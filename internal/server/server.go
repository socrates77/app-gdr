package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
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

	"gdr/internal/fog"
	"gdr/internal/proto"
	"gdr/internal/world"
)

// Valori predefiniti della configurazione.
const (
	DefaultTokenSpeed   = 6
	DefaultTokenVision  = 12
	DefaultReadTimeout  = 30 * time.Second
	DefaultHelloTimeout = 10 * time.Second
	DefaultWriteTimeout = 5 * time.Second
	DefaultOutQueue     = 256
	MaxNameLen          = 32
	maxMessageBytes     = 64 << 10
)

// GMPlayerID è l'ID fisso del master.
const GMPlayerID world.PlayerID = "gm"

// Config configura il server.
type Config struct {
	World        *world.World
	GMKey        string    // chiave che dà il ruolo GM; vuota = nessun GM
	Spawn        world.Pos // dove compaiono i token dei nuovi giocatori
	TokenSpeed   int       // velocità dei nuovi token; 0 = DefaultTokenSpeed
	TokenVision  int       // raggio di visione dei nuovi token; 0 = DefaultTokenVision
	GroupVision  bool      // i giocatori condividono la vista
	Logger       *slog.Logger
	ReadTimeout  time.Duration // silenzio massimo dal client; 0 = predefinito
	HelloTimeout time.Duration
	WriteTimeout time.Duration
	OutQueue     int // messaggi in coda per connessione prima di scollegarla
	// RateLimit e RateBurst limitano i messaggi da ogni client (al secondo
	// e di fila); 0 = DefaultRateLimit e DefaultRateBurst. I messaggi
	// oltre il limite sono scartati con un Reject; se il client ne manda
	// più di RateBurst di fila oltre il limite viene scollegato.
	RateLimit int
	RateBurst int

	// AllowNameJoin permette ai giocatori di entrare col solo nome, senza
	// ticket: chiunque raggiunga l'host può prendere il posto di un altro.
	// Solo per lo sviluppo e le prove in LAN.
	AllowNameJoin bool
	TicketTTL     time.Duration    // durata dei ticket; 0 = DefaultTicketTTL
	SessionTTL    time.Duration    // durata dei token di sessione dall'ultimo ingresso; 0 = DefaultSessionTTL
	Now           func() time.Time // orologio; nil = time.Now (i test lo sostituiscono)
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
	tickets *tickets // immutabile: usabile da qualunque goroutine

	// Posseduti dalla goroutine di Run.
	w           *world.World
	fog         *fog.Fog
	conns       map[*conn]struct{}
	byPlayer    map[world.PlayerID]*conn
	idents      map[string]world.PlayerID // "discord:<id>" o "name:<nome>" → giocatore
	playerNames map[world.PlayerID]string
	usedTickets map[string]time.Time // nonce → scadenza del ticket
	sessions    map[[32]byte]session // hash del token → sessione
	sessionOf   map[world.PlayerID][32]byte
	nextPlayer  int
}

// session è un token di sessione valido, ricordato solo come hash.
type session struct {
	player  world.PlayerID
	expires time.Time
}

// conn è una connessione WebSocket accettata.
type conn struct {
	ctx    context.Context
	cancel context.CancelFunc
	out    chan []byte
	// replaced si chiude (una volta, dalla goroutine di Run) quando il
	// giocatore entra da un'altra connessione: writeLoop chiude il WebSocket
	// col motivo proto.CodeReplaced.
	replaced chan struct{}
	// limited si chiude (una volta, da readLoop) quando il client manda
	// troppi messaggi: writeLoop chiude il WebSocket col motivo
	// proto.CodeRateLimited.
	limited chan struct{}

	// Scritti dalla goroutine di Run prima che la connessione sia attiva.
	player world.PlayerID
	role   world.Role
	name   string

	// Usati solo dalla goroutine di Run.
	seq    uint64
	view   *view          // ciò che il client sa
	viewAs world.PlayerID // solo GM: giocatore di cui vede la vista ("" = tutto)
}

type joinReq struct {
	c     *conn
	hello proto.Hello
	reply chan *proto.Reject // nil = accettato
}

type inbound struct {
	c       *conn
	seq     uint64
	msg     proto.Message
	err     error // messaggio non decodificabile
	limited bool  // scartato perché oltre il limite di frequenza
}

