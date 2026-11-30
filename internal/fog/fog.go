package fog

import (
	"errors"
	"fmt"

	"gdr/internal/world"
)

// ErrSizeMismatch indica che il mondo non ha le dimensioni della nebbia.
var ErrSizeMismatch = errors.New("dimensioni della mappa diverse da quelle della nebbia")

// Options regola il calcolo della nebbia.
type Options struct {
	// GroupVision: ogni giocatore vede ciò che vede almeno uno dei giocatori.
	GroupVision bool
}

// Delta è la differenza della vista di un giocatore rispetto al calcolo
// precedente. Le caselle sono ordinate per righe.
type Delta struct {
	Seen       []world.Pos // diventate visibili
	Unseen     []world.Pos // non più visibili (restano esplorate)
	Discovered []world.Pos // esplorate per la prima volta: il client non ne conosce il terreno
	Forgotten  []world.Pos // tolte dalla memoria (il master le ha richiuse)
}

// Empty dice se il delta non contiene niente.
func (d Delta) Empty() bool {
	return len(d.Seen) == 0 && len(d.Unseen) == 0 && len(d.Discovered) == 0 && len(d.Forgotten) == 0
}

// view è lo stato della nebbia di un giocatore.
type view struct {
	visible      *Bitset                     // visibili all'ultimo Update
	explored     *Bitset                     // esplorate ora (Hide può toglierne)
	sentExplored *Bitset                     // esplorate all'ultimo Update
	edges        map[world.EdgeID]world.Edge // bordi conosciuti, nell'ultimo stato visto
}

// Fog tiene la nebbia di tutti i giocatori. Il master non ha nebbia: vede
// tutto. Come il World, non è sicura per l'uso concorrente.
type Fog struct {
	w, h     int
	opts     Options
	revealed *Bitset // rivelazione manuale del master, uguale per tutti
	views    map[world.PlayerID]*view
}

// New crea la nebbia per una mappa w×h.
func New(w, h int, opts Options) *Fog {
	return &Fog{
		w:        w,
		h:        h,
		opts:     opts,
		revealed: NewBitset(w, h),
		views:    make(map[world.PlayerID]*view),
	}
}

func (f *Fog) view(pid world.PlayerID) *view {
	v, ok := f.views[pid]
	if !ok {
		v = &view{
			visible:      NewBitset(f.w, f.h),
			explored:     NewBitset(f.w, f.h),
			sentExplored: NewBitset(f.w, f.h),
			edges:        make(map[world.EdgeID]world.Edge),
		}
		f.views[pid] = v
	}
	return v
}

// Reveal rende visibili a tutti i giocatori le caselle date (pennello del
// master). Le caselle fuori mappa sono ignorate. Vale dal prossimo Update.
func (f *Fog) Reveal(cells []world.Pos) {
	for _, p := range cells {
		f.revealed.Set(p)
	}
}

// Hide richiude le caselle date: non sono più rivelate e spariscono dalla
// memoria di tutti i giocatori. Chi le vede davvero con un token le rivede
// al prossimo Update.
func (f *Fog) Hide(cells []world.Pos) {
	for _, p := range cells {
		f.revealed.Unset(p)
		for _, v := range f.views {
			v.explored.Unset(p)
		}
	}
}

// Revealed restituisce una copia delle caselle rivelate dal master.
func (f *Fog) Revealed() *Bitset { return f.revealed.Clone() }

// Update ricalcola la vista di tutti i giocatori (ruolo RolePlayer) del mondo
// e restituisce i delta non vuoti rispetto al calcolo precedente.
func (f *Fog) Update(wd *world.World) (map[world.PlayerID]Delta, error) {
	if w, h := wd.Size(); w != f.w || h != f.h {
		return nil, fmt.Errorf("fog update %dx%d su %dx%d: %w", w, h, f.w, f.h, ErrSizeMismatch)
	}
	sm := NewSightMap(wd)
	edges := wd.Edges()
	players := wd.Players(world.RolePlayer)

	own := make(map[world.PlayerID]*Bitset, len(players))
	group := NewBitset(f.w, f.h)
	for _, pid := range players {
		vis := f.revealed.Clone()
		for _, t := range wd.TokensOf(pid) {
			vis.Or(sm.FOV(t.Pos, t.Vision))
		}
		own[pid] = vis
		group.Or(vis)
	}

	deltas := make(map[world.PlayerID]Delta)
	for _, pid := range players {
		vis := own[pid]
		if f.opts.GroupVision {
			vis = group.Clone()
		}
		v := f.view(pid)
		v.explored.Or(vis)
		d := Delta{
			Seen:       minus(vis, v.visible),
			Unseen:     minus(v.visible, vis),
			Discovered: minus(v.explored, v.sentExplored),
			Forgotten:  minus(v.sentExplored, v.explored),
		}
		v.visible = vis
		v.sentExplored = v.explored.Clone()
		v.rememberEdges(wd, edges)
		if !d.Empty() {
			deltas[pid] = d
		}
	}
	return deltas, nil
}

