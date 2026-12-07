package netutil

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

func newCert(t *testing.T) SessionCert {
	t.Helper()
	sc, err := NewSessionCert(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

func TestSessionCert(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	sc, err := NewSessionCert(now)
	if err != nil {
		t.Fatal(err)
	}
	if got := Fingerprint(sc.Cert.Certificate[0]); got != sc.Fingerprint {
		t.Fatalf("impronta %q, ricalcolata %q", sc.Fingerprint, got)
	}
	if len(sc.Fingerprint) != 43 {
		t.Fatalf("impronta di %d caratteri", len(sc.Fingerprint))
	}
	if !sc.Cert.Leaf.NotAfter.Equal(now.Add(CertValidity)) || sc.Cert.Leaf.NotBefore.After(now) {
		t.Fatalf("validità %v – %v", sc.Cert.Leaf.NotBefore, sc.Cert.Leaf.NotAfter)
	}
	if other := newCert(t); other.Fingerprint == sc.Fingerprint {
		t.Fatal("due certificati con la stessa impronta")
	}
}

func TestParseFingerprint(t *testing.T) {
	good := newCert(t).Fingerprint
	tests := []struct {
		name string
		fp   string
		ok   bool
	}{
		{"valida", good, true},
		{"vuota", "", false},
		{"corta", good[:42], false},
		{"lunga", good + "A", false},
		{"carattere non base64url", "+" + good[1:], false},
		{"esadecimale", strings.Repeat("ab", 32), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseFingerprint(tt.fp)
			if (err == nil) != tt.ok {
				t.Fatalf("ParseFingerprint(%q) = %v", tt.fp, err)
			}
			if _, err := PinnedClientConfig(tt.fp); (err == nil) != tt.ok {
				t.Fatalf("PinnedClientConfig(%q) = %v", tt.fp, err)
			}
		})
	}
}

// handshake fa un handshake TLS in memoria tra un host con sc e un client
// che si aspetta l'impronta fp.
func handshake(t *testing.T, sc SessionCert, fp string) error {
	t.Helper()
	cfg, err := PinnedClientConfig(fp)
	if err != nil {
		t.Fatal(err)
	}
	cli, srv := net.Pipe()
	defer cli.Close()
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	srvErr := make(chan error, 1)
	go func() {
		s := tls.Server(srv, sc.ServerConfig())
		err := s.HandshakeContext(ctx)
		srv.Close() // sblocca il client se l'host abbandona
		srvErr <- err
	}()
	c := tls.Client(cli, cfg)
	err = c.HandshakeContext(ctx)
	cli.Close()
	<-srvErr
	return err
}

func TestPinning(t *testing.T) {
	host := newCert(t)
	if err := handshake(t, host, host.Fingerprint); err != nil {
		t.Fatalf("impronta giusta: %v", err)
	}
	// Un altro certificato (es. un intermediario) viene rifiutato.
	attacker := newCert(t)
	if err := handshake(t, attacker, host.Fingerprint); !errors.Is(err, ErrPinMismatch) {
		t.Fatalf("impronta sbagliata: err = %v, atteso ErrPinMismatch", err)
	}
}

func TestServerOnlyTLS13(t *testing.T) {
	host := newCert(t)
	cli, srv := net.Pipe()
	defer cli.Close()
	defer srv.Close()
	go func() {
		_ = tls.Server(srv, host.ServerConfig()).Handshake()
		srv.Close()
	}()
	c := tls.Client(cli, &tls.Config{InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12}) //nolint:gosec // test
	if err := c.Handshake(); err == nil {
		t.Fatal("handshake TLS 1.2 accettato")
	}
}
