package receiver

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"
)

const (
	typedDigits = 6
	// typedTries counts for all phones together. Six digits are easy to guess,
	// so after this many wrong ones only the QR code works.
	typedTries = 5
)

func sixDigits() string {
	number, _ := rand.Int(rand.Reader, big.NewInt(1_000_000))
	return fmt.Sprintf("%06d", number)
}

// wrongDigits tells the phone how many tries are left.
type wrongDigits struct {
	Error string `json:"error"`
	Left  int    `json:"left"`
}

// TypedPairing is for a phone that cannot scan the QR code. It has the address
// to open and the digits to enter there, or nothing when only a new code helps.
func (s *Server) TypedPairing() (address, digits string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.code == "" || s.typed == "" || !time.Now().Before(s.deadline) {
		return "", ""
	}
	return strings.TrimPrefix(s.direct(), "http://"), s.typed
}

// typedPairingLocked turns typed digits into the code of the QR code that shows
// them, or returns the status to answer with.
func (s *Server) typedPairingLocked(digits, token string) (code string, status int, answer any) {
	if p := s.confirming; p != nil && sameSecret(p.token, token) && sameSecret(p.typed, digits) {
		return p.code, 0, nil
	}
	switch {
	case s.sessionLocked(token) != nil:
		return digits, 0, nil // The answer to an earlier request got lost.
	case s.closed || s.code == "" || s.typed == "" || !time.Now().Before(s.deadline):
		return "", http.StatusGone, errorInfo{"pair_expired"}
	case sameSecret(s.typed, digits):
		return s.code, 0, nil
	}
	s.typedTries--
	if s.typedTries > 0 {
		return "", http.StatusForbidden, wrongDigits{"pair_code_wrong", s.typedTries}
	}
	s.typed = ""
	s.log().Warn("pairing by typed code stopped", "reason", "too many wrong codes")
	return "", http.StatusGone, errorInfo{"pair_expired"}
}
