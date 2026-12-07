package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"gdr/internal/proto"
	"gdr/internal/world"
)

const testGMKey = "chiave-di-prova"

// startServer avvia un server su una mappa 10×6 con un muro in x=4.
func startServer(t *testing.T, mod func(*Config)) string {
	t.Helper()
	_, url := startServerSrv(t, mod)
	return url
}

// startServerSrv è come startServer ma restituisce anche il server.
func startServerSrv(t *testing.T, mod func(*Config)) (*Server, string) {
	t.Helper()
	w, err := world.New(10, 6)
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 5; y++ {
		_ = w.SetBlocked(world.Pos{X: 4, Y: y}, true)
	}
	cfg := Config{World: w, GMKey: testGMKey, Spawn: world.Pos{X: 1, Y: 1}, AllowNameJoin: true}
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
	return srv, "ws" + strings.TrimPrefix(hs.URL, "http")
}

type testClient struct {
	t   *testing.T
	ws  *websocket.Conn
	seq uint64
}

func dial(t *testing.T, url string) *testClient {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	return &testClient{t: t, ws: ws}
}

func (c *testClient) send(msg proto.Message) uint64 {
	c.t.Helper()
	c.seq++
	b, err := proto.Encode(c.seq, msg)
	if err != nil {
		c.t.Fatal(err)
	}
	c.sendRaw(b)
	return c.seq
}

func (c *testClient) sendRaw(b []byte) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := c.ws.Write(ctx, websocket.MessageText, b); err != nil {
		c.t.Fatalf("write: %v", err)
	}
}

func (c *testClient) recv() (proto.Message, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, data, err := c.ws.Read(ctx)
	if err != nil {
		return nil, err
	}
	_, msg, err := proto.Decode(data)
	return msg, err
}

// expect legge il prossimo messaggio e verifica che sia di tipo T.
func expect[T proto.Message](t *testing.T, c *testClient) T {
	t.Helper()
	msg, err := c.recv()
	if err != nil {
		t.Fatalf("recv: %v", err)
	}
	m, ok := msg.(T)
	if !ok {
		var zero T
		t.Fatalf("ricevuto %#v, atteso %s", msg, zero.Type())
	}
	return m
}

// until legge i messaggi fino al primo di tipo T (compreso) e li restituisce
// tutti; l'ultimo è il T.
func until[T proto.Message](t *testing.T, c *testClient) []proto.Message {
	t.Helper()
	var got []proto.Message
	for {
		msg, err := c.recv()
		if err != nil {
			t.Fatalf("recv dopo %d messaggi: %v", len(got), err)
		}
		got = append(got, msg)
		if _, ok := msg.(T); ok {
			return got
		}
	}
}

// find restituisce il primo messaggio di tipo T in msgs.
func find[T proto.Message](msgs []proto.Message) (T, bool) {
	for _, m := range msgs {
		if v, ok := m.(T); ok {
			return v, true
		}
	}
	var zero T
	return zero, false
}

// quiet verifica che il client non abbia messaggi in attesa: il Pong deve
// essere la prima cosa che riceve.
func quiet(t *testing.T, c *testClient) {
	t.Helper()
	c.send(proto.Ping{Nonce: 99})
	msg, err := c.recv()
	if err != nil {
		t.Fatalf("recv: %v", err)
	}
	if _, ok := msg.(proto.Pong); !ok {
		t.Fatalf("ricevuto %#v invece del Pong", msg)
	}
}

func join(t *testing.T, url, name, gmKey string) (*testClient, proto.Welcome) {
	t.Helper()
	c := dial(t, url)
	c.send(proto.Hello{Proto: proto.Version, Name: name, GMKey: gmKey})
	return c, expect[proto.Welcome](t, c)
}

func tokenIn(snap proto.Snapshot, id string) (proto.Token, bool) {
	for _, tk := range snap.Tokens {
		if tk.ID == id {
			return tk, true
		}
	}
	return proto.Token{}, false
}