// New crea un server; va avviato con Run.
func New(cfg Config) (*Server, error) {
	if cfg.World == nil {
		return nil, errors.New("server: World mancante")
	}
	if cfg.TokenSpeed == 0 {
		cfg.TokenSpeed = DefaultTokenSpeed
	}
	if cfg.TokenVision == 0 {
		cfg.TokenVision = DefaultTokenVision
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
	if cfg.RateLimit == 0 {
		cfg.RateLimit = DefaultRateLimit
	}
	if cfg.RateBurst == 0 {
		cfg.RateBurst = DefaultRateBurst
	}
	if cfg.TicketTTL == 0 {
		cfg.TicketTTL = DefaultTicketTTL
	}
	if cfg.SessionTTL == 0 {
		cfg.SessionTTL = DefaultSessionTTL
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	tk, err := newTickets(cfg.TicketTTL)
	if err != nil {
		return nil, fmt.Errorf("server: %w", err)
	}
	w, h := cfg.World.Size()
	fg := fog.New(w, h, fog.Options{GroupVision: cfg.GroupVision})
	if _, err := fg.Update(cfg.World); err != nil {
		return nil, fmt.Errorf("server: %w", err)
	}
	return &Server{
		fog:      fg,
		cfg:      cfg,
		log:      cfg.Logger,
		joinCh:   make(chan joinReq),
		leaveCh:  make(chan *conn),
		inCh:     make(chan inbound),
		done:     make(chan struct{}),
		w:        cfg.World,
		tickets:  tk,
		conns:    make(map[*conn]struct{}),
		byPlayer: make(map[world.PlayerID]*conn),

		idents:      make(map[string]world.PlayerID),
		playerNames: make(map[world.PlayerID]string),
		usedTickets: make(map[string]time.Time),
		sessions:    make(map[[32]byte]session),
		sessionOf:   make(map[world.PlayerID][32]byte),
	}, nil
}

// IssueTicket firma un ticket monouso per l'utente Discord userID (già
// verificato da Discord), valido Config.TicketTTL. name è il nome da
// mostrare sul token; viene ripulito e accorciato. Si può chiamare da
// qualunque goroutine. Il ticket è un segreto: non va scritto nei log.
func (s *Server) IssueTicket(userID, name string) (string, error) {
	t, err := s.tickets.issue(userID, name, s.cfg.Now())
	if err != nil {
		return "", fmt.Errorf("ticket: %w", err)
	}
	return t, nil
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

	c := &conn{ctx: ctx, cancel: cancel, out: make(chan []byte, s.cfg.OutQueue),
		replaced: make(chan struct{}), limited: make(chan struct{})}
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

// readLoop legge i messaggi del client e li passa alla goroutine di Run,
// applicando il limite di frequenza: un messaggio oltre il limite arriva a
// Run solo come "scartato" (per il Reject); oltre RateBurst scarti di fila
// la connessione si chiude e da lì in poi non passa più nulla.
func (s *Server) readLoop(c *conn, ws *websocket.Conn) {
	b := newBucket(s.cfg.RateLimit, s.cfg.RateBurst, time.Now())
	excess := 0 // messaggi scartati di fila
	kicked := false
	for {
		rctx, cancel := context.WithTimeout(c.ctx, s.cfg.ReadTimeout)
		typ, data, err := ws.Read(rctx)
		cancel()
		if err != nil {
			return
		}
		if kicked {
			continue // si aspetta che writeLoop chiuda il WebSocket
		}
		in := inbound{c: c}
		switch {
		case !b.allow(time.Now()):
			excess++
			if excess > s.cfg.RateBurst {
				kicked = true
				s.log.Warn("client scollegato: troppi messaggi", "name", c.name, "player", c.player)
				close(c.limited)
				continue
			}
			// Solo il seq, per il Reject: il messaggio non arriva a Run.
			in.limited = true
			if typ == websocket.MessageText {
				in.seq, _, _ = proto.Decode(data)
			}
		case typ != websocket.MessageText:
			excess = 0
			in.err = errors.New("messaggio binario")
		default:
			excess = 0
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
		case <-c.replaced:
			// Close manda il motivo al client e sblocca readLoop. Annullare
			// il contesto prima chiuderebbe la connessione senza motivo.
			ws.Close(websocket.StatusPolicyViolation, proto.CodeReplaced)
			c.cancel()
			return
		case <-c.limited:
			ws.Close(websocket.StatusPolicyViolation, proto.CodeRateLimited)
			c.cancel()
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
	now := s.cfg.Now()
	s.purgeCredentials(now)

	var (
		pid     world.PlayerID
		ident   string // identità per trovare o creare il giocatore
		name    string
		role    = world.RolePlayer
		claims  ticketClaims
		fresh   bool // rilasciare un nuovo token di sessione
		resumed bool // rientro con token di sessione
	)
	switch {
	case h.GMKey != "":
		n, err := validName(h.Name)
		if err != nil {
			return &proto.Reject{Code: proto.CodeBadRequest, Reason: err.Error()}
		}
		if s.cfg.GMKey == "" || subtle.ConstantTimeCompare([]byte(h.GMKey), []byte(s.cfg.GMKey)) != 1 {
			s.log.Warn("chiave GM non valida", "name", n)
			return &proto.Reject{Code: proto.CodeNotAllowed, Reason: "chiave GM non valida"}
		}
		pid, role, name = GMPlayerID, world.RoleGM, n
	case h.Ticket != "":
		cl, err := s.tickets.verify(h.Ticket, now)
		if err == nil {
			if _, used := s.usedTickets[cl.Nonce]; used {
				err = errTicketUsed
			}
		}
		if err != nil {
			s.log.Warn("ticket rifiutato", "motivo", err)
			return &proto.Reject{Code: proto.CodeBadTicket,
				Reason: "invito non valido, scaduto o già usato: chiedine uno nuovo"}
		}
		claims, ident, name, fresh = cl, "discord:"+cl.UserID, cl.Name, true
	case h.Session != "":
		hash := sha256.Sum256([]byte(h.Session))
		se, ok := s.sessions[hash]
		if !ok || !now.Before(se.expires) {
			s.log.Warn("token di sessione rifiutato")
			return &proto.Reject{Code: proto.CodeBadSession,
				Reason: "sessione scaduta o non valida: rientra con un nuovo invito"}
		}
		pid, name, resumed = se.player, s.playerNames[se.player], true
	default:
		if !s.cfg.AllowNameJoin {
			return &proto.Reject{Code: proto.CodeNotAllowed,
				Reason: "per entrare serve un invito dell'host"}
		}
		n, err := validName(h.Name)
		if err != nil {
			return &proto.Reject{Code: proto.CodeBadRequest, Reason: err.Error()}
		}
		ident, name = "name:"+n, n
	}

	isNew := false
	if pid == "" {
		if id, ok := s.idents[ident]; ok {
			pid = id
		} else {
			s.nextPlayer++
			pid = world.PlayerID(fmt.Sprintf("p%d", s.nextPlayer))
			isNew = true
		}
	}
	if old, busy := s.byPlayer[pid]; busy {
		// Con un ticket o un token di sessione chi entra è davvero quel
		// giocatore (o la sua nuova finestra): subentra alla connessione
		// vecchia, che si chiude con il motivo "replaced". Col solo nome no:
		// chiunque potrebbe scalzare un altro.
		if h.Ticket == "" && h.Session == "" {
			return &proto.Reject{Code: proto.CodeNameInUse, Reason: "giocatore già collegato in questa sessione"}
		}
		s.log.Info("subentro a una connessione attiva", "name", old.name, "player", pid)
		s.detach(old)
		close(old.replaced)
	}

	if isNew {
		if _, err := s.spawnToken(pid, name); err != nil {
			s.nextPlayer--
			s.log.Error("impossibile piazzare il token", "name", name, "err", err)
			return &proto.Reject{Code: proto.CodeInternal, Reason: "nessuna casella libera per il token"}
		}
		s.idents[ident] = pid
	}
	if h.Ticket != "" {
		// Usato solo ora: un rifiuto temporaneo (già collegato) lascia
		// valido il ticket per il nuovo tentativo.
		s.usedTickets[claims.Nonce] = time.Unix(claims.Expires, 0)
	}
	s.playerNames[pid] = name

	var token string
	switch {
	case fresh:
		t, err := s.newSession(pid, now)
		if err != nil {
			s.log.Error("token di sessione", "err", err)
			return &proto.Reject{Code: proto.CodeInternal, Reason: "errore interno"}
		}
		token = t
	case resumed:
		// Il token resta lo stesso (il client lo conserva): si allunga solo
		// la scadenza. Cambiarlo qui renderebbe inutilizzabile il vecchio
		// se il Welcome andasse perso.
		hash := s.sessionOf[pid]
		s.sessions[hash] = session{player: pid, expires: now.Add(s.cfg.SessionTTL)}
	}

	s.w.AddPlayer(pid, role)
	// Gli altri vedono il nuovo token (se è in vista); la nebbia del nuovo
	// giocatore è pronta per il Welcome.
	s.sync()

	c.player, c.role, c.name = pid, role, name
	c.view = s.emptyView()
	s.conns[c] = struct{}{}
	s.byPlayer[pid] = c
	s.log.Info("giocatore entrato", "name", name, "player", pid, "role", role, "nuovo", isNew)

	var own []string
	for _, t := range s.w.TokensOf(pid) {
		own = append(own, string(t.ID))
	}
	s.send(c, proto.Welcome{
		PlayerID:     string(pid),
		Name:         name,
		Role:         roleString(role),
		Tokens:       own,
		SessionToken: token,
		Snapshot:     s.snapshotFor(c),
	})
	return nil
}

// newSession rilascia un token di sessione per pid e revoca il precedente.
func (s *Server) newSession(pid world.PlayerID, now time.Time) (string, error) {
	tok, hash, err := newSecret()
	if err != nil {
		return "", err
	}
	if old, ok := s.sessionOf[pid]; ok {
		delete(s.sessions, old)
	}
	s.sessions[hash] = session{player: pid, expires: now.Add(s.cfg.SessionTTL)}
	s.sessionOf[pid] = hash
	return tok, nil
}

// purgeCredentials dimentica i ticket usati ormai scaduti (non sarebbero
// comunque accettati) e i token di sessione scaduti.
func (s *Server) purgeCredentials(now time.Time) {
	for n, exp := range s.usedTickets {
		if !now.Before(exp) {
			delete(s.usedTickets, n)
		}
	}
	for h, se := range s.sessions {
		if !now.Before(se.expires) {
			delete(s.sessions, h)
			if s.sessionOf[se.player] == h {
				delete(s.sessionOf, se.player)
			}
		}
	}
}

func (s *Server) emptyView() *view {
	w, h := s.w.Size()
	return &view{
		visible:  fog.NewBitset(w, h),
		explored: fog.NewBitset(w, h),
		edges:    make(map[world.EdgeID]world.Edge),
		tokens:   make(map[world.TokenID]proto.Token),
	}
}

func (s *Server) spawnToken(pid world.PlayerID, name string) (world.Token, error) {
	p, ok := s.w.FreeCellNear(s.cfg.Spawn)
	if !ok {
		return world.Token{}, errors.New("mappa piena")
	}
	t := world.Token{ID: world.TokenID("t-" + string(pid)), OwnerID: pid, Pos: p,
		Speed: s.cfg.TokenSpeed, Vision: s.cfg.TokenVision, Name: name}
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
	if in.limited {
		s.send(c, proto.Reject{Ref: in.seq, Code: proto.CodeRateLimited, Reason: "troppi messaggi: rallenta"})
		return
	}
	if in.err != nil {
		s.send(c, proto.Reject{Ref: in.seq, Code: proto.CodeBadRequest, Reason: "messaggio non valido"})
		return
	}
	switch m := in.msg.(type) {
	case proto.Intent:
		s.handleIntent(c, in.seq, m)
	case proto.SnapshotRequest:
		s.send(c, s.snapshotFor(c))
	case proto.Ping:
		s.send(c, proto.Pong{Nonce: m.Nonce})
	case proto.Pong:
		// keepalive: niente da fare
	default:
		s.send(c, proto.Reject{Ref: in.seq, Code: proto.CodeBadRequest,
			Reason: fmt.Sprintf("messaggio %s non atteso", in.msg.Type())})
	}
}

// send è l'unica via d'uscita dei messaggi verso i client: applica il filtro
// di visibilità e accoda il messaggio. Se la coda è piena il client è troppo
// lento e viene scollegato.
func (s *Server) send(c *conn, msg proto.Message) {
	if _, ok := s.conns[c]; !ok {
		return // già scollegata (es. coda piena durante un sync)
	}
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
// messaggio non deve partire affatto. I messaggi di stato sono già costruiti
// dalla vista del destinatario (sync, snapshotFor); qui checkLeak li
// verifica ancora contro la nebbia, come seconda difesa.
func (s *Server) viewFor(c *conn, msg proto.Message) (proto.Message, bool) {
	switch msg.(type) {
	case proto.Welcome, proto.Snapshot, proto.EntityEnter, proto.EntityUpdate,
		proto.EntityLeave, proto.VisionDelta, proto.RevealChunks:
		if err := s.checkLeak(c, msg); err != nil {
			s.log.Error("messaggio scartato dal filtro di visibilità",
				"type", msg.Type(), "player", c.player, "err", err)
			return nil, false
		}
		return msg, true
	case proto.Ack, proto.Reject, proto.Pong, proto.Ping:
		return msg, true // nessun dato di gioco
	default:
		// Un tipo nuovo deve essere aggiunto qui esplicitamente.
		s.log.Error("messaggio senza filtro di visibilità, scartato", "type", msg.Type())
		return nil, false
	}
}

func (s *Server) drop(c *conn) {
	s.detach(c)
	c.cancel()
}

// detach toglie c dalle connessioni attive: non riceve più messaggi.
func (s *Server) detach(c *conn) {
	delete(s.conns, c)
	if s.byPlayer[c.player] == c {
		delete(s.byPlayer, c.player)
	}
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
		Vision:  t.Vision,
		Hidden:  t.Hidden,
		Name:    t.Name,
	}
}

func roleString(r world.Role) string {
	if r == world.RoleGM {
		return proto.RoleGM
	}
	return proto.RolePlayer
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
