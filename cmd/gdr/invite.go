package main

import (
	"fmt"

	"gdr/internal/bridge"
	"gdr/internal/netutil"
)

// ticketIssuer crea ticket firmati; è *server.Server.
type ticketIssuer interface {
	IssueTicket(userID, name string) (string, error)
}

// inviteFunc compone i link d'invito con gli indirizzi correnti dell'host,
// l'impronta del certificato e un ticket nuovo per il giocatore.
func inviteFunc(tk ticketIssuer, fp string, addrs *hostAddrs) bridge.InviteFunc {
	return func(userID, name string) (string, error) {
		a := addrs.Get()
		if len(a) == 0 {
			return "", fmt.Errorf("nessun indirizzo dell'host: %w", bridge.ErrUnavailable)
		}
		t, err := tk.IssueTicket(userID, name)
		if err != nil {
			return "", err
		}
		l := netutil.JoinLink{Addrs: a, Fingerprint: fp, Ticket: t}
		if err := l.Validate(); err != nil {
			return "", err
		}
		return l.String(), nil
	}
}
