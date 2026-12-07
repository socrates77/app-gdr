package world

import (
	"errors"
	"fmt"
	"sort"
)

// PlayerID identifica un giocatore (o il GM) all'interno della sessione.
type PlayerID string

// TokenID identifica un token sulla mappa.
type TokenID string

// Role è il ruolo di un giocatore nella sessione.
type Role int

const (
	RolePlayer Role = iota
	RoleGM
)

// String restituisce il nome del ruolo.
func (r Role) String() string {
	switch r {
	case RoleGM:
		return "gm"
	case RolePlayer:
		return "player"
	default:
		return fmt.Sprintf("role(%d)", int(r))
	}
}

// Pos è una casella della griglia; (0,0) è in alto a sinistra.
type Pos struct {
	X, Y int
}

// Token è una pedina sulla mappa.
type Token struct {
	ID      TokenID
	OwnerID PlayerID
	Pos     Pos
	Speed   int    // caselle percorribili in un movimento
	Vision  int    // raggio di visione in caselle
	Hidden  bool   // invisibile ai giocatori (solo il GM lo vede)
	Name    string // nome da mostrare (il giocatore proprietario); vuoto per i PNG
}

// Errori restituiti dalle operazioni sul mondo. Il server li traduce nel
// motivo del Reject.
var (
	ErrUnknownPlayer = errors.New("giocatore sconosciuto")
	ErrUnknownToken  = errors.New("token sconosciuto")
	ErrDuplicate     = errors.New("token già esistente")
	ErrNotOwner      = errors.New("il token non è del giocatore")
	ErrOutOfBounds   = errors.New("casella fuori dalla mappa")
	ErrBlocked       = errors.New("casella bloccata")
	ErrOccupied      = errors.New("casella occupata da un altro token")
	ErrSamePosition  = errors.New("il token è già in quella casella")
	ErrUnreachable   = errors.New("casella non raggiungibile")
	ErrTooFar        = errors.New("casella oltre la velocità del token")
	ErrInvalidSize   = errors.New("dimensioni della mappa non valide")
	ErrInvalidSpeed  = errors.New("velocità non valida")
	ErrInvalidVision = errors.New("raggio di visione non valido")
	ErrGMOnly        = errors.New("azione riservata al GM")
	ErrNoDoor        = errors.New("lì non c'è una porta")
	ErrLocked        = errors.New("la porta è chiusa a chiave")
	ErrNotAdjacent   = errors.New("nessun tuo token accanto alla porta")
	ErrSameState     = errors.New("niente da cambiare")
	ErrInvalidEdge   = errors.New("bordo non valido")
)

// World è lo stato completo della partita. Non è sicuro per l'uso
// concorrente: lo possiede una sola goroutine (il loop del server).
type World struct {
	w, h    int
	blocked []bool
	hEdges  []Edge // bordi orizzontali: lato nord della cella (x,y), y in [0,h]
	vEdges  []Edge // bordi verticali: lato ovest della cella (x,y), x in [0,w]
	tokens  map[TokenID]*Token
	players map[PlayerID]Role
	version uint64
	npcSeq  int
}

// New crea una mappa vuota di w×h caselle.
func New(w, h int) (*World, error) {
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("new %dx%d: %w", w, h, ErrInvalidSize)
	}
	return &World{
		w:       w,
		h:       h,
		blocked: make([]bool, w*h),
		hEdges:  make([]Edge, w*(h+1)),
		vEdges:  make([]Edge, (w+1)*h),
		tokens:  make(map[TokenID]*Token),
		players: make(map[PlayerID]Role),
	}, nil
}

// Size restituisce larghezza e altezza della griglia.
func (wd *World) Size() (int, int) { return wd.w, wd.h }

// Version cresce di uno a ogni modifica dello stato condiviso.
func (wd *World) Version() uint64 { return wd.version }

// InBounds dice se p è dentro la griglia.
func (wd *World) InBounds(p Pos) bool {
	return p.X >= 0 && p.Y >= 0 && p.X < wd.w && p.Y < wd.h
}

// Blocked dice se la casella è bloccata. Le caselle fuori mappa sono
// considerate bloccate.
func (wd *World) Blocked(p Pos) bool {
	if !wd.InBounds(p) {
		return true
	}
	return wd.blocked[p.Y*wd.w+p.X]
}

// SetBlocked imposta il flag "bloccata" di una casella.
func (wd *World) SetBlocked(p Pos, b bool) error {
	if !wd.InBounds(p) {
		return fmt.Errorf("set blocked %v: %w", p, ErrOutOfBounds)
	}
	i := p.Y*wd.w + p.X
	if wd.blocked[i] != b {
		wd.blocked[i] = b
		wd.version++
	}
	return nil
}

// AddPlayer registra un giocatore con il suo ruolo (o ne aggiorna il ruolo).
func (wd *World) AddPlayer(id PlayerID, role Role) {
	wd.players[id] = role
}

// PlayerRole restituisce il ruolo di un giocatore registrato.
func (wd *World) PlayerRole(id PlayerID) (Role, bool) {
	r, ok := wd.players[id]
	return r, ok
}

