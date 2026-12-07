package integration

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"reflect"
	"sync"
	"testing"
	"time"

	"gdr/internal/client"
	"gdr/internal/netutil"
	"gdr/internal/proto"
	"gdr/internal/server"
	"gdr/internal/world"
)

// memListener è un net.Listener in memoria: ogni Dial crea una coppia di
// net.Pipe, nessuna porta viene aperta.
type memListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func newMemListener() *memListener {
	return &memListener{conns: make(chan net.Conn), done: make(chan struct{})}
}

func (l *memListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *memListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *memListener) Addr() net.Addr { return memAddr{} }

func (l *memListener) DialContext(ctx context.Context, _, _ string) (net.Conn, error) {
	cli, srv := net.Pipe()
	select {
	case l.conns <- srv:
		return cli, nil
	case <-l.done:
		cli.Close()
		srv.Close()
		return nil, net.ErrClosed
	case <-ctx.Done():
		cli.Close()
		srv.Close()
		return nil, ctx.Err()
	}
}

type memAddr struct{}

func (memAddr) Network() string { return "mem" }
func (memAddr) String() string  { return "mem" }

type host struct {
	url  string
	fp   string // impronta del certificato di sessione
	http *http.Client
}

// startHost avvia il server su una mappa 20×15 con un muro verticale.
func startHost(t *testing.T) host {
	t.Helper()
	w, err := world.New(20, 15)
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 10; y++ {
		if err := w.SetBlocked(world.Pos{X: 8, Y: y}, true); err != nil {
			t.Fatal(err)
		}
	}
	return startHostWith(t, w, world.Pos{X: 2, Y: 2})
}

const gmKey = "chiave-di-prova"

// startHostWith avvia il server sul mondo dato; la UI del master entra con
// gmKey.
func startHostWith(t *testing.T, w *world.World, spawn world.Pos) host {
	t.Helper()
	srv, err := server.New(server.Config{World: w, Spawn: spawn, GMKey: gmKey, AllowNameJoin: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		_ = srv.Run(ctx)
	}()

	// Come il vero host: WebSocket su TLS con un certificato di sessione.
	sc, err := netutil.NewSessionCert(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ln := newMemListener()
	mux := http.NewServeMux()
	mux.Handle("/ws", srv)
	hs := &http.Server{Handler: mux}
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		_ = hs.Serve(tls.NewListener(ln, sc.ServerConfig()))
	}()
	t.Cleanup(func() {
		cancel()
		<-runDone
		_ = hs.Close()
		<-serveDone
	})
	return host{
		url:  "wss://mem/ws",
		fp:   sc.Fingerprint,
		http: &http.Client{Transport: &http.Transport{DialContext: ln.DialContext}},
	}
}

type player struct {
	*client.Client
	stop func()
}

func (h host) connect(t *testing.T, name string) player {
	t.Helper()
	return h.connectKey(t, name, "")
}

func (h host) connectKey(t *testing.T, name, key string) player {
	t.Helper()
	c, err := client.New(client.Config{
		URL: h.url, Fingerprint: h.fp, Name: name, GMKey: key, HTTPClient: h.http,
		BackoffMin: 10 * time.Millisecond, BackoffMax: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		if err := c.Run(ctx); err != nil {
			t.Errorf("%s: Run = %v", name, err)
		}
	}()
	var once sync.Once
	p := player{Client: c, stop: func() {
		once.Do(func() {
			cancel()
			<-stopped
		})
	}}
	t.Cleanup(p.stop)
	p.waitEvent(t, client.EventConnected)
	return p
}

func (p player) waitEvent(t *testing.T, kind client.EventKind) client.Event {
	t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case e := <-p.Events():
			if e.Kind == kind {
				return e
			}
		case <-timeout:
			t.Fatalf("evento %d non arrivato", kind)
			return client.Event{}
		}
	}
}

// move propone un movimento e aspetta l'esito.
func (p player) move(t *testing.T, tokenID string, to proto.Pos) client.Event {
	t.Helper()
	return p.do(t, func() { p.Move(tokenID, to) })
}

// do esegue un'azione del client e aspetta l'esito.
func (p player) do(t *testing.T, action func()) client.Event {
	t.Helper()
	action()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case e := <-p.Events():
			if e.Kind == client.EventAck || e.Kind == client.EventReject {
				return e
			}
		case <-timeout:
			t.Fatal("nessun esito per l'azione")
			return client.Event{}
		}
	}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout in attesa di: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// sameState: stessa mappa e stessi token nelle stesse caselle. Versioni e
