package grub

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const config = `{"hosts":{"desktop":{"ip":"192.0.2.1","macAddress":"52:54:00:12:34:56","configs":["fedora","windows"],"timeout":300,"resetAfterGet":true}}}`

func loadTest(t *testing.T, data string) *Store {
	t.Helper()
	s, err := parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func wake(string, string) error { return nil }

func TestResetWithoutID(t *testing.T) {
	s := loadTest(t, config)
	boot := func() {
		t.Helper()
		if err := s.Boot("desktop", "windows", wake); err != nil {
			t.Fatal(err)
		}
	}
	boot()
	if _, ok := s.Marker("192.0.2.1", "fedora"); ok {
		t.Fatal("wrong OS")
	}
	if _, ok := s.Marker("192.0.2.2", "windows"); ok {
		t.Fatal("wrong host")
	}
	old, ok := s.Marker("192.0.2.1", "windows")
	if !ok {
		t.Fatal("missing choice")
	}
	boot()
	old()
	complete, ok := s.Marker("192.0.2.1", "windows")
	if !ok {
		t.Fatal("late ACK consumed new choice")
	}
	complete()
	if _, ok := s.Marker("192.0.2.1", "windows"); ok {
		t.Fatal("reused choice")
	}
}

func TestExpiry(t *testing.T) {
	for _, timeout := range []string{"300", "0"} {
		s := loadTest(t, strings.NewReplacer("true", "false", "300", timeout).Replace(config))
		start := time.Now()
		now := start
		s.now = func() time.Time { return now }
		if err := s.Boot("desktop", "windows", wake); err != nil {
			t.Fatal(err)
		}
		for _, sec := range []int{299, 300, 301, 600} {
			now = start.Add(time.Duration(sec) * time.Second)
			finish, ok := s.Marker("192.0.2.1", "windows")
			if ok != (sec < 300 || timeout == "0") {
				t.Fatalf("timeout %s, second %d, got %v", timeout, sec, ok)
			}
			if ok {
				finish()
			}
		}
	}
}

func TestFailedWake(t *testing.T) {
	s := loadTest(t, config)
	if err := s.Boot("desktop", "windows", wake); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("send failed")
	if err := s.Boot("desktop", "fedora", func(string, string) error { return boom }); err != boom {
		t.Fatal(err)
	}
	if _, ok := s.Marker("192.0.2.1", "windows"); !ok {
		t.Fatal("lost prior choice")
	}
}

func TestInvalidConfig(t *testing.T) {
	for _, bad := range []string{`{}`, config + "{}", strings.Replace(config, "192.0.2.1", "bad", 1), strings.Replace(config, "52:54", "ff:ff", 1), strings.Replace(config, "fedora", "windows", 1), strings.Replace(config, "fedora", "set default=1", 1), strings.Replace(config, `"ip":`, `"id":"other","ip":`, 1), strings.Replace(config, `["fedora","windows"]`, `{"windows":"set default=1"}`, 1)} {
		if _, err := parse([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
