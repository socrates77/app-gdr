package bridge

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
)

// Console è un bridge per le prove senza Discord: legge un nome per riga da
// in e scrive su out il link d'invito per quel giocatore, da passargli a
// mano. Lo stesso nome dà sempre la stessa identità, così si prova anche il
// rientro con un secondo invito.
//
// Chi può scrivere su in può far entrare chiunque: va usato solo dal
// terminale del master.
type Console struct {
	in      io.Reader
	out     io.Writer
	invites chan JoinRequest
}

// NewConsole crea il bridge da terminale. La lettura di in parte con
// CreateSession.
func NewConsole(in io.Reader, out io.Writer) *Console {
	return &Console{in: in, out: out, invites: make(chan JoinRequest)}
}

// consoleUserID deriva un ID utente stabile dal nome (senza distinguere
// maiuscole), nel formato accettato dai ticket e diverso da un ID Discord,
// che è solo numerico.
func consoleUserID(name string) string {
	h := sha256.Sum256([]byte(strings.ToLower(name)))
	return "console-" + hex.EncodeToString(h[:8])
}

func (c *Console) CreateSession(ctx context.Context, cfg SessionConfig) (Session, error) {
	fmt.Fprintf(c.out, "  sessione %q aperta: scrivi il nome di un giocatore e premi Invio per il suo link d'invito\n", cfg.Title)
	go c.read(ctx)
	return Session{ID: "console"}, nil
}

// read legge i nomi finché in non finisce o ctx non viene annullato. Una
// lettura bloccata su in resta tale fino alla fine del processo: per il
// terminale va bene.
func (c *Console) read(ctx context.Context) {
	defer close(c.invites)
	sc := bufio.NewScanner(c.in)
	for sc.Scan() {
		name := strings.TrimSpace(sc.Text())
		if name == "" {
			continue
		}
		req := JoinRequest{UserID: consoleUserID(name), Name: name, Ref: name}
		select {
		case c.invites <- req:
		case <-ctx.Done():
			return
		}
	}
}

func (c *Console) Invites() <-chan JoinRequest { return c.invites }

func (c *Console) SendTicket(_ context.Context, req JoinRequest, link string) error {
	_, err := fmt.Fprintf(c.out, "  invito per %s (vale 10 minuti, una volta sola):\n    gdr %q\n", req.Name, link)
	return err
}

func (c *Console) Refuse(_ context.Context, req JoinRequest, reason string) error {
	_, err := fmt.Fprintf(c.out, "  nessun invito per %s: %s\n", req.Name, reason)
	return err
}

func (c *Console) VoiceChannel(Session) (string, error) { return "", nil }

func (c *Console) Close(context.Context, Session) error { return nil }
