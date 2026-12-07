package netutil

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// Limiti di un link d'invito.
const (
	LinkScheme    = "gdr"
	MaxLinkLen    = 4096
	MaxLinkAddrs  = 8
	maxTicketLen  = 2048 // come proto.MaxCredentialLen
	linkHostJoin  = "join"
	linkParamAddr = "addr"
	linkParamFP   = "fp"
	linkParamTk   = "ticket"
)

// JoinLink è un invito a una partita:
//
//	gdr://join?addr=192.168.1.10:7777&addr=[2001:db8::1]:7777&fp=…&ticket=…
//
// Addrs sono gli indirizzi candidati dell'host (si provano in parallelo),
// Fingerprint l'impronta del suo certificato, Ticket l'invito firmato. Il
// link contiene un segreto (il ticket): non va scritto nei log.
type JoinLink struct {
	Addrs       []string
	Fingerprint string
	Ticket      string
}

// String compone il link.
func (l JoinLink) String() string {
	q := url.Values{}
	for _, a := range l.Addrs {
		q.Add(linkParamAddr, a)
	}
	q.Set(linkParamFP, l.Fingerprint)
	q.Set(linkParamTk, l.Ticket)
	u := url.URL{Scheme: LinkScheme, Host: linkHostJoin, RawQuery: q.Encode()}
	return u.String()
}

// Validate controlla indirizzi, impronta e ticket.
func (l JoinLink) Validate() error {
	if len(l.Addrs) == 0 || len(l.Addrs) > MaxLinkAddrs {
		return fmt.Errorf("link: servono da 1 a %d indirizzi, ce ne sono %d", MaxLinkAddrs, len(l.Addrs))
	}
	for _, a := range l.Addrs {
		h, p, err := net.SplitHostPort(a)
		if err != nil || h == "" || p == "" {
			return fmt.Errorf("link: indirizzo %q non valido", a)
		}
	}
	if _, err := ParseFingerprint(l.Fingerprint); err != nil {
		return fmt.Errorf("link: %w", err)
	}
	if l.Ticket == "" || len(l.Ticket) > maxTicketLen {
		return errors.New("link: ticket mancante o troppo lungo")
	}
	return nil
}

// IsJoinLink dice se s sembra un link gdr:// (per distinguerlo dalle
// opzioni sulla riga di comando).
func IsJoinLink(s string) bool {
	return len(s) > len(LinkScheme)+1 && strings.EqualFold(s[:len(LinkScheme)+1], LinkScheme+":")
}

// ParseJoinLink legge e valida un link d'invito. Gli errori non riportano
// il link, che contiene il ticket.
func ParseJoinLink(s string) (JoinLink, error) {
	if len(s) > MaxLinkLen {
		return JoinLink{}, errors.New("link troppo lungo")
	}
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		return JoinLink{}, errors.New("link non valido")
	}
	// Alcuni sistemi aggiungono una barra: gdr://join/?…
	if !strings.EqualFold(u.Scheme, LinkScheme) || !strings.EqualFold(u.Host, linkHostJoin) ||
		(u.Path != "" && u.Path != "/") || u.User != nil || u.Fragment != "" {
		return JoinLink{}, errors.New("link non valido: atteso gdr://join?…")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return JoinLink{}, errors.New("link non valido: parametri illeggibili")
	}
	for k, v := range q {
		switch k {
		case linkParamAddr:
		case linkParamFP, linkParamTk:
			if len(v) != 1 {
				return JoinLink{}, fmt.Errorf("link non valido: parametro %q ripetuto", k)
			}
		default:
			return JoinLink{}, fmt.Errorf("link non valido: parametro %q sconosciuto", k)
		}
	}
	l := JoinLink{Addrs: q[linkParamAddr], Fingerprint: q.Get(linkParamFP), Ticket: q.Get(linkParamTk)}
	if err := l.Validate(); err != nil {
		return JoinLink{}, err
	}
	return l, nil
}
