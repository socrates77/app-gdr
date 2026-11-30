package fog

import (
	"errors"
	"reflect"
	"testing"

	"gdr/internal/world"
)

const (
	alice world.PlayerID = "alice"
	bob   world.PlayerID = "bob"
	gm    world.PlayerID = "gm"
)

// twoRooms: due stanze 3×2 separate da una parete con una porta chiusa tra
// (2,0) e (3,0). Alice ha un token in (0,0), Bob in (5,1).
//
//	+-+-+-+-+-+-+
//	|. . .d. . .|
//	+ + + + + + +
//	|. . .|. . .|
//	+-+-+-+-+-+-+
func twoRooms(t *testing.T) *world.World {
	t.Helper()
	w, _ := parse(t,
		"+-+-+-+-+-+-+",
		"|. . .d. . .|",
		"+ + + + + + +",
		"|. . .|. . .|",
		"+-+-+-+-+-+-+",
	)
	w.AddPlayer(alice, world.RolePlayer)
	w.AddPlayer(bob, world.RolePlayer)
	w.AddPlayer(gm, world.RoleGM)
	for _, tok := range []world.Token{
		{ID: "a", OwnerID: alice, Pos: world.Pos{X: 0, Y: 0}, Speed: 6, Vision: 12},
		{ID: "b", OwnerID: bob, Pos: world.Pos{X: 5, Y: 1}, Speed: 6, Vision: 12},
	} {
		if err := w.AddToken(tok); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

var (
	left  = lines("***...", "***...")
	right = lines("...***", "...***")
	all   = lines("******", "******")
	none  = lines("......", "......")
)

func update(t *testing.T, f *Fog, w *world.World) map[world.PlayerID]Delta {
	t.Helper()
	d, err := f.Update(w)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func row(cells ...int) []world.Pos {
	var out []world.Pos
	for i := 0; i+1 < len(cells); i += 2 {
		out = append(out, world.Pos{X: cells[i], Y: cells[i+1]})
	}
	return out
}

func TestUpdateFirstView(t *testing.T) {
	w := twoRooms(t)
	f := New(6, 2, Options{})
	d := update(t, f, w)
	if _, ok := d[gm]; ok {
		t.Error("il GM non deve avere una vista")
	}
	if got := picture(f.Visible(alice)); got != left {
		t.Errorf("Alice vede:\n%s", got)
	}
	if got := picture(f.Visible(bob)); got != right {
		t.Errorf("Bob vede:\n%s", got)
	}
	want := row(0, 0, 1, 0, 2, 0, 0, 1, 1, 1, 2, 1)
	if !reflect.DeepEqual(d[alice], Delta{Seen: want, Discovered: want}) {
		t.Errorf("delta di Alice = %+v", d[alice])
	}
	// Un secondo calcolo senza cambiamenti non produce delta.
	if d := update(t, f, w); len(d) != 0 {
		t.Errorf("delta senza cambiamenti: %+v", d)
	}
}

func TestUpdateDoorAndMove(t *testing.T) {
	w := twoRooms(t)
	f := New(6, 2, Options{})
	update(t, f, w)

	door := world.EdgeID{X: 3, Y: 0, Vertical: true}
	if err := w.SetDoor(gm, door, world.EdgeDoorOpen); err != nil {
		t.Fatal(err)
	}
	d := update(t, f, w)
	// Da (0,0) la fila in basso della stanza di Bob resta dietro la parete.
	openView := lines("******", "***...")
	if got := picture(f.Visible(alice)); got != openView {
		t.Errorf("con la porta aperta Alice vede:\n%s", got)
	}
	if want := row(3, 0, 4, 0, 5, 0); !reflect.DeepEqual(d[alice].Discovered, want) {
		t.Errorf("scoperte = %v", d[alice].Discovered)
	}

	// Richiusa la porta, la stanza di Bob esce dalla vista ma resta in memoria.
	if err := w.SetDoor(gm, door, world.EdgeDoorClosed); err != nil {
		t.Fatal(err)
	}
	d = update(t, f, w)
	if got := picture(f.Visible(alice)); got != left {
		t.Errorf("con la porta chiusa Alice vede:\n%s", got)
	}
	if got := picture(f.Explored(alice)); got != openView {
		t.Errorf("Alice ricorda:\n%s", got)
	}
	if len(d[alice].Unseen) != 3 || len(d[alice].Discovered) != 0 || len(d[alice].Seen) != 0 {
		t.Errorf("delta = %+v", d[alice])
	}
	// Bob vedeva la stanza di Alice con la porta aperta e ora no.
	if !f.KnowsCell(bob, world.Pos{X: 2, Y: 0}) || f.CanSeeCell(bob, world.Pos{X: 2, Y: 0}) {
		t.Error("Bob deve ricordare la stanza di Alice senza vederla")
	}
}

func TestRevealAndHide(t *testing.T) {
	w := twoRooms(t)
	f := New(6, 2, Options{})
	update(t, f, w)

	f.Reveal(row(4, 0, 9, 9)) // la casella fuori mappa è ignorata
	d := update(t, f, w)
	if want := row(4, 0); !reflect.DeepEqual(d[alice], Delta{Seen: want, Discovered: want}) {
		t.Errorf("delta di Alice dopo la rivelazione = %+v", d[alice])
	}
	if _, ok := d[bob]; ok {
		t.Errorf("Bob vedeva già (4,0): delta %+v", d[bob])
	}

	// Richiudendo (4,0) e (1,0): Alice dimentica (4,0), ma (1,0) la vede con il
	// suo token e quindi per lei non cambia; Bob vede (4,0) con il suo token e
	// non aveva mai esplorato (1,0).
	f.Hide(row(4, 0, 1, 0))
	d = update(t, f, w)
	if want := row(4, 0); !reflect.DeepEqual(d[alice], Delta{Unseen: want, Forgotten: want}) {
		t.Errorf("delta di Alice dopo la richiusura = %+v", d[alice])
	}
	if _, ok := d[bob]; ok {
		t.Errorf("delta di Bob = %+v", d[bob])
	}
	if f.Revealed().Count() != 0 {
		t.Error("non devono restare caselle rivelate")
	}

	// Una casella solo ricordata e poi richiusa sparisce dalla memoria.
	door := world.EdgeID{X: 3, Y: 0, Vertical: true}
	if err := w.SetDoor(gm, door, world.EdgeDoorOpen); err != nil {
		t.Fatal(err)
	}
	update(t, f, w)
	if err := w.SetDoor(gm, door, world.EdgeDoorClosed); err != nil {
		t.Fatal(err)
	}
	update(t, f, w)
	f.Hide(row(5, 0))
	d = update(t, f, w)
	if want := row(5, 0); !reflect.DeepEqual(d[alice], Delta{Forgotten: want}) {
		t.Errorf("delta di Alice = %+v", d[alice])
	}
	if f.KnowsCell(alice, world.Pos{X: 5, Y: 0}) {
		t.Error("Alice ricorda ancora (5,0)")
	}
}

func TestGroupVision(t *testing.T) {
	w := twoRooms(t)
	f := New(6, 2, Options{GroupVision: true})
	update(t, f, w)
	for _, pid := range []world.PlayerID{alice, bob} {
		if got := picture(f.Visible(pid)); got != all {
			t.Errorf("%s con visione di gruppo vede:\n%s", pid, got)
		}
	}
}

func TestNoTokens(t *testing.T) {
	w := twoRooms(t)
	w.AddPlayer("carol", world.RolePlayer)
	f := New(6, 2, Options{})
	d := update(t, f, w)
	if _, ok := d["carol"]; ok {
		t.Errorf("chi non ha token non vede niente: %+v", d["carol"])
	}
	if got := picture(f.Visible("carol")); got != none {
		t.Errorf("Carol vede:\n%s", got)
	}
	if got := picture(f.Explored("mallory")); got != none {
		t.Errorf("un giocatore sconosciuto ricorda:\n%s", got)
	}
}

func TestSizeMismatch(t *testing.T) {
	w := twoRooms(t)
	if _, err := New(5, 2, Options{}).Update(w); !errors.Is(err, ErrSizeMismatch) {
		t.Errorf("errore = %v", err)
	}
}

func TestCanSeeToken(t *testing.T) {
	w := twoRooms(t)
	f := New(6, 2, Options{})
	update(t, f, w)
	tests := []struct {
		name string
		pid  world.PlayerID
		tok  world.Token
		want bool
	}{
		{"proprio", alice, world.Token{OwnerID: alice, Pos: world.Pos{X: 0, Y: 0}}, true},
		{"proprio nascosto", alice, world.Token{OwnerID: alice, Pos: world.Pos{X: 0, Y: 0}, Hidden: true}, true},
		{"altrui in vista", alice, world.Token{OwnerID: gm, Pos: world.Pos{X: 2, Y: 1}}, true},
		{"altrui nascosto in vista", alice, world.Token{OwnerID: gm, Pos: world.Pos{X: 2, Y: 1}, Hidden: true}, false},
		{"altrui fuori vista", alice, world.Token{OwnerID: bob, Pos: world.Pos{X: 5, Y: 1}}, false},
		{"giocatore sconosciuto", "mallory", world.Token{OwnerID: gm, Pos: world.Pos{X: 0, Y: 0}}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := f.CanSeeToken(tc.pid, tc.tok); got != tc.want {
				t.Errorf("CanSeeToken = %v, atteso %v", got, tc.want)
			}
		})
	}
}

func TestEdges(t *testing.T) {
	w := twoRooms(t)
	f := New(6, 2, Options{})
	update(t, f, w)
	tests := []struct {
		name      string
		e         world.EdgeID
		see, know bool
	}{
		{"porta tra le stanze", world.EdgeID{X: 3, Y: 0, Vertical: true}, true, true},
		{"perimetro ovest", world.EdgeID{X: 0, Y: 0, Vertical: true}, true, true},
		{"perimetro est", world.EdgeID{X: 6, Y: 0, Vertical: true}, false, false},
		{"bordo interno della stanza di Bob", world.EdgeID{X: 4, Y: 1}, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := f.CanSeeEdge(alice, tc.e); got != tc.see {
				t.Errorf("CanSeeEdge = %v", got)
			}
			if got := f.KnowsEdge(alice, tc.e); got != tc.know {
				t.Errorf("KnowsEdge = %v", got)
			}
		})
	}
}

// Corridoio 8×1 con una porta chiusa tra (4,0) e (5,0); Alice in (4,0) con
// raggio di visione 1.
func corridor(t *testing.T) *world.World {
	t.Helper()
	w, _ := parse(t, "+-+-+-+-+-+-+-+-+", "|. . . . .d. . .|", "+-+-+-+-+-+-+-+-+")
	w.AddPlayer(alice, world.RolePlayer)
	w.AddPlayer(gm, world.RoleGM)
	if err := w.AddToken(world.Token{ID: "a", OwnerID: alice, Pos: world.Pos{X: 4, Y: 0}, Speed: 6, Vision: 1}); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestKnownEdges(t *testing.T) {
	w := corridor(t)
	f := New(8, 1, Options{})
	door := world.EdgeID{X: 5, Y: 0, Vertical: true}
	far := world.EdgeID{X: 6, Y: 0, Vertical: true} // vuoto
	setDoor := func(e world.Edge) {
		t.Helper()
		if err := w.SetDoor(gm, door, e); err != nil {
			t.Fatal(err)
		}
		update(t, f, w)
	}
	move := func(x int) {
		t.Helper()
		if _, err := w.ApplyMove(gm, "a", world.Pos{X: x, Y: 0}); err != nil {
			t.Fatal(err)
		}
		update(t, f, w)
	}
	update(t, f, w)
	// Da (4,0) con raggio 1 e porta chiusa: le caselle 3 e 4, con i loro
	// tratti di perimetro nord e sud, e la porta.
	if k := f.KnownEdges(alice); k[door] != world.EdgeDoorClosed || len(k) != 5 {
		t.Fatalf("bordi conosciuti = %v", k)
	}

	setDoor(world.EdgeDoorOpen)
	if k := f.KnownEdges(alice); k[door] != world.EdgeDoorOpen {
		t.Fatalf("porta aperta = %v", k[door])
	}
	if _, ok := f.KnownEdges(alice)[far]; ok {
		t.Error("un bordo vuoto non va ricordato")
	}

	// Lontano dalla porta: il GM la chiude a chiave, Alice la ricorda aperta.
	move(1)
	setDoor(world.EdgeDoorLocked)
	if !f.KnowsEdge(alice, door) || f.CanSeeEdge(alice, door) {
		t.Fatal("la porta deve essere conosciuta ma non vista")
	}
	if k := f.KnownEdges(alice); k[door] != world.EdgeDoorOpen {
		t.Errorf("ultimo stato visto = %v, atteso aperta", k[door])
	}

	// Tornata vicino, la vede chiusa a chiave.
	move(4)
	if k := f.KnownEdges(alice); k[door] != world.EdgeDoorLocked {
		t.Errorf("porta rivista = %v", k[door])
	}

	// Richiuse dal master le caselle ai due lati, la porta è dimenticata.
	move(1)
	f.Hide(row(4, 0, 5, 0))
	update(t, f, w)
	if _, ok := f.KnownEdges(alice)[door]; ok {
		t.Error("la porta è ancora ricordata dopo la richiusura")
	}
	if len(f.KnownEdges("mallory")) != 0 {
		t.Error("un giocatore sconosciuto conosce dei bordi")
	}
}
