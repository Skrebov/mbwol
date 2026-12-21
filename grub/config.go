// Package grub tracks the boot choice for each preconfigured machine.
package grub

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"sync"
	"time"
)

var ErrNotFound = errors.New("unknown host or boot choice")
var name = regexp.MustCompile("^[a-zA-Z0-9_-]+$")

type hostConfig struct {
	ID        string   `json:"id"` // optional for older clients, must match the key
	IP        string   `json:"ip"`
	MAC       string   `json:"macAddress"`
	Broadcast string   `json:"broadcastIp"`
	Configs   []string `json:"configs"`
	Timeout   uint32   `json:"timeout"`
	Reset     bool     `json:"resetAfterGet"`
}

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

func Load(path string) (*Store, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parse(data)
}

func parse(data []byte) (*Store, error) {
	var cfg struct {
		Hosts map[string]hostConfig `json:"hosts"`
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("invalid configuration (configs must be a list of OS names): %w", err)
	}
	if d.Decode(new(any)) != io.EOF || len(cfg.Hosts) == 0 {
		return nil, errors.New("expected one configuration with at least one host")
	}
	s := &Store{byID: make(map[string]*host), byIP: make(map[string]*host), now: time.Now}
	for id, c := range cfg.Hosts {
		if !name.MatchString(id) || (c.ID != "" && c.ID != id) {
			return nil, fmt.Errorf("invalid or mismatched host ID %q", id)
		}
		if c.Broadcast == "" {
			c.Broadcast = "255.255.255.255"
		}
		ip, err := netip.ParseAddr(c.IP)
		if err != nil || !ip.Is4() || ip.IsUnspecified() || ip.IsMulticast() || c.IP == "255.255.255.255" || s.byIP[c.IP] != nil {
			return nil, fmt.Errorf("%s: expected unique host IPv4 address", id)
		}
		if b, err := netip.ParseAddr(c.Broadcast); err != nil || !b.Is4() {
			return nil, fmt.Errorf("%s: invalid broadcastIp", id)
		}
		if m, err := net.ParseMAC(c.MAC); err != nil || len(m) != 6 || m[0]&1 != 0 || bytes.Equal(m, make([]byte, 6)) {
			return nil, fmt.Errorf("%s: expected unicast Ethernet MAC", id)
		}
		if len(c.Configs) == 0 {
			return nil, fmt.Errorf("%s: missing configs", id)
		}
		for i, choice := range c.Configs {
			if !name.MatchString(choice) || slices.Contains(c.Configs[:i], choice) {
				return nil, fmt.Errorf("%s: invalid or duplicate choice %q", id, choice)
			}
		}
		h := &host{config: c}
		s.byID[id], s.byIP[c.IP] = h, h
	}
	return s, nil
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
	sel := h.current
	if sel == nil {
		return nil, false
	}
	if !sel.expires.IsZero() && !s.now().Before(sel.expires) {
		h.current = nil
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
