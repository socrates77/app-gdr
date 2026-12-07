package main

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"gdr/internal/bridge"
	"gdr/internal/netutil"
)

// lockedBuffer raccoglie l'uscita della console da più goroutine.
type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

var printedLink = regexp.MustCompile(`gdr "(gdr://[^"]+)"`)

// Dal nome scritto nel terminale del master alla partita: la console crea
// la richiesta, Run compone il link con indirizzi, impronta e ticket, il
// giocatore lo apre ed entra col suo nome.
func TestConsoleInviteJoins(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv, fp, addr := startTestHost(ctx, t)
	var addrs hostAddrs
	addrs.set([]string{addr})

	var out, logs lockedBuffer
	b := bridge.NewConsole(strings.NewReader("Carla\n"), &out)
	go func() {
		_ = bridge.Run(ctx, b, bridge.SessionConfig{Title: "Prova"}, inviteFunc(srv, fp, &addrs),
			slog.New(slog.NewTextHandler(&logs, nil)))
	}()
	var link string
	deadline := time.Now().Add(5 * time.Second)
	for link == "" {
		if m := printedLink.FindStringSubmatch(out.String()); m != nil {
			link = m[1]
		} else if time.Now().After(deadline) {
			t.Fatalf("nessun link stampato:\n%s", out.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
	l, err := netutil.ParseJoinLink(link)
	if err != nil {
		t.Fatal(err)
	}
	if l.Fingerprint != fp || len(l.Addrs) != 1 || l.Addrs[0] != addr {
		t.Fatalf("link = %+v", l)
	}
	if strings.Contains(logs.String(), l.Ticket) {
		t.Fatal("il ticket è finito nel log")
	}
	joinWithLink(ctx, cancel, t, link, "Carla")
}

type fakeIssuer struct{ err error }

func (f fakeIssuer) IssueTicket(userID, name string) (string, error) {
	return "payload.firma", f.err
}

func TestInviteFunc(t *testing.T) {
	var addrs hostAddrs
	inv := inviteFunc(fakeIssuer{}, testFP, &addrs)
	if _, err := inv("1001", "Alice"); !errors.Is(err, bridge.ErrUnavailable) {
		t.Fatalf("senza indirizzi: err = %v", err)
	}
	addrs.set([]string{"192.168.1.10:7777", "[2001:db8::1]:7777"})
	link, err := inv("1001", "Alice")
	if err != nil {
		t.Fatal(err)
	}
	l, err := netutil.ParseJoinLink(link)
	if err != nil {
		t.Fatal(err)
	}
	if l.Ticket != "payload.firma" || l.Fingerprint != testFP || len(l.Addrs) != 2 {
		t.Fatalf("link = %+v", l)
	}
	inv = inviteFunc(fakeIssuer{err: errors.New("no")}, testFP, &addrs)
	if _, err := inv("1001", "Alice"); err == nil || errors.Is(err, bridge.ErrUnavailable) {
		t.Fatalf("errore del ticket: %v", err)
	}
}
