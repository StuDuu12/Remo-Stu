package receiver

import (
	"errors"
	"net"
	"strings"

	"syncvoice/internal/localnet"
)

// secondNetwork is another address of this PC that serves the same phones.
type secondNetwork struct {
	localnet.Candidate
	listener net.Listener
	address  string
}

// AlsoListen serves the same phones on one more network, so that Wi-Fi and
// Tailscale work at the same time. An empty network stops it. A server with
// HTTPS keeps one address, because its certificate names only that one.
func (s *Server) AlsoListen(network localnet.Candidate) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.http == nil || strings.HasPrefix(s.origin, "https:") {
		return nil
	}
	if old := s.second.Load(); old != nil {
		if old.IP == network.IP {
			return nil
		}
		s.second.Store(nil)
		old.listener.Close()
	}
	if !network.IP.IsValid() {
		return nil
	}
	if !listenable(network.IP, network.Tailnet) {
		return errors.New("listener requires a private IPv4 address")
	}
	_, port, err := net.SplitHostPort(s.address)
	if err != nil {
		return err
	}
	address := net.JoinHostPort(network.IP.String(), port)
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		return err
	}
	s.second.Store(&secondNetwork{Candidate: network, listener: listener, address: address})
	go s.http.Serve(listener)
	return nil
}

// away is the address that a phone reaches from any network, or empty.
func (s *Server) away() string {
	if second := s.second.Load(); second != nil && second.Tailnet {
		return "http://" + second.address
	}
	return ""
}
