package client

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"gdr/internal/netutil"
	"gdr/internal/proto"
)

// Valori predefiniti della configurazione.
const (
	DefaultPingInterval = 5 * time.Second
	DefaultDialTimeout  = 5 * time.Second
	DefaultWriteTimeout = 5 * time.Second
	DefaultBackoffMin   = 250 * time.Millisecond
	DefaultBackoffMax   = 5 * time.Second
	eventBuffer         = 64
	cmdBuffer           = 64
	maxMessageBytes     = 4 << 20 // gli snapshot possono essere grandi
)

// CodeNotConnected è il codice degli eventi di rifiuto locali, quando un
// intent non può partire perché il client non è connesso.
const CodeNotConnected = "not_connected"

// ErrRejected indica che l'host ha rifiutato l'ingresso in modo definitivo.
var ErrRejected = errors.New("ingresso rifiutato dall'host")

// ErrReplaced indica che lo stesso giocatore è entrato da un'altra finestra
// (o un altro computer): questa connessione è stata chiusa dall'host.
var ErrReplaced = errors.New("sei entrato nella partita da un'altra finestra")

// Config configura il client.
type Config struct {
	URL          string       // es. wss://192.168.1.10:7777/ws (vedi URLFromAddr)
	URLs         []string     // in alternativa a URL: indirizzi dello stesso host, provati in parallelo
	Fingerprint  string       // impronta del certificato dell'host; obbligatoria con wss://
	Ticket       string       // invito dell'host; in alternativa a Name
	Name         string       // UI del master (con GMKey) o host che ammette l'ingresso col nome
	GMKey        string       // solo per la UI del master
	HTTPClient   *http.Client // nil = client HTTP standard; i test lo usano per la rete in memoria
	Logger       *slog.Logger
	PingInterval time.Duration
	ReadTimeout  time.Duration // 0 = 3 × PingInterval
	DialTimeout  time.Duration
	WriteTimeout time.Duration
	BackoffMin   time.Duration
	BackoffMax   time.Duration
}

// EventKind è il tipo di un evento per la UI.
type EventKind int

const (
	EventConnected    EventKind = iota // Welcome ricevuto
	EventDisconnected                  // connessione persa, si riprova
	EventAck                           // intent accettato
	EventReject                        // intent rifiutato
)

// Event è una notifica per la UI. Le notifiche si perdono se la UI non le
// legge: lo stato vero è sempre in State.
type Event struct {
	Kind    EventKind
	Ref     uint64 // seq dell'intent a cui si riferisce
	TokenID string // token dell'intent, se noto
	Code    string
	Reason  string
	Err     error // causa della disconnessione
}

// Client è la connessione di un giocatore all'host. Lo stato locale lo
// modifica solo la goroutine di Run; la UI legge copie immutabili con State.
type Client struct {
	cfg    Config
	log    *slog.Logger
	cmds   chan command
	events chan Event
	state  atomic.Pointer[State]

	// Usato solo dalla goroutine di Run: token di sessione dell'ultimo
	// Welcome, per rientrare senza riusare il ticket (che è monouso).
	sessionToken string
}

type command struct {
	intent  proto.Intent
	tokenID string // per gli eventi, se l'intent riguarda un token
}

// URLFromAddr trasforma "host:porta" nell'URL WebSocket su TLS del server.
func URLFromAddr(addr string) (string, error) {
	if strings.Contains(addr, "://") {
		return "", fmt.Errorf("indirizzo %q: atteso host:porta", addr)
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return "", fmt.Errorf("indirizzo %q: %w", addr, err)
	}
	return "wss://" + addr + "/ws", nil
}

