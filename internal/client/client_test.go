package client

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"gdr/internal/proto"
	"gdr/internal/server"
	"gdr/internal/world"
)

const testGMKey = "chiave-di-prova"

// killableServer avvia un server vero; kill() chiude tutte le connessioni
// aperte, come una caduta di rete.
type killableServer struct {
	url   string
	kills chan context.CancelFunc
}

func (k *killableServer) killAll() {
	for {
		select {
		case c := <-k.kills:
			c()
		default:
			return
		}
	}
}

func startServer(t *testing.T) *killableServer {
	t.Helper()
	w, err := world.New(10, 6)
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 5; y++ {
		_ = w.SetBlocked(world.Pos{X: 4, Y: y}, true)
	}
	return startServerWith(t, w, world.Pos{X: 1, Y: 1})
}

// startServerWith avvia un server vero sul mondo dato.
func startServerWith(t *testing.T, w *world.World, spawn world.Pos) *killableServer {
	t.Helper()
	srv, err := server.New(server.Config{World: w, GMKey: testGMKey, Spawn: spawn, AllowNameJoin: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		_ = srv.Run(ctx)
	}()
	ks := &killableServer{kills: make(chan context.CancelFunc, 100)}
	hs := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		cctx, ccancel := context.WithCancel(r.Context())
		ks.kills <- ccancel
		srv.ServeHTTP(rw, r.WithContext(cctx))
	}))
	t.Cleanup(func() {
		cancel()
		<-runDone
		hs.Close()
	})
	ks.url = "ws" + strings.TrimPrefix(hs.URL, "http") + "/ws"
	return ks
}

// startClient avvia Run in background; il client si ferma a fine test.
func startClient(t *testing.T, url, name, gmKey string) (*Client, <-chan error) {
	t.Helper()
	c, err := New(Config{
		URL: url, Name: name, GMKey: gmKey,
		BackoffMin: 10 * time.Millisecond, BackoffMax: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		done <- c.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-stopped:
		case <-time.After(2 * time.Second):
			t.Error("Run non si è fermato")
		}
	})
	return c, done
}

func waitEvent(t *testing.T, c *Client, kind EventKind) Event {
	t.Helper()
	timeout := time.After(2 * time.Second)
	for {
		select {
		case e := <-c.Events():
			if e.Kind == kind {
				return e
			}
		case <-timeout:
			t.Fatalf("evento %d non arrivato", kind)
			return Event{}
		}
	}
}

