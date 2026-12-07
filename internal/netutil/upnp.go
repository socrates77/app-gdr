package netutil

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"time"

	"github.com/huin/goupnp/dcps/internetgateway2"
)

// Valori della mappatura UPnP.
const (
	DefaultLease     = time.Hour
	mappingDesc      = "gdr (partita di gioco di ruolo)"
	unmapTimeout     = 3 * time.Second
	minRenewInterval = 30 * time.Second
)

// ErrNotPublic indica che il router ha un indirizzo esterno privato (doppio
// NAT o CGNAT): la porta aperta sul router non è raggiungibile da Internet.
var ErrNotPublic = errors.New("il router non ha un indirizzo pubblico (doppio NAT o CGNAT)")

// Mapper apre e chiude una porta TCP sul router verso questa macchina.
// L'implementazione vera è UPnP; i test ne usano una finta.
type Mapper interface {
	ExternalIP(ctx context.Context) (netip.Addr, error)
	// AddMapping inoltra la porta esterna port alla stessa porta di questa
	// macchina, per lease (0 = senza scadenza).
	AddMapping(ctx context.Context, port uint16, lease time.Duration) error
	DeleteMapping(ctx context.Context, port uint16) error
}

// PortMapping è una porta aperta sul router.
type PortMapping struct {
	Public netip.AddrPort // indirizzo da dare ai giocatori
	m      Mapper
	port   uint16
	lease  time.Duration // 0 = permanente
	renew  time.Duration // intervallo dei rinnovi
	log    *slog.Logger
}

// OpenPort apre port sul router e ne legge l'indirizzo pubblico. Prova una
// mappatura a scadenza (rinnovata da Keep) e, se il router accetta solo
// mappature permanenti, una permanente. Se l'indirizzo esterno non è
// pubblico richiude la porta e restituisce ErrNotPublic.
func OpenPort(ctx context.Context, m Mapper, port uint16, log *slog.Logger) (*PortMapping, error) {
	lease := DefaultLease
	if err := m.AddMapping(ctx, port, lease); err != nil {
		log.Debug("mappatura a scadenza rifiutata, provo permanente", "err", err)
		lease = 0
		if err := m.AddMapping(ctx, port, 0); err != nil {
			return nil, fmt.Errorf("apertura della porta %d sul router: %w", port, err)
		}
	}
	pm := &PortMapping{m: m, port: port, lease: lease, renew: max(lease/2, minRenewInterval), log: log}
	ip, err := m.ExternalIP(ctx)
	if err == nil && !IsPublic(ip) {
		err = fmt.Errorf("%w: %s", ErrNotPublic, ip)
	}
	if err != nil {
		pm.close()
		return nil, err
	}
	pm.Public = netip.AddrPortFrom(ip, port)
	return pm, nil
}

// Keep rinnova la mappatura a metà della sua durata finché ctx non viene
// annullato, poi la toglie dal router.
func (pm *PortMapping) Keep(ctx context.Context) {
	defer pm.close()
	if pm.lease == 0 {
		<-ctx.Done()
		return
	}
	t := time.NewTicker(pm.renew)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := pm.m.AddMapping(ctx, pm.port, pm.lease); err != nil && ctx.Err() == nil {
				pm.log.Warn("rinnovo della porta sul router non riuscito", "porta", pm.port, "err", err)
			}
		}
	}
}

func (pm *PortMapping) close() {
	ctx, cancel := context.WithTimeout(context.Background(), unmapTimeout)
	defer cancel()
	if err := pm.m.DeleteMapping(ctx, pm.port); err != nil {
		pm.log.Warn("chiusura della porta sul router non riuscita", "porta", pm.port, "err", err)
	}
}

// --- UPnP ---

// igdClient è ciò che serve dei servizi WANIPConnection1/2 e
// WANPPPConnection1 di goupnp, che hanno gli stessi metodi.
type igdClient interface {
	AddPortMappingCtx(ctx context.Context, remoteHost string, extPort uint16, proto string,
		intPort uint16, intClient string, enabled bool, desc string, lease uint32) error
	DeletePortMappingCtx(ctx context.Context, remoteHost string, extPort uint16, proto string) error
	GetExternalIPAddressCtx(ctx context.Context) (string, error)
	LocalAddr() net.IP
}

type upnpMapper struct{ c igdClient }

// DiscoverUPnP cerca sulla rete locale un router con UPnP IGD (circa due
// secondi). Preferisce WANIPConnection2, poi WANIPConnection1, poi
// WANPPPConnection1.
func DiscoverUPnP(ctx context.Context) (Mapper, error) {
	type found struct {
		rank int
		c    igdClient
		err  error
	}
	ch := make(chan found, 3)
	go func() {
		cs, _, err := internetgateway2.NewWANIPConnection2ClientsCtx(ctx)
		f := found{rank: 0, err: err}
		if len(cs) > 0 {
			f.c = cs[0]
		}
		ch <- f
	}()
	go func() {
		cs, _, err := internetgateway2.NewWANIPConnection1ClientsCtx(ctx)
		f := found{rank: 1, err: err}
		if len(cs) > 0 {
			f.c = cs[0]
		}
		ch <- f
	}()
	go func() {
		cs, _, err := internetgateway2.NewWANPPPConnection1ClientsCtx(ctx)
		f := found{rank: 2, err: err}
		if len(cs) > 0 {
			f.c = cs[0]
		}
		ch <- f
	}()
	var best igdClient
	bestRank := 3
	var errs []error
	for range 3 {
		f := <-ch
		if f.err != nil {
			errs = append(errs, f.err)
		}
		if f.c != nil && f.rank < bestRank {
			best, bestRank = f.c, f.rank
		}
	}
	if best == nil {
		if len(errs) > 0 {
			return nil, fmt.Errorf("ricerca UPnP: %w", errors.Join(errs...))
		}
		return nil, errors.New("nessun router con UPnP trovato")
	}
	return upnpMapper{c: best}, nil
}

func (u upnpMapper) ExternalIP(ctx context.Context) (netip.Addr, error) {
	s, err := u.c.GetExternalIPAddressCtx(ctx)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("indirizzo esterno: %w", err)
	}
	ip, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("indirizzo esterno %q: %w", s, err)
	}
	return ip.Unmap(), nil
}

func (u upnpMapper) AddMapping(ctx context.Context, port uint16, lease time.Duration) error {
	local := u.c.LocalAddr()
	if local == nil {
		return errors.New("indirizzo locale verso il router sconosciuto")
	}
	return u.c.AddPortMappingCtx(ctx, "", port, "TCP", port, local.String(), true, mappingDesc,
		uint32(lease/time.Second))
}

func (u upnpMapper) DeleteMapping(ctx context.Context, port uint16) error {
	return u.c.DeletePortMappingCtx(ctx, "", port, "TCP")
}
