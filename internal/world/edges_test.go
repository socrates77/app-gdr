package world

import (
	"errors"
	"testing"
)

func TestEdgeBetween(t *testing.T) {
	c := Pos{2, 3}
	tests := []struct {
		name string
		b    Pos
		want EdgeID
		ok   bool
	}{
		{"est", Pos{3, 3}, EdgeID{X: 3, Y: 3, Vertical: true}, true},
		{"ovest", Pos{1, 3}, EdgeID{X: 2, Y: 3, Vertical: true}, true},
		{"sud", Pos{2, 4}, EdgeID{X: 2, Y: 4}, true},
		{"nord", Pos{2, 2}, EdgeID{X: 2, Y: 3}, true},
		{"diagonale", Pos{3, 4}, EdgeID{}, false},
		{"stessa casella", c, EdgeID{}, false},
		{"lontana", Pos{4, 3}, EdgeID{}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := EdgeBetween(c, tc.b)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("EdgeBetween = %+v, %v; atteso %+v, %v", got, ok, tc.want, tc.ok)
			}
			if !ok {
				return
			}
			// Il bordo separa proprio le due caselle, in un ordine qualsiasi.
			a, b := got.Cells()
			if !(a == c && b == tc.b) && !(a == tc.b && b == c) {
				t.Errorf("Cells() = %v, %v; attese %v e %v", a, b, c, tc.b)
			}
			if back, _ := EdgeBetween(tc.b, c); back != got {
				t.Errorf("EdgeBetween non simmetrico: %+v e %+v", got, back)
			}
		})
	}
}

func TestCellEdgesMatchNeighbours(t *testing.T) {
	p := Pos{4, 4}
	neigh := []Pos{{4, 3}, {5, 4}, {4, 5}, {3, 4}} // nord, est, sud, ovest
	for i, e := range CellEdges(p) {
		if want, _ := EdgeBetween(p, neigh[i]); e != want {
			t.Errorf("lato %d = %+v, atteso %+v", i, e, want)
		}
	}
}

func TestEdgeProperties(t *testing.T) {
	tests := []struct {
		e                 Edge
		door, move, sight bool
	}{
		{EdgeNone, false, false, false},
		{EdgeWall, false, true, true},
		{EdgeDoorClosed, true, true, true},
		{EdgeDoorOpen, true, false, false},
		{EdgeDoorLocked, true, true, true},
	}
	for _, tc := range tests {
		if tc.e.IsDoor() != tc.door || tc.e.BlocksMove() != tc.move || tc.e.BlocksSight() != tc.sight {
			t.Errorf("%s: porta %v, blocca passo %v, blocca vista %v", tc.e, tc.e.IsDoor(), tc.e.BlocksMove(), tc.e.BlocksSight())
		}
	}
}

func TestSetEdge(t *testing.T) {
	w, _ := New(3, 2)
	tests := []struct {
		name    string
		id      EdgeID
		e       Edge
		wantErr error
	}{
		{"verticale interno", EdgeID{X: 1, Y: 0, Vertical: true}, EdgeWall, nil},
		{"verticale sul bordo est", EdgeID{X: 3, Y: 1, Vertical: true}, EdgeWall, nil},
		{"orizzontale sul bordo sud", EdgeID{X: 2, Y: 2}, EdgeDoorClosed, nil},
		{"verticale fuori", EdgeID{X: 4, Y: 0, Vertical: true}, EdgeWall, ErrInvalidEdge},
		{"verticale riga fuori", EdgeID{X: 0, Y: 2, Vertical: true}, EdgeWall, ErrInvalidEdge},
		{"orizzontale fuori", EdgeID{X: 3, Y: 0}, EdgeWall, ErrInvalidEdge},
		{"valore non valido", EdgeID{X: 0, Y: 0}, Edge(99), ErrInvalidEdge},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := w.SetEdge(tc.id, tc.e)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("errore = %v, atteso %v", err, tc.wantErr)
			}
			if err == nil && w.EdgeAt(tc.id) != tc.e {
				t.Errorf("EdgeAt = %s, atteso %s", w.EdgeAt(tc.id), tc.e)
			}
		})
	}
	if w.EdgeAt(EdgeID{X: 9, Y: 9}) != EdgeWall {
		t.Error("un bordo fuori griglia deve valere come muro")
	}
	got := w.Edges()
	if len(got) != 3 || got[0].ID != (EdgeID{X: 1, Y: 0, Vertical: true}) {
		t.Errorf("Edges() = %+v", got)
	}
}