// Players restituisce gli ID dei giocatori registrati con il ruolo dato,
// ordinati.
func (wd *World) Players(role Role) []PlayerID {
	var out []PlayerID
	for id, r := range wd.players {
		if r == role {
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// AddToken piazza un nuovo token su una casella libera.
func (wd *World) AddToken(t Token) error {
	if _, ok := wd.tokens[t.ID]; ok {
		return fmt.Errorf("add token %q: %w", t.ID, ErrDuplicate)
	}
	if t.Speed < 0 {
		return fmt.Errorf("add token %q: %w", t.ID, ErrInvalidSpeed)
	}
	if t.Vision < 0 {
		return fmt.Errorf("add token %q: %w", t.ID, ErrInvalidVision)
	}
	if err := wd.checkFree(t.Pos, ""); err != nil {
		return fmt.Errorf("add token %q: %w", t.ID, err)
	}
	tok := t
	wd.tokens[t.ID] = &tok
	wd.version++
	return nil
}

// Token restituisce una copia del token richiesto.
func (wd *World) Token(id TokenID) (Token, bool) {
	t, ok := wd.tokens[id]
	if !ok {
		return Token{}, false
	}
	return *t, true
}

// Tokens restituisce una copia di tutti i token, ordinati per ID.
func (wd *World) Tokens() []Token {
	out := make([]Token, 0, len(wd.tokens))
	for _, t := range wd.tokens {
		out = append(out, *t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// TokensOf restituisce i token di un giocatore, ordinati per ID.
func (wd *World) TokensOf(owner PlayerID) []Token {
	var out []Token
	for _, t := range wd.Tokens() {
		if t.OwnerID == owner {
			out = append(out, t)
		}
	}
	return out
}

// ApplyMove sposta un token se il movimento è valido: il token deve essere
// del giocatore (o il giocatore è GM), la destinazione libera e raggiungibile
// entro la velocità del token. Restituisce il token aggiornato.
//
// Regole di percorso (vedi canStep): 8 direzioni, ogni passo costa 1; muri e
// porte chiuse sui bordi non si attraversano; le diagonali non tagliano gli
// spigoli. Gli altri token non bloccano il passaggio, solo la destinazione.
func (wd *World) ApplyMove(playerID PlayerID, tokenID TokenID, dest Pos) (Token, error) {
	role, ok := wd.players[playerID]
	if !ok {
		return Token{}, fmt.Errorf("move %q: %w", tokenID, ErrUnknownPlayer)
	}
	t, ok := wd.tokens[tokenID]
	if !ok {
		return Token{}, fmt.Errorf("move %q: %w", tokenID, ErrUnknownToken)
	}
	if role != RoleGM && t.OwnerID != playerID {
		return Token{}, fmt.Errorf("move %q: %w", tokenID, ErrNotOwner)
	}
	if dest == t.Pos {
		return Token{}, fmt.Errorf("move %q: %w", tokenID, ErrSamePosition)
	}
	if err := wd.checkFree(dest, tokenID); err != nil {
		return Token{}, fmt.Errorf("move %q: %w", tokenID, err)
	}
	d := wd.pathLen(t.Pos, dest)
	switch {
	case d < 0:
		return Token{}, fmt.Errorf("move %q: %w", tokenID, ErrUnreachable)
	case d > t.Speed:
		return Token{}, fmt.Errorf("move %q: %d > %d: %w", tokenID, d, t.Speed, ErrTooFar)
	}
	t.Pos = dest
	wd.version++
	return *t, nil
}

// FreeCellNear restituisce la casella libera più vicina a p (p compresa),
// raggiungibile a piedi da p. Serve per piazzare i nuovi token.
func (wd *World) FreeCellNear(p Pos) (Pos, bool) {
	if wd.Blocked(p) {
		return Pos{}, false
	}
	found := Pos{}
	ok := false
	wd.bfs(p, func(q Pos, _ int) bool {
		if wd.checkFree(q, "") == nil {
			found, ok = q, true
			return false
		}
		return true
	})
	return found, ok
}

// checkFree verifica che p sia dentro la mappa, non bloccata e non occupata
// da token diversi da except.
func (wd *World) checkFree(p Pos, except TokenID) error {
	if !wd.InBounds(p) {
		return ErrOutOfBounds
	}
	if wd.Blocked(p) {
		return ErrBlocked
	}
	for id, t := range wd.tokens {
		if id != except && t.Pos == p {
			return ErrOccupied
		}
	}
	return nil
}

// pathLen restituisce la lunghezza del percorso più breve da a a b, o -1.
func (wd *World) pathLen(a, b Pos) int {
	res := -1
	wd.bfs(a, func(q Pos, d int) bool {
		if q == b {
			res = d
			return false
		}
		return true
	})
	return res
}

var dirs = [8]Pos{
	{0, -1}, {1, 0}, {0, 1}, {-1, 0},
	{1, -1}, {1, 1}, {-1, 1}, {-1, -1},
}

// bfs visita le caselle percorribili a partire da start in ordine di
// distanza; visit restituisce false per interrompere la visita.
func (wd *World) bfs(start Pos, visit func(p Pos, dist int) bool) {
	dist := make([]int, wd.w*wd.h)
	for i := range dist {
		dist[i] = -1
	}
	idx := func(p Pos) int { return p.Y*wd.w + p.X }
	dist[idx(start)] = 0
	queue := []Pos{start}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		d := dist[idx(cur)]
		if !visit(cur, d) {
			return
		}
		for _, dv := range dirs {
			n := Pos{cur.X + dv.X, cur.Y + dv.Y}
			if !wd.canStep(cur, n) || dist[idx(n)] >= 0 {
				continue
			}
			dist[idx(n)] = d + 1
			queue = append(queue, n)
		}
	}
}
