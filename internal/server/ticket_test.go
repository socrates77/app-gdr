package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"gdr/internal/proto"
)

var t0 = time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC)

func newTestTickets(t *testing.T) *tickets {
	t.Helper()
	tk, err := newTickets(DefaultTicketTTL)
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

func TestTicketRoundTrip(t *testing.T) {
	tk := newTestTickets(t)
	tok, err := tk.issue("123456789012345678", "  Alice  ", t0)
	if err != nil {
		t.Fatal(err)
	}
	c, err := tk.verify(tok, t0.Add(DefaultTicketTTL-time.Second))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if c.UserID != "123456789012345678" || c.Name != "Alice" || c.Session != tk.session {
		t.Fatalf("claims = %+v", c)
	}
	other, _ := tk.issue("123456789012345678", "Alice", t0)
	if c2, _ := tk.verify(other, t0); c2.Nonce == c.Nonce {
		t.Fatal("due ticket con lo stesso nonce")
	}
}

func TestTicketRejected(t *testing.T) {
	tk := newTestTickets(t)
	good, err := tk.issue("42", "Alice", t0)
	if err != nil {
		t.Fatal(err)
	}
	p64, s64, _ := strings.Cut(good, ".")
	enc := base64.RawURLEncoding

	// Contenuto alterato (altro utente) con la firma originale.
	payload, _ := enc.DecodeString(p64)
	forged := enc.EncodeToString(bytes.Replace(payload, []byte(`"uid":"42"`), []byte(`"uid":"43"`), 1)) + "." + s64
	// Firma alterata.
	sig, _ := enc.DecodeString(s64)
	sig[0] ^= 1
	badSig := p64 + "." + enc.EncodeToString(sig)
	// Ticket di un'altra sessione (altra chiave).
	otherSession, _ := newTestTickets(t).issue("42", "Alice", t0)

	tests := []struct {
		name   string
		ticket string
		now    time.Time
		want   error
	}{
		{"scaduto", good, t0.Add(DefaultTicketTTL), errTicketExpired},
		{"contenuto alterato", forged, t0, errTicketSignature},
		{"firma alterata", badSig, t0, errTicketSignature},
		{"altra sessione", otherSession, t0, errTicketSignature},
		{"senza punto", p64, t0, errTicketMalformed},
		{"vuoto", "", t0, errTicketMalformed},
		{"base64 non valido", "!!!." + s64, t0, errTicketMalformed},
		{"firma corta", p64 + "." + s64[:10], t0, errTicketMalformed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tk.verify(tt.ticket, tt.now); !errors.Is(err, tt.want) {
				t.Fatalf("verify = %v, atteso %v", err, tt.want)
			}
		})
	}
}

// Stessa chiave ma ID di sessione diverso: il ticket non vale.
func TestTicketSessionBound(t *testing.T) {
	tk := newTestTickets(t)
	tok, _ := tk.issue("42", "Alice", t0)
	moved := *tk
	moved.session = "altra"
	if _, err := moved.verify(tok, t0); !errors.Is(err, errTicketSession) {
		t.Fatalf("verify = %v, atteso errTicketSession", err)
	}
}

func TestTicketUserID(t *testing.T) {
	tk := newTestTickets(t)
	for _, id := range []string{"", "con spazio", "àccento", strings.Repeat("1", MaxUserIDLen+1), "a\x00b"} {
		if _, err := tk.issue(id, "Alice", t0); err == nil {
			t.Errorf("issue(%q) accettato", id)
		}
	}
}

func TestDisplayName(t *testing.T) {
	tests := []struct{ in, want string }{
		{"Alice", "Alice"},
		{"  Bob  ", "Bob"},
		{"", defaultTicketName},
		{"\x00\x01", defaultTicketName},
		{"Al\nice", "Alice"},
		{strings.Repeat("é", 40), strings.Repeat("é", MaxNameLen)},
	}
	for _, tt := range tests {
		if got := displayName(tt.in); got != tt.want {
			t.Errorf("displayName(%q) = %q, atteso %q", tt.in, got, tt.want)
		}
		if _, err := validName(displayName(tt.in)); err != nil {
			t.Errorf("displayName(%q) non è un nome valido: %v", tt.in, err)
		}
	}
}

// --- ingresso con ticket e token di sessione sul server vero ---

