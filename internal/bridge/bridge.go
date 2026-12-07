// Package bridge collega l'host a un servizio esterno (Discord) che
// verifica l'identità dei giocatori e recapita loro gli inviti. Il bridge
// non trasporta mai lo stato di gioco: consegna solo il link gdr:// con il
// ticket, e il gioco passa poi dal collegamento diretto con l'host.
package bridge

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// closeTimeout è il tempo concesso per chiudere la sessione sul servizio
// esterno (canale vocale, messaggio) quando l'host si ferma.
const closeTimeout = 5 * time.Second

// SessionConfig descrive la sessione da aprire.
type SessionConfig struct {
	Title string // nome della sessione, mostrato ai giocatori
}

// Session è una sessione aperta sul servizio esterno. ID è opaco: lo usa
// solo l'implementazione.
type Session struct {
	ID string
}

// JoinRequest è un giocatore già verificato (e ammesso) che chiede di
// entrare. L'ammissione dei giocatori sconosciuti avviene dentro
// l'implementazione: Invites consegna solo chi può entrare.
type JoinRequest struct {
	// UserID è l'identità verificata dal servizio (l'ID Discord). Resta
	// sull'host: entra nel ticket, mai nel protocollo di gioco.
	UserID string
	Name   string // nome da mostrare
	// Ref collega la risposta alla richiesta (per Discord, l'interazione);
	// è opaco e lo usa solo l'implementazione.
	Ref string
}

// Bridge è il servizio che fa entrare i giocatori. Le implementazioni sono
// il bot Discord e, per le prove, la console.
type Bridge interface {
	// CreateSession apre la sessione: messaggio con il bottone Unisciti e
	// canale vocale.
	CreateSession(ctx context.Context, cfg SessionConfig) (Session, error)
	// Invites consegna le richieste di ingresso; si chiude quando il bridge
	// non ne produrrà altre.
	Invites() <-chan JoinRequest
	// SendTicket recapita in privato al giocatore il link d'invito, che
	// contiene il ticket: non va scritto nei log.
	SendTicket(ctx context.Context, req JoinRequest, link string) error
	// Refuse dice al giocatore che ora non può entrare, con un motivo
	// leggibile.
	Refuse(ctx context.Context, req JoinRequest, reason string) error
	// VoiceChannel restituisce il link al canale vocale della sessione
	// ("" se non c'è).
	VoiceChannel(s Session) (string, error)
	// Close chiude la sessione: il canale vocale sparisce e il bottone non
	// funziona più.
	Close(ctx context.Context, s Session) error
}

// InviteFunc crea il link d'invito (con un ticket nuovo) per un giocatore.
type InviteFunc func(userID, name string) (string, error)

// ErrUnavailable indica che ora l'host non può creare inviti (per esempio
// perché non conosce ancora i propri indirizzi). Il motivo viene mostrato
// al giocatore.
var ErrUnavailable = errors.New("host non pronto")

// Reason* sono i motivi di rifiuto mostrati ai giocatori.
const (
	ReasonUnavailable = "l'host non è ancora pronto: riprova tra qualche secondo"
	ReasonFailed      = "l'host non è riuscito a creare l'invito"
)

// Run apre la sessione su b e risponde alle richieste di ingresso con un
// link creato da invite, finché ctx non viene annullato o il bridge non
// chiude Invites. Le richieste si servono una alla volta. All'uscita chiude
// la sessione. Il link non compare mai nel log.
func Run(ctx context.Context, b Bridge, cfg SessionConfig, invite InviteFunc, log *slog.Logger) error {
	s, err := b.CreateSession(ctx, cfg)
	if err != nil {
		return fmt.Errorf("apertura della sessione: %w", err)
	}
	defer func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
		defer cancel()
		if err := b.Close(cctx, s); err != nil {
			log.Warn("chiusura della sessione", "err", err)
		}
	}()
	if voice, err := b.VoiceChannel(s); err != nil {
		log.Warn("canale vocale", "err", err)
	} else if voice != "" {
		log.Info("canale vocale della sessione", "link", voice)
	}

	invites := b.Invites()
	for {
		select {
		case <-ctx.Done():
			return nil
		case req, ok := <-invites:
			if !ok {
				return nil
			}
			answer(ctx, b, req, invite, log)
		}
	}
}

// answer risponde a una richiesta. Gli errori finiscono nel log senza il
// link né il ticket.
func answer(ctx context.Context, b Bridge, req JoinRequest, invite InviteFunc, log *slog.Logger) {
	link, err := invite(req.UserID, req.Name)
	if err != nil {
		reason := ReasonFailed
		if errors.Is(err, ErrUnavailable) {
			reason = ReasonUnavailable
		}
		log.Warn("invito non creato", "giocatore", req.Name, "err", err)
		if err := b.Refuse(ctx, req, reason); err != nil && ctx.Err() == nil {
			log.Warn("risposta al giocatore non recapitata", "giocatore", req.Name, "err", err)
		}
		return
	}
	if err := b.SendTicket(ctx, req, link); err != nil {
		if ctx.Err() == nil {
			log.Warn("invito non recapitato", "giocatore", req.Name, "err", err)
		}
		return
	}
	log.Info("invito inviato", "giocatore", req.Name)
}
