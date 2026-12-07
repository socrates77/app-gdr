package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"gdr/internal/client"
	"gdr/internal/netutil"
	"gdr/internal/server"
)

// Dall'invito alla partita: host vero su TLS in loopback, link con un
// ticket firmato, un indirizzo morto e quello giusto; il client nato da
// parseFlags entra col nome del ticket.
func TestJoinFromLink(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv, fp, addr := startTestHost(ctx, t)

	dead, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := dead.Addr().String()
	dead.Close()

	ticket, err := srv.IssueTicket("1001", "Alice")
	if err != nil {
		t.Fatal(err)
	}
	link := netutil.JoinLink{
		Addrs:       []string{deadAddr, addr},
		Fingerprint: fp,
		Ticket:      ticket,
	}.String()

	joinWithLink(ctx, cancel, t, link, "Alice")
}

// joinWithLink apre la partita da link come farebbe il clic e controlla che
// il giocatore entri col nome atteso.
func joinWithLink(ctx context.Context, cancel context.CancelFunc, t *testing.T, link, name string) {
	t.Helper()
	opts, err := parseFlags([]string{link}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	var logs strings.Builder
	cfg, _, err := joinConfig(opts, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logs.String(), opts.link.Ticket) {
		t.Fatal("il ticket è finito nel log")
	}
	c, err := client.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case e := <-c.Events():
			if e.Kind != client.EventConnected {
				continue
			}
			if st := c.State(); st.Name != name || st.Role != "player" {
				t.Fatalf("stato = %+v", st)
			}
			cancel()
			if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
				t.Fatalf("Run = %v", err)
			}
			return
		case err := <-done:
			t.Fatalf("Run terminato: %v", err)
		case <-deadline:
			t.Fatal("il client non è entrato")
		}
	}
}

// startTestHost avvia un host vero su TLS in loopback e ne restituisce
// server, impronta e indirizzo. Si ferma con ctx.
func startTestHost(ctx context.Context, t *testing.T) (*server.Server, string, string) {
	t.Helper()
	w, spawn, err := demoWorld()
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(server.Config{World: w, Spawn: spawn})
	if err != nil {
		t.Fatal(err)
	}
	cert, err := netutil.NewSessionCert(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Run(ctx) }()
	mux := http.NewServeMux()
	mux.Handle("/ws", srv)
	hs := &http.Server{Handler: mux, ReadHeaderTimeout: time.Second}
	go func() { _ = hs.Serve(tls.NewListener(tcp, cert.ServerConfig())) }()
	t.Cleanup(func() { hs.Close() })
	return srv, cert.Fingerprint, tcp.Addr().String()
}