// Mappa 3×3 con un token di velocità 1 al centro: si verifica quali caselle
// vicine raggiunge in un passo con muri e porte sui bordi.
func TestMoveWithEdges(t *testing.T) {
	east := EdgeID{X: 2, Y: 1, Vertical: true}     // tra (1,1) e (2,1)
	northOfE := EdgeID{X: 2, Y: 1}                 // tra (2,0) e (2,1)
	northOfC := EdgeID{X: 1, Y: 1}                 // tra (1,0) e (1,1)
	topRight := EdgeID{X: 2, Y: 0, Vertical: true} // tra (1,0) e (2,0)
	tests := []struct {
		name    string
		edges   map[EdgeID]Edge
		dest    Pos
		wantErr error
	}{
		{"nessun bordo", nil, Pos{2, 1}, nil},
		{"muro", map[EdgeID]Edge{east: EdgeWall}, Pos{2, 1}, ErrTooFar},
		{"porta chiusa", map[EdgeID]Edge{east: EdgeDoorClosed}, Pos{2, 1}, ErrTooFar},
		{"porta chiusa a chiave", map[EdgeID]Edge{east: EdgeDoorLocked}, Pos{2, 1}, ErrTooFar},
		{"porta aperta", map[EdgeID]Edge{east: EdgeDoorOpen}, Pos{2, 1}, nil},
		{"diagonale libera", nil, Pos{2, 0}, nil},
		{"diagonale con muro su un lato della L", map[EdgeID]Edge{northOfE: EdgeWall}, Pos{2, 0}, ErrTooFar},
		{"diagonale con muro sull'altra L", map[EdgeID]Edge{topRight: EdgeWall}, Pos{2, 0}, ErrTooFar},
		{"diagonale con muro sul proprio lato", map[EdgeID]Edge{northOfC: EdgeWall}, Pos{2, 0}, ErrTooFar},
		{"diagonale con porta aperta", map[EdgeID]Edge{east: EdgeDoorOpen}, Pos{2, 2}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w, _ := New(3, 3)
			for id, e := range tc.edges {
				if err := w.SetEdge(id, e); err != nil {
					t.Fatal(err)
				}
			}
			w.AddPlayer(alice, RolePlayer)
			if err := w.AddToken(Token{ID: "a", OwnerID: alice, Pos: Pos{1, 1}, Speed: 1}); err != nil {
				t.Fatal(err)
			}
			if _, err := w.ApplyMove(alice, "a", tc.dest); !errors.Is(err, tc.wantErr) {
				t.Fatalf("errore = %v, atteso %v", err, tc.wantErr)
			}
		})
	}
}

func TestMoveAroundWallTakesDetour(t *testing.T) {
	// Il muro tra (1,1) e (2,1) si aggira passando da sopra. La diagonale
	// (1,1)->(2,0) non vale perché una delle due L attraversa il muro, quindi
	// servono 3 passi: (1,0), (2,0), (2,1).
	for speed, wantErr := range map[int]error{2: ErrTooFar, 3: nil} {
		w, _ := New(3, 3)
		_ = w.SetEdge(EdgeID{X: 2, Y: 1, Vertical: true}, EdgeWall)
		w.AddPlayer(alice, RolePlayer)
		_ = w.AddToken(Token{ID: "a", OwnerID: alice, Pos: Pos{1, 1}, Speed: speed})
		if _, err := w.ApplyMove(alice, "a", Pos{2, 1}); !errors.Is(err, wantErr) {
			t.Errorf("velocità %d: errore = %v, atteso %v", speed, err, wantErr)
		}
	}
}

