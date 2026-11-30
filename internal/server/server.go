package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coder/websocket"

	"gdr/internal/proto"
	"gdr/internal/world"
)

// Valori predefiniti della configurazione.
const (
	DefaultTokenSpeed   = 6
	DefaultReadTimeout  = 30 * time.Second
	DefaultHelloTimeout = 10 * time.Second
	DefaultWriteTimeout = 5 * time.Second
	DefaultOutQueue     = 256
	MaxNameLen          = 32
	maxMessageBytes     = 64 << 10
)

// GMPlayerID è l'ID fisso del master.
const GMPlayerID world.PlayerID = "gm"

// Visibility decide se un token è visibile a chi guarda. È il punto in cui,
// dalla Fase 2, si aggancerà la nebbia di guerra (internal/fog).
type Visibility func(viewer world.PlayerID, role world.Role, t world.Token) bool

// SeeAll è la visibilità della Fase 1: senza nebbia si vede tutto.
func SeeAll(world.PlayerID, world.Role, world.Token) bool { return true }

// Config configura il server.
type Config struct {
	World        *world.World
	GMKey        string     // chiave che dà il ruolo GM; vuota = nessun GM
	Spawn        world.Pos  // dove compaiono i token dei nuovi giocatori
	TokenSpeed   int        // velocità dei nuovi token; 0 = DefaultTokenSpeed
	Visible      Visibility // nil = SeeAll
	Logger       *slog.Logger
	ReadTimeout  time.Duration // silenzio massimo dal client; 0 = predefinito
	HelloTimeout time.Duration
	WriteTimeout time.Duration
	OutQueue     int // messaggi in coda per connessione prima di scollegarla
}

// Server è il server autoritativo. Lo stato (World e connessioni) lo
// possiede solo la goroutine di Run; ServeHTTP comunica con essa via canali.
type Server struct {
	cfg     Config
	log     *slog.Logger
	joinCh  chan joinReq
	leaveCh chan *conn
	inCh    chan inbound
	done    chan struct{}

	// Posseduti dalla goroutine di Run.
	w          *world.World
	conns      map[*conn]struct{}
	byPlayer   map[world.PlayerID]*conn
	names      map[string]world.PlayerID
	nextPlayer int
}

// conn è una connessione WebSocket accettata.
type conn struct {
	ctx    context.Context
	cancel context.CancelFunc
	out    chan []byte

	// Scritti dalla goroutine di Run prima che la connessione sia attiva.
	player world.PlayerID
	role   world.Role
	name   string
	seq    uint64 // usato solo dalla goroutine di Run
}

type joinReq struct {
	c     *conn
	hello proto.Hello
	reply chan *proto.Reject // nil = accettato
}

type inbound struct {
	c   *conn
	seq uint64
	msg proto.Message
	err error // messaggio non decodificabile
}

// New crea un server; va avviato con Run.
func New(cfg Config) (*Server, error) {
	if cfg.World == nil {
		return nil, errors.New("server: World mancante")
	}
	if cfg.TokenSpeed == 0 {
		cfg.TokenSpeed = DefaultTokenSpeed
	}
	if cfg.Visible == nil {
		cfg.Visible = SeeAll
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.ReadTimeout == 0 {
		cfg.ReadTimeout = DefaultReadTimeout
	}
	if cfg.HelloTimeout == 0 {
		cfg.HelloTimeout = DefaultHelloTimeout
	}
	if cfg.WriteTimeout == 0 {
		cfg.WriteTimeout = DefaultWriteTimeout
	}
	if cfg.OutQueue == 0 {
		cfg.OutQueue = DefaultOutQueue
	}
	return &Server{
		cfg:      cfg,
		log:      cfg.Logger,
		joinCh:   make(chan joinReq),
		leaveCh:  make(chan *conn),
		inCh:     make(chan inbound),
		done:     make(chan struct{}),
		w:        cfg.World,
		conns:    make(map[*conn]struct{}),
		byPlayer: make(map[world.PlayerID]*conn),
		names:    make(map[string]world.PlayerID),
	}, nil
}

// NewGMKey genera una chiave GM casuale. Non va mai scritta nei log.
func NewGMKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("chiave GM: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// Run esegue il loop che possiede il World finché ctx non viene annullato.
// Va chiamato una sola volta.
func (s *Server) Run(ctx context.Context) error {
	defer close(s.done)
	defer s.closeAll()
	for {
		select {
		case <-ctx.Done():
			return nil
		case j := <-s.joinCh:
			j.reply <- s.handleJoin(j.c, j.hello)
		case c := <-s.leaveCh:
			s.handleLeave(c)
		case in := <-s.inCh:
			s.handleInbound(in)
		}
	}
}

// ServeHTTP accetta una connessione WebSocket e la tiene aperta finché il
// client non si scollega.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		s.log.Warn("websocket rifiutato", "remote", r.RemoteAddr, "err", err)
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(maxMessageBytes)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	hello, err := s.readHello(ctx, ws)
	if err != nil {
		s.log.Info("hello non valido", "remote", r.RemoteAddr, "err", err)
		s.writeDirect(ctx, ws, proto.Reject{Code: proto.CodeBadRequest, Reason: "atteso un Hello"})
		ws.Close(websocket.StatusPolicyViolation, "hello non valido")
		return
	}

	c := &conn{ctx: ctx, cancel: cancel, out: make(chan []byte, s.cfg.OutQueue)}
	reply := make(chan *proto.Reject, 1)
	select {
	case s.joinCh <- joinReq{c: c, hello: hello, reply: reply}:
	case <-s.done:
		ws.Close(websocket.StatusGoingAway, "server chiuso")
		return
	case <-ctx.Done():
		return
	}
	if rej := <-reply; rej != nil {
		s.writeDirect(ctx, ws, *rej)
		ws.Close(websocket.StatusPolicyViolation, rej.Code)
		return
	}

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		s.writeLoop(c, ws)
	}()

	s.readLoop(c, ws)
	cancel()
	select {
	case s.leaveCh <- c:
	case <-s.done:
	}
	<-writerDone
	ws.Close(websocket.StatusNormalClosure, "")
}

