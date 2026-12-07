package server

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Durate predefinite delle credenziali.
const (
	DefaultTicketTTL  = 10 * time.Minute
	DefaultSessionTTL = 24 * time.Hour
	MaxUserIDLen      = 64
	ticketVersion     = 1
	defaultTicketName = "Giocatore"
)

// Errori di verifica dei ticket. Al client arriva solo un generico
// "ticket non valido"; il dettaglio resta nel log dell'host (senza il
// ticket).
var (
	errTicketMalformed = errors.New("ticket malformato")
	errTicketSignature = errors.New("firma del ticket non valida")
	errTicketSession   = errors.New("ticket di un'altra sessione")
	errTicketExpired   = errors.New("ticket scaduto")
	errTicketUsed      = errors.New("ticket già usato")
)

// ticketClaims è il contenuto firmato di un ticket.
type ticketClaims struct {
	V       int    `json:"v"`
	Session string `json:"sid"`
	UserID  string `json:"uid"`  // ID Discord, già verificato da Discord
	Name    string `json:"name"` // nome da mostrare
	Expires int64  `json:"exp"`  // Unix, secondi
	Nonce   string `json:"n"`    // casuale: rende il ticket monouso
}

// tickets firma e verifica i ticket di una sessione. La chiave nasce e muore
// con l'host: chiudere la sessione invalida tutti i ticket. È immutabile
// dopo la creazione, quindi si può usare da qualunque goroutine; il
// registro dei ticket usati lo tiene invece la goroutine di Run.
type tickets struct {
	priv    ed25519.PrivateKey
	pub     ed25519.PublicKey
	session string
	ttl     time.Duration
}

func newTickets(ttl time.Duration) (*tickets, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("chiave dei ticket: %w", err)
	}
	sid := make([]byte, 16)
	if _, err := rand.Read(sid); err != nil {
		return nil, fmt.Errorf("ID di sessione: %w", err)
	}
	return &tickets{priv: priv, pub: pub, session: hex.EncodeToString(sid), ttl: ttl}, nil
}

// issue firma un ticket per l'utente userID, valido ttl da now. Il ticket è
// "payload.firma", entrambi in base64url.
func (t *tickets) issue(userID, name string, now time.Time) (string, error) {
	if err := validUserID(userID); err != nil {
		return "", err
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("nonce del ticket: %w", err)
	}
	payload, err := json.Marshal(ticketClaims{
		V:       ticketVersion,
		Session: t.session,
		UserID:  userID,
		Name:    displayName(name),
		Expires: now.Add(t.ttl).Unix(),
		Nonce:   base64.RawURLEncoding.EncodeToString(nonce),
	})
	if err != nil {
		return "", fmt.Errorf("ticket: %w", err)
	}
	sig := ed25519.Sign(t.priv, payload)
	enc := base64.RawURLEncoding
	return enc.EncodeToString(payload) + "." + enc.EncodeToString(sig), nil
}

// verify controlla firma, sessione e scadenza. Che il ticket non sia già
// stato usato lo controlla il chiamante con il nonce.
func (t *tickets) verify(ticket string, now time.Time) (ticketClaims, error) {
	p64, s64, ok := strings.Cut(ticket, ".")
	if !ok {
		return ticketClaims{}, errTicketMalformed
	}
	enc := base64.RawURLEncoding
	payload, err := enc.DecodeString(p64)
	if err != nil {
		return ticketClaims{}, errTicketMalformed
	}
	sig, err := enc.DecodeString(s64)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ticketClaims{}, errTicketMalformed
	}
	// La firma si verifica prima di interpretare il contenuto.
	if !ed25519.Verify(t.pub, payload, sig) {
		return ticketClaims{}, errTicketSignature
	}
	var c ticketClaims
	if err := json.Unmarshal(payload, &c); err != nil || c.V != ticketVersion || c.Nonce == "" {
		return ticketClaims{}, errTicketMalformed
	}
	if c.Session != t.session {
		return ticketClaims{}, errTicketSession
	}
	if validUserID(c.UserID) != nil {
		return ticketClaims{}, errTicketMalformed
	}
	if !now.Before(time.Unix(c.Expires, 0)) {
		return ticketClaims{}, errTicketExpired
	}
	return c, nil
}

func validUserID(id string) error {
	if id == "" || len(id) > MaxUserIDLen {
		return fmt.Errorf("ID utente vuoto o più lungo di %d byte", MaxUserIDLen)
	}
	for _, r := range id {
		if r > unicode.MaxASCII || !unicode.IsPrint(r) || r == ' ' {
			return errors.New("ID utente con caratteri non ammessi")
		}
	}
	return nil
}

// displayName rende presentabile un nome che arriva da fuori (es. il nome
// Discord): toglie i caratteri non stampabili e lo accorcia a MaxNameLen.
func displayName(n string) string {
	var b strings.Builder
	count := 0
	for _, r := range strings.TrimSpace(n) {
		if count == MaxNameLen {
			break
		}
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			continue
		}
		b.WriteRune(r)
		count++
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return defaultTicketName
	}
	return out
}

// newSecret genera un token di sessione casuale e l'hash con cui l'host lo
// ricorda: il token in chiaro esiste solo nel Welcome.
func newSecret() (string, [32]byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", [32]byte{}, fmt.Errorf("token di sessione: %w", err)
	}
	tok := base64.RawURLEncoding.EncodeToString(b)
	return tok, sha256.Sum256([]byte(tok)), nil
}
