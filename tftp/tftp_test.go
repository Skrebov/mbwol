package tftp

import (
	"bytes"
	"net"
	"os"
	"testing"
	"time"

	"github.com/bducha/mbwol/grub"
	"github.com/pin/tftp/v3"
)

func TestMarkerTransfer(t *testing.T) {
	path := t.TempDir() + "/test.json"
	err := os.WriteFile(path, []byte(`{"hosts":{"desktop":{"ip":"127.0.0.1","macAddress":"52:54:00:12:34:56","configs":["windows"],"resetAfterGet":true}}}`), 0600)
	if err != nil {
		t.Fatal(err)
	}
	store, err := grub.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Boot("desktop", "windows", func(string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	socket, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := New(store)
	go server.Serve(socket)
	defer server.Shutdown()
	c, err := tftp.NewClient(socket.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.SetTimeout(time.Second)
	c.SetRetries(1)
	for _, p := range []string{"config", "boot/fedora", "/boot/windows"} {
		r, err := c.Receive(p, "octet")
		if p != "/boot/windows" {
			if err == nil {
				t.Fatalf("unexpected success for %s", p)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		var data bytes.Buffer
		if _, err := r.WriteTo(&data); err != nil || data.String() != "1\n" {
			t.Fatalf("marker %q: %v", data.String(), err)
		}
	}
	deadline := time.Now().Add(time.Second)
	for {
		if _, ok := store.Marker("127.0.0.1", "windows"); !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("choice not cleared after ack")
		}
		time.Sleep(time.Millisecond)
	}
}