// New crea un client; la connessione parte con Run.
//
// Con un URL wss:// il client accetta solo il certificato con l'impronta
// cfg.Fingerprint (pinning). Gli URL ws:// in chiaro restano per i test dei
// package server e client.
func New(cfg Config) (*Client, error) {
	if cfg.URL != "" {
		cfg.URLs = append([]string{cfg.URL}, cfg.URLs...)
		cfg.URL = ""
	}
	if len(cfg.URLs) == 0 {
		return nil, errors.New("client: URL mancante")
	}
	scheme := ""
	for _, raw := range cfg.URLs {
		u, err := url.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("client: URL: %w", err)
		}
		if scheme != "" && u.Scheme != scheme {
			return nil, errors.New("client: URL con schemi diversi")
		}
		scheme = u.Scheme
	}
	switch scheme {
	case "wss":
		if cfg.Fingerprint == "" {
			return nil, errors.New("client: manca l'impronta del certificato dell'host")
		}
		hc, err := pinnedHTTPClient(cfg.HTTPClient, cfg.Fingerprint)
		if err != nil {
			return nil, fmt.Errorf("client: %w", err)
		}
		cfg.HTTPClient = hc
	case "ws":
		if cfg.Fingerprint != "" {
			return nil, errors.New("client: impronta indicata ma URL senza TLS")
		}
	default:
		return nil, fmt.Errorf("client: schema %q non supportato", scheme)
	}
	hasName := strings.TrimSpace(cfg.Name) != ""
	switch {
	case hasName == (cfg.Ticket != ""):
		return nil, errors.New("client: serve un ticket oppure un nome")
	case cfg.GMKey != "" && !hasName:
		return nil, errors.New("client: la chiave GM va con un nome")
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.PingInterval == 0 {
		cfg.PingInterval = DefaultPingInterval
	}
	if cfg.ReadTimeout == 0 {
		cfg.ReadTimeout = 3 * cfg.PingInterval
	}
	if cfg.DialTimeout == 0 {
		cfg.DialTimeout = DefaultDialTimeout
	}
	if cfg.WriteTimeout == 0 {
		cfg.WriteTimeout = DefaultWriteTimeout
	}
	if cfg.BackoffMin == 0 {
		cfg.BackoffMin = DefaultBackoffMin
	}
	if cfg.BackoffMax == 0 {
		cfg.BackoffMax = DefaultBackoffMax
	}
	c := &Client{
		cfg:    cfg,
		log:    cfg.Logger,
		cmds:   make(chan command, cmdBuffer),
		events: make(chan Event, eventBuffer),
	}
	c.state.Store(&State{})
	return c, nil
}

// State restituisce l'ultimo stato locale. Non va modificato.
func (c *Client) State() *State { return c.state.Load() }

// Events restituisce il canale delle notifiche per la UI.
func (c *Client) Events() <-chan Event { return c.events }

// Le azioni non bloccano: l'esito arriva come evento (Ack o Reject) e, se
// accettato, nello stato.

// Move propone lo spostamento di un token.
func (c *Client) Move(tokenID string, to proto.Pos) {
	c.do(command{intent: proto.Intent{MoveToken: &proto.MoveToken{TokenID: tokenID, To: to}}, tokenID: tokenID})
}

// OpenDoor chiede di aprire una porta.
func (c *Client) OpenDoor(e proto.EdgeRef) {
	c.do(command{intent: proto.Intent{OpenDoor: &proto.DoorAction{Edge: e}}})
}

// CloseDoor chiede di chiudere una porta (al GM toglie anche la chiave).
func (c *Client) CloseDoor(e proto.EdgeRef) {
	c.do(command{intent: proto.Intent{CloseDoor: &proto.DoorAction{Edge: e}}})
}

// LockDoor chiede di chiudere a chiave una porta (GM).
func (c *Client) LockDoor(e proto.EdgeRef) {
	c.do(command{intent: proto.Intent{LockDoor: &proto.DoorAction{Edge: e}}})
}

// Reveal rivela le caselle a tutti i giocatori, o le richiude (GM).
func (c *Client) Reveal(cells []proto.Pos, hide bool) {
	c.do(command{intent: proto.Intent{RevealCells: &proto.RevealCells{Cells: proto.AreaOf(cells), Hide: hide}}})
}

// CreateNPC crea un PNG nella casella data (GM); velocità e visione 0 =
// valori predefiniti dell'host.
func (c *Client) CreateNPC(p proto.Pos, vision int, hidden bool) {
	c.do(command{intent: proto.Intent{CreateToken: &proto.CreateToken{Pos: p, Vision: vision, Hidden: hidden}}})
}

