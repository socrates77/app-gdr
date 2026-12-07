package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strconv"
	"sync/atomic"
	"time"

	"gdr/internal/netutil"
)

// upnpTimeout è il tempo massimo per trovare il router e aprire la porta.
const upnpTimeout = 10 * time.Second

// hostAddrs sono gli indirizzi candidati dell'host da mettere negli inviti.
// Cambiano quando UPnP apre la porta; si leggono da qualunque goroutine.
type hostAddrs struct{ p atomic.Pointer[[]string] }

func (h *hostAddrs) Get() []string {
	if a := h.p.Load(); a != nil {
		return *a
	}
	return nil
}

func (h *hostAddrs) set(a []string) { h.p.Store(&a) }

// specificListen dice se l'host ascolta su un indirizzo preciso (e quale),
// invece che su tutte le interfacce.
func specificListen(listen string) (string, bool) {
	h, _, err := net.SplitHostPort(listen)
	if err != nil || h == "" || h == "0.0.0.0" || h == "::" {
		return "", false
	}
	return h, true
}

// joinAddrs restituisce gli indirizzi da comunicare ai giocatori: quello di
// ascolto se è specifico, altrimenti i candidati della macchina (IPv6
// globali, indirizzi pubblici, LAN). public sono gli indirizzi pubblici noti
// (--public, UPnP).
func joinAddrs(listen string, port int, public []string) []string {
	if h, ok := specificListen(listen); ok {
		return append([]string{net.JoinHostPort(h, strconv.Itoa(port))}, public...)
	}
	local, err := netutil.LocalAddrs()
	if err != nil {
		slog.Warn("indirizzi locali", "err", err)
	}
	return netutil.Candidates(port, local, public)
}

// exposeHost calcola gli indirizzi dell'host e, se ascolta su tutte le
// interfacce e UPnP non è disattivato, apre la porta sul router. Chiama
// announce a ogni cambiamento degli indirizzi. Ritorna quando ctx viene
// annullato, dopo aver richiuso la porta sul router.
func exposeHost(ctx context.Context, opts options, port int, addrs *hostAddrs,
	announce func([]string), log *slog.Logger) {
	var public []string
	if opts.public != "" {
		public = append(public, opts.public)
	}
	addrs.set(joinAddrs(opts.host, port, public))
	announce(addrs.Get())

	if _, specific := specificListen(opts.host); specific || opts.noUPnP {
		<-ctx.Done()
		return
	}
	dctx, cancel := context.WithTimeout(ctx, upnpTimeout)
	pm, err := openRouterPort(dctx, port, log)
	cancel()
	if err != nil {
		if ctx.Err() == nil {
			log.Info("porta non aperta sul router: in LAN si gioca lo stesso; da fuori serve il port forwarding a mano (--public)",
				"err", err)
		}
		<-ctx.Done()
		return
	}
	log.Info("porta aperta sul router con UPnP", "indirizzo", pm.Public.String())
	addrs.set(joinAddrs(opts.host, port, append(public, pm.Public.String())))
	announce(addrs.Get())
	pm.Keep(ctx)
}

func openRouterPort(ctx context.Context, port int, log *slog.Logger) (*netutil.PortMapping, error) {
	if port <= 0 || port > 65535 {
		return nil, errors.New("porta non valida")
	}
	m, err := netutil.DiscoverUPnP(ctx)
	if err != nil {
		return nil, err
	}
	return netutil.OpenPort(ctx, m, uint16(port), log)
}

// printJoinInfo scrive come far entrare i giocatori.
func printJoinInfo(w io.Writer, devNames, devInv bool, fp string, addrs []string) {
	if devNames {
		for _, a := range addrs {
			fmt.Fprintf(w, "  i giocatori si collegano con: gdr --join %s --fp %s --name <nome>\n", a, fp)
		}
		return
	}
	fmt.Fprintf(w, "  indirizzi per gli inviti: %v\n", addrs)
	if devInv {
		return
	}
	fmt.Fprintln(w, "  i giocatori entrano con un invito; per le prove senza Discord avvia l'host con --dev-invites (link dal terminale) o --dev-name-join")
}
