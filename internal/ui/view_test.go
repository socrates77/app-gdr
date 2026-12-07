package ui

import (
	"image/color"
	"math"
	"reflect"
	"testing"

	"gdr/internal/client"
	"gdr/internal/proto"
)

func TestCameraRoundTrip(t *testing.T) {
	c := camera{offX: 13, offY: -7, zoom: 1.7}
	for _, p := range []proto.Pos{{X: 0, Y: 0}, {X: 3, Y: 5}, {X: 19, Y: 14}, {X: -2, Y: -1}} {
		x, y := c.toScreen(p)
		// Il centro della casella deve tornare alla stessa casella.
		if got := c.toCell(x+c.cellPx()/2, y+c.cellPx()/2); got != p {
			t.Errorf("toCell(toScreen(%v)) = %v", p, got)
		}
	}
}

func TestCameraZoomKeepsCursorPoint(t *testing.T) {
	tests := []struct {
		name     string
		steps    float64
		wantZoom float64
	}{
		{"zoom avanti", 3, math.Pow(zoomStep, 3)},
		{"zoom indietro", -2, math.Pow(zoomStep, -2)},
		{"limite massimo", 100, maxZoom},
		{"limite minimo", -100, minZoom},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := newCamera()
			c.pan(50, 30)
			const mx, my = 237.0, 151.0
			beforeX, beforeY := (mx-c.offX)/c.cellPx(), (my-c.offY)/c.cellPx()
			c.zoomAt(mx, my, tc.steps)
			afterX, afterY := (mx-c.offX)/c.cellPx(), (my-c.offY)/c.cellPx()
			if math.Abs(c.zoom-tc.wantZoom) > 1e-9 {
				t.Errorf("zoom = %v, atteso %v", c.zoom, tc.wantZoom)
			}
			if math.Abs(beforeX-afterX) > 1e-9 || math.Abs(beforeY-afterY) > 1e-9 {
				t.Errorf("punto sotto il cursore spostato: (%v,%v) -> (%v,%v)", beforeX, beforeY, afterX, afterY)
			}
		})
	}
}

func TestCameraCenter(t *testing.T) {
	c := newCamera()
	c.center(20, 15, 1000, 800)
	x0, y0 := c.toScreen(proto.Pos{})
	x1, y1 := c.toScreen(proto.Pos{X: 20, Y: 15})
	if x0 < 0 || y0 < 0 || x1 > 1000 || y1 > 800 {
		t.Errorf("mappa fuori dallo schermo: (%v,%v)-(%v,%v)", x0, y0, x1, y1)
	}
	if math.Abs((x0+x1)/2-500) > 1e-6 || math.Abs((y0+y1)/2-400) > 1e-6 {
		t.Errorf("mappa non centrata: (%v,%v)-(%v,%v)", x0, y0, x1, y1)
	}
}

func testState(role string) *client.State {
	return client.NewState(proto.Welcome{
		PlayerID: "p1",
		Role:     role,
		Tokens:   []string{"t-p1"},
		Snapshot: proto.Snapshot{
			Version: 1, Width: 10, Height: 6,
			Tokens: []proto.Token{
				{ID: "t-p1", OwnerID: "p1", Pos: proto.Pos{X: 1, Y: 1}, Speed: 6},
				{ID: "t-p2", OwnerID: "p2", Pos: proto.Pos{X: 5, Y: 1}, Speed: 6},
			},
		},
	})
}

