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
	"time"
)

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
