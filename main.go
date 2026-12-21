package main

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/bducha/mbwol/api"
	"github.com/bducha/mbwol/grub"
	"github.com/bducha/mbwol/tftp"
	"github.com/bducha/mbwol/wol"
)

func main() {
	if err := run(); err != nil {
		slog.Error("mbwol stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	path := os.Getenv("MBWOL_CONFIG_FILE")
	if path == "" {
		path = "mbwol.json"
	}
	port := "8000"
	if p := os.Getenv("MBWOL_HTTP_PORT"); p != "" {
		if n, err := strconv.ParseUint(p, 10, 16); err != nil || n == 0 {
			return fmt.Errorf("invalid HTTP port %q", p)
		}
		port = p
	}
	if v := os.Getenv("MBWOL_VERBOSE"); v != "" {
		enabled, err := strconv.ParseBool(v)
		if err != nil {
			return err
		}
		if enabled {
			slog.SetLogLoggerLevel(slog.LevelDebug)
		}
	}
	store, err := grub.Load(path)
	if err != nil {
		return err
	}
	token := os.Getenv("MBWOL_API_TOKEN")
	if token == "" {
		slog.Warn("boot API authentication disabled")
	}
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		return err
	}
	defer listener.Close()
	socket, err := net.ListenPacket("udp4", "0.0.0.0:69")
	if err != nil {
		return err
	}
	defer socket.Close()
	server := &http.Server{
		Handler:           api.Handler(store, token, wol.SendMagicPacket),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	result := make(chan error, 2)
	slog.Info("listeners ready", "HTTP", listener.Addr(), "TFTP", socket.LocalAddr())
	go func() { result <- server.Serve(listener) }()
	go func() { result <- tftp.New(store).Serve(socket) }()
	return <-result
}