// visione dei token altrui non si confrontano: dalla Fase 2 ognuno ha la
// versione della propria vista e conosce solo la visione dei propri token.
func sameState(a, b *client.State) bool {
	type seen struct {
		id, owner string
		pos       proto.Pos
	}
	view := func(s *client.State) []seen {
		var out []seen
		for _, t := range s.Tokens() {
			out = append(out, seen{t.ID, t.OwnerID, t.Pos})
		}
		return out
	}
	return a.Width == b.Width && a.Height == b.Height && reflect.DeepEqual(view(a), view(b))
}

func pos(st *client.State, id string) proto.Pos {
	t, _ := st.Token(id)
	return t.Pos
}

func TestTwoClientsShareAuthoritativeState(t *testing.T) {
	h := startHost(t)
	alice := h.connect(t, "Alice")
	bob := h.connect(t, "Bob")
	eventually(t, "Alice vede il token di Bob", func() bool {
		_, ok := alice.State().Token("t-p2")
		return ok
	})

	// Ognuno muove il proprio token.
	aliceDest, bobDest := proto.Pos{X: 5, Y: 6}, proto.Pos{X: 1, Y: 7}
	if e := alice.move(t, "t-p1", aliceDest); e.Kind != client.EventAck {
		t.Fatalf("movimento di Alice: %+v", e)
	}
	if e := bob.move(t, "t-p2", bobDest); e.Kind != client.EventAck {
		t.Fatalf("movimento di Bob: %+v", e)
	}

	// Muovere il token altrui riceve Reject, in entrambe le direzioni.
	if e := alice.move(t, "t-p2", proto.Pos{X: 3, Y: 3}); e.Kind != client.EventReject || e.Code != proto.CodeNotAllowed {
		t.Errorf("Alice muove il token di Bob: %+v", e)
	}
	if e := bob.move(t, "t-p1", proto.Pos{X: 3, Y: 3}); e.Kind != client.EventReject || e.Code != proto.CodeNotAllowed {
		t.Errorf("Bob muove il token di Alice: %+v", e)
	}
	// Movimenti non validi sul proprio token.
	if e := alice.move(t, "t-p1", proto.Pos{X: 8, Y: 0}); e.Code != proto.CodeBlocked {
		t.Errorf("su un muro: %+v", e)
	}
	// (0,14) è in vista ma a 8 passi; oltre il muro Alice non ha esplorato.
	if e := alice.move(t, "t-p1", proto.Pos{X: 0, Y: 14}); e.Code != proto.CodeTooFar {
		t.Errorf("oltre la velocità: %+v", e)
	}
	if e := alice.move(t, "t-p1", proto.Pos{X: 19, Y: 0}); e.Code != proto.CodeUnreachable {
		t.Errorf("casella non esplorata: %+v", e)
	}

	// Entrambi finiscono con lo stesso stato, quello atteso.
	eventually(t, "stati uguali", func() bool { return sameState(alice.State(), bob.State()) })
	st := alice.State()
	if pos(st, "t-p1") != aliceDest || pos(st, "t-p2") != bobDest {
		t.Errorf("posizioni finali: t-p1 %v, t-p2 %v", pos(st, "t-p1"), pos(st, "t-p2"))
	}
	if len(st.Tokens()) != 2 {
		t.Errorf("token = %+v, attesi 2", st.Tokens())
	}
}

// Chiudendo e riaprendo un client, questo ritrova lo stato corrente.
func TestReopenedClientFindsCurrentState(t *testing.T) {
	h := startHost(t)
	alice := h.connect(t, "Alice")
	bob := h.connect(t, "Bob")
	if e := alice.move(t, "t-p1", proto.Pos{X: 4, Y: 4}); e.Kind != client.EventAck {
		t.Fatalf("movimento di Alice: %+v", e)
	}

	// Alice chiude l'app; Bob intanto si muove.
	alice.stop()
	if e := bob.move(t, "t-p2", proto.Pos{X: 0, Y: 7}); e.Kind != client.EventAck {
		t.Fatalf("movimento di Bob: %+v", e)
	}

	// Alice riapre l'app (un client nuovo, stesso nome). Il server può non
	// aver ancora visto la chiusura: il client riprova da solo.
	alice2 := h.connect(t, "Alice")
	eventually(t, "stati uguali dopo il rientro", func() bool { return sameState(alice2.State(), bob.State()) })
	st := alice2.State()
	if st.PlayerID != "p1" || !st.Controls("t-p1") {
		t.Errorf("identità dopo il rientro: %s, controlla t-p1 = %v", st.PlayerID, st.Controls("t-p1"))
	}
	if pos(st, "t-p1") != (proto.Pos{X: 4, Y: 4}) || pos(st, "t-p2") != (proto.Pos{X: 0, Y: 7}) {
		t.Errorf("posizioni dopo il rientro: %+v", st.Tokens())
	}
	if e := alice2.move(t, "t-p1", proto.Pos{X: 5, Y: 5}); e.Kind != client.EventAck {
		t.Errorf("movimento dopo il rientro: %+v", e)
	}
}
