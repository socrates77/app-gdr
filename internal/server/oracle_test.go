package server

import (
	"context"
	"fmt"
	"math/rand"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"gdr/internal/fog"
	"gdr/internal/proto"
	"gdr/internal/world"
)

// model è lo stato che un client ricostruisce dai soli messaggi ricevuti.
type model struct {
	name     string
	version  uint64
	visible  map[proto.Pos]bool
	explored map[proto.Pos]bool
	blocked  map[proto.Pos]bool
	edges    map[proto.EdgeRef]string
	tokens   map[string]proto.Token
}

func newModel(name string) *model { return &model{name: name} }

func (m *model) reset(snap proto.Snapshot) {
	m.version = snap.Version
	m.visible = set(snap.Visible)
	m.explored = set(snap.Explored)
	m.blocked = set(snap.Blocked)
	m.edges = make(map[proto.EdgeRef]string)
	for _, e := range snap.Edges {
		m.edges[e.EdgeRef] = e.State
	}
	m.tokens = make(map[string]proto.Token)
	for _, t := range snap.Tokens {
		m.tokens[t.ID] = t
	}
}

func set(a proto.Area) map[proto.Pos]bool {
	out := make(map[proto.Pos]bool)
	for _, p := range a.Cells() {
		out[p] = true
	}
	return out
}

// apply aggiorna il modello con un messaggio e verifica che la versione
// della vista cresca di uno senza salti.
func (m *model) apply(msg proto.Message) error {
	next := func(v uint64) error {
		if v != m.version+1 {
			return fmt.Errorf("%s: versione %d dopo %d", m.name, v, m.version)
		}
		m.version = v
		return nil
	}
	switch x := msg.(type) {
	case proto.Welcome:
		m.reset(x.Snapshot)
	case proto.Snapshot:
		if x.Version != m.version+1 {
			return fmt.Errorf("%s: snapshot con versione %d dopo %d", m.name, x.Version, m.version)
		}
		m.reset(x)
	case proto.RevealChunks:
		if err := next(x.Version); err != nil {
			return err
		}
		for _, ch := range x.Chunks {
			for _, p := range ch.Cells.Cells() {
				m.explored[p] = true
			}
			for _, p := range ch.Blocked.Cells() {
				m.blocked[p] = true
			}
			for _, e := range ch.Edges {
				m.edges[e.EdgeRef] = e.State
			}
			for _, r := range ch.Cleared {
				if _, ok := m.edges[r]; !ok {
					return fmt.Errorf("%s: cancellato il bordo sconosciuto %+v", m.name, r)
				}
				delete(m.edges, r)
			}
		}
	case proto.VisionDelta:
		if err := next(x.Version); err != nil {
			return err
		}
		for _, p := range x.Seen.Cells() {
			if !m.explored[p] {
				return fmt.Errorf("%s: visibile %v senza terreno", m.name, p)
			}
			m.visible[p] = true
		}
		for _, p := range x.Unseen.Cells() {
			delete(m.visible, p)
		}
		for _, p := range x.Forgotten.Cells() {
			delete(m.visible, p)
			delete(m.explored, p)
			delete(m.blocked, p)
		}
	case proto.EntityEnter:
		if err := next(x.Version); err != nil {
			return err
		}
		if _, ok := m.tokens[x.Token.ID]; ok {
			return fmt.Errorf("%s: entra %s già presente", m.name, x.Token.ID)
		}
		m.tokens[x.Token.ID] = x.Token
	case proto.EntityUpdate:
		if err := next(x.Version); err != nil {
			return err
		}
		if _, ok := m.tokens[x.Token.ID]; !ok {
			return fmt.Errorf("%s: aggiornato %s sconosciuto", m.name, x.Token.ID)
		}
		m.tokens[x.Token.ID] = x.Token
	case proto.EntityLeave:
		if err := next(x.Version); err != nil {
			return err
		}
		if _, ok := m.tokens[x.TokenID]; !ok {
			return fmt.Errorf("%s: esce %s sconosciuto", m.name, x.TokenID)
		}
		delete(m.tokens, x.TokenID)
	case proto.Ack, proto.Reject, proto.Pong:
	default:
		return fmt.Errorf("%s: messaggio inatteso %T", m.name, msg)
	}
	return nil
}