func (s *Server) readHello(ctx context.Context, ws *websocket.Conn) (proto.Hello, error) {
	rctx, cancel := context.WithTimeout(ctx, s.cfg.HelloTimeout)
	defer cancel()
	_, data, err := ws.Read(rctx)
	if err != nil {
		return proto.Hello{}, fmt.Errorf("lettura hello: %w", err)
	}
	_, msg, err := proto.Decode(data)
	if err != nil {
		return proto.Hello{}, fmt.Errorf("decodifica hello: %w", err)
	}
	h, ok := msg.(proto.Hello)
	if !ok {
		return proto.Hello{}, fmt.Errorf("primo messaggio %s invece di hello", msg.Type())
	}
	return h, nil
}

// writeDirect scrive un messaggio prima che la connessione sia attiva
// (solo Reject, che non contiene stato di gioco).
func (s *Server) writeDirect(ctx context.Context, ws *websocket.Conn, rej proto.Reject) {
	b, err := proto.Encode(1, rej)
	if err != nil {
		return
	}
	wctx, cancel := context.WithTimeout(ctx, s.cfg.WriteTimeout)
	defer cancel()
	_ = ws.Write(wctx, websocket.MessageText, b)
}

func (s *Server) readLoop(c *conn, ws *websocket.Conn) {
	for {
		rctx, cancel := context.WithTimeout(c.ctx, s.cfg.ReadTimeout)
		typ, data, err := ws.Read(rctx)
		cancel()
		if err != nil {
			return
		}
		in := inbound{c: c}
		if typ != websocket.MessageText {
			in.err = errors.New("messaggio binario")
		} else {
			in.seq, in.msg, in.err = proto.Decode(data)
		}
		select {
		case s.inCh <- in:
		case <-c.ctx.Done():
			return
		case <-s.done:
			return
		}
	}
}

func (s *Server) writeLoop(c *conn, ws *websocket.Conn) {
	for {
		select {
		case <-c.ctx.Done():
			return
		case b := <-c.out:
			wctx, cancel := context.WithTimeout(c.ctx, s.cfg.WriteTimeout)
			err := ws.Write(wctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				c.cancel()
				return
			}
		}
	}
}

// --- da qui in giù: solo goroutine di Run ---