// Corridoio 3×1: | a d . b |, porta tra (0,0) e (1,0).
func doorWorld(t *testing.T, door Edge) (*World, EdgeID) {
	t.Helper()
	w, _ := New(3, 1)
	id := EdgeID{X: 1, Y: 0, Vertical: true}
	if err := w.SetEdge(id, door); err != nil {
		t.Fatal(err)
	}
	w.AddPlayer(alice, RolePlayer)
	w.AddPlayer(bob, RolePlayer)
	w.AddPlayer(gm, RoleGM)
	_ = w.AddToken(Token{ID: "a", OwnerID: alice, Pos: Pos{0, 0}, Speed: 3})
	_ = w.AddToken(Token{ID: "b", OwnerID: bob, Pos: Pos{2, 0}, Speed: 3})
	return w, id
}

func TestSetDoor(t *testing.T) {
	doorID := EdgeID{X: 1, Y: 0, Vertical: true}
	plainEdge := EdgeID{X: 2, Y: 0, Vertical: true}
	tests := []struct {
		name    string
		start   Edge
		player  PlayerID
		edge    EdgeID
		want    Edge
		wantErr error
	}{
		{"giocatore accanto apre", EdgeDoorClosed, alice, doorID, EdgeDoorOpen, nil},
		{"giocatore accanto chiude", EdgeDoorOpen, alice, doorID, EdgeDoorClosed, nil},
		{"giocatore lontano", EdgeDoorClosed, bob, doorID, EdgeDoorOpen, ErrNotAdjacent},
		{"GM da lontano", EdgeDoorClosed, gm, doorID, EdgeDoorOpen, nil},
		{"giocatore chiude a chiave", EdgeDoorClosed, alice, doorID, EdgeDoorLocked, ErrGMOnly},
		{"giocatore apre porta a chiave", EdgeDoorLocked, alice, doorID, EdgeDoorOpen, ErrLocked},
		{"GM chiude a chiave", EdgeDoorOpen, gm, doorID, EdgeDoorLocked, nil},
		{"GM toglie la chiave", EdgeDoorLocked, gm, doorID, EdgeDoorClosed, nil},
		{"già in quello stato", EdgeDoorOpen, alice, doorID, EdgeDoorOpen, ErrSameState},
		{"bordo senza porta", EdgeDoorClosed, gm, plainEdge, EdgeDoorOpen, ErrNoDoor},
		{"bordo fuori griglia", EdgeDoorClosed, gm, EdgeID{X: 9, Y: 0, Vertical: true}, EdgeDoorOpen, ErrNoDoor},
		{"stato non da porta", EdgeDoorClosed, gm, doorID, EdgeWall, ErrInvalidEdge},
		{"giocatore sconosciuto", EdgeDoorClosed, "mallory", doorID, EdgeDoorOpen, ErrUnknownPlayer},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w, _ := doorWorld(t, tc.start)
			v0 := w.Version()
			err := w.SetDoor(tc.player, tc.edge, tc.want)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("errore = %v, atteso %v", err, tc.wantErr)
			}
			if err != nil {
				if w.EdgeAt(doorID) != tc.start || w.Version() != v0 {
					t.Errorf("stato cambiato dopo un rifiuto: %s, versione %d -> %d", w.EdgeAt(doorID), v0, w.Version())
				}
				return
			}
			if w.EdgeAt(tc.edge) != tc.want || w.Version() != v0+1 {
				t.Errorf("porta = %s (versione %d), attesa %s (versione %d)", w.EdgeAt(tc.edge), w.Version(), tc.want, v0+1)
			}
		})
	}
}

func TestDoorOpensThePassage(t *testing.T) {
	w, id := doorWorld(t, EdgeDoorClosed)
	if _, err := w.ApplyMove(alice, "a", Pos{1, 0}); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("attraverso la porta chiusa: %v", err)
	}
	if err := w.SetDoor(alice, id, EdgeDoorOpen); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ApplyMove(alice, "a", Pos{1, 0}); err != nil {
		t.Fatalf("attraverso la porta aperta: %v", err)
	}
}
