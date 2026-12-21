package grub

import (
	"errors"
	"slices"
	"sync"
	"time"
)

var ErrNotFound = errors.New("unknown host or boot choice")

type selection struct {
	choice  string
	expires time.Time
}

type host struct {
	config  hostConfig
	mu      sync.Mutex
	current *selection
}

type Store struct {
	byID map[string]*host
	byIP map[string]*host
	now  func() time.Time
}

// Pending is a snapshot of a request, never proof that the OS started.
type Pending struct {
	Choice    string     `json:"choice"`
	ExpiresAt *time.Time `json:"expiresAt"`
}

// active is called with h.mu held. Expiry is independent of reads and ACKs.
func (h *host) active(now time.Time) *selection {
	if sel := h.current; sel != nil && !sel.expires.IsZero() && !now.Before(sel.expires) {
		h.current = nil
	}
	return h.current
}

func (s *Store) Pending(id string) (*Pending, error) {
	h := s.byID[id]
	if h == nil {
		return nil, ErrNotFound
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	sel := h.active(s.now())
	if sel == nil {
		return nil, nil
	}
	result := &Pending{Choice: sel.choice}
	if !sel.expires.IsZero() {
		expiry := sel.expires.UTC()
		result.ExpiresAt = &expiry
	}
	return result, nil
}

// Boot serializes wake requests per host. A failed send preserves the previous choice.
func (s *Store) Boot(id, choice string, wake func(string, string) error) error {
	h := s.byID[id]
	if h == nil || !slices.Contains(h.config.Configs, choice) {
		return ErrNotFound
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	prev := h.current
	h.current = &selection{choice: choice}
	if h.config.Timeout != 0 {
		h.current.expires = s.now().Add(time.Duration(h.config.Timeout) * time.Second)
	}
	if err := wake(h.config.MAC, h.config.Broadcast); err != nil {
		h.current = prev
		return err
	}
	return nil
}

// Marker returns a completion callback for a matching request. Network I/O runs
// outside the lock. A late ACK must never clear a newer selection, even for the same OS.
func (s *Store) Marker(ip, choice string) (complete func(), ok bool) {
	h := s.byIP[ip]
	if h == nil {
		return nil, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	sel := h.active(s.now())
	if sel == nil {
		return nil, false
	}
	if sel.choice != choice {
		return nil, false
	}
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.config.Reset && h.current == sel {
			h.current = nil
		}
	}, true
}
