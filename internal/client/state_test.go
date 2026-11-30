package client

import (
	"reflect"
	"testing"

	"gdr/internal/proto"
)

func pos(x, y int) proto.Pos { return proto.Pos{X: x, Y: y} }

func area(cells ...proto.Pos) proto.Area { return proto.AreaOf(cells) }

// base: mappa 4×2; il giocatore vede (0,0) e (1,0), ricorda (0,1); (1,0) è
// bloccata; c'è una porta chiusa tra (1,0) e (2,0).
func base() *State {
	door := proto.EdgeState{EdgeRef: proto.EdgeRef{X: 2, Y: 0, Vertical: true}, State: proto.EdgeDoorClosed}
	return NewState(proto.Welcome{
		PlayerID: "p1", Role: proto.RolePlayer, Tokens: []string{"t1"},
		Snapshot: proto.Snapshot{
			Version: 1, Width: 4, Height: 2,
			Visible:  area(pos(0, 0), pos(1, 0)),
			Explored: area(pos(0, 0), pos(1, 0), pos(0, 1)),
			Blocked:  area(pos(1, 0)),
			Edges:    []proto.EdgeState{door},
			Tokens:   []proto.Token{{ID: "t1", OwnerID: "p1", Pos: pos(0, 0)}},
		},
	})
}

var doorRef = proto.EdgeRef{X: 2, Y: 0, Vertical: true}

func visMap(s *State) [][]Vis {
	out := make([][]Vis, s.Height)
	for y := range out {
		out[y] = make([]Vis, s.Width)
		for x := range out[y] {
			out[y][x] = s.Vis(pos(x, y))
		}
	}
	return out
}

func TestStateFromSnapshot(t *testing.T) {
	s := base()
	want := [][]Vis{
		{VisVisible, VisVisible, VisUnknown, VisUnknown},
		{VisExplored, VisUnknown, VisUnknown, VisUnknown},
	}
	if got := visMap(s); !reflect.DeepEqual(got, want) {
		t.Errorf("vis = %v", got)
	}
	if !s.Blocked(pos(1, 0)) || s.Blocked(pos(3, 1)) || !s.Blocked(pos(-1, 0)) {
		t.Error("Blocked sbagliato")
	}
	if e, ok := s.Edge(doorRef); !ok || e != proto.EdgeDoorClosed || !IsDoor(e) {
		t.Errorf("porta = %q, %v", e, ok)
	}
	if s.Vis(pos(9, 9)) != VisUnknown || s.Revealed(pos(0, 0)) {
		t.Error("fuori mappa o rivelata")
	}
}

func TestStateApply(t *testing.T) {
	tests := []struct {
		name  string
		msg   proto.Message
		check func(t *testing.T, s *State)
	}{
		{"terreno scoperto", proto.RevealChunks{Version: 2, Chunks: []proto.Chunk{{
			Cells:   area(pos(2, 0), pos(3, 0), pos(9, 9)), // (9,9) fuori mappa: ignorata
			Blocked: area(pos(3, 0)),
			Edges:   []proto.EdgeState{{EdgeRef: doorRef, State: proto.EdgeDoorOpen}, {EdgeRef: proto.EdgeRef{X: 3, Y: 1}, State: proto.EdgeWall}},
		}}}, func(t *testing.T, s *State) {
			if s.Vis(pos(2, 0)) != VisExplored || !s.Blocked(pos(3, 0)) {
				t.Errorf("vis %v bloccata %v", s.Vis(pos(2, 0)), s.Blocked(pos(3, 0)))
			}
			if e, _ := s.Edge(doorRef); e != proto.EdgeDoorOpen || len(s.Edges()) != 2 {
				t.Errorf("bordi = %v", s.Edges())
			}
		}},
		{"bordo cancellato", proto.RevealChunks{Version: 2, Chunks: []proto.Chunk{{Cleared: []proto.EdgeRef{doorRef}}}},
			func(t *testing.T, s *State) {
				if _, ok := s.Edge(doorRef); ok {
					t.Error("la porta è ancora nota")
				}
			}},
		{"visione", proto.VisionDelta{Version: 2, Seen: area(pos(0, 1)), Unseen: area(pos(1, 0))},
			func(t *testing.T, s *State) {
				want := [][]Vis{
					{VisVisible, VisExplored, VisUnknown, VisUnknown},
					{VisVisible, VisUnknown, VisUnknown, VisUnknown},
				}
				if got := visMap(s); !reflect.DeepEqual(got, want) {
					t.Errorf("vis = %v", got)
				}
				if !s.Blocked(pos(1, 0)) {
					t.Error("una casella fuori vista resta bloccata")
				}
			}},
		{"dimenticate", proto.VisionDelta{Version: 2, Forgotten: area(pos(1, 0), pos(0, 1))},
			func(t *testing.T, s *State) {
				if s.Vis(pos(1, 0)) != VisUnknown || s.Vis(pos(0, 1)) != VisUnknown || s.Blocked(pos(1, 0)) {
					t.Errorf("vis = %v", visMap(s))
				}
			}},
		{"token entra", proto.EntityEnter{Version: 2, Token: proto.Token{ID: "t2", OwnerID: "p2", Pos: pos(1, 0)}},
			func(t *testing.T, s *State) {
				if tk, ok := s.TokenAt(pos(1, 0)); !ok || tk.ID != "t2" || s.Controls("t2") {
					t.Errorf("token = %+v, %v", tk, ok)
				}
			}},
		{"token esce", proto.EntityLeave{Version: 2, TokenID: "t1"},
			func(t *testing.T, s *State) {
				if len(s.Tokens()) != 0 {
					t.Errorf("token = %v", s.Tokens())
				}
			}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			old := base()
			before := visMap(old)
			edgesBefore := old.Edges()
			s := old.apply(tc.msg)
			if s.Version != 2 {
				t.Errorf("versione = %d", s.Version)
			}
			tc.check(t, s)
			// Lo stato precedente non cambia: la UI può ancora leggerlo.
			if !reflect.DeepEqual(visMap(old), before) || !reflect.DeepEqual(old.Edges(), edgesBefore) ||
				len(old.Tokens()) != 1 || old.Version != 1 || !old.Blocked(pos(1, 0)) {
				t.Error("apply ha modificato lo stato precedente")
			}
		})
	}
}

func TestStateGMSnapshot(t *testing.T) {
	s := NewState(proto.Welcome{PlayerID: "gm", Role: proto.RoleGM, Snapshot: proto.Snapshot{
		Version: 1, Width: 2, Height: 1, Visible: area(pos(0, 0), pos(1, 0)), Explored: area(pos(0, 0), pos(1, 0)),
		Revealed: area(pos(1, 0)), ViewAs: "p2",
	}})
	if !s.Revealed(pos(1, 0)) || s.Revealed(pos(0, 0)) || s.ViewAs != "p2" || !s.IsGM() {
		t.Errorf("stato GM = %+v", s)
	}
	// Un nuovo snapshot sostituisce tutto, mantenendo identità e ruolo.
	s = fromSnapshot(proto.Snapshot{Version: 5, Width: 2, Height: 1}, s)
	if s.ViewAs != "" || s.Revealed(pos(1, 0)) || s.Vis(pos(0, 0)) != VisUnknown || s.PlayerID != "gm" || s.Version != 5 {
		t.Errorf("dopo lo snapshot = %+v", s)
	}
}
