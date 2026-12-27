package wol

import (
	"bytes"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestParseMAC(t *testing.T) {
	for _, s := range []string{"aa:bb:cc:dd:ee:ff", "AA-BB-CC-DD-EE-FF", "aabb.ccdd.eeff"} {
		mac, err := ParseMAC(s)
		if err != nil || mac.String() != "aa:bb:cc:dd:ee:ff" {
			t.Errorf("ParseMAC(%q) = %v, %v", s, mac, err)
		}
	}
	for _, s := range []string{"", "nope", "aa:bb:cc:dd:ee", "aa:bb:cc:dd:ee:ff:00:11"} {
		if _, err := ParseMAC(s); err == nil {
			t.Errorf("ParseMAC(%q) succeeded, want error", s)
		}
	}
}

func TestPacket(t *testing.T) {
	mac := net.HardwareAddr{1, 2, 3, 4, 5, 6}
	p, err := Packet(mac)
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 102 {
		t.Fatalf("len = %d, want 102", len(p))
	}
	if !bytes.Equal(p[:6], []byte{255, 255, 255, 255, 255, 255}) {
		t.Errorf("bad sync bytes: %x", p[:6])
	}
	for i := 6; i < len(p); i += 6 {
		if !bytes.Equal(p[i:i+6], mac) {
			t.Errorf("bad MAC at offset %d: %x", i, p[i:i+6])
		}
	}
	if _, err := Packet(mac[:5]); err == nil {
		t.Error("short MAC accepted")
	}
}

// Sends to the loopback subnet's broadcast address, which fails without SO_BROADCAST.
func TestSendBroadcast(t *testing.T) {
	l, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := uint16(l.LocalAddr().(*net.UDPAddr).Port)
	mac := net.HardwareAddr{1, 2, 3, 4, 5, 6}

	dst := netip.AddrPortFrom(netip.MustParseAddr("127.255.255.255"), port)
	if err := Send(t.Context(), mac, dst); err != nil {
		t.Fatal(err)
	}
	want, _ := Packet(mac)
	buf := make([]byte, 1500)
	l.SetReadDeadline(time.Now().Add(2 * time.Second))
	for range copies {
		n, err := l.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(buf[:n], want) {
			t.Errorf("got %x", buf[:n])
		}
	}
}
