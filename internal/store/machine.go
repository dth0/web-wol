package store

import (
	"errors"
	"net/netip"
	"regexp"
	"strings"

	"github.com/dth0/web-wol/internal/wol"
)

// DefaultPort is the usual Wake-on-LAN UDP port.
const DefaultPort = 9

// Machine is a registered Wake-on-LAN target.
type Machine struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	MAC       string `json:"mac"`
	Broadcast string `json:"broadcast"`
	Port      int    `json:"port"`
	// Host and CheckPort enable the online check. Both are set, or neither.
	Host      string `json:"host"`
	CheckPort int    `json:"check_port"`
}

var hostname = regexp.MustCompile(`^(?i)[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?(\.[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?)*\.?$`)

// Normalize puts the fields in canonical form, fills in defaults, and returns
// an error suitable for showing to the user if any field is invalid.
func (m *Machine) Normalize() error {
	m.Name = strings.TrimSpace(m.Name)
	if m.Name == "" || len(m.Name) > 100 {
		return errors.New("name is required and must be at most 100 bytes")
	}

	mac, err := wol.ParseMAC(strings.TrimSpace(m.MAC))
	if err != nil {
		return err
	}
	m.MAC = mac.String()

	addr, err := netip.ParseAddr(strings.TrimSpace(m.Broadcast))
	if err != nil || !addr.Is4() || addr.IsUnspecified() || addr.IsMulticast() {
		return errors.New("broadcast must be an IPv4 address, such as 192.168.1.255")
	}
	m.Broadcast = addr.String()

	if m.Port == 0 {
		m.Port = DefaultPort
	}
	if !validPort(m.Port) {
		return errors.New("WoL port must be between 1 and 65535")
	}

	m.Host = strings.TrimSpace(m.Host)
	if (m.Host == "") != (m.CheckPort == 0) {
		return errors.New("the online check needs both a host and a TCP port")
	}
	if m.Host != "" {
		if _, err := netip.ParseAddr(m.Host); err != nil && (len(m.Host) > 253 || !hostname.MatchString(m.Host)) {
			return errors.New("host must be an IP address or hostname, without a port")
		}
		if !validPort(m.CheckPort) {
			return errors.New("check port must be between 1 and 65535")
		}
	}
	return nil
}

func validPort(p int) bool { return p >= 1 && p <= 65535 }
