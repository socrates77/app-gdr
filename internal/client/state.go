package client

import (
	"sort"
	"time"

	"gdr/internal/proto"
)

// State è una copia immutabile dello stato locale del client: ciò che il
// client ha ricevuto dall'host. Ogni modifica produce un nuovo State, quindi
// la UI può leggerlo da un'altra goroutine senza lock.
type State struct {
	Connected bool
	PlayerID  string
	Role      string
	Version   uint64
	Width     int
	Height    int
	RTT       time.Duration // ultima latenza misurata con Ping/Pong

	blocked []bool                 // condiviso tra copie, mai modificato
	tokens  map[string]proto.Token // sostituito a ogni modifica
	own     map[string]bool
}

// IsGM dice se il client ha ruolo GM.
func (s *State) IsGM() bool { return s.Role == proto.RoleGM }

// InBounds dice se p è dentro la mappa conosciuta.
func (s *State) InBounds(p proto.Pos) bool {
	return p.X >= 0 && p.Y >= 0 && p.X < s.Width && p.Y < s.Height
}

// Blocked dice se la casella è bloccata (fuori mappa = bloccata).
func (s *State) Blocked(p proto.Pos) bool {
	if !s.InBounds(p) || len(s.blocked) != s.Width*s.Height {
		return true
	}
	return s.blocked[p.Y*s.Width+p.X]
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
	s.Role = w.Role
	s.own = make(map[string]bool, len(w.Tokens))
	for _, id := range w.Tokens {
		s.own[id] = true
	}
	return s
}

// fromSnapshot sostituisce mappa e token con quelli dello snapshot,
// mantenendo identità e connessione di prev.
func fromSnapshot(snap proto.Snapshot, prev *State) *State {
	s := &State{}
	if prev != nil {
		*s = *prev
	}
	s.Version = snap.Version
	s.Width, s.Height = snap.Width, snap.Height
	s.blocked = make([]bool, max(0, snap.Width*snap.Height))
	for _, p := range snap.Blocked.Cells() {
		if p.X >= 0 && p.Y >= 0 && p.X < snap.Width && p.Y < snap.Height {
			s.blocked[p.Y*snap.Width+p.X] = true
		}
	}
	s.tokens = make(map[string]proto.Token, len(snap.Tokens))
	for _, t := range snap.Tokens {
		s.tokens[t.ID] = t
	}
	return s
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
// TODO(fase2/client): terreno e nebbia (VisionDelta, RevealChunks).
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
