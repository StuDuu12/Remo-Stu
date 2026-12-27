package localnet

import (
	"net"
	"net/netip"
	"slices"
	"strings"
)

type Candidate struct {
	Name   string
	IP     netip.Addr
	Subnet netip.Prefix
	// Tailnet marks the address that Tailscale gives this computer. Only
	// devices in the same tailnet reach it, from any network.
	Tailnet bool
}

// Tailnet has the addresses that Tailscale gives to devices. Internet providers
// use the same range, so the name of the interface counts too.
var Tailnet = netip.MustParsePrefix("100.64.0.0/10")

// candidate accepts private addresses and the one from Tailscale. Its interface
// is called Tailscale on Windows and tailscale0 on Linux.
func candidate(name string, prefix netip.Prefix) (Candidate, bool) {
	ip := prefix.Addr()
	switch {
	case !ip.Is4():
		return Candidate{}, false
	case ip.IsPrivate():
		return Candidate{Name: name, IP: ip, Subnet: prefix.Masked()}, true
	case Tailnet.Contains(ip) && strings.HasPrefix(strings.ToLower(name), "tailscale"):
		// The interface itself reports a single address.
		return Candidate{Name: name, IP: ip, Subnet: Tailnet, Tailnet: true}, true
	}
	return Candidate{}, false
}

// OnlyInternet reports whether this computer is online but not in a local
// network, which is usual for a rented server. Call it when Candidates finds
// nothing.
func OnlyInternet() bool {
	addresses, err := net.InterfaceAddrs()
	return err == nil && onlyInternet(addresses)
}

func onlyInternet(addresses []net.Addr) bool {
	found := false
	for _, address := range addresses {
		prefix, err := netip.ParsePrefix(address.String())
		if err != nil || !prefix.Addr().Is4() {
			continue
		}
		if prefix.Addr().IsPrivate() {
			return false
		}
		// Windows gives itself a link-local address while a cable is unplugged.
		found = found || prefix.Addr().IsGlobalUnicast()
	}
	return found
}

func Candidates() ([]Candidate, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var networks []Candidate
	seen := make(map[netip.Addr]bool)
	for _, nic := range interfaces {
		if nic.Flags&net.FlagUp == 0 || nic.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, err := nic.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			prefix, err := netip.ParsePrefix(address.String())
			network, ok := candidate(nic.Name, prefix)
			if err != nil || !ok || seen[network.IP] {
				continue
			}
			networks = append(networks, network)
			seen[network.IP] = true
		}
	}

	// A connected UDP socket asks the OS for its preferred route without sending.
	probe, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(netip.MustParseAddrPort("192.0.2.1:9")))
	if err == nil {
		preferred := probe.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
		probe.Close()
		if index := slices.IndexFunc(networks, func(network Candidate) bool { return network.IP == preferred }); index > 0 {
			networks[0], networks[index] = networks[index], networks[0]
		}
	}
	// The local network needs no extra app on the phone, so it comes first.
	slices.SortStableFunc(networks, func(a, b Candidate) int {
		switch {
		case a.Tailnet == b.Tailnet:
			return 0
		case a.Tailnet:
			return 1
		}
		return -1
	})
	return networks, nil
}
