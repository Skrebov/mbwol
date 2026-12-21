package wol

import (
	"fmt"
	"net"
	"time"
)

// SendMagicPacket sends the standard Ethernet wake sequence over UDP.
func SendMagicPacket(macAddress, ipAddress string) error {
	return send(macAddress, net.JoinHostPort(ipAddress, "9"))
}

func send(macAddress, address string) error {
	mac, err := net.ParseMAC(macAddress)
	if err != nil || len(mac) != 6 {
		return fmt.Errorf("invalid Ethernet MAC %q", macAddress)
	}
	var packet [102]byte
	for i := range 6 {
		packet[i] = 0xff
	}
	for i := 6; i < len(packet); i += 6 {
		copy(packet[i:], mac)
	}
	conn, err := net.DialTimeout("udp4", address, 2*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	_, err = conn.Write(packet[:])
	return err
}
