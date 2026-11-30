package client

import (
	"testing"

	"gdr/internal/proto"
	"gdr/internal/world"
)

// Due stanze separate da una porta chiusa tra (2,0) e (3,0).
func roomsServer(t *testing.T) *killableServer {
	t.Helper()
	w, spawns, err := world.ParseMap([]string{
		"+-+-+-+-+-+-+",
		"|S . .d. . .|",
		"+ + + + + + +",
		"|. . .|. . .|",
		"+-+-+-+-+-+-+",
	})
	if err != nil {
		t.Fatal(err)
	}
	return startServerWith(t, w, spawns[0])
}

var door = proto.EdgeRef{X: 3, Y: 0, Vertical: true}

func TestFogDoorsAndGMTools(t *testing.T) {
	srv := roomsServer(t)
	alice, _ := startClient(t, srv.url, "Alice", "")
	waitEvent(t, alice, EventConnected)
	gm, _ := startClient(t, srv.url, "Master", testGMKey)
	waitEvent(t, gm, EventConnected)

	st := alice.State()
	if st.Vis(proto.Pos{X: 4, Y: 0}) != VisUnknown || st.Vis(proto.Pos{X: 2, Y: 1}) != VisVisible {
		t.Fatalf("vista iniziale di Alice: %v", visMap(st))
	}
	if e, _ := st.Edge(door); e != proto.EdgeDoorClosed {
		t.Fatalf("porta = %q", e)
	}

	// Alice va alla porta e la apre: vede l'altra stanza.
	alice.Move("t-p1", proto.Pos{X: 2, Y: 0})
	waitEvent(t, alice, EventAck)
	alice.OpenDoor(door)
	waitEvent(t, alice, EventAck)
	waitFor(t, "stanza scoperta", func(s *State) bool {
		e, _ := s.Edge(door)
		return e == proto.EdgeDoorOpen && s.Vis(proto.Pos{X: 4, Y: 0}) == VisVisible
	}, alice)

	// Richiusa, la stanza resta esplorata.
	alice.CloseDoor(door)
	waitEvent(t, alice, EventAck)
	waitFor(t, "stanza ricordata", func(s *State) bool {
		return s.Vis(proto.Pos{X: 4, Y: 0}) == VisExplored
	}, alice)

	// Il GM la chiude a chiave: Alice non può riaprirla.
	gm.LockDoor(door)
	waitEvent(t, gm, EventAck)
	alice.OpenDoor(door)
	if e := waitEvent(t, alice, EventReject); e.Code != proto.CodeLocked {
		t.Errorf("rifiuto = %+v", e)
	}

	// PNG nascosto: il GM lo vede, Alice no; mostrato, Alice lo vede.
	gm.CreateNPC(proto.Pos{X: 0, Y: 1}, 0, true)
	waitEvent(t, gm, EventAck)
	waitFor(t, "PNG per il GM", func(s *State) bool { _, ok := s.Token("npc-1"); return ok }, gm)
	if _, ok := alice.State().Token("npc-1"); ok {
		t.Error("Alice vede il PNG nascosto")
	}
	gm.SetHidden("npc-1", false)
	waitEvent(t, gm, EventAck)
	waitFor(t, "PNG per Alice", func(s *State) bool { _, ok := s.Token("npc-1"); return ok }, alice)

	// Rivelazione: Alice vede una casella dell'altra stanza.
	gm.Reveal([]proto.Pos{{X: 5, Y: 1}}, false)
	waitEvent(t, gm, EventAck)
	waitFor(t, "casella rivelata", func(s *State) bool { return s.Vis(proto.Pos{X: 5, Y: 1}) == VisVisible }, alice)
	waitFor(t, "rivelata per il GM", func(s *State) bool { return s.Revealed(proto.Pos{X: 5, Y: 1}) }, gm)

	// Vedi come Alice e ritorno alla vista completa.
	gm.ViewAs("p1")
	waitEvent(t, gm, EventAck)
	waitFor(t, "vista di Alice", func(s *State) bool {
		return s.ViewAs == "p1" && s.Vis(proto.Pos{X: 4, Y: 0}) == VisExplored
	}, gm)
	gm.ViewAs("")
	waitEvent(t, gm, EventAck)
	waitFor(t, "vista completa", func(s *State) bool {
		return s.ViewAs == "" && s.Vis(proto.Pos{X: 3, Y: 1}) == VisVisible
	}, gm)

	// Azioni del GM da un giocatore: rifiutate.
	alice.ViewAs("p1")
	if e := waitEvent(t, alice, EventReject); e.Code != proto.CodeGMOnly {
		t.Errorf("rifiuto = %+v", e)
	}
}
