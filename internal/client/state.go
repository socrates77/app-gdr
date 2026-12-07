package client

import (
	"sort"
	"time"

	"gdr/internal/proto"
)

// Vis è ciò che il client sa di una casella.
type Vis uint8

const (
	VisUnknown  Vis = iota // mai vista: nera
	VisExplored            // vista in passato: terreno noto, niente token
	VisVisible             // vista ora
)

// Bit dello stato di una casella.
const (
	cellExplored uint8 = 1 << iota
	cellVisible
	cellBlocked
	cellRevealed // solo GM: rivelata a mano
)

// State è una copia immutabile dello stato locale del client: ciò che il
// client ha ricevuto dall'host. Ogni modifica produce un nuovo State, quindi
// la UI può leggerlo da un'altra goroutine senza lock.
type State struct {
	Connected bool
	PlayerID  string
	Name      string // nome del giocatore assegnato dall'host
	Role      string
	Version   uint64
	Width     int
	Height    int
	RTT       time.Duration // ultima latenza misurata con Ping/Pong
	ViewAs    string        // solo GM: giocatore di cui si vede la vista ("" = tutto)

	// Condivisi tra copie e mai modificati: ogni cambiamento li sostituisce.
	cells  []uint8 // bit cell* per casella
	edges  map[proto.EdgeRef]string
	tokens map[string]proto.Token
	own    map[string]bool
}

// IsGM dice se il client ha ruolo GM.
func (s *State) IsGM() bool { return s.Role == proto.RoleGM }

// InBounds dice se p è dentro la mappa.
func (s *State) InBounds(p proto.Pos) bool {
	return p.X >= 0 && p.Y >= 0 && p.X < s.Width && p.Y < s.Height
}

func (s *State) cell(p proto.Pos) uint8 {
	if !s.InBounds(p) || len(s.cells) != s.Width*s.Height {
		return 0
	}
	return s.cells[p.Y*s.Width+p.X]
}

// Vis dice se la casella è sconosciuta, esplorata o visibile.
func (s *State) Vis(p proto.Pos) Vis {
	c := s.cell(p)
	switch {
	case c&cellVisible != 0:
		return VisVisible
	case c&cellExplored != 0:
		return VisExplored
	default:
		return VisUnknown
	}
}

// Blocked dice se la casella è bloccata. Le caselle fuori mappa lo sono;
// quelle mai viste no (il client non sa cosa c'è).
func (s *State) Blocked(p proto.Pos) bool {
	if !s.InBounds(p) {
		return true
	}
	return s.cell(p)&cellBlocked != 0
}

// Revealed dice se il master ha rivelato a mano la casella (solo GM).
func (s *State) Revealed(p proto.Pos) bool { return s.cell(p)&cellRevealed != 0 }

// Edge restituisce lo stato noto di un bordo (proto.Edge*), se non è vuoto.
func (s *State) Edge(r proto.EdgeRef) (string, bool) {
	e, ok := s.edges[r]
	return e, ok
}

// Edges restituisce i bordi noti, in ordine stabile.
func (s *State) Edges() []proto.EdgeState {
	out := make([]proto.EdgeState, 0, len(s.edges))
	for r, e := range s.edges {
		out = append(out, proto.EdgeState{EdgeRef: r, State: e})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].EdgeRef, out[j].EdgeRef
		if a.Y != b.Y {
			return a.Y < b.Y
		}
		if a.X != b.X {
			return a.X < b.X
		}
		return !a.Vertical && b.Vertical
	})
	return out
}

// IsDoor dice se lo stato di un bordo è una porta.
func IsDoor(state string) bool {
	return state == proto.EdgeDoorClosed || state == proto.EdgeDoorOpen || state == proto.EdgeDoorLocked
}

// Token restituisce un token per ID.
func (s *State) Token(id string) (proto.Token, bool) {
	t, ok := s.tokens[id]
	return t, ok
}

// TokenAt restituisce il token nella casella p, se c'è.
func (s *State) TokenAt(p proto.Pos) (proto.Token, bool) {
	for _, t := range s.tokens {
		if t.Pos == p {
			return t, true
		}
	}
	return proto.Token{}, false
}

