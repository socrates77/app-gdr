package world

import (
	"errors"
	"testing"
)

func TestSpawnNPC(t *testing.T) {
	tests := []struct {
		name    string
		player  PlayerID
		pos     Pos
		vision  int
		wantErr error
	}{
		{"GM su casella libera", gm, Pos{0, 5}, 8, nil},
		{"giocatore", alice, Pos{0, 5}, 8, ErrGMOnly},
		{"giocatore sconosciuto", "mallory", Pos{0, 5}, 8, ErrUnknownPlayer},
		{"casella occupata", gm, Pos{1, 0}, 8, ErrOccupied},
		{"casella bloccata", gm, Pos{4, 0}, 8, ErrBlocked},
		{"visione negativa", gm, Pos{0, 5}, -1, ErrInvalidVision},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := testWorld(t)
			v0 := w.Version()
			tok, err := w.SpawnNPC(tc.player, tc.pos, 6, tc.vision, true)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("errore = %v, atteso %v", err, tc.wantErr)
			}
			if err != nil {
				if w.Version() != v0 || len(w.Tokens()) != 2 {
					t.Error("il mondo è cambiato dopo un rifiuto")
				}
				return
			}
			if tok.ID != "npc-1" || tok.OwnerID != GMOwner || !tok.Hidden || tok.Pos != tc.pos {
				t.Errorf("PNG = %+v", tok)
			}
		})
	}
}

func TestSpawnNPCIDs(t *testing.T) {
	w := testWorld(t)
	// Un tentativo fallito non consuma l'ID.
	if _, err := w.SpawnNPC(gm, Pos{1, 0}, 6, 8, false); err == nil {
		t.Fatal("atteso errore su casella occupata")
	}
	want := []TokenID{"npc-1", "npc-2", "npc-3"}
	for i, p := range []Pos{{0, 3}, {0, 4}, {0, 5}} {
		tok, err := w.SpawnNPC(gm, p, 6, 8, false)
		if err != nil || tok.ID != want[i] {
			t.Errorf("PNG %d = %q, %v; atteso %q", i, tok.ID, err, want[i])
		}
	}
}

func TestSetHidden(t *testing.T) {
	tests := []struct {
		name    string
		player  PlayerID
		token   TokenID
		hidden  bool
		wantErr error
	}{
		{"GM nasconde", gm, "a", true, nil},
		{"GM mostra un token già visibile", gm, "a", false, ErrSameState},
		{"giocatore nasconde il proprio", alice, "a", true, ErrGMOnly},
		{"token sconosciuto", gm, "zz", true, ErrUnknownToken},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := testWorld(t)
			v0 := w.Version()
			tok, err := w.SetHidden(tc.player, tc.token, tc.hidden)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("errore = %v, atteso %v", err, tc.wantErr)
			}
			got, _ := w.Token(tc.token)
			if err != nil {
				if got.Hidden || w.Version() != v0 {
					t.Error("il mondo è cambiato dopo un rifiuto")
				}
				return
			}
			if !tok.Hidden || !got.Hidden || w.Version() != v0+1 {
				t.Errorf("token = %+v, versione %d", got, w.Version())
			}
		})
	}
}

func TestPlayers(t *testing.T) {
	w := testWorld(t)
	if got := w.Players(RolePlayer); len(got) != 2 || got[0] != alice || got[1] != bob {
		t.Errorf("giocatori = %v", got)
	}
	if got := w.Players(RoleGM); len(got) != 1 || got[0] != gm {
		t.Errorf("GM = %v", got)
	}
}
