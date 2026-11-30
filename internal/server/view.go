package server

import (
	"errors"
	"fmt"
	"sort"

	"gdr/internal/fog"
	"gdr/internal/proto"
	"gdr/internal/world"
)

// target è di chi è la vista che una connessione deve ricevere: tutto (GM),
// oppure quella di un giocatore (il giocatore stesso, o il GM in "vedi come").
type target struct {
	full bool
	pid  world.PlayerID
}

// view è ciò che il client di una connessione sa in questo momento: è la
// base per calcolare i messaggi da mandargli quando lo stato cambia.
type view struct {
	version  uint64
	visible  *fog.Bitset
	explored *fog.Bitset
	edges    map[world.EdgeID]world.Edge
	tokens   map[world.TokenID]proto.Token
}

func (s *Server) targetOf(c *conn) target {
	if c.role == world.RoleGM {
		if c.viewAs == "" {
			return target{full: true}
		}
		return target{pid: c.viewAs}
	}
	return target{pid: c.player}
}

// desired calcola ciò che il client dovrebbe sapere ora.
func (s *Server) desired(tg target) *view {
	w, h := s.w.Size()
	v := &view{tokens: make(map[world.TokenID]proto.Token)}
	if tg.full {
		v.visible = fog.NewBitset(w, h)
		v.visible.Fill()
		v.explored = v.visible.Clone()
		v.edges = make(map[world.EdgeID]world.Edge)
		for _, e := range s.w.Edges() {
			v.edges[e.ID] = e.Edge
		}
	} else {
		v.visible = s.fog.Visible(tg.pid)
		v.explored = s.fog.Explored(tg.pid)
		v.edges = s.fog.KnownEdges(tg.pid)
	}
	for _, t := range s.w.Tokens() {
		if s.tokenVisible(tg, t) {
			v.tokens[t.ID] = tokenFor(tg, t)
		}
	}
	return v
}

func (s *Server) tokenVisible(tg target, t world.Token) bool {
	return tg.full || s.fog.CanSeeToken(tg.pid, t)
}

// tokenFor converte un token per chi guarda: visione e flag nascosto li
// conoscono solo il GM e il proprietario.
func tokenFor(tg target, t world.Token) proto.Token {
	pt := tokenToProto(t)
	if !tg.full && t.OwnerID != tg.pid {
		pt.Vision, pt.Hidden = 0, false
	}
	return pt
}

// sync ricalcola la nebbia e manda a ogni connessione la differenza tra ciò
// che sa e ciò che dovrebbe sapere. Va chiamata dopo ogni modifica del mondo
// o della nebbia.
func (s *Server) sync() {
	if _, err := s.fog.Update(s.w); err != nil {
		s.log.Error("calcolo della nebbia fallito", "err", err)
		return
	}
	for c := range s.conns {
		s.syncConn(c)
	}
}

func (s *Server) syncConn(c *conn) {
	tg := s.targetOf(c)
	want := s.desired(tg)
	old := c.view

	// Terreno: caselle appena scoperte e bordi cambiati.
	discovered := minus(want.explored, old.explored)
	var changed []proto.EdgeState
	var cleared []world.EdgeID
	for id, e := range want.edges {
		if old.edges[id] != e {
			changed = append(changed, edgeToProto(id, e))
		}
	}
	for id := range old.edges {
		if _, ok := want.edges[id]; !ok {
			cleared = append(cleared, id)
		}
	}
	if len(discovered) > 0 || len(changed) > 0 || len(cleared) > 0 {
		c.view.version++
		s.send(c, proto.RevealChunks{Version: c.view.version, Chunks: s.chunks(discovered, changed, cleared)})
	}

	// Visione.
	forgotten := minus(old.explored, want.explored)
	unseenSet := old.visible.Clone()
	unseenSet.AndNot(want.visible)
	unseenSet.AndNot(cellSet(forgotten, want.visible))
	d := proto.VisionDelta{
		Seen:      proto.AreaOf(minus(want.visible, old.visible)),
		Unseen:    proto.AreaOf(toProto(unseenSet.Cells())),
		Forgotten: proto.AreaOf(forgotten),
	}
	if len(d.Seen) > 0 || len(d.Unseen) > 0 || len(d.Forgotten) > 0 {
		c.view.version++
		d.Version = c.view.version
		s.send(c, d)
	}

	// Token, in ordine di ID.
	ids := make([]string, 0, len(want.tokens)+len(old.tokens))
	for id := range want.tokens {
		ids = append(ids, string(id))
	}
	for id := range old.tokens {
		if _, ok := want.tokens[id]; !ok {
			ids = append(ids, string(id))
		}
	}
	sort.Strings(ids)
	for _, sid := range ids {
		id := world.TokenID(sid)
		nt, now := want.tokens[id]
		ot, before := old.tokens[id]
		switch {
		case now && !before:
			c.view.version++
			s.send(c, proto.EntityEnter{Version: c.view.version, Token: nt})
		case now && before && nt != ot:
			c.view.version++
			s.send(c, proto.EntityUpdate{Version: c.view.version, Token: nt})
		case !now && before:
			c.view.version++
			s.send(c, proto.EntityLeave{Version: c.view.version, TokenID: sid})
		}
	}

	want.version = c.view.version
	c.view = want
}