// SetHidden nasconde o mostra un token ai giocatori (GM).
func (c *Client) SetHidden(tokenID string, hidden bool) {
	c.do(command{intent: proto.Intent{SetHidden: &proto.SetHidden{TokenID: tokenID, Hidden: hidden}}, tokenID: tokenID})
}

// ViewAs mostra la mappa come la vede un giocatore; "" torna alla vista
// completa (GM).
func (c *Client) ViewAs(playerID string) {
	c.do(command{intent: proto.Intent{ViewAs: &proto.ViewAs{PlayerID: playerID}}})
}

func (c *Client) do(cmd command) {
	select {
	case c.cmds <- cmd:
	default:
		c.emit(Event{Kind: EventReject, TokenID: cmd.tokenID, Code: CodeNotConnected, Reason: "troppe richieste in coda"})
	}
}

// Run tiene viva la connessione finché ctx non viene annullato, ricollegandosi
// con backoff. Restituisce un errore che avvolge ErrRejected se l'host
// rifiuta l'ingresso in modo definitivo (chiave GM, versione, nome non
// valido, invito usato), ErrReplaced se il giocatore è entrato da un'altra
// finestra, oppure netutil.ErrPinMismatch se il certificato dell'host non ha
// l'impronta attesa: in questi casi riprovare non serve.
func (c *Client) Run(ctx context.Context) error {
	backoff := c.cfg.BackoffMin
	for {
		welcomed, err := c.session(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, ErrRejected) || errors.Is(err, ErrReplaced) || errors.Is(err, netutil.ErrPinMismatch) {
			return err
		}
		if welcomed {
			backoff = c.cfg.BackoffMin
		}
		c.log.Info("connessione persa, riprovo", "err", err, "attesa", backoff)
		c.setDisconnected(err)

		// Gli intent proposti mentre si è scollegati non partono.
		c.drainCommands()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, c.cfg.BackoffMax)
	}
}

// pinnedHTTPClient copia base (o il client standard) sostituendo la
// configurazione TLS con quella che verifica l'impronta fp.
func pinnedHTTPClient(base *http.Client, fp string) (*http.Client, error) {
	tlsCfg, err := netutil.PinnedClientConfig(fp)
	if err != nil {
		return nil, err
	}
	var tr *http.Transport
	switch {
	case base == nil || base.Transport == nil:
		tr = http.DefaultTransport.(*http.Transport).Clone()
	default:
		t, ok := base.Transport.(*http.Transport)
		if !ok {
			return nil, errors.New("pinning: il client HTTP deve usare un *http.Transport")
		}
		tr = t.Clone()
	}
	tr.TLSClientConfig = tlsCfg
	tr.Proxy = nil // la connessione va diretta all'host
	hc := &http.Client{Transport: tr}
	if base != nil {
		hc.Timeout = base.Timeout
	}
	return hc, nil
}

type incoming struct {
	seq uint64
	msg proto.Message
}