func (s *Server) handleJoin(c *conn, h proto.Hello) *proto.Reject {
	if h.Proto != proto.Version {
		return &proto.Reject{Code: proto.CodeVersion,
			Reason: fmt.Sprintf("versione del protocollo %d non supportata (attesa %d)", h.Proto, proto.Version)}
	}
	name, err := validName(h.Name)
	if err != nil {
		return &proto.Reject{Code: proto.CodeBadRequest, Reason: err.Error()}
	}

	var pid world.PlayerID
	role := world.RolePlayer
	isNew := false
	if h.GMKey != "" {
		if s.cfg.GMKey == "" || subtle.ConstantTimeCompare([]byte(h.GMKey), []byte(s.cfg.GMKey)) != 1 {
			s.log.Warn("chiave GM non valida", "name", name)
			return &proto.Reject{Code: proto.CodeNotAllowed, Reason: "chiave GM non valida"}
		}
		pid, role = GMPlayerID, world.RoleGM
	} else if id, ok := s.names[name]; ok {
		pid = id
	} else {
		s.nextPlayer++
		pid = world.PlayerID(fmt.Sprintf("p%d", s.nextPlayer))
		isNew = true
	}
	if _, busy := s.byPlayer[pid]; busy {
		return &proto.Reject{Code: proto.CodeNameInUse, Reason: "nome già in uso in questa sessione"}
	}

	var spawned *world.Token
	if isNew {
		t, err := s.spawnToken(pid)
		if err != nil {
			s.nextPlayer--
			s.log.Error("impossibile piazzare il token", "name", name, "err", err)
			return &proto.Reject{Code: proto.CodeInternal, Reason: "nessuna casella libera per il token"}
		}
		s.names[name] = pid
		spawned = &t
	}
	s.w.AddPlayer(pid, role)

	c.player, c.role, c.name = pid, role, name
	s.conns[c] = struct{}{}
	s.byPlayer[pid] = c
	s.log.Info("giocatore entrato", "name", name, "player", pid, "role", role, "nuovo", isNew)

	var own []string
	for _, t := range s.w.TokensOf(pid) {
		own = append(own, string(t.ID))
	}
	s.send(c, proto.Welcome{
		PlayerID: string(pid),
		Role:     roleString(role),
		Tokens:   own,
		Snapshot: s.snapshot(),
	})
	if spawned != nil {
		s.broadcastToken(*spawned, c)
	}
	return nil
}

func (s *Server) spawnToken(pid world.PlayerID) (world.Token, error) {
	p, ok := s.w.FreeCellNear(s.cfg.Spawn)
	if !ok {
		return world.Token{}, errors.New("mappa piena")
	}
	t := world.Token{ID: world.TokenID("t-" + string(pid)), OwnerID: pid, Pos: p, Speed: s.cfg.TokenSpeed}
	if err := s.w.AddToken(t); err != nil {
		return world.Token{}, fmt.Errorf("spawn: %w", err)
	}
	return t, nil
}

func (s *Server) handleLeave(c *conn) {
	if _, ok := s.conns[c]; !ok {
		return
	}
	s.log.Info("giocatore uscito", "name", c.name, "player", c.player)
	s.drop(c)
}

func (s *Server) handleInbound(in inbound) {
	c := in.c
	if _, ok := s.conns[c]; !ok {
		return // connessione già chiusa
	}
	if in.err != nil {
		s.send(c, proto.Reject{Ref: in.seq, Code: proto.CodeBadRequest, Reason: "messaggio non valido"})
		return
	}
	switch m := in.msg.(type) {
	case proto.Intent:
		s.handleIntent(c, in.seq, m)
	case proto.SnapshotRequest:
		s.send(c, s.snapshot())
	case proto.Ping:
		s.send(c, proto.Pong{Nonce: m.Nonce})
	case proto.Pong:
		// keepalive: niente da fare
	default:
		s.send(c, proto.Reject{Ref: in.seq, Code: proto.CodeBadRequest,
			Reason: fmt.Sprintf("messaggio %s non atteso", in.msg.Type())})
	}
}

func (s *Server) handleIntent(c *conn, seq uint64, in proto.Intent) {
	mv := in.MoveToken
	if mv == nil {
		s.send(c, proto.Reject{Ref: seq, Code: proto.CodeBadRequest, Reason: "intent senza azione"})
		return
	}
	t, err := s.w.ApplyMove(c.player, world.TokenID(mv.TokenID), world.Pos{X: mv.To.X, Y: mv.To.Y})
	if err != nil {
		code, reason := rejectFor(err)
		s.log.Debug("movimento rifiutato", "player", c.player, "token", mv.TokenID, "err", err)
		s.send(c, proto.Reject{Ref: seq, Code: code, Reason: reason})
		return
	}
	s.broadcastToken(t, nil)
	s.send(c, proto.Ack{Ref: seq})
}

// broadcastToken invia l'aggiornamento di un token a tutte le connessioni
// tranne skip.
func (s *Server) broadcastToken(t world.Token, skip *conn) {
	msg := proto.EntityUpdate{Version: s.w.Version(), Token: tokenToProto(t)}
	for c := range s.conns {
		if c != skip {
			s.send(c, msg)
		}
	}
}

// send è l'unica via d'uscita dei messaggi verso i client: applica il filtro
// di visibilità e accoda il messaggio. Se la coda è piena il client è troppo
// lento e viene scollegato.
func (s *Server) send(c *conn, msg proto.Message) {
	msg, ok := s.viewFor(c, msg)
	if !ok {
		return
	}
	c.seq++
	b, err := proto.Encode(c.seq, msg)
	if err != nil {
		s.log.Error("codifica fallita", "type", msg.Type(), "err", err)
		return
	}
	select {
	case c.out <- b:
	default:
		s.log.Warn("coda di uscita piena, scollego", "name", c.name, "player", c.player)
		s.drop(c)
	}
}