func TestSelectionClick(t *testing.T) {
	type click struct {
		at       proto.Pos
		wantSel  string
		wantMove *proto.MoveToken
		wantHint bool
	}
	tests := []struct {
		name   string
		role   string
		clicks []click
	}{
		{"seleziona e muove", proto.RolePlayer, []click{
			{at: proto.Pos{X: 1, Y: 1}, wantSel: "t-p1"},
			{at: proto.Pos{X: 3, Y: 2}, wantMove: &proto.MoveToken{TokenID: "t-p1", To: proto.Pos{X: 3, Y: 2}}},
		}},
		{"clic su casella vuota senza selezione", proto.RolePlayer, []click{
			{at: proto.Pos{X: 3, Y: 2}},
		}},
		{"secondo clic sullo stesso token deseleziona", proto.RolePlayer, []click{
			{at: proto.Pos{X: 1, Y: 1}, wantSel: "t-p1"},
			{at: proto.Pos{X: 1, Y: 1}},
		}},
		{"token altrui senza selezione", proto.RolePlayer, []click{
			{at: proto.Pos{X: 5, Y: 1}, wantHint: true},
		}},
		{"token altrui come destinazione va all'host", proto.RolePlayer, []click{
			{at: proto.Pos{X: 1, Y: 1}, wantSel: "t-p1"},
			{at: proto.Pos{X: 5, Y: 1}, wantMove: &proto.MoveToken{TokenID: "t-p1", To: proto.Pos{X: 5, Y: 1}}},
		}},
		{"clic fuori mappa annulla", proto.RolePlayer, []click{
			{at: proto.Pos{X: 1, Y: 1}, wantSel: "t-p1"},
			{at: proto.Pos{X: -1, Y: 3}},
		}},
		{"il GM seleziona token altrui", proto.RoleGM, []click{
			{at: proto.Pos{X: 5, Y: 1}, wantSel: "t-p2"},
			{at: proto.Pos{X: 1, Y: 1}, wantSel: "t-p1"},
			{at: proto.Pos{X: 0, Y: 0}, wantMove: &proto.MoveToken{TokenID: "t-p1", To: proto.Pos{X: 0, Y: 0}}},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			st := testState(tc.role)
			var s selection
			for i, c := range tc.clicks {
				mv, hint := s.click(st, c.at)
				if s.tokenID != c.wantSel {
					t.Errorf("clic %d: selezionato %q, atteso %q", i, s.tokenID, c.wantSel)
				}
				if (mv == nil) != (c.wantMove == nil) || (mv != nil && *mv != *c.wantMove) {
					t.Errorf("clic %d: movimento %+v, atteso %+v", i, mv, c.wantMove)
				}
				if (hint != "") != c.wantHint {
					t.Errorf("clic %d: suggerimento %q", i, hint)
				}
			}
		})
	}
}