// session gestisce una singola connessione. welcomed dice se si è arrivati
// al Welcome (per azzerare il backoff).
func (c *Client) session(ctx context.Context) (welcomed bool, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	ws, err := c.dial(ctx)
	if err != nil {
		return false, fmt.Errorf("dial: %w", err)
	}
	defer ws.CloseNow()
	ws.SetReadLimit(maxMessageBytes)

	var seq uint64
	write := func(msg proto.Message) (uint64, error) {
		seq++
		b, err := proto.Encode(seq, msg)
		if err != nil {
			return 0, err
		}
		wctx, wcancel := context.WithTimeout(ctx, c.cfg.WriteTimeout)
		defer wcancel()
		if err := ws.Write(wctx, websocket.MessageText, b); err != nil {
			return 0, fmt.Errorf("write %s: %w", msg.Type(), err)
		}
		return seq, nil
	}

	if _, err := write(c.hello()); err != nil {
		return false, err
	}
	wel, err := c.readWelcome(ctx, ws)
	if err != nil {
		return false, err
	}
	if wel.SessionToken != "" {
		c.sessionToken = wel.SessionToken
	}
	st := fromWelcome(wel)
	c.state.Store(st)
	c.log.Info("connesso", "player", st.PlayerID, "role", st.Role, "version", st.Version)
	c.emit(Event{Kind: EventConnected})

	in := make(chan incoming)
	readErr := make(chan error, 1)
	go func() {
		readErr <- c.readLoop(ctx, ws, in)
	}()

	ping := time.NewTicker(c.cfg.PingInterval)
	defer ping.Stop()
	pending := make(map[uint64]string) // seq dell'intent → token
	awaitingSnapshot := false

	for {
		select {
		case <-ctx.Done():
			ws.Close(websocket.StatusNormalClosure, "")
			return true, ctx.Err()
		case err := <-readErr:
			return true, replacedErr(err)
		case <-ping.C:
			if _, err := write(proto.Ping{Nonce: time.Now().UnixNano()}); err != nil {
				return true, err
			}
		case cmd := <-c.cmds:
			s, err := write(cmd.intent)
			if err != nil {
				return true, err
			}
			pending[s] = cmd.tokenID
		case m := <-in:
			switch msg := m.msg.(type) {
			case proto.EntityUpdate, proto.EntityEnter, proto.EntityLeave,
				proto.VisionDelta, proto.RevealChunks:
				cur := c.State()
				v := versionOf(msg)
				switch {
				case awaitingSnapshot || v <= cur.Version:
					// Già incluso nello snapshot in arrivo, oppure vecchio.
				case v != cur.Version+1:
					c.log.Info("aggiornamento perso, chiedo uno snapshot",
						"locale", cur.Version, "ricevuto", v)
					if _, err := write(proto.SnapshotRequest{}); err != nil {
						return true, err
					}
					awaitingSnapshot = true
				default:
					c.state.Store(cur.apply(msg))
				}
			case proto.Snapshot:
				awaitingSnapshot = false
				c.state.Store(fromSnapshot(msg, c.State()))
			case proto.Ack:
				tok := pending[msg.Ref]
				delete(pending, msg.Ref)
				c.emit(Event{Kind: EventAck, Ref: msg.Ref, TokenID: tok})
			case proto.Reject:
				tok := pending[msg.Ref]
				delete(pending, msg.Ref)
				c.emit(Event{Kind: EventReject, Ref: msg.Ref, TokenID: tok, Code: msg.Code, Reason: msg.Reason})
			case proto.Ping:
				if _, err := write(proto.Pong{Nonce: msg.Nonce}); err != nil {
					return true, err
				}
			case proto.Pong:
				if msg.Nonce > 0 {
					n := *c.State()
					n.RTT = time.Since(time.Unix(0, msg.Nonce))
					c.state.Store(&n)
				}
			default:
				c.log.Debug("messaggio ignorato", "type", m.msg.Type())
			}
		}
	}
}

// replacedErr trasforma la chiusura "replaced" dell'host in ErrReplaced.
func replacedErr(err error) error {
	var ce websocket.CloseError
	if errors.As(err, &ce) && ce.Reason == proto.CodeReplaced {
		return fmt.Errorf("%w: %w", ErrReplaced, err)
	}
	return err
}

