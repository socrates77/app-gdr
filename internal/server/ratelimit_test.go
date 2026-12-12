package server

import (
	"errors"
	"testing"
	"time"

	"github.com/coder/websocket"

	"gdr/internal/proto"
)

func TestBucket(t *testing.T) {
	t0 := time.Unix(1000, 0)
	b := newBucket(10, 3, t0)
	for i := range 3 {
		if !b.allow(t0) {
			t.Fatalf("messaggio %d della raffica rifiutato", i)
		}
	}
	if b.allow(t0) {
		t.Fatal("quarto messaggio accettato")
	}
	// Un decimo di secondo dopo c'è un gettone nuovo, uno solo.
	t1 := t0.Add(100 * time.Millisecond)
	if !b.allow(t1) || b.allow(t1) {
		t.Fatal("ricarica sbagliata")
	}
	// Dopo una pausa lunga il secchio è pieno, ma non oltre la raffica.
	t2 := t1.Add(time.Hour)
	for i := range 3 {
		if !b.allow(t2) {
			t.Fatalf("messaggio %d dopo la pausa rifiutato", i)
		}
	}
	if b.allow(t2) {
		t.Fatal("secchio oltre la raffica")
	}
	// Un orologio che torna indietro non regala gettoni.
	if b.allow(t0) {
		t.Fatal("gettone dal passato")
	}
}

// rateServer è un server con un limite stretto: un messaggio al secondo,
// raffiche da tre.
func rateServer(t *testing.T) string {
	return startServer(t, func(c *Config) {
		c.RateLimit = 1
		c.RateBurst = 3
	})
}

// Oltre il limite il messaggio è scartato con un Reject che rimanda al suo
// seq; la connessione resta aperta.
func TestRateLimitReject(t *testing.T) {
	url := rateServer(t)
	c, _ := join(t, url, "Alice", "")
	var seqs []uint64
	for i := range 4 {
		seqs = append(seqs, c.send(proto.Ping{Nonce: int64(i)}))
	}
	pongs, rejected := 0, false
	for pongs < 3 || !rejected {
		msg, err := c.recv()
		if err != nil {
			t.Fatalf("recv: %v (pong %d, rifiuto %v)", err, pongs, rejected)
		}
		switch m := msg.(type) {
		case proto.Pong:
			pongs++
		case proto.Reject:
			if m.Code != proto.CodeRateLimited || m.Ref != seqs[3] {
				t.Fatalf("rifiuto = %+v, atteso %s per seq %d", m, proto.CodeRateLimited, seqs[3])
			}
			rejected = true
		}
	}
	if pongs != 3 {
		t.Fatalf("%d pong", pongs)
	}
}

// Chi continua oltre il limite viene scollegato col motivo rate_limited.
func TestRateLimitKick(t *testing.T) {
	url := rateServer(t)
	c, _ := join(t, url, "Alice", "")
	for i := range 3 + 4 {
		c.send(proto.Ping{Nonce: int64(i)})
	}
	rejects := 0
	for {
		msg, err := c.recv()
		if err == nil {
			if r, ok := msg.(proto.Reject); ok && r.Code == proto.CodeRateLimited {
				rejects++
			}
			continue
		}
		var ce websocket.CloseError
		if !errors.As(err, &ce) || ce.Code != websocket.StatusPolicyViolation || ce.Reason != proto.CodeRateLimited {
			t.Fatalf("chiusura = %v, attesa %q", err, proto.CodeRateLimited)
		}
		break
	}
	if rejects != 3 {
		t.Fatalf("%d rifiuti prima della chiusura, attesi 3", rejects)
	}
	// Si può rientrare: il limite vale per la connessione.
	if _, msg := helloRetry(t, url, proto.Hello{Name: "Alice"}); msg.Type() != proto.TypeWelcome {
		t.Fatalf("rientro: %#v", msg)
	}
}