// viewFor filtra un messaggio per chi lo riceve. Restituisce false se il
// messaggio non deve partire affatto.
func (s *Server) viewFor(c *conn, msg proto.Message) (proto.Message, bool) {
	switch m := msg.(type) {
	case proto.EntityUpdate:
		if !s.visible(c, m.Token) {
			return nil, false
		}
		return m, true
	case proto.Snapshot:
		return s.filterSnapshot(c, m), true
	case proto.Welcome:
		m.Snapshot = s.filterSnapshot(c, m.Snapshot)
		return m, true
	case proto.Ack, proto.Reject, proto.Pong, proto.Ping:
		return m, true // nessun dato di gioco
	default:
		// Un tipo nuovo deve essere aggiunto qui esplicitamente.
		s.log.Error("messaggio senza filtro di visibilità, scartato", "type", msg.Type())
		return nil, false
	}
}

func (s *Server) filterSnapshot(c *conn, snap proto.Snapshot) proto.Snapshot {
	out := snap
	out.Tokens = make([]proto.Token, 0, len(snap.Tokens))
	for _, t := range snap.Tokens {
		if s.visible(c, t) {
			out.Tokens = append(out.Tokens, t)
		}
	}
	return out
}

func (s *Server) visible(c *conn, t proto.Token) bool {
	return s.cfg.Visible(c.player, c.role, world.Token{
		ID:      world.TokenID(t.ID),
		OwnerID: world.PlayerID(t.OwnerID),
		Pos:     world.Pos{X: t.Pos.X, Y: t.Pos.Y},
		Speed:   t.Speed,
	})
}

// snapshot costruisce la vista completa (non filtrata) del mondo.
func (s *Server) snapshot() proto.Snapshot {
	w, h := s.w.Size()
	snap := proto.Snapshot{Version: s.w.Version(), Width: w, Height: h}
	var blocked []proto.Pos
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if s.w.Blocked(world.Pos{X: x, Y: y}) {
				blocked = append(blocked, proto.Pos{X: x, Y: y})
			}
		}
	}
	snap.Blocked = proto.AreaOf(blocked)
	for _, t := range s.w.Tokens() {
		snap.Tokens = append(snap.Tokens, tokenToProto(t))
	}
	return snap
}

func (s *Server) drop(c *conn) {
	delete(s.conns, c)
	if s.byPlayer[c.player] == c {
		delete(s.byPlayer, c.player)
	}
	c.cancel()
}

func (s *Server) closeAll() {
	for c := range s.conns {
		s.drop(c)
	}
}

func tokenToProto(t world.Token) proto.Token {
	return proto.Token{
		ID:      string(t.ID),
		OwnerID: string(t.OwnerID),
		Pos:     proto.Pos{X: t.Pos.X, Y: t.Pos.Y},
		Speed:   t.Speed,
	}
}

func roleString(r world.Role) string {
	if r == world.RoleGM {
		return proto.RoleGM
	}
	return proto.RolePlayer
}

var rejectCodes = []struct {
	err  error
	code string
}{
	{world.ErrNotOwner, proto.CodeNotAllowed},
	{world.ErrUnknownPlayer, proto.CodeNotAllowed},
	{world.ErrUnknownToken, proto.CodeUnknown},
	{world.ErrOutOfBounds, proto.CodeOutOfBounds},
	{world.ErrBlocked, proto.CodeBlocked},
	{world.ErrOccupied, proto.CodeOccupied},
	{world.ErrSamePosition, proto.CodeSamePos},
	{world.ErrUnreachable, proto.CodeUnreachable},
	{world.ErrTooFar, proto.CodeTooFar},
}

// rejectFor traduce un errore del mondo in codice e motivo per il client.
func rejectFor(err error) (string, string) {
	for _, rc := range rejectCodes {
		if errors.Is(err, rc.err) {
			return rc.code, rc.err.Error()
		}
	}
	return proto.CodeInternal, "errore interno"
}

func validName(n string) (string, error) {
	n = strings.TrimSpace(n)
	if n == "" {
		return "", errors.New("nome vuoto")
	}
	if !utf8.ValidString(n) || utf8.RuneCountInString(n) > MaxNameLen {
		return "", fmt.Errorf("nome non valido (massimo %d caratteri)", MaxNameLen)
	}
	for _, r := range n {
		if !unicode.IsPrint(r) {
			return "", errors.New("nome con caratteri non stampabili")
		}
	}
	return n, nil
}