// rememberEdges aggiorna la memoria dei bordi: quelli visti ora prendono lo
// stato attuale, quelli non più esplorati da nessun lato si dimenticano, gli
// altri restano come erano l'ultima volta che sono stati visti.
func (v *view) rememberEdges(wd *world.World, edges []world.EdgeInfo) {
	for id := range v.edges {
		switch {
		case !edgeTouches(v.sentExplored, id):
			delete(v.edges, id)
		case edgeTouches(v.visible, id):
			if cur := wd.EdgeAt(id); cur == world.EdgeNone {
				delete(v.edges, id)
			} else {
				v.edges[id] = cur
			}
		}
	}
	for _, e := range edges {
		if edgeTouches(v.visible, e.ID) {
			v.edges[e.ID] = e.Edge
		}
	}
}

// edgeTouches dice se una delle due caselle del bordo è nell'insieme.
func edgeTouches(b *Bitset, e world.EdgeID) bool {
	a, c := e.Cells()
	return b.Has(a) || b.Has(c)
}

// KnownEdges restituisce una copia dei bordi non vuoti che il giocatore
// conosce, ciascuno nell'ultimo stato in cui l'ha visto.
func (f *Fog) KnownEdges(pid world.PlayerID) map[world.EdgeID]world.Edge {
	out := make(map[world.EdgeID]world.Edge)
	if v, ok := f.views[pid]; ok {
		for id, e := range v.edges {
			out[id] = e
		}
	}
	return out
}

// Visible restituisce una copia delle caselle visibili al giocatore
// all'ultimo Update (vuota se il giocatore non ha ancora una vista).
func (f *Fog) Visible(pid world.PlayerID) *Bitset {
	if v, ok := f.views[pid]; ok {
		return v.visible.Clone()
	}
	return NewBitset(f.w, f.h)
}

// Explored restituisce una copia delle caselle esplorate dal giocatore
// all'ultimo Update.
func (f *Fog) Explored(pid world.PlayerID) *Bitset {
	if v, ok := f.views[pid]; ok {
		return v.sentExplored.Clone()
	}
	return NewBitset(f.w, f.h)
}

// CanSeeCell dice se la casella è visibile al giocatore.
func (f *Fog) CanSeeCell(pid world.PlayerID, p world.Pos) bool {
	v, ok := f.views[pid]
	return ok && v.visible.Has(p)
}

// KnowsCell dice se il giocatore ha esplorato la casella.
func (f *Fog) KnowsCell(pid world.PlayerID, p world.Pos) bool {
	v, ok := f.views[pid]
	return ok && v.sentExplored.Has(p)
}

// CanSeeEdge dice se il giocatore vede ora un bordo: basta che veda una
// delle due caselle che separa.
func (f *Fog) CanSeeEdge(pid world.PlayerID, e world.EdgeID) bool {
	v, ok := f.views[pid]
	return ok && edgeTouches(v.visible, e)
}

// KnowsEdge dice se il giocatore conosce un bordo (ne ha esplorato almeno
// una delle due caselle).
func (f *Fog) KnowsEdge(pid world.PlayerID, e world.EdgeID) bool {
	v, ok := f.views[pid]
	return ok && edgeTouches(v.sentExplored, e)
}

// CanSeeToken dice se il giocatore vede il token: i propri sempre, gli altri
// solo se non nascosti e in una casella visibile.
func (f *Fog) CanSeeToken(pid world.PlayerID, t world.Token) bool {
	if t.OwnerID == pid {
		return true
	}
	return !t.Hidden && f.CanSeeCell(pid, t.Pos)
}
