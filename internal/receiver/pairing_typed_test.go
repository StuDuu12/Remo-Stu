package receiver

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestATypedCodePairsOnceWithTheChosenAccess(t *testing.T) {
	s, _, pair := confirmServer(t)
	s.options.ConfirmPairing = nil
	if address, digits := s.TypedPairing(); address != "" || digits != "" {
		t.Fatalf("before a QR code: %q %q", address, digits)
	}
	newCode(s, ViewDashboard)
	address, digits := s.TypedPairing()
	if len(digits) != typedDigits || strings.Contains(address, "http://") || strings.Contains(address, "#") || address == "" {
		t.Fatalf("typed pairing = %q %q", address, digits)
	}
	token := testToken('a')
	if status, _ := pair(digits, token, ""); status != http.StatusOK {
		t.Fatal(status)
	}
	if access := s.sessions[token].access; access != ViewDashboard {
		t.Fatalf("access = %s", access)
	}
	// The answer may get lost, so the same phone can ask again. Nobody else can.
	if status, _ := pair(digits, token, ""); status != http.StatusOK {
		t.Fatalf("repeated request = %d", status)
	}
	if status, _ := pair(digits, testToken('b'), ""); status != http.StatusGone {
		t.Fatalf("second phone = %d", status)
	}
	if _, digits := s.TypedPairing(); digits != "" {
		t.Fatal("a used code still shows")
	}
}

func TestWrongTypedCodesStopTypingButNotTheQRCode(t *testing.T) {
	s, _, pair := confirmServer(t)
	s.options.ConfirmPairing = nil
	code := newCode(s, DefaultAccess)
	_, digits := s.TypedPairing()
	wrong := "000000"
	if digits == wrong {
		wrong = "111111"
	}
	for try := 1; try <= typedTries; try++ {
		// Each try comes from another phone, because the limit is for all.
		status, answer := pair(wrong, testToken(byte('a'+try)), "")
		if try < typedTries && (status != http.StatusForbidden || !strings.Contains(answer, fmt.Sprintf(`"left":%d`, typedTries-try))) || try == typedTries && status != http.StatusGone {
			t.Fatalf("try %d = %d %v", try, status, answer)
		}
	}
	if status, _ := pair(digits, testToken('m'), ""); status != http.StatusGone {
		t.Fatalf("the right digits after too many wrong ones = %d", status)
	}
	if _, shown := s.TypedPairing(); shown != "" {
		t.Fatal("the PC still shows digits that do not work")
	}
	if status, _ := pair(code, testToken('n'), ""); status != http.StatusOK {
		t.Fatalf("QR code = %d", status)
	}
}

func TestATypedCodeEndsWithItsQRCode(t *testing.T) {
	s, _, pair := confirmServer(t)
	s.options.ConfirmPairing = nil
	newCode(s, DefaultAccess)
	_, old := s.TypedPairing()
	newCode(s, DefaultAccess)
	if _, digits := s.TypedPairing(); digits == old {
		newCode(s, DefaultAccess) // The same number twice in a row is possible.
	}
	if status, _ := pair(old, testToken('a'), ""); status == http.StatusOK {
		t.Fatal("a replaced code paired")
	}
	_, digits := s.TypedPairing()
	s.deadline = time.Now().Add(-time.Second)
	if _, shown := s.TypedPairing(); shown != "" {
		t.Fatal("an expired code still shows")
	}
	if status, _ := pair(digits, testToken('b'), ""); status != http.StatusGone {
		t.Fatalf("expired = %d", status)
	}
	newCode(s, DefaultAccess)
	_, digits = s.TypedPairing()
	s.CancelPairing()
	if status, _ := pair(digits, testToken('c'), ""); status != http.StatusGone {
		t.Fatalf("cancelled = %d", status)
	}
}

func TestATypedCodeStillNeedsTheConfirmation(t *testing.T) {
	s, shown, pair := confirmServer(t)
	newCode(s, DefaultAccess)
	_, digits := s.TypedPairing()
	token := testToken('a')
	if status, _ := pair(digits, token, ""); status != http.StatusAccepted || len(*shown) != 1 {
		t.Fatalf("status = %d, shown %v", status, *shown)
	}
	if status, _ := pair(digits, testToken('b'), (*shown)[0].Digits); status != http.StatusGone {
		t.Fatalf("another phone = %d", status)
	}
	if status, _ := pair(digits, token, (*shown)[0].Digits); status != http.StatusOK {
		t.Fatalf("confirmed = %d", status)
	}
}
