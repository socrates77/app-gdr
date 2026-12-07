package bridge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// recorder è un Bridge finto che registra le risposte.
type recorder struct {
	invites   chan JoinRequest
	createErr error

	mu      sync.Mutex
	created []SessionConfig
	sent    map[string]string // Ref → link
	refused map[string]string // Ref → motivo
	closed  int
}

func newRecorder() *recorder {
	return &recorder{invites: make(chan JoinRequest), sent: map[string]string{}, refused: map[string]string{}}
}

func (r *recorder) CreateSession(_ context.Context, cfg SessionConfig) (Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.createErr != nil {
		return Session{}, r.createErr
	}
	r.created = append(r.created, cfg)
	return Session{ID: "s1"}, nil
}

func (r *recorder) Invites() <-chan JoinRequest { return r.invites }

func (r *recorder) SendTicket(_ context.Context, req JoinRequest, link string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent[req.Ref] = link
	return nil
}

func (r *recorder) Refuse(_ context.Context, req JoinRequest, reason string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.refused[req.Ref] = reason
	return nil
}

func (r *recorder) VoiceChannel(Session) (string, error) { return "https://voce.example/1", nil }

func (r *recorder) Close(_ context.Context, s Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.ID != "s1" {
		return fmt.Errorf("sessione %q sconosciuta", s.ID)
	}
	r.closed++
	return nil
}

func (r *recorder) snapshot() (sent, refused map[string]string, closed int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	sent, refused = map[string]string{}, map[string]string{}
	for k, v := range r.sent {
		sent[k] = v
	}
	for k, v := range r.refused {
		refused[k] = v
	}
	return sent, refused, r.closed
}

// syncBuffer è un log condiviso tra goroutine.
type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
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

const secretLink = "gdr://join?ticket=SEGRETO"

func TestRun(t *testing.T) {
	r := newRecorder()
	var logs syncBuffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	invite := func(userID, name string) (string, error) {
		switch name {
		case "Presto":
			return "", fmt.Errorf("indirizzi: %w", ErrUnavailable)
		case "Rotto":
			return "", errors.New("firma fallita")
		}
		return secretLink + "&u=" + userID, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, r, SessionConfig{Title: "Prova"}, invite, log) }()

	for _, req := range []JoinRequest{
		{UserID: "1001", Name: "Alice", Ref: "a"},
		{UserID: "1002", Name: "Presto", Ref: "p"},
		{UserID: "1003", Name: "Rotto", Ref: "r"},
	} {
		r.invites <- req
	}
	// Una richiesta in più garantisce che le tre precedenti siano servite:
	// Run le serve una alla volta.
	r.invites <- JoinRequest{UserID: "1004", Name: "Bob", Ref: "b"}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run = %v", err)
	}

	sent, refused, closed := r.snapshot()
	if sent["a"] != secretLink+"&u=1001" {
		t.Fatalf("link per Alice = %q", sent["a"])
	}
	if refused["p"] != ReasonUnavailable || refused["r"] != ReasonFailed {
		t.Fatalf("rifiuti = %v", refused)
	}
	if closed != 1 {
		t.Fatalf("sessione chiusa %d volte", closed)
	}
	if l := logs.String(); strings.Contains(l, "SEGRETO") {
		t.Fatalf("il link è finito nel log:\n%s", l)
	} else if !strings.Contains(l, "voce.example") {
		t.Fatalf("manca il canale vocale nel log:\n%s", l)
	}
}

// Quando il bridge chiude Invites, Run esce e chiude la sessione.
func TestRunInvitesClosed(t *testing.T) {
	r := newRecorder()
	close(r.invites)
	err := Run(context.Background(), r, SessionConfig{}, func(string, string) (string, error) { return "", nil },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, closed := r.snapshot(); closed != 1 {
		t.Fatalf("sessione chiusa %d volte", closed)
	}
}

func TestRunCreateFails(t *testing.T) {
	r := newRecorder()
	r.createErr = errors.New("discord giù")
	err := Run(context.Background(), r, SessionConfig{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err == nil || !strings.Contains(err.Error(), "discord giù") {
		t.Fatalf("Run = %v", err)
	}
	if _, _, closed := r.snapshot(); closed != 0 {
		t.Fatal("chiusa una sessione mai aperta")
	}
}

func TestConsole(t *testing.T) {
	in := strings.NewReader("Alice\n\n  bob  \nALICE\n")
	var out syncBuffer
	c := NewConsole(in, &out)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := c.CreateSession(ctx, SessionConfig{Title: "Prova"}); err != nil {
		t.Fatal(err)
	}
	var got []JoinRequest
	timeout := time.After(2 * time.Second)
	for done := false; !done; {
		select {
		case req, ok := <-c.Invites():
			if !ok {
				done = true
				break
			}
			got = append(got, req)
		case <-timeout:
			t.Fatal("richieste non arrivate")
		}
	}
	if len(got) != 3 || got[0].Name != "Alice" || got[1].Name != "bob" || got[2].Name != "ALICE" {
		t.Fatalf("richieste = %+v", got)
	}
	// Stesso nome, stessa identità; nomi diversi, identità diverse.
	if got[0].UserID != got[2].UserID || got[0].UserID == got[1].UserID {
		t.Fatalf("identità = %q %q %q", got[0].UserID, got[1].UserID, got[2].UserID)
	}
	if !strings.HasPrefix(got[0].UserID, "console-") || len(got[0].UserID) > 64 {
		t.Fatalf("UserID = %q", got[0].UserID)
	}

	if err := c.SendTicket(ctx, got[0], secretLink); err != nil {
		t.Fatal(err)
	}
	if err := c.Refuse(ctx, got[1], ReasonUnavailable); err != nil {
		t.Fatal(err)
	}
	o := out.String()
	if !strings.Contains(o, `gdr "`+secretLink+`"`) || !strings.Contains(o, "nessun invito per bob") {
		t.Fatalf("uscita:\n%s", o)
	}
}

// Con ctx annullato la console smette di consegnare richieste.
func TestConsoleStops(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	c := NewConsole(pr, io.Discard)
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := c.CreateSession(ctx, SessionConfig{}); err != nil {
		t.Fatal(err)
	}
	cancel()
	go func() {
		_, _ = io.WriteString(pw, "Alice\n")
		pw.Close()
	}()
	select {
	case _, ok := <-c.Invites():
		if ok {
			// La richiesta può essere già stata letta prima di vedere
			// l'annullamento; dopo, il canale si chiude.
			if _, ok := <-c.Invites(); ok {
				t.Fatal("altre richieste dopo l'annullamento")
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("il canale non si è chiuso")
	}
}
