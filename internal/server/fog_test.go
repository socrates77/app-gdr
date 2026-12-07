package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"gdr/internal/proto"
	"gdr/internal/world"
)

// Due stanze 3×3 e 5×3 separate da una parete con una porta chiusa tra (2,0)
// e (3,0). I giocatori compaiono vicino a S.
var roomsMap = []string{
	"+-+-+-+-+-+-+-+-+",
	"|S . .d. . . . .|",
	"+ + + + + + + + +",
	"|. . .|. . . . .|",
	"+ + + + + + + + +",
	"|. . .|. . . . .|",
	"+-+-+-+-+-+-+-+-+",
}

var door = proto.EdgeRef{X: 3, Y: 0, Vertical: true}

func startMapServer(t *testing.T, rows []string, mod func(*Config)) string {
	t.Helper()
	w, spawns, err := world.ParseMap(rows)
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{World: w, GMKey: testGMKey, Spawn: spawns[0], AllowNameJoin: true}
	if mod != nil {
		mod(&cfg)
	}
	srv, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		_ = srv.Run(ctx)
	}()
	hs := httptest.NewServer(srv)
	t.Cleanup(func() {
		cancel()
		<-runDone
		hs.Close()
	})
	return "ws" + strings.TrimPrefix(hs.URL, "http")
}

// collect restituisce tutti i messaggi in attesa per il client (fino al
// Pong di un Ping mandato ora, escluso).
func collect(t *testing.T, c *testClient) []proto.Message {
	t.Helper()
	c.send(proto.Ping{Nonce: 77})
	msgs := until[proto.Pong](t, c)
	return msgs[:len(msgs)-1]
}

// act manda un intent e restituisce i messaggi ricevuti fino all'esito,
// verificando che sia un Ack.
func act(t *testing.T, c *testClient, in proto.Intent) []proto.Message {
	t.Helper()
	c.send(in)
	for msgs := []proto.Message{}; ; {
		msg, err := c.recv()
		if err != nil {
			t.Fatalf("recv: %v", err)
		}
		switch m := msg.(type) {
		case proto.Ack:
			return msgs
		case proto.Reject:
			t.Fatalf("intent %+v rifiutato: %s (%s)", in, m.Code, m.Reason)
		}
		msgs = append(msgs, msg)
	}
}

// refuse manda un intent e verifica che sia rifiutato con il codice dato.
func refuse(t *testing.T, c *testClient, in proto.Intent, code string) {
	t.Helper()
	c.send(in)
	msgs := until[proto.Reject](t, c)
	if len(msgs) != 1 {
		t.Errorf("prima del rifiuto: %+v", msgs[:len(msgs)-1])
	}
	if rej := msgs[len(msgs)-1].(proto.Reject); rej.Code != code {
		t.Errorf("intent %+v: codice %q (%s), atteso %q", in, rej.Code, rej.Reason, code)
	}
}

func move(id string, x, y int) proto.Intent {
	return proto.Intent{MoveToken: &proto.MoveToken{TokenID: id, To: proto.Pos{X: x, Y: y}}}
}

// separateRooms fa entrare GM, Alice (p1) e Bob (p2); il GM porta Bob in
// (5,1), nell'altra stanza, e richiude la porta.
func separateRooms(t *testing.T, url string) (gm, alice, bob *testClient) {
	t.Helper()
	gm, _ = join(t, url, "Master", testGMKey)
	alice, _ = join(t, url, "Alice", "")
	bob, _ = join(t, url, "Bob", "")
	act(t, gm, proto.Intent{OpenDoor: &proto.DoorAction{Edge: door}})
	act(t, gm, move("t-p2", 5, 1))
	act(t, gm, proto.Intent{CloseDoor: &proto.DoorAction{Edge: door}})
	collect(t, alice)
	collect(t, bob)
	return gm, alice, bob
}

func snapshotOf(t *testing.T, c *testClient) proto.Snapshot {
	t.Helper()
	c.send(proto.SnapshotRequest{})
	return expect[proto.Snapshot](t, c)
}