// snapshotFor costruisce lo snapshot della vista di c e la reimposta.
func (s *Server) snapshotFor(c *conn) proto.Snapshot {
	tg := s.targetOf(c)
	want := s.desired(tg)
	want.version = c.view.version + 1
	c.view = want

	w, h := s.w.Size()
	snap := proto.Snapshot{
		Version:  want.version,
		Width:    w,
		Height:   h,
		Visible:  proto.AreaOf(toProto(want.visible.Cells())),
		Explored: proto.AreaOf(toProto(want.explored.Cells())),
		Tokens:   []proto.Token{},
	}
	var blocked []proto.Pos
	for _, p := range want.explored.Cells() {
		if s.w.Blocked(p) {
			blocked = append(blocked, proto.Pos{X: p.X, Y: p.Y})
		}
	}
	snap.Blocked = proto.AreaOf(blocked)
	for id, e := range want.edges {
		snap.Edges = append(snap.Edges, edgeToProto(id, e))
	}
	sortEdges(snap.Edges)
	for _, t := range s.w.Tokens() {
		if pt, ok := want.tokens[t.ID]; ok {
			snap.Tokens = append(snap.Tokens, pt)
		}
	}
	if c.role == world.RoleGM {
		snap.ViewAs = string(c.viewAs)
		if tg.full {
			snap.Revealed = proto.AreaOf(toProto(s.fog.Revealed().Cells()))
		}
	}
	return snap
}

// chunks raggruppa per chunk le caselle scoperte (con quelle bloccate) e i
// bordi cambiati o spariti.
func (s *Server) chunks(cells []proto.Pos, edges []proto.EdgeState, cleared []world.EdgeID) []proto.Chunk {
	w, h := s.w.Size()
	type key struct{ x, y int }
	type acc struct {
		cells, blocked []proto.Pos
		edges          []proto.EdgeState
		cleared        []proto.EdgeRef
	}
	m := make(map[key]*acc)
	get := func(x, y int) *acc {
		k := key{min(x, w-1) / proto.ChunkSize, min(y, h-1) / proto.ChunkSize}
		a, ok := m[k]
		if !ok {
			a = &acc{}
			m[k] = a
		}
		return a
	}
	for _, p := range cells {
		a := get(p.X, p.Y)
		a.cells = append(a.cells, p)
		if s.w.Blocked(world.Pos{X: p.X, Y: p.Y}) {
			a.blocked = append(a.blocked, p)
		}
	}
	for _, e := range edges {
		a := get(e.X, e.Y)
		a.edges = append(a.edges, e)
	}
	for _, id := range cleared {
		a := get(id.X, id.Y)
		a.cleared = append(a.cleared, proto.EdgeRef{X: id.X, Y: id.Y, Vertical: id.Vertical})
	}
	keys := make([]key, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].y != keys[j].y {
			return keys[i].y < keys[j].y
		}
		return keys[i].x < keys[j].x
	})
	out := make([]proto.Chunk, 0, len(keys))
	for _, k := range keys {
		a := m[k]
		sortEdges(a.edges)
		sort.Slice(a.cleared, func(i, j int) bool { return lessRef(a.cleared[i], a.cleared[j]) })
		out = append(out, proto.Chunk{
			X: k.x, Y: k.y,
			Cells:   proto.AreaOf(a.cells),
			Blocked: proto.AreaOf(a.blocked),
			Edges:   a.edges,
			Cleared: a.cleared,
		})
	}
	return out
}

// errLeak segnala un messaggio che porterebbe a un giocatore dati che non
// deve vedere.
var errLeak = errors.New("dati non visibili")