// dial prova tutti gli URL in parallelo e tiene la prima connessione
// riuscita; le altre vengono annullate o chiuse. Il pinning garantisce che
// qualunque indirizzo risponda sia l'host giusto. Restituisce
// netutil.ErrPinMismatch solo se tutti gli indirizzi hanno presentato un
// certificato sbagliato: uno solo potrebbe essere un'altra macchina sulla
// stessa rete.
func (c *Client) dial(ctx context.Context) (*websocket.Conn, error) {
	dctx, cancel := context.WithTimeout(ctx, c.cfg.DialTimeout)
	defer cancel()
	type result struct {
		ws  *websocket.Conn
		url string
		err error
	}
	results := make(chan result, len(c.cfg.URLs))
	for _, u := range c.cfg.URLs {
		go func() {
			ws, _, err := websocket.Dial(dctx, u, &websocket.DialOptions{HTTPClient: c.cfg.HTTPClient})
			results <- result{ws, u, err}
		}()
	}
	var (
		win  *websocket.Conn
		errs []error
		pin  int
	)
	for range c.cfg.URLs {
		r := <-results
		switch {
		case r.err == nil && win == nil:
			win = r.ws
			c.log.Debug("collegato", "url", r.url)
			cancel() // gli altri tentativi non servono più
		case r.err == nil:
			r.ws.CloseNow()
		default:
			if errors.Is(r.err, netutil.ErrPinMismatch) {
				pin++
			}
			errs = append(errs, fmt.Errorf("%s: %w", r.url, r.err))
		}
	}
	switch {
	case win != nil:
		return win, nil
	case pin == len(c.cfg.URLs):
		return nil, errors.Join(errs...)
	}
	// Qualche indirizzo ha risposto con un altro certificato ma non tutti:
	// l'errore non deve risultare definitivo.
	msgs := make([]string, len(errs))
	for i, e := range errs {
		msgs[i] = e.Error()
	}
	return nil, errors.New(strings.Join(msgs, "; "))
}

// hello sceglie la credenziale: il token di sessione se c'è, altrimenti il
// ticket, altrimenti il nome.
func (c *Client) hello() proto.Hello {
	h := proto.Hello{Proto: proto.Version}
	switch {
	case c.sessionToken != "":
		h.Session = c.sessionToken
	case c.cfg.Ticket != "":
		h.Ticket = c.cfg.Ticket
	default:
		h.Name, h.GMKey = c.cfg.Name, c.cfg.GMKey
	}
	return h
}

func (c *Client) readWelcome(ctx context.Context, ws *websocket.Conn) (proto.Welcome, error) {
	rctx, cancel := context.WithTimeout(ctx, c.cfg.ReadTimeout)
	defer cancel()
	_, data, err := ws.Read(rctx)
	if err != nil {
		return proto.Welcome{}, fmt.Errorf("attesa welcome: %w", err)
	}
	_, msg, err := proto.Decode(data)
	if err != nil {
		return proto.Welcome{}, fmt.Errorf("attesa welcome: %w", err)
	}
	switch m := msg.(type) {
	case proto.Welcome:
		return m, nil
	case proto.Reject:
		err := fmt.Errorf("%s (%s)", m.Reason, m.Code)
		if m.Code == proto.CodeNameInUse || m.Code == proto.CodeInternal {
			return proto.Welcome{}, err // può risolversi: si riprova
		}
		return proto.Welcome{}, fmt.Errorf("%w: %w", ErrRejected, err)
	default:
		return proto.Welcome{}, fmt.Errorf("atteso welcome, ricevuto %s", msg.Type())
	}
}

func (c *Client) readLoop(ctx context.Context, ws *websocket.Conn, out chan<- incoming) error {
	for {
		rctx, cancel := context.WithTimeout(ctx, c.cfg.ReadTimeout)
		_, data, err := ws.Read(rctx)
		cancel()
		if err != nil {
			return fmt.Errorf("read: %w", err)
		}
		seq, msg, err := proto.Decode(data)
		if err != nil {
			c.log.Warn("messaggio dall'host non valido", "err", err)
			continue
		}
		select {
		case out <- incoming{seq: seq, msg: msg}:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (c *Client) setDisconnected(err error) {
	cur := c.State()
	if cur.Connected {
		n := *cur
		n.Connected = false
		c.state.Store(&n)
	}
	c.emit(Event{Kind: EventDisconnected, Err: err})
}

func (c *Client) drainCommands() {
	for {
		select {
		case cmd := <-c.cmds:
			c.emit(Event{Kind: EventReject, TokenID: cmd.tokenID, Code: CodeNotConnected, Reason: "non connesso all'host"})
		default:
			return
		}
	}
}

func (c *Client) emit(e Event) {
	select {
	case c.events <- e:
	default: // la UI non sta leggendo: l'evento si perde
	}
}