func has(a proto.Area, x, y int) bool {
	for _, p := range a.Cells() {
		if p == (proto.Pos{X: x, Y: y}) {
			return true
		}
	}
	return false
}

func TestFogSeparateRooms(t *testing.T) {
	url := startMapServer(t, roomsMap, nil)
	gm, alice, bob := separateRooms(t, url)

	snap := snapshotOf(t, alice)
	if _, ok := tokenIn(snap, "t-p2"); ok {
		t.Error("Alice vede Bob attraverso la porta chiusa")
	}
	if has(snap.Visible, 5, 1) || has(snap.Explored, 7, 2) {
		t.Errorf("Alice vede o ricorda la stanza di Bob: %+v", snap)
	}
	if !has(snap.Visible, 0, 0) || !has(snap.Visible, 2, 2) {
		t.Errorf("Alice non vede la propria stanza: %+v", snap.Visible)
	}

	// Bob si muove nella sua stanza: ad Alice non arriva niente.
	act(t, bob, move("t-p2", 6, 2))
	quiet(t, alice)

	// Alice non è accanto alla porta; ci va e la apre: i due si vedono a
	// vicenda (lo shadowcasting è simmetrico).
	refuse(t, alice, proto.Intent{OpenDoor: &proto.DoorAction{Edge: door}}, proto.CodeNotAdjacent)
	act(t, alice, move("t-p1", 2, 0))
	got := act(t, alice, proto.Intent{OpenDoor: &proto.DoorAction{Edge: door}})
	if e, ok := find[proto.EntityEnter](got); !ok || e.Token.ID != "t-p2" {
		t.Errorf("aprendo la porta Alice riceve %+v", got)
	}
	if rc, ok := find[proto.RevealChunks](got); !ok || len(rc.Chunks) == 0 {
		t.Errorf("nessun terreno scoperto: %+v", got)
	}
	if e, ok := find[proto.EntityEnter](collect(t, bob)); !ok || e.Token.ID != "t-p1" {
		t.Error("Bob non vede entrare Alice")
	}
	collect(t, gm)

	// Richiusa la porta, Alice ricorda la stanza ma non ci vede Bob, e la
	// porta resta nel suo ultimo stato visto (chiusa, perché la vede).
	got = act(t, alice, proto.Intent{CloseDoor: &proto.DoorAction{Edge: door}})
	if l, ok := find[proto.EntityLeave](got); !ok || l.TokenID != "t-p2" {
		t.Errorf("chiudendo la porta Alice riceve %+v", got)
	}
	snap = snapshotOf(t, alice)
	if has(snap.Visible, 6, 2) || !has(snap.Explored, 4, 0) {
		t.Errorf("visibili %v esplorate %v", snap.Visible, snap.Explored)
	}
}

