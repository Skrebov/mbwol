package grub

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPendingExpiry(t *testing.T) {
	for _, duration := range []string{"0", "300"} {
		s := loadTest(t, strings.Replace(config, "300", duration, 1))
		now := time.Now()
		s.now = func() time.Time { return now }
		if err := s.Boot("desktop", "windows", wake); err != nil {
			t.Fatal(err)
		}
		now = now.Add(300 * time.Second)
		got, err := s.Pending("desktop")
		if err != nil {
			t.Fatal(err)
		}
		if duration == "300" && got != nil {
			t.Fatal("expired choice visible")
		}
		if duration == "0" && (got == nil || got.Choice != "windows" || got.ExpiresAt != nil) {
			t.Fatalf("expected unbounded choice, got %v", got)
		}
	}
}

func TestConcurrentRequests(t *testing.T) {
	s := loadTest(t, config)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			choice := []string{"fedora", "windows"}[i%2]
			for range 100 {
				if err := s.Boot("desktop", choice, wake); err != nil {
					t.Error(err)
					return
				}
				if ack, ok := s.Marker("192.0.2.1", choice); ok {
					ack()
				}
				if _, err := s.Pending("desktop"); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if err := s.Boot("desktop", "windows", wake); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Marker("192.0.2.1", "windows"); !ok {
		t.Fatal("final selection missing")
	}
}
