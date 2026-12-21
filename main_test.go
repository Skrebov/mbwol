package main

import (
	"errors"
	"net"
	"syscall"
	"testing"
)

func TestOccupiedHTTPPort(t *testing.T) {
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MBWOL_CONFIG_FILE", "mbwol.example.json")
	t.Setenv("MBWOL_HTTP_PORT", port)
	if err := run(); !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("expected address in use, got %v", err)
	}
}