func TestJoinPlayer(t *testing.T) {
	url := startServer(t, nil)
	_, wel := join(t, url, "Alice", "")

	if wel.Role != proto.RolePlayer || wel.PlayerID != "p1" {
		t.Errorf("welcome = %s/%s, atteso p1/player", wel.PlayerID, wel.Role)
	}
	if len(wel.Tokens) != 1 || wel.Tokens[0] != "t-p1" {
		t.Fatalf("token controllati = %v, atteso [t-p1]", wel.Tokens)
	}
	snap := wel.Snapshot
	if snap.Width != 10 || snap.Height != 6 || snap.Blocked.Len() != 5 {
		t.Errorf("snapshot %dx%d con %d celle bloccate", snap.Width, snap.Height, snap.Blocked.Len())
	}
	tk, ok := tokenIn(snap, "t-p1")
	if !ok || tk.Pos != (proto.Pos{X: 1, Y: 1}) || tk.OwnerID != "p1" || tk.Speed != DefaultTokenSpeed {
		t.Errorf("token = %+v, %v", tk, ok)
	}
}

func TestJoinBroadcastsNewToken(t *testing.T) {
	url := startServer(t, nil)
	alice, awel := join(t, url, "Alice", "")
	_, wel := join(t, url, "Bob", "")

	// Sulla mappa aperta Alice vede arrivare Bob, con la versione della
	// propria vista successiva a quella del Welcome.
	enter := expect[proto.EntityEnter](t, alice)
	if enter.Token.ID != "t-p2" || enter.Version != awel.Snapshot.Version+1 {
		t.Errorf("enter = %+v, attesa versione %d", enter, awel.Snapshot.Version+1)
	}
	if enter.Token.Vision != 0 {
		t.Errorf("Alice conosce la visione del token di Bob: %+v", enter.Token)
	}
	if len(wel.Snapshot.Tokens) != 2 {
		t.Errorf("Bob vede %d token, attesi 2", len(wel.Snapshot.Tokens))
	}
}

func TestJoinGM(t *testing.T) {
	url := startServer(t, nil)
	_, alice := join(t, url, "Alice", "")
	_, wel := join(t, url, "Master", testGMKey)

	if wel.Role != proto.RoleGM || wel.PlayerID != string(GMPlayerID) || len(wel.Tokens) != 0 {
		t.Errorf("welcome GM = %+v", wel)
	}
	if len(wel.Snapshot.Tokens) != 1 || wel.Snapshot.Explored.Len() != 60 || wel.Snapshot.Visible.Len() != 60 {
		t.Errorf("il GM non vede tutto: %+v", wel.Snapshot)
	}
	if alice.Snapshot.Explored.Len() >= 60 {
		t.Errorf("Alice vede dietro il muro: %d caselle", alice.Snapshot.Explored.Len())
	}
}

func TestJoinRejected(t *testing.T) {
	tests := []struct {
		name     string
		noGMKey  bool // server senza chiave GM
		first    proto.Message
		wantCode string
	}{
		{"chiave GM sbagliata", false, proto.Hello{Proto: proto.Version, Name: "M", GMKey: "x"}, proto.CodeNotAllowed},
		{"chiave GM senza GM configurato", true, proto.Hello{Proto: proto.Version, Name: "M", GMKey: testGMKey}, proto.CodeNotAllowed},
		{"versione protocollo", false, proto.Hello{Proto: 99, Name: "Alice"}, proto.CodeVersion},
		{"nome vuoto", false, proto.Hello{Proto: proto.Version, Name: "   "}, proto.CodeBadRequest},
		{"nome troppo lungo", false, proto.Hello{Proto: proto.Version, Name: strings.Repeat("a", MaxNameLen+1)}, proto.CodeBadRequest},
		{"nome non stampabile", false, proto.Hello{Proto: proto.Version, Name: "a\x00b"}, proto.CodeBadRequest},
		{"primo messaggio non hello", false, proto.Ping{Nonce: 1}, proto.CodeBadRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			url := startServer(t, func(c *Config) {
				if tc.noGMKey {
					c.GMKey = ""
				}
			})
			c := dial(t, url)
			c.send(tc.first)
			rej := expect[proto.Reject](t, c)
			if rej.Code != tc.wantCode {
				t.Errorf("codice = %q (%s), atteso %q", rej.Code, rej.Reason, tc.wantCode)
			}
			if _, err := c.recv(); err == nil {
				t.Error("la connessione è rimasta aperta dopo il rifiuto")
			}
		})
	}
}

