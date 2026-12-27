package localnet

import (
	"net"
	"net/netip"
	"testing"
)

func TestTailscaleIsALocalNetwork(t *testing.T) {
	for _, tc := range []struct{ name, address, subnet string }{
		{"Tailscale", "100.104.45.3/32", "100.64.0.0/10"},
		{"tailscale0", "100.104.45.3/32", "100.64.0.0/10"},
		{"Wi-Fi", "192.168.1.20/24", "192.168.1.0/24"},
		// An internet provider can give out the same range.
		{"Ethernet", "100.104.45.3/24", ""},
		{"Tailscale", "203.0.113.9/24", ""},
		{"Tailscale", "fd7a:115c:a1e0::1/128", ""},
	} {
		network, ok := candidate(tc.name, netip.MustParsePrefix(tc.address))
		if ok != (tc.subnet != "") || ok && (network.Subnet.String() != tc.subnet || network.Tailnet != (tc.subnet == "100.64.0.0/10")) {
			t.Errorf("%s %s = %+v, %v", tc.name, tc.address, network, ok)
		}
	}
}

func TestOnlyInternet(t *testing.T) {
	for name, tc := range map[string]struct {
		addresses []string
		want      bool
	}{
		"rented server":        {[]string{"127.0.0.1/8", "::1/128", "203.0.113.9/24", "2001:db8::1/64"}, true},
		"home":                 {[]string{"127.0.0.1/8", "192.168.1.20/24"}, false},
		"server and local":     {[]string{"203.0.113.9/24", "10.0.0.4/24"}, false},
		"cable unplugged":      {[]string{"127.0.0.1/8", "169.254.10.3/16", "fe80::1/64"}, false},
		"no network interface": {nil, false},
	} {
		var addresses []net.Addr
		for _, text := range tc.addresses {
			ip, network, err := net.ParseCIDR(text)
			if err != nil {
				t.Fatal(err)
			}
			addresses = append(addresses, &net.IPNet{IP: ip, Mask: network.Mask})
		}
		if got := onlyInternet(addresses); got != tc.want {
			t.Errorf("%s = %v", name, got)
		}
	}
}
