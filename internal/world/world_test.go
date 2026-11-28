package world

import (
	"errors"
	"testing"
)

const (
	alice PlayerID = "alice"
	bob   PlayerID = "bob"
	gm    PlayerID = "gm"
)

// testWorld costruisce una mappa 10×6:
//
//	  0123456789
//	0 .ab.#..###   a = token di alice, b = token di bob
//	1 ....#..#.#   # = bloccata (colonna x=4 aperta solo in y=5;
//	2 ....#..###       recinto chiuso attorno a (8,1))
//	3 ....#.....
//	4 ....#.....
//	5 ..........
func testWorld(t *testing.T) *World {
	t.Helper()
	w, err := New(10, 6)
	if err != nil {
		t.Fatal(err)
	}
	walls := []Pos{
		{4, 0}, {4, 1}, {4, 2}, {4, 3}, {4, 4},
		{7, 0}, {8, 0}, {9, 0}, {7, 1}, {9, 1}, {7, 2}, {8, 2}, {9, 2},
	}
	for _, p := range walls {
		if err := w.SetBlocked(p, true); err != nil {
			t.Fatal(err)
		}
	}
	w.AddPlayer(alice, RolePlayer)
	w.AddPlayer(bob, RolePlayer)
	w.AddPlayer(gm, RoleGM)
	for _, tok := range []Token{
		{ID: "a", OwnerID: alice, Pos: Pos{1, 0}, Speed: 6},
		{ID: "b", OwnerID: bob, Pos: Pos{2, 0}, Speed: 6},
	} {
		if err := w.AddToken(tok); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func TestApplyMove(t *testing.T) {
	tests := []struct {
		name    string
		player  PlayerID
		token   TokenID
		dest    Pos
		wantErr error
	}{
		{"proprio token, passo singolo", alice, "a", Pos{1, 1}, nil},
		{"proprio token, diagonale", alice, "a", Pos{3, 3}, nil},
		{"esattamente alla velocità", alice, "a", Pos{4, 5}, nil},
		{"GM muove token altrui", gm, "a", Pos{0, 3}, nil},
		{"token altrui", bob, "a", Pos{1, 1}, ErrNotOwner},
		{"giocatore sconosciuto", "mallory", "a", Pos{1, 1}, ErrUnknownPlayer},
		{"token sconosciuto", alice, "zz", Pos{1, 1}, ErrUnknownToken},
		{"stessa casella", alice, "a", Pos{1, 0}, ErrSamePosition},
		{"casella occupata", alice, "a", Pos{2, 0}, ErrOccupied},
		{"casella bloccata", alice, "a", Pos{4, 2}, ErrBlocked},
		{"fuori mappa a sinistra", alice, "a", Pos{-1, 0}, ErrOutOfBounds},
		{"fuori mappa in basso", alice, "a", Pos{1, 6}, ErrOutOfBounds},
		{"oltre la velocità (aggira il muro)", alice, "a", Pos{5, 4}, ErrTooFar},
		{"oltre la velocità anche per il GM", gm, "a", Pos{9, 5}, ErrTooFar},
		{"casella recintata", gm, "a", Pos{8, 1}, ErrUnreachable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := testWorld(t)
			before, _ := w.Token(tc.token)
			v0 := w.Version()

			got, err := w.ApplyMove(tc.player, tc.token, tc.dest)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("errore = %v, atteso %v", err, tc.wantErr)
			}
			after, _ := w.Token(tc.token)
			if tc.wantErr != nil {
				if after != before {
					t.Errorf("token cambiato dopo un rifiuto: %+v -> %+v", before, after)
				}
				if w.Version() != v0 {
					t.Errorf("versione cambiata dopo un rifiuto: %d -> %d", v0, w.Version())
				}
				return
			}
			if got.Pos != tc.dest || after.Pos != tc.dest {
				t.Errorf("posizione = %v (restituita %v), attesa %v", after.Pos, got.Pos, tc.dest)
			}
			if w.Version() != v0+1 {
				t.Errorf("versione = %d, attesa %d", w.Version(), v0+1)
			}
		})
	}
}