// oracle tiene una copia del mondo e della nebbia, aggiornata con le sole
// azioni accettate dal server: da qui viene ciò che ogni client deve sapere.
type oracle struct {
	w      *world.World
	fog    *fog.Fog
	spawn  world.Pos
	viewAs world.PlayerID
}

func (o *oracle) update(t *testing.T) {
	t.Helper()
	if _, err := o.fog.Update(o.w); err != nil {
		t.Fatal(err)
	}
}

func (o *oracle) join(t *testing.T, pid world.PlayerID, role world.Role, name string) {
	t.Helper()
	if role == world.RolePlayer {
		p, ok := o.w.FreeCellNear(o.spawn)
		if !ok {
			t.Fatal("mappa piena")
		}
		tok := world.Token{ID: world.TokenID("t-" + string(pid)), OwnerID: pid, Pos: p,
			Speed: DefaultTokenSpeed, Vision: DefaultTokenVision, Name: name}
		if err := o.w.AddToken(tok); err != nil {
			t.Fatal(err)
		}
	}
	o.w.AddPlayer(pid, role)
	o.update(t)
}

// expected è il modello che il client di pid (con il suo ruolo) deve avere.
func (o *oracle) expected(pid world.PlayerID, role world.Role) *model {
	tg := target{pid: pid}
	if role == world.RoleGM {
		tg = target{full: o.viewAs == "", pid: o.viewAs}
	}
	m := &model{
		visible: map[proto.Pos]bool{}, explored: map[proto.Pos]bool{}, blocked: map[proto.Pos]bool{},
		edges: map[proto.EdgeRef]string{}, tokens: map[string]proto.Token{},
	}
	w, h := o.w.Size()
	vis, exp := fog.NewBitset(w, h), fog.NewBitset(w, h)
	edges := map[world.EdgeID]world.Edge{}
	if tg.full {
		vis.Fill()
		exp.Fill()
		for _, e := range o.w.Edges() {
			edges[e.ID] = e.Edge
		}
	} else {
		vis, exp, edges = o.fog.Visible(tg.pid), o.fog.Explored(tg.pid), o.fog.KnownEdges(tg.pid)
	}
	for _, p := range vis.Cells() {
		m.visible[proto.Pos{X: p.X, Y: p.Y}] = true
	}
	for _, p := range exp.Cells() {
		pp := proto.Pos{X: p.X, Y: p.Y}
		m.explored[pp] = true
		if o.w.Blocked(p) {
			m.blocked[pp] = true
		}
	}
	for id, e := range edges {
		es := edgeToProto(id, e)
		m.edges[es.EdgeRef] = es.State
	}
	for _, t := range o.w.Tokens() {
		if tg.full || o.fog.CanSeeToken(tg.pid, t) {
			m.tokens[string(t.ID)] = tokenFor(tg, t)
		}
	}
	return m
}

func diffModels(got, want *model) string {
	var out []string
	cells := func(name string, g, w map[proto.Pos]bool) {
		for p := range g {
			if !w[p] {
				out = append(out, fmt.Sprintf("%s: in più %v", name, p))
			}
		}
		for p := range w {
			if !g[p] {
				out = append(out, fmt.Sprintf("%s: manca %v", name, p))
			}
		}
	}
	cells("visibili", got.visible, want.visible)
	cells("esplorate", got.explored, want.explored)
	cells("bloccate", got.blocked, want.blocked)
	for r, s := range got.edges {
		if want.edges[r] != s {
			out = append(out, fmt.Sprintf("bordo %+v: %q, atteso %q", r, s, want.edges[r]))
		}
	}
	for r, s := range want.edges {
		if _, ok := got.edges[r]; !ok {
			out = append(out, fmt.Sprintf("bordo %+v: manca (%q)", r, s))
		}
	}
	for id, tk := range got.tokens {
		if want.tokens[id] != tk {
			out = append(out, fmt.Sprintf("token %s: %+v, atteso %+v", id, tk, want.tokens[id]))
		}
	}
	for id := range want.tokens {
		if _, ok := got.tokens[id]; !ok {
			out = append(out, fmt.Sprintf("token %s: manca", id))
		}
	}
	sort.Strings(out)
	if len(out) > 10 {
		out = append(out[:10], fmt.Sprintf("... e altre %d differenze", len(out)-10))
	}
	return strings.Join(out, "\n")
}

