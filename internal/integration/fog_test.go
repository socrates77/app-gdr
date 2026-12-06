package integration

import (
	"testing"

	"gdr/internal/client"
	"gdr/internal/proto"
	"gdr/internal/world"
)

// Due stanze 4×3 separate da una parete con una porta chiusa tra (3,1) e
// (4,1); si compare nella stanza ovest.
var twoRooms = []string{
	"+-+-+-+-+-+-+-+-+",
	"|S . . .|. . . .|",
	"+ + + + + + + + +",
	"|. . . .d. . . .|",
	"+ + + + + + + + +",
	"|. . . .|. . . .|",
	"+-+-+-+-+-+-+-+-+",
}

var door = proto.EdgeRef{X: 4, Y: 1, Vertical: true}

func sees(p player, tokenID string) bool {
	_, ok := p.State().Token(tokenID)
	return ok
}

func ack(t *testing.T, p player, what string, action func()) {
	t.Helper()
	if e := p.do(t, action); e.Kind != client.EventAck {
		t.Fatalf("%s: %+v", what, e)
	}
}

// Due giocatori in stanze diverse non si vedono finché qualcuno non apre la
// porta; richiusa, tornano a non vedersi ma ricordano la stanza dell'altro.
func TestPlayersInSeparateRoomsSeeEachOtherThroughDoor(t *testing.T) {
	w, spawns, err := world.ParseMap(twoRooms)
	if err != nil {
		t.Fatal(err)
	}
	h := startHostWith(t, w, spawns[0])
	gm := h.connectKey(t, "Master", gmKey)
	alice := h.connect(t, "Alice")
	bob := h.connect(t, "Bob")
	// All'inizio sono nella stessa stanza: aspettare che si vedano, prima di
	// controllare che smettano di vedersi.
	eventually(t, "Alice vede Bob all'ingresso", func() bool { return sees(alice, "t-p2") })
	eventually(t, "Bob vede Alice all'ingresso", func() bool { return sees(bob, "t-p1") })

	// Il master porta Bob nella stanza est e richiude la porta.
	ack(t, gm, "apre", func() { gm.OpenDoor(door) })
	ack(t, gm, "porta Bob", func() { gm.Move("t-p2", proto.Pos{X: 6, Y: 1}) })
	ack(t, gm, "chiude", func() { gm.CloseDoor(door) })

	eventually(t, "Alice non vede Bob", func() bool { return !sees(alice, "t-p2") })
	eventually(t, "Bob non vede Alice", func() bool { return !sees(bob, "t-p1") })
	east := proto.Pos{X: 7, Y: 2}
	doorClosed := func(p player) bool {
		e, _ := p.State().Edge(door)
		return e == proto.EdgeDoorClosed
	}
	// I messaggi arrivano in modo asincrono: si controlla lo stato a cui il
	// client arriva (la precisione messaggio per messaggio la verifica il test
	// a oracolo del server).
	eventually(t, "Alice non vede la stanza est", func() bool {
		return doorClosed(alice) && alice.State().Vis(east) != client.VisVisible
	})
	// Il master vede tutti.
	eventually(t, "il master vede tutti", func() bool { return sees(gm, "t-p1") && sees(gm, "t-p2") })

	// Bob si muove nella sua stanza: per Alice non cambia niente.
	ack(t, bob, "Bob si muove", func() { bob.Move("t-p2", proto.Pos{X: 7, Y: 2}) })
	if sees(alice, "t-p2") {
		t.Error("Alice vede Bob muoversi oltre la porta chiusa")
	}

	// Alice va alla porta e la apre: si vedono a vicenda.
	ack(t, alice, "Alice va alla porta", func() { alice.Move("t-p1", proto.Pos{X: 3, Y: 1}) })
	ack(t, alice, "Alice apre", func() { alice.OpenDoor(door) })
	eventually(t, "Alice vede Bob", func() bool { return sees(alice, "t-p2") })
	eventually(t, "Bob vede Alice", func() bool { return sees(bob, "t-p1") })
	eventually(t, "Alice vede la stanza est", func() bool { return alice.State().Vis(east) == client.VisVisible })

	// Richiusa la porta: non si vedono più, ma Alice ricorda la stanza est.
	ack(t, alice, "Alice chiude", func() { alice.CloseDoor(door) })
	eventually(t, "Alice non vede più Bob e ricorda la stanza est", func() bool {
		return doorClosed(alice) && !sees(alice, "t-p2") && alice.State().Vis(east) == client.VisExplored
	})
	eventually(t, "Bob non vede più Alice", func() bool { return !sees(bob, "t-p1") })
}
