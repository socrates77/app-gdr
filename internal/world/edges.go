package world

import (
	"fmt"
	"sort"
)

// Edge è ciò che sta sul bordo tra due caselle.
type Edge uint8

const (
	EdgeNone       Edge = iota // nessun ostacolo
	EdgeWall                   // muro
	EdgeDoorClosed             // porta chiusa
	EdgeDoorOpen               // porta aperta
	EdgeDoorLocked             // porta chiusa a chiave
)

// IsDoor dice se il bordo è una porta, in qualunque stato.
func (e Edge) IsDoor() bool {
	return e == EdgeDoorClosed || e == EdgeDoorOpen || e == EdgeDoorLocked
}

// BlocksMove dice se il bordo impedisce il passaggio.
func (e Edge) BlocksMove() bool { return e != EdgeNone && e != EdgeDoorOpen }

// BlocksSight dice se il bordo impedisce la vista.
func (e Edge) BlocksSight() bool { return e.BlocksMove() }

// String restituisce il nome del bordo.
func (e Edge) String() string {
	switch e {
	case EdgeNone:
		return "none"
	case EdgeWall:
		return "wall"
	case EdgeDoorClosed:
		return "door_closed"
	case EdgeDoorOpen:
		return "door_open"
	case EdgeDoorLocked:
		return "door_locked"
	default:
		return fmt.Sprintf("edge(%d)", uint8(e))
	}
}

// EdgeID identifica un bordo. Un bordo verticale (Vertical) è il lato ovest
// della casella (X,Y), con X in [0,W] e Y in [0,H); uno orizzontale è il lato
// nord della casella (X,Y), con X in [0,W) e Y in [0,H].
type EdgeID struct {
	X, Y     int
	Vertical bool
}

// Cells restituisce le due caselle separate dal bordo (una può essere fuori
// mappa, se il bordo è sul perimetro).
func (e EdgeID) Cells() (Pos, Pos) {
	if e.Vertical {
		return Pos{e.X - 1, e.Y}, Pos{e.X, e.Y}
	}
	return Pos{e.X, e.Y - 1}, Pos{e.X, e.Y}
}

// EdgeBetween restituisce il bordo tra due caselle adiacenti in orizzontale o
// in verticale.
func EdgeBetween(a, b Pos) (EdgeID, bool) {
	switch {
	case a.Y == b.Y && b.X == a.X+1:
		return EdgeID{X: b.X, Y: a.Y, Vertical: true}, true
	case a.Y == b.Y && b.X == a.X-1:
		return EdgeID{X: a.X, Y: a.Y, Vertical: true}, true
	case a.X == b.X && b.Y == a.Y+1:
		return EdgeID{X: a.X, Y: b.Y}, true
	case a.X == b.X && b.Y == a.Y-1:
		return EdgeID{X: a.X, Y: a.Y}, true
	}
	return EdgeID{}, false
}

// EdgeInBounds dice se il bordo appartiene alla griglia.
func (wd *World) EdgeInBounds(e EdgeID) bool {
	if e.Vertical {
		return e.X >= 0 && e.X <= wd.w && e.Y >= 0 && e.Y < wd.h
	}
	return e.X >= 0 && e.X < wd.w && e.Y >= 0 && e.Y <= wd.h
}

func (wd *World) edgeSlot(e EdgeID) *Edge {
	if !wd.EdgeInBounds(e) {
		return nil
	}
	if e.Vertical {
		return &wd.vEdges[e.Y*(wd.w+1)+e.X]
	}
	return &wd.hEdges[e.Y*wd.w+e.X]
}

// EdgeAt restituisce il contenuto di un bordo. I bordi fuori griglia sono muri.
func (wd *World) EdgeAt(e EdgeID) Edge {
	if s := wd.edgeSlot(e); s != nil {
		return *s
	}
	return EdgeWall
}

// SetEdge imposta il contenuto di un bordo (costruzione della mappa).
func (wd *World) SetEdge(e EdgeID, v Edge) error {
	s := wd.edgeSlot(e)
	if s == nil || v > EdgeDoorLocked {
		return fmt.Errorf("set edge %+v: %w", e, ErrInvalidEdge)
	}
	if *s != v {
		*s = v
		wd.version++
	}
	return nil
}