// syncBuffer è un io.Writer sicuro tra goroutine, per leggere i log.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// ticketServer avvia un server che ammette solo ticket, con un orologio
// controllato dal test e i log in un buffer.
func ticketServer(t *testing.T) (*Server, string, *atomic.Int64, *syncBuffer) {
	t.Helper()
	var clock atomic.Int64
	clock.Store(t0.Unix())
	logs := &syncBuffer{}
	srv, url := startServerSrv(t, func(c *Config) {
		c.AllowNameJoin = false
		c.Now = func() time.Time { return time.Unix(clock.Load(), 0) }
		c.Logger = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	return srv, url, &clock, logs
}

func hello(t *testing.T, url string, h proto.Hello) (*testClient, proto.Message) {
	t.Helper()
	c := dial(t, url)
	h.Proto = proto.Version
	c.send(h)
	msg, err := c.recv()
	if err != nil {
		t.Fatalf("recv: %v", err)
	}
	return c, msg
}

func wantReject(t *testing.T, msg proto.Message, code string) {
	t.Helper()
	r, ok := msg.(proto.Reject)
	if !ok || r.Code != code {
		t.Fatalf("ricevuto %#v, atteso rifiuto %s", msg, code)
	}
}

func TestTicketJoin(t *testing.T) {
	srv, url, clock, logs := ticketServer(t)
	ticket, err := srv.IssueTicket("1001", "Alice")
	if err != nil {
		t.Fatal(err)
	}

	alice, msg := hello(t, url, proto.Hello{Ticket: ticket})
	wel, ok := msg.(proto.Welcome)
	if !ok {
		t.Fatalf("ricevuto %#v, atteso welcome", msg)
	}
	if wel.Name != "Alice" || wel.Role != proto.RolePlayer || wel.SessionToken == "" || len(wel.Tokens) != 1 {
		t.Fatalf("welcome = %+v", wel)
	}
	if tk, ok := findToken(wel.Snapshot.Tokens, wel.Tokens[0]); !ok || tk.Name != "Alice" {
		t.Fatalf("token del giocatore senza nome: %+v", wel.Snapshot.Tokens)
	}

	// Il ticket è monouso, anche dopo che Alice si è scollegata.
	alice.ws.CloseNow()
	_, msg = hello(t, url, proto.Hello{Ticket: ticket})
	wantReject(t, msg, proto.CodeBadTicket)

	// Col token di sessione Alice ritrova il suo giocatore.
	again, msg := helloRetry(t, url, proto.Hello{Session: wel.SessionToken})
	wel2, ok := msg.(proto.Welcome)
	if !ok {
		t.Fatalf("ricevuto %#v, atteso welcome", msg)
	}
	if wel2.PlayerID != wel.PlayerID || wel2.Name != "Alice" || wel2.SessionToken != "" {
		t.Fatalf("rientro = %+v (primo %+v)", wel2, wel)
	}

	// Un secondo collegamento con lo stesso token mentre il primo è attivo
	// (es. rete caduta che l'host non ha ancora notato): subentra, e la
	// connessione vecchia si chiude col motivo "replaced".
	again2, msg := hello(t, url, proto.Hello{Session: wel.SessionToken})
	if w, ok := msg.(proto.Welcome); !ok || w.PlayerID != wel.PlayerID {
		t.Fatalf("subentro col token: %#v", msg)
	}
	wantReplaced(t, again)

	// Un nuovo ticket per lo stesso utente Discord (una seconda finestra):
	// stesso giocatore, nuovo token di sessione, la connessione attiva si
	// chiude e il vecchio token non vale più.
	t2, _ := srv.IssueTicket("1001", "Alice")
	c3, msg := hello(t, url, proto.Hello{Ticket: t2})
	wel3, ok := msg.(proto.Welcome)
	if !ok || wel3.PlayerID != wel.PlayerID || wel3.SessionToken == "" || wel3.SessionToken == wel.SessionToken {
		t.Fatalf("nuovo ticket: %#v", msg)
	}
	wantReplaced(t, again2)
	_, msg = hello(t, url, proto.Hello{Session: wel.SessionToken})
	wantReject(t, msg, proto.CodeBadSession)
	c3.ws.CloseNow()

	// Il token di sessione scade SessionTTL dopo l'ultimo ingresso.
	clock.Add(int64(DefaultSessionTTL / time.Second))
	_, msg = helloRetry(t, url, proto.Hello{Session: wel3.SessionToken})
	wantReject(t, msg, proto.CodeBadSession)

	// Utente diverso, giocatore diverso.
	t4, _ := srv.IssueTicket("2002", "Bob")
	_, msg = hello(t, url, proto.Hello{Ticket: t4})
	if w, ok := msg.(proto.Welcome); !ok || w.PlayerID == wel.PlayerID || w.Name != "Bob" {
		t.Fatalf("Bob: %#v", msg)
	}

	// Nessun segreto nei log.
	out := logs.String()
	for _, secret := range []string{ticket, t2, t4, wel.SessionToken, wel3.SessionToken} {
		if strings.Contains(out, secret) || strings.Contains(out, secret[:20]) {
			t.Fatal("un ticket o un token di sessione è finito nel log")
		}
	}
}

func TestTicketExpiredAndForged(t *testing.T) {
	srv, url, clock, _ := ticketServer(t)
	ticket, _ := srv.IssueTicket("1001", "Alice")
	clock.Add(int64(DefaultTicketTTL / time.Second))
	_, msg := hello(t, url, proto.Hello{Ticket: ticket})
	wantReject(t, msg, proto.CodeBadTicket)

	_, msg = hello(t, url, proto.Hello{Ticket: "abc.def"})
	wantReject(t, msg, proto.CodeBadTicket)
	_, msg = hello(t, url, proto.Hello{Session: "inventato"})
	wantReject(t, msg, proto.CodeBadSession)
}

func TestNameJoinDisabled(t *testing.T) {
	_, url, _, _ := ticketServer(t)
	_, msg := hello(t, url, proto.Hello{Name: "Alice"})
	wantReject(t, msg, proto.CodeNotAllowed)
	// La UI del master entra sempre con nome e chiave.
	_, msg = hello(t, url, proto.Hello{Name: "Master", GMKey: testGMKey})
	if w, ok := msg.(proto.Welcome); !ok || w.Role != proto.RoleGM || w.SessionToken != "" {
		t.Fatalf("master: %#v", msg)
	}
}

// wantReplaced verifica che il server chiuda la connessione col motivo
// "replaced", dopo eventuali messaggi di stato.
func wantReplaced(t *testing.T, c *testClient) {
	t.Helper()
	for {
		_, err := c.recv()
		if err == nil {
			continue
		}
		var ce websocket.CloseError
		if !errors.As(err, &ce) || ce.Code != websocket.StatusPolicyViolation || ce.Reason != proto.CodeReplaced {
			t.Fatalf("chiusura = %v, attesa %q", err, proto.CodeReplaced)
		}
		return
	}
}

// Col solo nome (sviluppo) non si subentra: si aspetta che l'altro esca.
func TestNameJoinNoTakeover(t *testing.T) {
	url := startServer(t, nil)
	join(t, url, "Alice", "")
	_, msg := hello(t, url, proto.Hello{Name: "Alice"})
	wantReject(t, msg, proto.CodeNameInUse)
}

func findToken(ts []proto.Token, id string) (proto.Token, bool) {
	for _, t := range ts {
		if t.ID == id {
			return t, true
		}
	}
	return proto.Token{}, false
}

// helloRetry è come hello, ma riprova finché il giocatore risulta ancora
// collegato (la chiusura della connessione precedente è asincrona).
func helloRetry(t *testing.T, url string, h proto.Hello) (*testClient, proto.Message) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		c, msg := hello(t, url, h)
		if r, ok := msg.(proto.Reject); !ok || r.Code != proto.CodeNameInUse || time.Now().After(deadline) {
			return c, msg
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// collectRaw è come collect ma restituisce i byte ricevuti, per cercarvi
// dati che non dovrebbero esserci.
func collectRaw(t *testing.T, c *testClient) string {
	t.Helper()
	c.send(proto.Ping{Nonce: 78})
	var all strings.Builder
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, data, err := c.ws.Read(ctx)
		cancel()
		if err != nil {
			t.Fatalf("recv: %v", err)
		}
		if _, msg, _ := proto.Decode(data); msg != nil && msg.Type() == proto.TypePong {
			return all.String()
		}
		all.Write(data)
	}
}

// Il nome di un giocatore viaggia solo col suo token: chi non vede il token
// non riceve neanche il nome.
func TestTokenNameOnlyWhenVisible(t *testing.T) {
	url := startMapServer(t, roomsMap, nil)
	gm, _ := join(t, url, "Master", testGMKey)
	alice, _ := join(t, url, "Alice", "")
	// Alice va nell'altra stanza e il GM richiude la porta.
	act(t, gm, proto.Intent{OpenDoor: &proto.DoorAction{Edge: door}})
	act(t, gm, move("t-p1", 5, 1))
	act(t, gm, proto.Intent{CloseDoor: &proto.DoorAction{Edge: door}})
	collect(t, alice)

	// Bob compare nella prima stanza, fuori dalla vista di Alice.
	bob, wel := join(t, url, "Zaffiro", "")
	if !strings.Contains(fmt.Sprint(wel.Snapshot.Tokens), "Zaffiro") {
		t.Fatalf("Bob non vede il proprio nome: %+v", wel.Snapshot.Tokens)
	}
	if raw := collectRaw(t, alice); strings.Contains(raw, "Zaffiro") {
		t.Fatalf("il nome di un token non visibile è arrivato ad Alice: %s", raw)
	}
	alice.send(proto.SnapshotRequest{})
	if raw := collectRaw(t, alice); strings.Contains(raw, "Zaffiro") {
		t.Fatalf("nome non visibile nello snapshot: %s", raw)
	}

	// Aperta la porta e portato Bob davanti, Alice vede Bob e il suo nome.
	act(t, gm, proto.Intent{OpenDoor: &proto.DoorAction{Edge: door}})
	act(t, gm, move("t-p2", 2, 0))
	if raw := collectRaw(t, alice); !strings.Contains(raw, "Zaffiro") {
		t.Fatalf("Alice vede Bob ma non il suo nome: %s", raw)
	}
	collect(t, bob)
}