func TestFogHiddenNPC(t *testing.T) {
	url := startMapServer(t, roomsMap, nil)
	gm, alice, bob := separateRooms(t, url)

	// PNG nascosto nella stanza di Alice: lo vede solo il GM.
	got := act(t, gm, proto.Intent{CreateToken: &proto.CreateToken{Pos: proto.Pos{X: 1, Y: 2}, Vision: 8, Hidden: true}})
	if e, ok := find[proto.EntityEnter](got); !ok || e.Token.ID != "npc-1" || !e.Token.Hidden || e.Token.Vision != 8 {
		t.Errorf("il GM riceve %+v", got)
	}
	quiet(t, alice)
	quiet(t, bob)

	// Alice prova a muoversi sul PNG: rifiuto generico, non "occupata".
	refuse(t, alice, move("t-p1", 1, 2), proto.CodeUnreachable)
	// Muovere il PNG o un token inesistente dà la stessa risposta.
	refuse(t, alice, move("npc-1", 0, 2), proto.CodeNotAllowed)
	refuse(t, alice, move("npc-9", 0, 2), proto.CodeNotAllowed)

	// Mostrato, Alice lo vede comparire senza i dati del master.
	act(t, gm, proto.Intent{SetHidden: &proto.SetHidden{TokenID: "npc-1", Hidden: false}})
	e := expect[proto.EntityEnter](t, alice)
	if e.Token.ID != "npc-1" || e.Token.Hidden || e.Token.Vision != 0 {
		t.Errorf("Alice riceve %+v", e.Token)
	}
	quiet(t, bob)
	refuse(t, alice, move("t-p1", 1, 2), proto.CodeOccupied)

	// Nascosto di nuovo, esce dalla vista di Alice.
	act(t, gm, proto.Intent{SetHidden: &proto.SetHidden{TokenID: "npc-1", Hidden: true}})
	if l := expect[proto.EntityLeave](t, alice); l.TokenID != "npc-1" {
		t.Errorf("leave = %+v", l)
	}

	// Azioni riservate al master.
	refuse(t, alice, proto.Intent{CreateToken: &proto.CreateToken{Pos: proto.Pos{X: 0, Y: 2}}}, proto.CodeGMOnly)
	refuse(t, alice, proto.Intent{SetHidden: &proto.SetHidden{TokenID: "t-p1", Hidden: true}}, proto.CodeGMOnly)
	refuse(t, gm, proto.Intent{SetHidden: &proto.SetHidden{TokenID: "npc-1", Hidden: true}}, proto.CodeSameState)
	refuse(t, gm, proto.Intent{CreateToken: &proto.CreateToken{Pos: proto.Pos{X: 1, Y: 2}}}, proto.CodeOccupied)
	refuse(t, gm, proto.Intent{CreateToken: &proto.CreateToken{Pos: proto.Pos{X: 0, Y: 2}, Vision: -1}}, proto.CodeBadRequest)
}

func TestFogDoors(t *testing.T) {
	url := startMapServer(t, roomsMap, nil)
	gm, alice, _ := separateRooms(t, url)
	act(t, alice, move("t-p1", 2, 0))
	collect(t, gm)

	tests := []struct {
		name string
		c    *testClient
		in   proto.Intent
		code string
	}{
		{"bordo fuori mappa", alice, proto.Intent{OpenDoor: &proto.DoorAction{Edge: proto.EdgeRef{X: 99, Y: 0}}}, proto.CodeBadRequest},
		{"bordo mai visto", alice, proto.Intent{OpenDoor: &proto.DoorAction{Edge: proto.EdgeRef{X: 7, Y: 2, Vertical: true}}}, proto.CodeNoDoor},
		{"muro conosciuto", alice, proto.Intent{OpenDoor: &proto.DoorAction{Edge: proto.EdgeRef{X: 3, Y: 1, Vertical: true}}}, proto.CodeNoDoor},
		{"già chiusa", alice, proto.Intent{CloseDoor: &proto.DoorAction{Edge: door}}, proto.CodeSameState},
		{"chiave al giocatore", alice, proto.Intent{LockDoor: &proto.DoorAction{Edge: door}}, proto.CodeGMOnly},
		{"GM su un muro", gm, proto.Intent{OpenDoor: &proto.DoorAction{Edge: proto.EdgeRef{X: 3, Y: 1, Vertical: true}}}, proto.CodeNoDoor},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) { refuse(t, tc.c, tc.in, tc.code) })
	}

	// Il GM chiude a chiave: Alice, che la vede, riceve il nuovo stato.
	act(t, gm, proto.Intent{LockDoor: &proto.DoorAction{Edge: door}})
	rc := expect[proto.RevealChunks](t, alice)
	if len(rc.Chunks) != 1 || len(rc.Chunks[0].Edges) != 1 || rc.Chunks[0].Edges[0].State != proto.EdgeDoorLocked {
		t.Errorf("Alice riceve %+v", rc)
	}
	refuse(t, alice, proto.Intent{OpenDoor: &proto.DoorAction{Edge: door}}, proto.CodeLocked)
	act(t, gm, proto.Intent{OpenDoor: &proto.DoorAction{Edge: door}})
}