func TestJoinNameInUse(t *testing.T) {
	url := startServer(t, nil)
	join(t, url, "Alice", "")
	c := dial(t, url)
	c.send(proto.Hello{Proto: proto.Version, Name: "Alice"})
	if rej := expect[proto.Reject](t, c); rej.Code != proto.CodeNameInUse {
		t.Errorf("codice = %q, atteso %q", rej.Code, proto.CodeNameInUse)
	}
}

func TestMove(t *testing.T) {
	url := startServer(t, nil)
	alice, _ := join(t, url, "Alice", "")
	bob, bwel := join(t, url, "Bob", "")
	expect[proto.EntityEnter](t, alice) // ingresso di Bob
	bobTok, _ := tokenIn(bwel.Snapshot, "t-p2")

	// Alice muove il proprio token: update a entrambi, poi Ack ad Alice.
	dest := proto.Pos{X: 3, Y: 3}
	seq := alice.send(proto.Intent{MoveToken: &proto.MoveToken{TokenID: "t-p1", To: dest}})
	msgs := until[proto.Ack](t, alice)
	if ack := msgs[len(msgs)-1].(proto.Ack); ack.Ref != seq {
		t.Errorf("ack.ref = %d, atteso %d", ack.Ref, seq)
	}
	for _, got := range [][]proto.Message{msgs, until[proto.EntityUpdate](t, bob)} {
		upd, ok := find[proto.EntityUpdate](got)
		if !ok || upd.Token.ID != "t-p1" || upd.Token.Pos != dest {
			t.Errorf("update = %+v, %v", upd, ok)
		}
	}

	// Alice prova a muovere il token di Bob: Reject solo ad Alice.
	seq = alice.send(proto.Intent{MoveToken: &proto.MoveToken{TokenID: "t-p2", To: proto.Pos{X: 0, Y: 5}}})
	rej := expect[proto.Reject](t, alice)
	if rej.Ref != seq || rej.Code != proto.CodeNotAllowed {
		t.Errorf("reject = %+v, atteso ref %d codice %s", rej, seq, proto.CodeNotAllowed)
	}

	// Casella mai vista (dietro il muro), troppo lontana, bloccata.
	alice.send(proto.Intent{MoveToken: &proto.MoveToken{TokenID: "t-p1", To: proto.Pos{X: 9, Y: 0}}})
	if rej := expect[proto.Reject](t, alice); rej.Code != proto.CodeUnreachable {
		t.Errorf("codice = %q, atteso %q", rej.Code, proto.CodeUnreachable)
	}
	alice.send(proto.Intent{MoveToken: &proto.MoveToken{TokenID: "t-p1", To: proto.Pos{X: 3, Y: 3}}})
	if rej := expect[proto.Reject](t, alice); rej.Code != proto.CodeSamePos {
		t.Errorf("codice = %q, atteso %q", rej.Code, proto.CodeSamePos)
	}
	alice.send(proto.Intent{MoveToken: &proto.MoveToken{TokenID: "t-p1", To: proto.Pos{X: 4, Y: 2}}})
	if rej := expect[proto.Reject](t, alice); rej.Code != proto.CodeBlocked {
		t.Errorf("codice = %q, atteso %q", rej.Code, proto.CodeBlocked)
	}

	// Il token di Bob non si è mosso, e Bob non ha ricevuto nulla dai rifiuti.
	bob.send(proto.SnapshotRequest{})
	snap := expect[proto.Snapshot](t, bob)
	if tk, _ := tokenIn(snap, "t-p2"); tk.Pos != bobTok.Pos {
		t.Errorf("token di Bob in %v, atteso %v", tk.Pos, bobTok.Pos)
	}

	// Il GM può muovere il token di Bob, ma entro la sua velocità.
	gm, _ := join(t, url, "Master", testGMKey)
	seq = gm.send(proto.Intent{MoveToken: &proto.MoveToken{TokenID: "t-p2", To: proto.Pos{X: 0, Y: 4}}})
	msgs = until[proto.Ack](t, gm)
	if ack := msgs[len(msgs)-1].(proto.Ack); ack.Ref != seq {
		t.Errorf("ack GM = %+v", ack)
	}
	if _, ok := find[proto.EntityUpdate](msgs); !ok {
		t.Error("il GM non ha ricevuto l'update")
	}
	gm.send(proto.Intent{MoveToken: &proto.MoveToken{TokenID: "t-p2", To: proto.Pos{X: 9, Y: 0}}})
	if rej := expect[proto.Reject](t, gm); rej.Code != proto.CodeTooFar {
		t.Errorf("codice = %q, atteso %q", rej.Code, proto.CodeTooFar)
	}
}

