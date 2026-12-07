package netutil

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"reflect"
	"sync"
	"testing"
	"time"
)

// fakeRouter è un Mapper finto che registra le chiamate.
type fakeRouter struct {
	mu       sync.Mutex
	external netip.Addr
	permOnly bool // accetta solo mappature permanenti (errore 725)
	failAdd  bool
	adds     []time.Duration
	deletes  int
}

func (f *fakeRouter) ExternalIP(context.Context) (netip.Addr, error) { return f.external, nil }

func (f *fakeRouter) AddMapping(_ context.Context, _ uint16, lease time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.adds = append(f.adds, lease)
	if f.failAdd || (f.permOnly && lease != 0) {
		return errors.New("rifiutata")
	}
	return nil
}

func (f *fakeRouter) DeleteMapping(context.Context, uint16) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes++
	return nil
}

func (f *fakeRouter) counts() ([]time.Duration, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Duration(nil), f.adds...), f.deletes
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestOpenPort(t *testing.T) {
	r := &fakeRouter{external: netip.MustParseAddr("203.0.113.7")}
	pm, err := OpenPort(context.Background(), r, 7777, quiet)
	if err != nil {
		t.Fatal(err)
	}
	if pm.Public.String() != "203.0.113.7:7777" || pm.lease != DefaultLease {
		t.Fatalf("mappatura = %+v", pm)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	pm.Keep(ctx)
	if _, del := r.counts(); del != 1 {
		t.Fatalf("porta chiusa %d volte, attesa 1", del)
	}
}

func TestOpenPortPermanentOnly(t *testing.T) {
	r := &fakeRouter{external: netip.MustParseAddr("203.0.113.7"), permOnly: true}
	pm, err := OpenPort(context.Background(), r, 7777, quiet)
	if err != nil {
		t.Fatal(err)
	}
	if adds, _ := r.counts(); !reflect.DeepEqual(adds, []time.Duration{DefaultLease, 0}) || pm.lease != 0 {
		t.Fatalf("tentativi = %v, lease %v", adds, pm.lease)
	}
}

func TestOpenPortErrors(t *testing.T) {
	r := &fakeRouter{failAdd: true}
	if _, err := OpenPort(context.Background(), r, 7777, quiet); err == nil {
		t.Fatal("errore atteso")
	}
	for _, ext := range []string{"192.168.0.2", "100.64.1.1", "10.0.0.1"} {
		r := &fakeRouter{external: netip.MustParseAddr(ext)}
		_, err := OpenPort(context.Background(), r, 7777, quiet)
		if !errors.Is(err, ErrNotPublic) {
			t.Fatalf("%s: err = %v, atteso ErrNotPublic", ext, err)
		}
		// La porta aperta inutilmente viene richiusa.
		if _, del := r.counts(); del != 1 {
			t.Fatalf("%s: porta chiusa %d volte", ext, del)
		}
	}
}

func TestKeepRenews(t *testing.T) {
	r := &fakeRouter{external: netip.MustParseAddr("203.0.113.7")}
	pm, err := OpenPort(context.Background(), r, 7777, quiet)
	if err != nil {
		t.Fatal(err)
	}
	if pm.renew != DefaultLease/2 {
		t.Fatalf("rinnovo ogni %v", pm.renew)
	}
	pm.renew = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { pm.Keep(ctx); close(done) }()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if adds, _ := r.counts(); len(adds) >= 3 {
			for _, l := range adds {
				if l != DefaultLease {
					t.Fatalf("rinnovo con durata %v", l)
				}
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("nessun rinnovo")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
	if _, del := r.counts(); del != 1 {
		t.Fatalf("porta chiusa %d volte", del)
	}
}

// Una mappatura permanente non si rinnova, ma si chiude.
func TestKeepPermanent(t *testing.T) {
	r := &fakeRouter{external: netip.MustParseAddr("203.0.113.7"), permOnly: true}
	pm, err := OpenPort(context.Background(), r, 7777, quiet)
	if err != nil {
		t.Fatal(err)
	}
	pm.renew = time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	pm.Keep(ctx)
	if adds, del := r.counts(); len(adds) != 2 || del != 1 {
		t.Fatalf("%d aggiunte, %d chiusure", len(adds), del)
	}
}

func TestIsPublic(t *testing.T) {
	for s, want := range map[string]bool{
		"203.0.113.7":    true,
		"8.8.8.8":        true,
		"2001:db8::1":    true,
		"192.168.1.1":    false,
		"10.1.2.3":       false,
		"172.16.0.1":     false,
		"100.64.0.1":     false,
		"127.0.0.1":      false,
		"169.254.1.1":    false,
		"fe80::1":        false,
		"fd00::1":        false,
		"::1":            false,
		"::ffff:8.8.8.8": true,
	} {
		if got := IsPublic(netip.MustParseAddr(s)); got != want {
			t.Errorf("IsPublic(%s) = %v", s, got)
		}
	}
}

func TestCandidates(t *testing.T) {
	addrs := func(ss ...string) []netip.Addr {
		var out []netip.Addr
		for _, s := range ss {
			out = append(out, netip.MustParseAddr(s))
		}
		return out
	}
	tests := []struct {
		name   string
		local  []netip.Addr
		public []string
		want   []string
	}{
		{"solo LAN", addrs("192.168.1.10", "127.0.0.1", "fe80::1", "169.254.0.1"), nil,
			[]string{"192.168.1.10:7777"}},
		{"ordine", addrs("192.168.1.10", "2001:db8::10", "fd00::1"), []string{"gioco.example:7777", "203.0.113.7:7777"},
			[]string{"[2001:db8::10]:7777", "gioco.example:7777", "203.0.113.7:7777", "192.168.1.10:7777"}},
		{"al massimo due IPv6", addrs("2001:db8::1", "2001:db8::2", "2001:db8::3"), nil,
			[]string{"[2001:db8::1]:7777", "[2001:db8::2]:7777"}},
		{"doppioni", addrs("192.168.1.10", "192.168.1.10"), []string{"203.0.113.7:7777", "203.0.113.7:7777"},
			[]string{"203.0.113.7:7777", "192.168.1.10:7777"}},
		{"al massimo otto", addrs("10.0.0.1", "10.0.0.2", "10.0.0.3", "10.0.0.4", "10.0.0.5", "10.0.0.6", "10.0.0.7", "10.0.0.8", "10.0.0.9"), nil,
			[]string{"10.0.0.1:7777", "10.0.0.2:7777", "10.0.0.3:7777", "10.0.0.4:7777", "10.0.0.5:7777", "10.0.0.6:7777", "10.0.0.7:7777", "10.0.0.8:7777"}},
		{"niente", nil, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Candidates(7777, tt.local, tt.public); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Candidates = %q, atteso %q", got, tt.want)
			}
			// Ogni candidato è un indirizzo valido per un link.
			if len(tt.want) > 0 {
				l := JoinLink{Addrs: tt.want, Fingerprint: testFP, Ticket: "t"}
				if err := l.Validate(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