func TestFogRevealHide(t *testing.T) {
	url := startMapServer(t, roomsMap, nil)
	gm, alice, bob := separateRooms(t, url)

	// Caselle che Alice non ha mai visto (nemmeno dalla porta aperta).
	cells := proto.Area{{X: 6, Y: 2, N: 2}}
	got := act(t, gm, proto.Intent{RevealCells: &proto.RevealCells{Cells: cells}})
	if s, ok := find[proto.Snapshot](got); !ok || !has(s.Revealed, 7, 2) {
		t.Errorf("il GM riceve %+v", got)
	}
	msgs := collect(t, alice)
	rc, ok1 := find[proto.RevealChunks](msgs)
	vd, ok2 := find[proto.VisionDelta](msgs)
	if !ok1 || !ok2 || !has(rc.Chunks[0].Cells, 6, 2) || !has(vd.Seen, 7, 2) {
		t.Errorf("Alice riceve %+v", msgs)
	}
	collect(t, bob)

	got = act(t, gm, proto.Intent{RevealCells: &proto.RevealCells{Cells: cells, Hide: true}})
	if s, ok := find[proto.Snapshot](got); !ok || len(s.Revealed) != 0 {
		t.Errorf("il GM riceve %+v", got)
	}
	// Alice dimentica le caselle e i loro bordi.
	msgs = collect(t, alice)
	rc, ok1 = find[proto.RevealChunks](msgs)
	vd, ok2 = find[proto.VisionDelta](msgs)
	if !ok1 || !ok2 || len(rc.Chunks[0].Cleared) == 0 || vd.Forgotten.Len() != 2 || len(vd.Unseen) != 0 {
		t.Errorf("Alice riceve %+v", msgs)
	}

	refuse(t, alice, proto.Intent{RevealCells: &proto.RevealCells{Cells: cells}}, proto.CodeGMOnly)
}

func TestFogViewAs(t *testing.T) {
	url := startMapServer(t, roomsMap, nil)
	gm, alice, bob := separateRooms(t, url)

	act(t, gm, proto.Intent{CreateToken: &proto.CreateToken{Pos: proto.Pos{X: 0, Y: 2}, Hidden: true}})
	quiet(t, alice)

	got := act(t, gm, proto.Intent{ViewAs: &proto.ViewAs{PlayerID: "p1"}})
	snap, ok := find[proto.Snapshot](got)
	if !ok || snap.ViewAs != "p1" || len(snap.Revealed) != 0 {
		t.Fatalf("il GM riceve %+v", got)
	}
	if len(snap.Tokens) != 1 || snap.Tokens[0].ID != "t-p1" || has(snap.Visible, 5, 1) {
		t.Errorf("vista di Alice per il GM: %+v", snap)
	}

	// Bob si muove nella sua stanza: il GM, che guarda come Alice, non lo sa.
	act(t, bob, move("t-p2", 6, 2))
	quiet(t, gm)
	// Alice si muove: il GM vede l'update.
	act(t, alice, move("t-p1", 1, 0))
	if _, ok := find[proto.EntityUpdate](collect(t, gm)); !ok {
		t.Error("il GM non vede muoversi Alice")
	}

	got = act(t, gm, proto.Intent{ViewAs: &proto.ViewAs{}})
	if snap, ok := find[proto.Snapshot](got); !ok || snap.ViewAs != "" || len(snap.Tokens) != 3 {
		t.Errorf("tornando alla vista completa il GM riceve %+v", got)
	}

	refuse(t, gm, proto.Intent{ViewAs: &proto.ViewAs{PlayerID: "gm"}}, proto.CodeUnknownUser)
	refuse(t, gm, proto.Intent{ViewAs: &proto.ViewAs{PlayerID: "p9"}}, proto.CodeUnknownUser)
	refuse(t, alice, proto.Intent{ViewAs: &proto.ViewAs{PlayerID: "p2"}}, proto.CodeGMOnly)
}

func TestNewTokenVision(t *testing.T) {
	url := startMapServer(t, roomsMap, func(c *Config) { c.TokenVision = 1 })
	_, wel := join(t, url, "Alice", "")
	tk, _ := tokenIn(wel.Snapshot, "t-p1")
	// Raggio 1 con soglia r²+r: la casella, le due vicine e la diagonale.
	if tk.Vision != 1 || wel.Snapshot.Visible.Len() != 4 {
		t.Errorf("token %+v, %d caselle visibili", tk, wel.Snapshot.Visible.Len())
	}
}
