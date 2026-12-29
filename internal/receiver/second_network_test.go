package receiver

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"syncvoice/internal/localnet"
)

func TestSecondNetworkServesTheSamePhones(t *testing.T) {
	const lan, tailnet = "192.168.1.12:47745", "100.104.45.3:47745"
	s := newServer(lan, "PC", nil, nil)
	defer s.Close()
	s.options.RemoteLAN = netip.MustParsePrefix("192.168.1.0/24")
	send := func(host, origin, route string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", "http://"+host+route, nil)
		if origin != "" {
			req.Header.Set("Origin", "http://"+origin)
		}
		out := httptest.NewRecorder()
		s.ServeHTTP(out, req)
		return out
	}
	fromTailnet := httptest.NewRequest("POST", "http://"+tailnet+"/", nil)
	fromTailnet.RemoteAddr = "100.65.1.2:40000"
	assertStatus(t, send(tailnet, "", "/"), http.StatusMisdirectedRequest)
	if s.remoteRequestInLAN(fromTailnet) {
		t.Fatal("Tailscale may control the PC before StatHop listens there")
	}

	s.second.Store(&secondNetwork{
		Candidate: localnet.Candidate{IP: netip.MustParseAddr("100.104.45.3"), Subnet: localnet.Tailnet, Tailnet: true},
		address:   tailnet,
	})
	if !s.remoteRequestInLAN(fromTailnet) {
		t.Fatal("a phone on Tailscale cannot control the PC")
	}
	assertStatus(t, send(tailnet, tailnet, "/"), http.StatusOK)
	assertStatus(t, send("other.example", "", "/"), http.StatusMisdirectedRequest)
	if policy := send(lan, "", "/").Header().Get("Content-Security-Policy"); !strings.Contains(policy, "connect-src 'self' http://"+tailnet+";") {
		t.Fatalf("the page cannot try the Tailscale address: %s", policy)
	}
	res := send(tailnet, lan, "/api/address")
	assertStatus(t, res, http.StatusOK)
	if got := decodeJSON[map[string]string](t, res); got["away"] != "http://"+tailnet || got["direct"] != "http://"+lan ||
		res.Header().Get("Access-Control-Allow-Origin") != "http://"+lan {
		t.Fatalf("addresses = %v", got)
	}
	assertStatus(t, send(tailnet, lan, "/api/session"), http.StatusForbidden)
}

func TestAlsoListenOpensAndClosesASecondAddress(t *testing.T) {
	first, second := netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("127.0.0.2")
	s, err := Listen(first, "PC", nil, nil, SendOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.AlsoListen(localnet.Candidate{IP: netip.MustParseAddr("203.0.113.9")}); err == nil {
		t.Fatal("accepted an address from the internet")
	}
	if err := s.AlsoListen(localnet.Candidate{IP: second}); err != nil {
		t.Skip("this system has no second loopback address:", err)
	}
	url := "http://" + s.second.Load().address
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	res, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatal(res.Status)
	}
	if err := s.AlsoListen(localnet.Candidate{}); err != nil {
		t.Fatal(err)
	}
	if res, err := client.Get(url); err == nil {
		res.Body.Close()
		t.Fatal("the second address still answers")
	}
}