// randomMap costruisce una mappa 16×10 con pareti piene interrotte da porte,
// qualche colonna e qualche muro sparso. Con lo stesso seme dà la stessa
// mappa.
func randomMap(t *testing.T, seed int64) *world.World {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	const w, h = 16, 10
	wd, err := world.New(w, h)
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	doors := []world.Edge{world.EdgeDoorClosed, world.EdgeDoorOpen, world.EdgeDoorLocked}
	for _, x := range []int{5, 11} {
		for y := 0; y < h; y++ {
			kind := world.EdgeWall
			if rng.Intn(4) == 0 {
				kind = doors[rng.Intn(len(doors))]
			}
			must(wd.SetEdge(world.EdgeID{X: x, Y: y, Vertical: true}, kind))
		}
	}
	for x := 0; x < w; x++ {
		kind := world.EdgeWall
		if rng.Intn(3) == 0 {
			kind = doors[rng.Intn(len(doors))]
		}
		must(wd.SetEdge(world.EdgeID{X: x, Y: 5}, kind))
	}
	for i := 0; i < 8; i++ {
		p := world.Pos{X: rng.Intn(w), Y: rng.Intn(h)}
		if p != (world.Pos{X: 1, Y: 1}) {
			must(wd.SetBlocked(p, true))
		}
	}
	for i := 0; i < 10; i++ {
		must(wd.SetEdge(world.EdgeID{X: 1 + rng.Intn(w-1), Y: rng.Intn(h), Vertical: true}, world.EdgeWall))
	}
	return wd
}

type actor struct {
	c    *testClient
	m    *model
	pid  world.PlayerID
	role world.Role
}

func TestOracleNoLeak(t *testing.T) {
	for _, group := range []bool{false, true} {
		for seed := int64(1); seed <= 3; seed++ {
			t.Run(fmt.Sprintf("gruppo=%v/seme=%d", group, seed), func(t *testing.T) {
				runOracle(t, seed, group, 150)
			})
		}
	}
}

