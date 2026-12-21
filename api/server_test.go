package api

import (
	"net/http/httptest"
	"testing"

	"github.com/bducha/mbwol/grub"
)

func TestRequests(t *testing.T) {
	store, err := grub.Load("../mbwol.example.json")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	h := Handler(store, "key", func(mac, ip string) error {
		calls++
		if mac != "52:54:00:12:34:56" || ip != "192.168.1.255" {
			t.Fatal(mac, ip)
		}
		return nil
	})
	for _, test := range []struct {
		method, path, token string
		status              int
	}{
		{"GET", "/healthz", "", 200},
		{"GET", "/boot/desktop/windows", "Bearer key", 405},
		{"POST", "/boot/desktop/windows", "", 401},
		{"POST", "/boot/desktop/windows", "Bearer invalid", 401},
		{"POST", "/boot/desktop/typo", "Bearer key", 404},
		{"POST", "/boot/unknown/windows", "Bearer key", 404},
		{"POST", "/boot/desktop/windows", "Bearer key", 200},
	} {
		r := httptest.NewRequest(test.method, test.path, nil)
		r.Header.Set("Authorization", test.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != test.status {
			t.Errorf("%s %s: got %d", test.method, test.path, w.Code)
		}
		if test.status != 200 && calls != 0 {
			t.Fatal("unexpected wake")
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}