func waitFor(t *testing.T, what string, cond func(*State) bool, c *Client) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond(c.State()) {
		if time.Now().After(deadline) {
			t.Fatalf("timeout in attesa di: %s (stato %+v)", what, c.State())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func tokenAt(id string, p proto.Pos) func(*State) bool {
	return func(s *State) bool {
		t, ok := s.Token(id)
		return ok && t.Pos == p
	}
}

func TestConnectAndMove(t *testing.T) {
	ks := startServer(t)
	alice, _ := startClient(t, ks.url, "Alice", "")
	waitEvent(t, alice, EventConnected)

	st := alice.State()
	if !st.Connected || st.PlayerID != "p1" || st.IsGM() || st.Width != 10 || st.Height != 6 {
		t.Fatalf("stato = %+v", st)
	}
	if !st.Controls("t-p1") || !st.Blocked(proto.Pos{X: 4, Y: 0}) || st.Blocked(proto.Pos{X: 0, Y: 0}) {
		t.Error("stato iniziale incoerente")
	}

	dest := proto.Pos{X: 3, Y: 3}
	alice.Move("t-p1", dest)
	ack := waitEvent(t, alice, EventAck)
	if ack.TokenID != "t-p1" {
		t.Errorf("ack per il token %q", ack.TokenID)
	}
	waitFor(t, "token spostato", tokenAt("t-p1", dest), alice)
}

func TestRejectEvent(t *testing.T) {
	ks := startServer(t)
	alice, _ := startClient(t, ks.url, "Alice", "")
	waitEvent(t, alice, EventConnected)
	bob, _ := startClient(t, ks.url, "Bob", "")
	waitEvent(t, bob, EventConnected)
	waitFor(t, "Alice vede Bob", func(s *State) bool { _, ok := s.Token("t-p2"); return ok }, alice)

	if alice.State().Controls("t-p2") {
		t.Error("Alice risulta controllare il token di Bob")
	}
	alice.Move("t-p2", proto.Pos{X: 0, Y: 5})
	rej := waitEvent(t, alice, EventReject)
	if rej.Code != proto.CodeNotAllowed || rej.TokenID != "t-p2" || rej.Reason == "" {
		t.Errorf("reject = %+v", rej)
	}
}

func TestGMControlsAll(t *testing.T) {
	ks := startServer(t)
	alice, _ := startClient(t, ks.url, "Alice", "")
	waitEvent(t, alice, EventConnected)
	gm, _ := startClient(t, ks.url, "Master", testGMKey)
	waitEvent(t, gm, EventConnected)

	if !gm.State().IsGM() || !gm.State().Controls("t-p1") {
		t.Fatalf("stato GM = %+v", gm.State())
	}
	gm.Move("t-p1", proto.Pos{X: 0, Y: 3})
	waitEvent(t, gm, EventAck)
	waitFor(t, "Alice vede la mossa del GM", tokenAt("t-p1", proto.Pos{X: 0, Y: 3}), alice)
}

func TestFatalReject(t *testing.T) {
	ks := startServer(t)
	_, done := startClient(t, ks.url, "Master", "chiave-sbagliata")
	select {
	case err := <-done:
		if !errors.Is(err, ErrRejected) {
			t.Fatalf("Run = %v, atteso ErrRejected", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run non si è fermato dopo un rifiuto definitivo")
	}
}

func TestReconnectGetsCurrentState(t *testing.T) {
	ks := startServer(t)
	alice, _ := startClient(t, ks.url, "Alice", "")
	waitEvent(t, alice, EventConnected)
	gm, _ := startClient(t, ks.url, "Master", testGMKey)
	waitEvent(t, gm, EventConnected)

	// Cade la rete: entrambi si scollegano.
	ks.killAll()
	waitEvent(t, alice, EventDisconnected)

	// Il GM rientra e muove il token di Alice prima che lei rientri (o
	// mentre sta rientrando): Alice deve comunque vedere lo stato corrente.
	waitEvent(t, gm, EventConnected)
	dest := proto.Pos{X: 2, Y: 4}
	gm.Move("t-p1", dest)
	waitEvent(t, gm, EventAck)

	waitFor(t, "Alice di nuovo connessa", func(s *State) bool { return s.Connected }, alice)
	waitFor(t, "Alice vede lo stato corrente", tokenAt("t-p1", dest), alice)
	if st := alice.State(); st.PlayerID != "p1" || !st.Controls("t-p1") || len(st.Tokens()) != 1 {
		t.Errorf("dopo il rientro: %+v", st)
	}
}

func TestMoveWhileDisconnected(t *testing.T) {
	// Una porta su cui non ascolta nessuno.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()

	c, _ := startClient(t, "ws://"+addr+"/ws", "Alice", "")
	c.Move("t-p1", proto.Pos{X: 1, Y: 1})
	rej := waitEvent(t, c, EventReject)
	if rej.Code != CodeNotConnected {
		t.Errorf("codice = %q, atteso %q", rej.Code, CodeNotConnected)
	}
	if c.State().Connected {
		t.Error("risulta connesso")
	}
}

// Con un host finto che salta una versione, il client deve chiedere uno
// snapshot invece di applicare l'aggiornamento.
func TestVersionGapRequestsSnapshot(t *testing.T) {
	gotRequest := make(chan struct{})
	hs := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(rw, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		ctx := r.Context()
		send := func(m proto.Message) {
			b, _ := proto.Encode(1, m)
			_ = ws.Write(ctx, websocket.MessageText, b)
		}
		recv := func() proto.Message {
			_, data, err := ws.Read(ctx)
			if err != nil {
				return nil
			}
			_, m, _ := proto.Decode(data)
			return m
		}
		tok := proto.Token{ID: "t1", OwnerID: "p1", Speed: 6}
		recv() // hello
		send(proto.Welcome{PlayerID: "p1", Role: proto.RolePlayer, Tokens: []string{"t1"},
			Snapshot: proto.Snapshot{Version: 1, Width: 5, Height: 5, Tokens: []proto.Token{tok}}})
		tok.Pos = proto.Pos{X: 1, Y: 1}
		send(proto.EntityUpdate{Version: 3, Token: tok}) // manca la 2
		for {
			m := recv()
			if m == nil {
				return
			}
			if _, ok := m.(proto.SnapshotRequest); ok {
				close(gotRequest)
				tok.Pos = proto.Pos{X: 2, Y: 2}
				send(proto.Snapshot{Version: 3, Width: 5, Height: 5, Tokens: []proto.Token{tok}})
			}
		}
	}))
	defer hs.Close()

	c, _ := startClient(t, "ws"+strings.TrimPrefix(hs.URL, "http"), "Alice", "")
	select {
	case <-gotRequest:
	case <-time.After(2 * time.Second):
		t.Fatal("il client non ha chiesto lo snapshot")
	}
	waitFor(t, "snapshot applicato", func(s *State) bool {
		tk, _ := s.Token("t1")
		return s.Version == 3 && tk.Pos == proto.Pos{X: 2, Y: 2}
	}, c)
}

func TestURLFromAddr(t *testing.T) {
	tests := []struct {
		addr    string
		want    string
		wantErr bool
	}{
		{"192.168.1.10:7777", "wss://192.168.1.10:7777/ws", false},
		{"localhost:7777", "wss://localhost:7777/ws", false},
		{"[::1]:7777", "wss://[::1]:7777/ws", false},
		{"192.168.1.10", "", true},
		{"ws://host:7777", "", true},
	}
	for _, tc := range tests {
		got, err := URLFromAddr(tc.addr)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("URLFromAddr(%q) = %q, %v", tc.addr, got, err)
		}
	}
}
