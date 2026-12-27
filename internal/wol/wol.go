// Package wol builds and sends Wake-on-LAN magic packets.
package wol

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/netip"
	"time"
)

const (
	macLen     = 6
	macRepeats = 16
	// PacketLen is the size of a magic packet: 6 sync bytes plus the MAC 16 times.
	PacketLen = 6 + macRepeats*macLen

	// UDP gives no delivery guarantee and waking twice is harmless, so send a few.
	copies   = 3
	interval = 50 * time.Millisecond
)

// ParseMAC parses a 48-bit MAC address in colon, dash or dot notation.
func ParseMAC(s string) (net.HardwareAddr, error) {
	mac, err := net.ParseMAC(s)
	if err != nil || len(mac) != macLen {
		return nil, fmt.Errorf("invalid MAC address %q", s)
	}
	return mac, nil
}

// Packet returns the magic packet for mac.
func Packet(mac net.HardwareAddr) ([]byte, error) {
	if len(mac) != macLen {
		return nil, fmt.Errorf("MAC address must be %d bytes, got %d", macLen, len(mac))
	}
	p := make([]byte, 0, PacketLen)
	p = append(p, bytes.Repeat([]byte{0xFF}, 6)...)
	return append(p, bytes.Repeat(mac, macRepeats)...), nil
}

// Send sends the magic packet for mac to dst, usually a subnet broadcast
// address. Go enables SO_BROADCAST on UDP sockets, so no privileges are needed.
// A nil error means the packets were sent, not that the machine woke up.
func Send(ctx context.Context, mac net.HardwareAddr, dst netip.AddrPort) error {
	p, err := Packet(mac)
	if err != nil {
		return err
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "udp4", dst.String())
	if err != nil {
		return err
	}
	defer conn.Close()

	for i := range copies {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(interval):
			}
		}
		if _, err := conn.Write(p); err != nil {
			return err
		}
	}
	return nil
}