// Tokens restituisce tutti i token noti, ordinati per ID.
func (s *State) Tokens() []proto.Token {
	out := make([]proto.Token, 0, len(s.tokens))
	for _, t := range s.tokens {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Controls dice se il client può proporre movimenti per il token. È solo un
// aiuto per la UI: la decisione resta dell'host.
func (s *State) Controls(id string) bool {
	if s.IsGM() {
		_, ok := s.tokens[id]
		return ok
	}
	return s.own[id]
}

// NewState costruisce lo stato che il client avrebbe dopo il Welcome dato.
// Serve soprattutto ai test della UI.
func NewState(w proto.Welcome) *State { return fromWelcome(w) }

// fromWelcome costruisce lo stato iniziale di una sessione.
func fromWelcome(w proto.Welcome) *State {
	s := fromSnapshot(w.Snapshot, nil)
	s.Connected = true
	s.PlayerID = w.PlayerID
	s.Name = w.Name
	s.Role = w.Role
	s.own = make(map[string]bool, len(w.Tokens))
	for _, id := range w.Tokens {
		s.own[id] = true
	}
	return s
}

// fromSnapshot sostituisce la vista con quella dello snapshot, mantenendo
// identità e connessione di prev.
func fromSnapshot(snap proto.Snapshot, prev *State) *State {
	s := &State{}
	if prev != nil {
		*s = *prev
	}
	s.Version = snap.Version
	s.Width, s.Height = max(0, snap.Width), max(0, snap.Height)
	s.ViewAs = snap.ViewAs
	s.cells = make([]uint8, s.Width*s.Height)
	s.mark(snap.Explored, cellExplored, 0)
	s.mark(snap.Visible, cellVisible|cellExplored, 0)
	s.mark(snap.Blocked, cellBlocked, 0)
	s.mark(snap.Revealed, cellRevealed, 0)
	s.edges = make(map[proto.EdgeRef]string, len(snap.Edges))
	for _, e := range snap.Edges {
		s.edges[e.EdgeRef] = e.State
	}
	s.tokens = make(map[string]proto.Token, len(snap.Tokens))
	for _, t := range snap.Tokens {
		s.tokens[t.ID] = t
	}
	return s
}

// mark accende i bit set e spegne i bit clear sulle caselle dell'area (solo
// su s.cells, che deve essere già una copia propria).
func (s *State) mark(a proto.Area, set, clear uint8) {
	for _, p := range a.Cells() {
		if s.InBounds(p) {
			i := p.Y*s.Width + p.X
			s.cells[i] = s.cells[i]&^clear | set
		}
	}
}

// versionOf restituisce la versione della vista portata da un messaggio di
// stato (0 per gli altri).
func versionOf(msg proto.Message) uint64 {
	switch m := msg.(type) {
	case proto.EntityUpdate:
		return m.Version
	case proto.EntityEnter:
		return m.Version
	case proto.EntityLeave:
		return m.Version
	case proto.VisionDelta:
		return m.Version
	case proto.RevealChunks:
		return m.Version
	}
	return 0
}

// apply restituisce una copia con il messaggio di stato applicato e la
// versione aggiornata.
func (s *State) apply(msg proto.Message) *State {
	n := *s
	n.Version = versionOf(msg)
	switch m := msg.(type) {
	case proto.EntityUpdate:
		n.tokens = s.copyTokens()
		n.tokens[m.Token.ID] = m.Token
	case proto.EntityEnter:
		n.tokens = s.copyTokens()
		n.tokens[m.Token.ID] = m.Token
	case proto.EntityLeave:
		n.tokens = s.copyTokens()
		delete(n.tokens, m.TokenID)
	case proto.RevealChunks:
		n.cells = append([]uint8(nil), s.cells...)
		n.edges = make(map[proto.EdgeRef]string, len(s.edges))
		for r, e := range s.edges {
			n.edges[r] = e
		}
		for _, ch := range m.Chunks {
			n.mark(ch.Cells, cellExplored, 0)
			n.mark(ch.Blocked, cellBlocked, 0)
			for _, e := range ch.Edges {
				n.edges[e.EdgeRef] = e.State
			}
			for _, r := range ch.Cleared {
				delete(n.edges, r)
			}
		}
	case proto.VisionDelta:
		n.cells = append([]uint8(nil), s.cells...)
		n.mark(m.Seen, cellVisible|cellExplored, 0)
		n.mark(m.Unseen, 0, cellVisible)
		n.mark(m.Forgotten, 0, cellVisible|cellExplored|cellBlocked)
	}
	return &n
}

func (s *State) copyTokens() map[string]proto.Token {
	out := make(map[string]proto.Token, len(s.tokens)+1)
	for k, v := range s.tokens {
		out[k] = v
	}
	return out
}