func runOracle(t *testing.T, seed int64, group bool, steps int) {
	spawn := world.Pos{X: 1, Y: 1}
	// L'oracolo manda centinaia di intent di fila: il limite di frequenza
	// (provato in ratelimit_test.go) qui non deve intervenire.
	srv, err := New(Config{World: randomMap(t, seed), GMKey: testGMKey, Spawn: spawn, GroupVision: group,
		AllowNameJoin: true, RateLimit: 1 << 20, RateBurst: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		_ = srv.Run(ctx)
	}()
	hs := httptest.NewServer(srv)
	t.Cleanup(func() {
		cancel()
		<-runDone
		hs.Close()
	})
	url := "ws" + strings.TrimPrefix(hs.URL, "http")

	mw := randomMap(t, seed)
	w, h := mw.Size()
	o := &oracle{w: mw, fog: fog.New(w, h, fog.Options{GroupVision: group}), spawn: spawn}

	var actors []*actor
	for _, a := range []struct {
		name, key string
		pid       world.PlayerID
		role      world.Role
	}{
		{"Master", testGMKey, GMPlayerID, world.RoleGM},
		{"Alice", "", "p1", world.RolePlayer},
		{"Bob", "", "p2", world.RolePlayer},
	} {
		c, wel := join(t, url, a.name, a.key)
		o.join(t, a.pid, a.role, a.name)
		m := newModel(a.name)
		if err := m.apply(wel); err != nil {
			t.Fatal(err)
		}
		actors = append(actors, &actor{c: c, m: m, pid: a.pid, role: a.role})
	}
	sync := func(skip *actor) {
		for _, a := range actors {
			if a == skip {
				continue
			}
			for _, msg := range collect(t, a.c) {
				if err := a.m.apply(msg); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	check := func(step int, what string) {
		for _, a := range actors {
			if d := diffModels(a.m, o.expected(a.pid, a.role)); d != "" {
				t.Fatalf("passo %d (%s), vista di %s:\n%s", step, what, a.m.name, d)
			}
		}
	}
	sync(nil)
	check(0, "ingresso")

	rng := rand.New(rand.NewSource(seed * 100))
	doors := func() []world.EdgeID {
		var out []world.EdgeID
		for _, e := range o.w.Edges() {
			if e.Edge.IsDoor() {
				out = append(out, e.ID)
			}
		}
		return out
	}
	near := func(p world.Pos, d int) world.Pos {
		return world.Pos{X: p.X + rng.Intn(2*d+1) - d, Y: p.Y + rng.Intn(2*d+1) - d}
	}
	accepted := 0
	for step := 1; step <= steps; step++ {
		a := actors[rng.Intn(len(actors))]
		var in proto.Intent
		var apply func() error // applica l'azione alla copia dell'oracolo
		ds := doors()
		kind := rng.Intn(10)
		if a.role != world.RoleGM && kind >= 6 {
			kind = rng.Intn(6) // i giocatori: solo movimenti e porte
		}
		switch {
		case kind < 4: // movimento
			toks := o.w.TokensOf(a.pid)
			if a.role == world.RoleGM {
				toks = o.w.Tokens()
			}
			if len(toks) == 0 {
				continue
			}
			tk := toks[rng.Intn(len(toks))]
			dest := near(tk.Pos, 4)
			in = move(string(tk.ID), dest.X, dest.Y)
			apply = func() error { _, err := o.w.ApplyMove(a.pid, tk.ID, dest); return err }
		case kind < 6: // porta
			if len(ds) == 0 {
				continue
			}
			id := ds[rng.Intn(len(ds))]
			ref := proto.DoorAction{Edge: proto.EdgeRef{X: id.X, Y: id.Y, Vertical: id.Vertical}}
			want := []world.Edge{world.EdgeDoorOpen, world.EdgeDoorClosed, world.EdgeDoorLocked}[rng.Intn(3)]
			switch want {
			case world.EdgeDoorOpen:
				in.OpenDoor = &ref
			case world.EdgeDoorClosed:
				in.CloseDoor = &ref
			default:
				in.LockDoor = &ref
			}
			apply = func() error { return o.w.SetDoor(a.pid, id, want) }
		case kind == 6: // rivela o richiude un rettangolo
			x0, y0 := rng.Intn(w), rng.Intn(h)
			var cells []proto.Pos
			var wcells []world.Pos
			for y := y0; y < y0+3; y++ {
				for x := x0; x < x0+4; x++ {
					cells = append(cells, proto.Pos{X: x, Y: y})
					wcells = append(wcells, world.Pos{X: x, Y: y})
				}
			}
			hide := rng.Intn(2) == 0
			in.RevealCells = &proto.RevealCells{Cells: proto.AreaOf(cells), Hide: hide}
			apply = func() error {
				if hide {
					o.fog.Hide(wcells)
				} else {
					o.fog.Reveal(wcells)
				}
				return nil
			}
		case kind == 7: // nuovo PNG
			p := world.Pos{X: rng.Intn(w), Y: rng.Intn(h)}
			hidden := rng.Intn(2) == 0
			in.CreateToken = &proto.CreateToken{Pos: proto.Pos{X: p.X, Y: p.Y}, Vision: 5, Hidden: hidden}
			apply = func() error {
				_, err := o.w.SpawnNPC(a.pid, p, DefaultTokenSpeed, 5, hidden)
				return err
			}
		case kind == 8: // nascondi o mostra
			toks := o.w.Tokens()
			tk := toks[rng.Intn(len(toks))]
			in.SetHidden = &proto.SetHidden{TokenID: string(tk.ID), Hidden: !tk.Hidden}
			apply = func() error { _, err := o.w.SetHidden(a.pid, tk.ID, !tk.Hidden); return err }
		default: // vedi come
			pid := []world.PlayerID{"", "p1", "p2"}[rng.Intn(3)]
			in.ViewAs = &proto.ViewAs{PlayerID: string(pid)}
			apply = func() error { o.viewAs = pid; return nil }
		}

		a.c.send(in)
		ok := false
	read:
		for {
			msg, err := a.c.recv()
			if err != nil {
				t.Fatalf("passo %d: recv: %v", step, err)
			}
			if err := a.m.apply(msg); err != nil {
				t.Fatalf("passo %d: %v", step, err)
			}
			switch msg.(type) {
			case proto.Ack:
				ok = true
				break read
			case proto.Reject:
				break read
			}
		}
		if ok {
			accepted++
			if err := apply(); err != nil {
				t.Fatalf("passo %d: il server ha accettato %+v, l'oracolo no: %v", step, in, err)
			}
			o.update(t)
		}
		sync(a)
		check(step, fmt.Sprintf("%s: %+v accettato=%v", a.m.name, in, ok))
	}
	if accepted < steps/5 {
		t.Errorf("solo %d azioni accettate su %d: il test non esercita abbastanza", accepted, steps)
	}
	t.Logf("%d azioni accettate su %d", accepted, steps)
}
