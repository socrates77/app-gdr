package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gdr/internal/server"
	"gdr/internal/world"
)

// startTicketServer avvia un server che ammette solo ticket.
func startTicketServer(t *testing.T) (*server.Server, *killableServer) {
	t.Helper()
	w, err := world.New(10, 6)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(server.Config{World: w, GMKey: testGMKey, Spawn: world.Pos{X: 1, Y: 1}})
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
	return srv, ks
}

func TestTicketThenSessionReconnect(t *testing.T) {
	srv, ks := startTicketServer(t)
	ticket, err := srv.IssueTicket("1001", "Alice")
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(Config{URL: ks.url, Ticket: ticket,
		BackoffMin: 10 * time.Millisecond, BackoffMax: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run = %v", err)
		}
	}()

	waitEvent(t, c, EventConnected)
	first := c.State()
	if first.Name != "Alice" || first.PlayerID == "" {
		t.Fatalf("stato = %+v", first)
	}

	// La connessione cade: il ticket è già usato, il client deve rientrare
	// col token di sessione e ritrovare lo stesso giocatore.
	ks.killAll()
	waitEvent(t, c, EventDisconnected)
	waitEvent(t, c, EventConnected)
	if st := c.State(); st.PlayerID != first.PlayerID || st.Name != "Alice" {
		t.Fatalf("dopo il rientro: %+v, prima %+v", st, first)
	}
}

func TestUsedTicketIsFinal(t *testing.T) {
	srv, ks := startTicketServer(t)
	ticket, _ := srv.IssueTicket("1001", "Alice")
	run := func() (*Client, <-chan error) {
		c, err := New(Config{URL: ks.url, Ticket: ticket,
			BackoffMin: 10 * time.Millisecond, BackoffMax: 50 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		done := make(chan error, 1)
		go func() { done <- c.Run(ctx) }()
		return c, done
	}
	first, _ := run()
	waitEvent(t, first, EventConnected)

	// Qualcuno riusa lo stesso link: rifiuto definitivo, niente tentativi.
	_, done := run()
	select {
	case err := <-done:
		if !errors.Is(err, ErrRejected) {
			t.Fatalf("Run = %v, atteso ErrRejected", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("il client riprova con un ticket già usato")
	}
}

func TestNewConfigCredentials(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
		ok   bool
	}{
		{"nome", Config{Name: "Alice"}, true},
		{"ticket", Config{Ticket: "t"}, true},
		{"nessuna credenziale", Config{}, false},
		{"nome e ticket", Config{Name: "Alice", Ticket: "t"}, false},
		{"chiave GM col nome", Config{Name: "Master", GMKey: "k"}, true},
		{"chiave GM col ticket", Config{Ticket: "t", GMKey: "k"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.cfg.URL = "ws://h:1/ws"
			if _, err := New(tt.cfg); (err == nil) != tt.ok {
				t.Fatalf("New = %v", err)
			}
		})
	}
}

// Una seconda finestra con un nuovo invito dello stesso utente subentra: la
// prima si ferma con ErrReplaced invece di riprovare.
func TestSecondWindowReplacesFirst(t *testing.T) {
	srv, ks := startTicketServer(t)
	newClient := func() *Client {
		ticket, err := srv.IssueTicket("1001", "Alice")
		if err != nil {
			t.Fatal(err)
		}
		c, err := New(Config{URL: ks.url, Ticket: ticket,
			BackoffMin: 10 * time.Millisecond, BackoffMax: 50 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	first := newClient()
	firstDone := runAsync(t, first)
	waitEvent(t, first, EventConnected)

	second := newClient()
	secondDone := runAsync(t, second)
	waitEvent(t, second, EventConnected)

	select {
	case err := <-firstDone:
		if !errors.Is(err, ErrReplaced) {
			t.Fatalf("prima finestra: Run = %v, atteso ErrReplaced", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("la prima finestra non si è fermata")
	}
	if second.State().PlayerID != first.State().PlayerID {
		t.Fatal("la seconda finestra non ha ritrovato lo stesso giocatore")
	}
	select {
	case err := <-secondDone:
		t.Fatalf("seconda finestra fermata: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
}