func TestApplyMoveCornerCutting(t *testing.T) {
	tests := []struct {
		name    string
		walls   []Pos
		wantErr error
	}{
		{"diagonale libera", nil, nil},
		{"spigolo orizzontale bloccato", []Pos{{1, 0}}, ErrTooFar},
		{"spigolo verticale bloccato", []Pos{{0, 1}}, ErrTooFar},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w, err := New(3, 3)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range tc.walls {
				if err := w.SetBlocked(p, true); err != nil {
					t.Fatal(err)
				}
			}
			w.AddPlayer(alice, RolePlayer)
			if err := w.AddToken(Token{ID: "a", OwnerID: alice, Pos: Pos{0, 0}, Speed: 1}); err != nil {
				t.Fatal(err)
			}
			_, err = w.ApplyMove(alice, "a", Pos{1, 1})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("errore = %v, atteso %v", err, tc.wantErr)
			}
		})
	}
}

func TestApplyMoveThroughTokens(t *testing.T) {
	// Un corridoio largo una casella con un token in mezzo: si passa.
	w, err := New(5, 1)
	if err != nil {
		t.Fatal(err)
	}
	w.AddPlayer(alice, RolePlayer)
	w.AddPlayer(bob, RolePlayer)
	_ = w.AddToken(Token{ID: "a", OwnerID: alice, Pos: Pos{0, 0}, Speed: 4})
	_ = w.AddToken(Token{ID: "b", OwnerID: bob, Pos: Pos{2, 0}, Speed: 4})
	if _, err := w.ApplyMove(alice, "a", Pos{4, 0}); err != nil {
		t.Fatalf("attraversare un token: %v", err)
	}
}

func TestAddToken(t *testing.T) {
	tests := []struct {
		name    string
		tok     Token
		wantErr error
	}{
		{"casella libera", Token{ID: "c", OwnerID: alice, Pos: Pos{0, 5}, Speed: 6}, nil},
		{"ID duplicato", Token{ID: "a", OwnerID: alice, Pos: Pos{0, 5}}, ErrDuplicate},
		{"casella occupata", Token{ID: "c", OwnerID: alice, Pos: Pos{1, 0}}, ErrOccupied},
		{"casella bloccata", Token{ID: "c", OwnerID: alice, Pos: Pos{4, 0}}, ErrBlocked},
		{"fuori mappa", Token{ID: "c", OwnerID: alice, Pos: Pos{10, 0}}, ErrOutOfBounds},
		{"velocità negativa", Token{ID: "c", OwnerID: alice, Pos: Pos{0, 5}, Speed: -1}, ErrInvalidSpeed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := testWorld(t)
			if err := w.AddToken(tc.tok); !errors.Is(err, tc.wantErr) {
				t.Fatalf("errore = %v, atteso %v", err, tc.wantErr)
			}
		})
	}
}

func TestFreeCellNear(t *testing.T) {
	tests := []struct {
		name   string
		start  Pos
		want   Pos
		wantOK bool
	}{
		{"casella già libera", Pos{0, 0}, Pos{0, 0}, true},
		{"occupata: prende la vicina", Pos{1, 0}, Pos{1, 1}, true},
		{"bloccata", Pos{4, 0}, Pos{}, false},
		{"fuori mappa", Pos{-1, 0}, Pos{}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := testWorld(t)
			got, ok := w.FreeCellNear(tc.start)
			if ok != tc.wantOK || (ok && got != tc.want) {
				t.Fatalf("FreeCellNear(%v) = %v, %v; atteso %v, %v", tc.start, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestNewInvalidSize(t *testing.T) {
	for _, sz := range [][2]int{{0, 5}, {5, 0}, {-1, -1}} {
		if _, err := New(sz[0], sz[1]); !errors.Is(err, ErrInvalidSize) {
			t.Errorf("New(%d,%d): errore = %v, atteso ErrInvalidSize", sz[0], sz[1], err)
		}
	}
}
