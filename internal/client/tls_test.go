package client

import (
	"context"
	"errors"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gdr/internal/netutil"
	"gdr/internal/server"
	"gdr/internal/world"
)

// startTLSServer avvia un server vero su TLS con un certificato di sessione e
// restituisce l'URL wss:// e il certificato.
func startTLSServer(t *testing.T) (string, netutil.SessionCert) {
	t.Helper()
	w, err := world.New(10, 6)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(server.Config{World: w, GMKey: testGMKey, Spawn: world.Pos{X: 1, Y: 1}, AllowNameJoin: true})
	if err != nil {
		t.Fatal(err)
	}
	sc, err := netutil.NewSessionCert(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		_ = srv.Run(ctx)
	}()
	hs := httptest.NewUnstartedServer(srv)
	hs.TLS = sc.ServerConfig()
	hs.StartTLS()
	t.Cleanup(func() {
		cancel()
		<-runDone
		hs.Close()
	})
	return "wss" + strings.TrimPrefix(hs.URL, "https") + "/ws", sc
}

func runTLSClient(t *testing.T, url, fp string) (*Client, <-chan error) {
	t.Helper()
	c, err := New(Config{
		URL: url, Fingerprint: fp, Name: "Alice",
		BackoffMin: 10 * time.Millisecond, BackoffMax: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("Run non si è fermato")
		}
	})
	return c, done
}

func TestTLSPinnedConnects(t *testing.T) {
	url, sc := startTLSServer(t)
	c, _ := runTLSClient(t, url, sc.Fingerprint)
	waitEvent(t, c, EventConnected)
	if c.State().PlayerID == "" {
		t.Fatal("nessun giocatore dopo il Welcome")
	}
}

func TestTLSWrongFingerprintStops(t *testing.T) {
	url, _ := startTLSServer(t)
	other, err := netutil.NewSessionCert(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(Config{URL: url, Fingerprint: other.Fingerprint, Name: "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Run(context.Background()) }()
	select {
	case err := <-done:
		// Errore definitivo: niente tentativi infiniti verso un host
		// sconosciuto.
		if !errors.Is(err, netutil.ErrPinMismatch) {
			t.Fatalf("Run = %v, atteso ErrPinMismatch", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run continua a riprovare con un certificato sbagliato")
	}
	if st := c.State(); st.PlayerID != "" {
		t.Fatalf("stato ricevuto da un host non verificato: %+v", st)
	}
}

func TestNewConfigTLS(t *testing.T) {
	sc, err := netutil.NewSessionCert(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		url  string
		fp   string
		ok   bool
	}{
		{"wss con impronta", "wss://h:7777/ws", sc.Fingerprint, true},
		{"wss senza impronta", "wss://h:7777/ws", "", false},
		{"wss con impronta malformata", "wss://h:7777/ws", "abc", false},
		{"ws in chiaro (test)", "ws://h:7777/ws", "", true},
		{"ws con impronta", "ws://h:7777/ws", sc.Fingerprint, false},
		{"schema sconosciuto", "http://h:7777/ws", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(Config{URL: tt.url, Fingerprint: tt.fp, Name: "Alice"})
			if (err == nil) != tt.ok {
				t.Fatalf("New = %v", err)
			}
		})
	}
}

// closedURL è un indirizzo su cui non ascolta nessuno.
func closedURL(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return "wss://" + addr + "/ws"
}

// Il client prova tutti gli indirizzi e tiene quello dell'host giusto, anche
// se un altro indirizzo risponde con un certificato diverso.
func TestParallelDial(t *testing.T) {
	good, sc := startTLSServer(t)
	other, _ := startTLSServer(t)
	c, err := New(Config{URLs: []string{closedURL(t), other, good}, Fingerprint: sc.Fingerprint, Name: "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	waitEvent(t, c, EventConnected)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run = %v", err)
	}
}

func TestParallelDialErrors(t *testing.T) {
	_, sc := startTLSServer(t)
	other1, _ := startTLSServer(t)
	other2, _ := startTLSServer(t)

	// Tutti gli indirizzi con un certificato sbagliato: errore definitivo.
	c, err := New(Config{URLs: []string{other1, other2}, Fingerprint: sc.Fingerprint, Name: "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-runAsync(t, c):
		if !errors.Is(err, netutil.ErrPinMismatch) {
			t.Fatalf("Run = %v, atteso ErrPinMismatch", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run continua a riprovare")
	}

	// Un certificato sbagliato e un indirizzo che non risponde: l'host
	// giusto potrebbe tornare raggiungibile, quindi si riprova.
	c, err = New(Config{URLs: []string{other1, closedURL(t)}, Fingerprint: sc.Fingerprint, Name: "Alice",
		BackoffMin: 10 * time.Millisecond, BackoffMax: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-runAsync(t, c):
		t.Fatalf("Run si è fermato: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
}

func runAsync(t *testing.T, c *Client) <-chan error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	t.Cleanup(cancel)
	return done
}
