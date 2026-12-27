// Package status checks whether a machine is online.
package status

import (
	"context"
	"errors"
	"net"
	"strconv"
	"syscall"
	"time"
)

type Status string

const (
	Online  Status = "online"
	Offline Status = "offline"
	Unknown Status = "unknown" // no check configured, or the name did not resolve
)

const timeout = 2 * time.Second

// Check tries a TCP connection to host:port. A refused connection counts as
// online, because the machine had to be up to refuse it.
func Check(ctx context.Context, host string, port int) Status {
	if host == "" {
		return Unknown
	}
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err == nil {
		conn.Close()
		return Online
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return Online
	}
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return Unknown
	}
	return Offline
}
