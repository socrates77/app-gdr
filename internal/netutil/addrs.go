package netutil

import (
	"fmt"
	"net"
	"net/netip"
	"strconv"
)

// maxIPv6Candidates limita gli indirizzi IPv6 nei link: con gli indirizzi
// temporanei (privacy) una macchina può averne parecchi.
const maxIPv6Candidates = 2

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// IsPublic dice se ip è raggiungibile da Internet: unicast globale, non
// privato, non CGNAT.
func IsPublic(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsValid() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !cgnat.Contains(ip)
}

// LocalAddrs elenca gli indirizzi delle interfacce attive, escluso il
// loopback.
func LocalAddrs() ([]netip.Addr, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("interfacce di rete: %w", err)
	}
	var out []netip.Addr
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			if ip, ok := netip.AddrFromSlice(ipn.IP); ok {
				out = append(out, ip.Unmap())
			}
		}
	}
	return out, nil
}

// Candidates compone gli indirizzi host:porta da mettere in un invito, in
// ordine di preferenza (il client li prova comunque tutti in parallelo):
//
//  1. IPv6 globali della macchina (al massimo due);
//  2. indirizzi pubblici: quello indicato a mano (anche un nome DNS) e quello
//     aperto con UPnP;
//  3. IPv4 della rete locale.
//
// Esclusi loopback, link-local e IPv6 locali (ULA); niente doppioni, al
// massimo MaxLinkAddrs.
func Candidates(port int, local []netip.Addr, public []string) []string {
	ps := strconv.Itoa(port)
	var out []string
	seen := make(map[string]bool)
	add := func(a string) {
		if !seen[a] && len(out) < MaxLinkAddrs {
			seen[a] = true
			out = append(out, a)
		}
	}
	v6 := 0
	for _, ip := range local {
		if ip.Is6() && IsPublic(ip) && v6 < maxIPv6Candidates {
			add(net.JoinHostPort(ip.String(), ps))
			v6++
		}
	}
	for _, a := range public {
		add(a)
	}
	for _, ip := range local {
		if ip.Is4() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified() {
			add(net.JoinHostPort(ip.String(), ps))
		}
	}
	return out
}
