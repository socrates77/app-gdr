package ui

import (
	"math"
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