// checkLeak è la seconda difesa del filtro: verifica, contro la nebbia, che
// un messaggio diretto a una vista di giocatore contenga solo ciò che quel
// giocatore vede o ricorda. La vista completa del GM non ha limiti.
func (s *Server) checkLeak(c *conn, msg proto.Message) error {
	tg := s.targetOf(c)
	if tg.full {
		return nil
	}
	switch m := msg.(type) {
	case proto.EntityEnter:
		return s.checkToken(tg, m.Token)
	case proto.EntityUpdate:
		return s.checkToken(tg, m.Token)
	case proto.EntityLeave:
		return nil // l'ID è di un token che il client già conosce
	case proto.VisionDelta:
		if !s.areaIn(m.Seen, s.fog.Visible(tg.pid)) {
			return fmt.Errorf("caselle visibili: %w", errLeak)
		}
		return nil
	case proto.RevealChunks:
		exp := s.fog.Explored(tg.pid)
		known := s.fog.KnownEdges(tg.pid)
		for _, ch := range m.Chunks {
			if !s.areaIn(ch.Cells, exp) || !s.blockedIn(ch.Blocked, exp) {
				return fmt.Errorf("terreno: %w", errLeak)
			}
			if err := checkEdges(ch.Edges, known); err != nil {
				return err
			}
		}
		return nil
	case proto.Welcome:
		return s.checkSnapshot(c, tg, m.Snapshot)
	case proto.Snapshot:
		return s.checkSnapshot(c, tg, m)
	default:
		return nil
	}
}

func (s *Server) checkSnapshot(c *conn, tg target, snap proto.Snapshot) error {
	exp := s.fog.Explored(tg.pid)
	if !s.areaIn(snap.Visible, s.fog.Visible(tg.pid)) || !s.areaIn(snap.Explored, exp) ||
		!s.blockedIn(snap.Blocked, exp) {
		return fmt.Errorf("snapshot: caselle: %w", errLeak)
	}
	if len(snap.Revealed) > 0 || snap.ViewAs != string(c.viewAs) {
		return fmt.Errorf("snapshot: dati del master: %w", errLeak)
	}
	if err := checkEdges(snap.Edges, s.fog.KnownEdges(tg.pid)); err != nil {
		return err
	}
	for _, t := range snap.Tokens {
		if err := s.checkToken(tg, t); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) checkToken(tg target, pt proto.Token) error {
	t, ok := s.w.Token(world.TokenID(pt.ID))
	if !ok || !s.fog.CanSeeToken(tg.pid, t) || pt != tokenFor(tg, t) {
		return fmt.Errorf("token %s: %w", pt.ID, errLeak)
	}
	return nil
}

func checkEdges(edges []proto.EdgeState, known map[world.EdgeID]world.Edge) error {
	for _, e := range edges {
		id := world.EdgeID{X: e.X, Y: e.Y, Vertical: e.Vertical}
		if k, ok := known[id]; !ok || edgeToProto(id, k) != e {
			return fmt.Errorf("bordo %+v: %w", e.EdgeRef, errLeak)
		}
	}
	return nil
}

func (s *Server) areaIn(a proto.Area, set *fog.Bitset) bool {
	for _, p := range a.Cells() {
		if !set.Has(world.Pos{X: p.X, Y: p.Y}) {
			return false
		}
	}
	return true
}

// blockedIn: le caselle sono esplorate e bloccate davvero.
func (s *Server) blockedIn(a proto.Area, explored *fog.Bitset) bool {
	for _, p := range a.Cells() {
		wp := world.Pos{X: p.X, Y: p.Y}
		if !explored.Has(wp) || !s.w.Blocked(wp) {
			return false
		}
	}
	return true
}

func minus(a, b *fog.Bitset) []proto.Pos {
	d := a.Clone()
	d.AndNot(b)
	return toProto(d.Cells())
}

func cellSet(cells []proto.Pos, like *fog.Bitset) *fog.Bitset {
	w, h := like.Size()
	b := fog.NewBitset(w, h)
	for _, p := range cells {
		b.Set(world.Pos{X: p.X, Y: p.Y})
	}
	return b
}

func toProto(cells []world.Pos) []proto.Pos {
	out := make([]proto.Pos, len(cells))
	for i, p := range cells {
		out[i] = proto.Pos{X: p.X, Y: p.Y}
	}
	return out
}

func edgeToProto(id world.EdgeID, e world.Edge) proto.EdgeState {
	var st string
	switch e {
	case world.EdgeWall:
		st = proto.EdgeWall
	case world.EdgeDoorClosed:
		st = proto.EdgeDoorClosed
	case world.EdgeDoorOpen:
		st = proto.EdgeDoorOpen
	case world.EdgeDoorLocked:
		st = proto.EdgeDoorLocked
	}
	return proto.EdgeState{EdgeRef: proto.EdgeRef{X: id.X, Y: id.Y, Vertical: id.Vertical}, State: st}
}

func lessRef(a, b proto.EdgeRef) bool {
	if a.Y != b.Y {
		return a.Y < b.Y
	}
	if a.X != b.X {
		return a.X < b.X
	}
	return !a.Vertical && b.Vertical
}

func sortEdges(es []proto.EdgeState) {
	sort.Slice(es, func(i, j int) bool { return lessRef(es[i].EdgeRef, es[j].EdgeRef) })
}