// EdgeInfo è un bordo non vuoto con il suo contenuto.
type EdgeInfo struct {
	ID   EdgeID
	Edge Edge
}

// Edges restituisce tutti i bordi non vuoti, in ordine stabile.
func (wd *World) Edges() []EdgeInfo {
	var out []EdgeInfo
	for y := 0; y <= wd.h; y++ {
		for x := 0; x < wd.w; x++ {
			if e := wd.hEdges[y*wd.w+x]; e != EdgeNone {
				out = append(out, EdgeInfo{EdgeID{X: x, Y: y}, e})
			}
		}
	}
	for y := 0; y < wd.h; y++ {
		for x := 0; x <= wd.w; x++ {
			if e := wd.vEdges[y*(wd.w+1)+x]; e != EdgeNone {
				out = append(out, EdgeInfo{EdgeID{X: x, Y: y, Vertical: true}, e})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return lessEdge(out[i].ID, out[j].ID) })
	return out
}

func lessEdge(a, b EdgeID) bool {
	if a.Y != b.Y {
		return a.Y < b.Y
	}
	if a.X != b.X {
		return a.X < b.X
	}
	return !a.Vertical && b.Vertical
}

// CellEdges restituisce i quattro bordi della casella p (nord, est, sud, ovest).
func CellEdges(p Pos) [4]EdgeID {
	return [4]EdgeID{
		{X: p.X, Y: p.Y},
		{X: p.X + 1, Y: p.Y, Vertical: true},
		{X: p.X, Y: p.Y + 1},
		{X: p.X, Y: p.Y, Vertical: true},
	}
}

// canOrth dice se si può passare da a alla casella adiacente b (in
// orizzontale o in verticale).
func (wd *World) canOrth(a, b Pos) bool {
	if wd.Blocked(b) {
		return false
	}
	e, ok := EdgeBetween(a, b)
	return ok && !wd.EdgeAt(e).BlocksMove()
}

// canStep dice se un passo da a alla casella vicina b è lecito. In diagonale
// devono essere liberi entrambi i percorsi a L (niente tagli sugli spigoli).
func (wd *World) canStep(a, b Pos) bool {
	dx, dy := b.X-a.X, b.Y-a.Y
	if dx == 0 || dy == 0 {
		return wd.canOrth(a, b)
	}
	h, v := Pos{a.X + dx, a.Y}, Pos{a.X, a.Y + dy}
	return wd.canOrth(a, h) && wd.canOrth(h, b) && wd.canOrth(a, v) && wd.canOrth(v, b)
}

// SetDoor porta una porta nello stato want (aperta, chiusa o chiusa a chiave).
// Un giocatore può solo aprire o chiudere una porta non chiusa a chiave, e
// solo se un suo token sta in una delle due caselle accanto. Il GM può tutto.
func (wd *World) SetDoor(playerID PlayerID, e EdgeID, want Edge) error {
	role, ok := wd.players[playerID]
	if !ok {
		return fmt.Errorf("porta %+v: %w", e, ErrUnknownPlayer)
	}
	s := wd.edgeSlot(e)
	if s == nil || !s.IsDoor() {
		return fmt.Errorf("porta %+v: %w", e, ErrNoDoor)
	}
	if !want.IsDoor() {
		return fmt.Errorf("porta %+v -> %s: %w", e, want, ErrInvalidEdge)
	}
	if *s == want {
		return fmt.Errorf("porta %+v: %w", e, ErrSameState)
	}
	if role != RoleGM {
		if want == EdgeDoorLocked {
			return fmt.Errorf("porta %+v: %w", e, ErrGMOnly)
		}
		if *s == EdgeDoorLocked {
			return fmt.Errorf("porta %+v: %w", e, ErrLocked)
		}
		if !wd.hasTokenBeside(playerID, e) {
			return fmt.Errorf("porta %+v: %w", e, ErrNotAdjacent)
		}
	}
	*s = want
	wd.version++
	return nil
}

func (wd *World) hasTokenBeside(owner PlayerID, e EdgeID) bool {
	a, b := e.Cells()
	for _, t := range wd.tokens {
		if t.OwnerID == owner && (t.Pos == a || t.Pos == b) {
			return true
		}
	}
	return false
}
