package receiver

import (
	"net/http"
	"net/netip"
	"time"
)

type RemoteControlStatus struct {
	Screen      bool
	Trackpad    bool
	MediaAction bool
	Paused      bool
	IdleStopped bool
}

func (s *Server) remoteControlStatusLocked(phone *phoneSession, now time.Time) RemoteControlStatus {
	s.trackpad.mu.Lock()
	defer s.trackpad.mu.Unlock()
	s.screen.mu.Lock()
	view := s.screen.view
	watching := view != nil && view.active && view.phone == phone
	s.screen.mu.Unlock()
	return RemoteControlStatus{
		Screen:      watching,
		Trackpad:    s.trackpad.owner == phone,
		MediaAction: phone.mediaControlActive(now),
		Paused:      phone.controlPaused,
		IdleStopped: phone.trackpadIdle,
	}
}

func (phone *phoneSession) mediaControlActive(now time.Time) bool {
	if phone.controlPaused || !now.Before(phone.expires) {
		return false
	}
	if phone.media.inFlight != nil {
		return phone.access.Has(mediaActionAccess(phone.media.inFlight.Action))
	}
	return now.Before(phone.controlUntil)
}

// RemoteControlActive is used by the local Windows indicator, including when
// the Remo-Stu window is hidden in the tray.
func (s *Server) RemoteControlActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trackpad.mu.Lock()
	pointing := s.trackpad.owner != nil
	s.trackpad.mu.Unlock()
	if _, watching := s.ScreenViewing(); pointing || watching {
		return true
	}
	now := time.Now()
	for _, phone := range s.sessions {
		if phone.mediaControlActive(now) {
			return true
		}
	}
	return false
}

// MovingFiles reports an upload in progress or a file that still waits for a
// phone. Both are lost when Remo-Stu closes.
func (s *Server) MovingFiles() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fileUploads > 0 || len(s.outbound.files) > 0
}

// SetRemoteControlPaused blocks new control actions for the selected session.
// Pairing and its saved permissions are independent of this local stop button.
func (s *Server) SetRemoteControlPaused(id uint64, paused bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, phone := range s.sessions {
		if phone.device.ID != id || s.sessionLocked(token) == nil {
			continue
		}
		phone.controlPaused = paused
		if paused {
			phone.controlUntil = time.Time{}
			phone.media.capture = nil
			phone.media.captureSequence = 0
			s.releaseTrackpad(phone)
			s.endScreen(phone, screenStopped)
		}
		return nil
	}
	return ErrDeviceNotFound
}

func (s *Server) SetTrackpadIdleTimeout(timeout time.Duration) {
	s.trackpad.mu.Lock()
	defer s.trackpad.mu.Unlock()
	s.trackpad.idleTimeout = timeout
	if s.trackpad.owner != nil {
		s.trackpad.armLocked(s.options.Trackpad, time.Now())
	}
}

func (s *Server) SetTrackpadPreferences(preferences TrackpadPreferences) {
	s.trackpad.mu.Lock()
	defer s.trackpad.mu.Unlock()
	s.trackpad.preferences = &preferences
}

func (s *Server) remoteRequestInLAN(r *http.Request) bool {
	prefix := s.options.RemoteLAN
	if !prefix.IsValid() {
		return true
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	second := s.second.Load()
	return prefix.Contains(peer.Addr().Unmap()) || second != nil && second.Subnet.Contains(peer.Addr().Unmap())
}