func TestBadMessageKeepsConnection(t *testing.T) {
	url := startServer(t, nil)
	alice, _ := join(t, url, "Alice", "")

	alice.sendRaw([]byte(`{"type":"teleport","seq":5}`))
	if rej := expect[proto.Reject](t, alice); rej.Code != proto.CodeBadRequest {
		t.Errorf("codice = %q, atteso %q", rej.Code, proto.CodeBadRequest)
	}
	alice.send(proto.Hello{Proto: proto.Version, Name: "Alice"})
	if rej := expect[proto.Reject](t, alice); rej.Code != proto.CodeBadRequest {
		t.Errorf("secondo hello: codice = %q", rej.Code)
	}
	alice.send(proto.Ping{Nonce: 42})
	if pong := expect[proto.Pong](t, alice); pong.Nonce != 42 {
		t.Errorf("pong = %+v", pong)
	}
}

func TestRejoinKeepsToken(t *testing.T) {
	url := startServer(t, nil)
	alice, _ := join(t, url, "Alice", "")
	dest := proto.Pos{X: 2, Y: 3}
	alice.send(proto.Intent{MoveToken: &proto.MoveToken{TokenID: "t-p1", To: dest}})
	until[proto.Ack](t, alice)
	alice.ws.Close(websocket.StatusNormalClosure, "")

	// Il server può non aver ancora visto la chiusura: riprova finché il
	// nome non torna libero.
	deadline := time.Now().Add(2 * time.Second)
	for {
		c := dial(t, url)
		c.send(proto.Hello{Proto: proto.Version, Name: "Alice"})
		msg, err := c.recv()
		if err != nil {
			t.Fatalf("recv: %v", err)
		}
		if rej, ok := msg.(proto.Reject); ok && rej.Code == proto.CodeNameInUse && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		wel, ok := msg.(proto.Welcome)
		if !ok {
			t.Fatalf("ricevuto %#v, atteso Welcome", msg)
		}
		if wel.PlayerID != "p1" || len(wel.Tokens) != 1 || wel.Tokens[0] != "t-p1" {
			t.Errorf("welcome = %+v", wel)
		}
		if len(wel.Snapshot.Tokens) != 1 {
			t.Errorf("rientrando è stato creato un nuovo token: %+v", wel.Snapshot.Tokens)
		}
		if tk, _ := tokenIn(wel.Snapshot, "t-p1"); tk.Pos != dest {
			t.Errorf("token in %v, atteso %v", tk.Pos, dest)
		}
		return
	}
}

func TestReadTimeoutClosesIdleClient(t *testing.T) {
	url := startServer(t, func(c *Config) { c.ReadTimeout = 100 * time.Millisecond })
	alice, _ := join(t, url, "Alice", "")
	if _, err := alice.recv(); err == nil {
		t.Fatal("il client inattivo non è stato scollegato")
	}
}