func TestEdgeAt(t *testing.T) {
	c := camera{offX: 10, offY: 20, zoom: 1} // casella di 40 px
	tests := []struct {
		name string
		x, y float64
		want proto.EdgeRef
		ok   bool
	}{
		{"centro della casella: nessun bordo", 10 + 60, 20 + 60, proto.EdgeRef{}, false},
		{"lato ovest di (1,1)", 10 + 42, 20 + 60, proto.EdgeRef{X: 1, Y: 1, Vertical: true}, true},
		{"lato est di (1,1)", 10 + 78, 20 + 60, proto.EdgeRef{X: 2, Y: 1, Vertical: true}, true},
		{"lato nord di (1,1)", 10 + 60, 20 + 43, proto.EdgeRef{X: 1, Y: 1}, true},
		{"lato sud di (1,1)", 10 + 60, 20 + 79, proto.EdgeRef{X: 1, Y: 2}, true},
		{"vicino allo spigolo vince il più vicino", 10 + 41, 20 + 43, proto.EdgeRef{X: 1, Y: 1, Vertical: true}, true},
		{"fuori tolleranza", 10 + 50, 20 + 60, proto.EdgeRef{}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := c.edgeAt(tc.x, tc.y)
			if ok != tc.ok || (ok && got != tc.want) {
				t.Errorf("edgeAt = %+v, %v; atteso %+v, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func doorState(role string, edges ...proto.EdgeState) *client.State {
	return client.NewState(proto.Welcome{PlayerID: "p1", Role: role, Snapshot: proto.Snapshot{
		Version: 1, Width: 4, Height: 2, Edges: edges,
	}})
}

func TestDoorClick(t *testing.T) {
	ref := proto.EdgeRef{X: 2, Y: 0, Vertical: true}
	wall := proto.EdgeRef{X: 1, Y: 1}
	edge := func(r proto.EdgeRef, s string) proto.EdgeState { return proto.EdgeState{EdgeRef: r, State: s} }
	tests := []struct {
		name    string
		role    string
		state   string
		lockMod bool
		want    doorOp
		hint    bool
	}{
		{"apre una porta chiusa", proto.RolePlayer, proto.EdgeDoorClosed, false, doorOpen, false},
		{"chiude una porta aperta", proto.RolePlayer, proto.EdgeDoorOpen, false, doorClose, false},
		{"chiusa a chiave: il giocatore no", proto.RolePlayer, proto.EdgeDoorLocked, false, doorNone, true},
		{"chiusa a chiave: il GM apre", proto.RoleGM, proto.EdgeDoorLocked, false, doorOpen, false},
		{"chiave: il giocatore no", proto.RolePlayer, proto.EdgeDoorClosed, true, doorNone, true},
		{"chiave: il GM chiude a chiave", proto.RoleGM, proto.EdgeDoorOpen, true, doorLock, false},
		{"chiave: il GM toglie la chiave", proto.RoleGM, proto.EdgeDoorLocked, true, doorClose, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			st := doorState(tc.role, edge(ref, tc.state), edge(wall, proto.EdgeWall))
			op, hint := doorClick(st, ref, tc.lockMod)
			if op != tc.want || (hint != "") != tc.hint {
				t.Errorf("doorClick = %v, %q", op, hint)
			}
			if op, _ := doorClick(st, wall, tc.lockMod); op != doorNone {
				t.Errorf("su un muro: %v", op)
			}
			if op, _ := doorClick(st, proto.EdgeRef{X: 3, Y: 1}, tc.lockMod); op != doorNone {
				t.Errorf("su un bordo sconosciuto: %v", op)
			}
		})
	}
}

func TestBrush(t *testing.T) {
	st := doorState(proto.RoleGM)
	var b brush
	for _, p := range []proto.Pos{{X: 3, Y: 1}, {X: 0, Y: 0}, {X: 3, Y: 1}, {X: 9, Y: 9}, {X: 1, Y: 0}} {
		b.add(st, p)
	}
	want := []proto.Pos{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 3, Y: 1}}
	if got := b.take(); !reflect.DeepEqual(got, want) {
		t.Errorf("take = %v", got)
	}
	if got := b.take(); len(got) != 0 {
		t.Errorf("il pennello non si è svuotato: %v", got)
	}
}

func TestNextViewAs(t *testing.T) {
	players := []string{"p1", "p2"}
	got := []string{}
	cur := ""
	for i := 0; i < 4; i++ {
		cur = nextViewAs(players, cur)
		got = append(got, cur)
	}
	if want := []string{"p1", "p2", "", "p1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("giro = %v", got)
	}
	if nextViewAs(nil, "") != "" || nextViewAs(players, "p9") != "" {
		t.Error("casi limite")
	}
}

func TestCellColor(t *testing.T) {
	tests := []struct {
		vis     client.Vis
		blocked bool
		want    color.RGBA
		ok      bool
	}{
		{client.VisVisible, false, colFloor, true},
		{client.VisVisible, true, colWall, true},
		{client.VisExplored, false, colFloorDim, true},
		{client.VisExplored, true, colWallDim, true},
		{client.VisUnknown, false, color.RGBA{}, false},
		{client.VisUnknown, true, color.RGBA{}, false},
	}
	for _, tc := range tests {
		if got, ok := cellColor(tc.vis, tc.blocked); got != tc.want || ok != tc.ok {
			t.Errorf("cellColor(%v, %v) = %v, %v", tc.vis, tc.blocked, got, ok)
		}
	}
}

func TestTokenLabel(t *testing.T) {
	tests := []struct {
		tok  proto.Token
		want string
	}{
		{proto.Token{OwnerID: "p1", Name: "Alice"}, "Alice"},
		{proto.Token{OwnerID: "p1"}, "p1"},
		{proto.Token{OwnerID: "gm"}, "PNG"},
		{proto.Token{OwnerID: "gm", Hidden: true}, "PNG (n)"},
		{proto.Token{OwnerID: "p2", Name: "Bob", Hidden: true}, "Bob (n)"},
	}
	for _, tt := range tests {
		if got := tokenLabel(tt.tok); got != tt.want {
			t.Errorf("tokenLabel(%+v) = %q, atteso %q", tt.tok, got, tt.want)
		}
	}
}
