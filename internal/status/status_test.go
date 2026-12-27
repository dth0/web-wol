package status

import (
	"net"
	"testing"
)

func TestCheck(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	if got := Check(t.Context(), "127.0.0.1", port); got != Online {
		t.Errorf("listening: %s", got)
	}
	l.Close()
	if got := Check(t.Context(), "127.0.0.1", port); got != Online {
		t.Errorf("refused: %s", got)
	}
	if got := Check(t.Context(), "", 0); got != Unknown {
		t.Errorf("unconfigured: %s", got)
	}
}
