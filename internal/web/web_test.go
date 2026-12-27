package web

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dth0/web-wol/internal/status"
	"github.com/dth0/web-wol/internal/store"
)

const nas = `{"name":"<b>nas</b>","mac":"AA:BB:CC:DD:EE:FF","broadcast":"10.0.0.255","host":"nas","check_port":22}`

func newServer(t *testing.T) *Server {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := New(st, "", "")
	s.Send = func(context.Context, net.HardwareAddr, netip.AddrPort) error {
		t.Error("unexpected Send")
		return nil
	}
	s.Check = func(context.Context, string, int) status.Status { return status.Online }
	return s
}

func do(t *testing.T, h http.Handler, method, path, body string, wantCode int, edit ...func(*http.Request)) string {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for _, f := range edit {
		f(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != wantCode {
		t.Errorf("%s %s = %d, want %d: %s", method, path, w.Code, wantCode, w.Body)
	}
	return w.Body.String()
}

func TestMachineLifecycle(t *testing.T) {
	s := newServer(t)
	h := s.Handler()

	if got := do(t, h, "GET", "/api/machines", "", 200); strings.TrimSpace(got) != "[]" {
		t.Errorf("empty list = %s", got)
	}
	do(t, h, "POST", "/api/machines", nas, 201)
	do(t, h, "POST", "/api/machines", nas, 409)
	do(t, h, "POST", "/api/machines", `{"name":"x"}`, 422)
	do(t, h, "POST", "/api/machines", `{`, 400)

	page := do(t, h, "GET", "/", "", 200)
	if !strings.Contains(page, "aa:bb:cc:dd:ee:ff") || strings.Contains(page, "<b>nas") {
		t.Error("page is missing the machine or does not escape its name")
	}

	var gotMAC, gotDst string
	s.Send = func(_ context.Context, mac net.HardwareAddr, dst netip.AddrPort) error {
		gotMAC, gotDst = mac.String(), dst.String()
		return nil
	}
	do(t, h, "POST", "/api/machines/1/wake", "", 202)
	if gotMAC != "aa:bb:cc:dd:ee:ff" || gotDst != "10.0.0.255:9" {
		t.Errorf("sent to %s via %s", gotMAC, gotDst)
	}
	s.Send = func(context.Context, net.HardwareAddr, netip.AddrPort) error { return errors.New("no route") }
	do(t, h, "POST", "/api/machines/1/wake", "", 502)

	if got := do(t, h, "GET", "/api/machines/1/status", "", 200); !strings.Contains(got, "online") {
		t.Errorf("status = %s", got)
	}

	do(t, h, "PUT", "/api/machines/1", strings.Replace(nas, "<b>nas</b>", "new", 1), 200)
	if got := do(t, h, "GET", "/api/machines", "", 200); !strings.Contains(got, `"new"`) {
		t.Errorf("after update: %s", got)
	}
	do(t, h, "DELETE", "/api/machines/1", "", 204)
	do(t, h, "DELETE", "/api/machines/1", "", 404)
	do(t, h, "PUT", "/api/machines/1", nas, 404)
	do(t, h, "POST", "/api/machines/1/wake", "", 404)
	do(t, h, "GET", "/api/machines/abc/status", "", 404)
}

func TestAuth(t *testing.T) {
	s := newServer(t)
	s.Username, s.Password = "admin", "secret"
	h := s.Handler()
	creds := func(u, p string) func(*http.Request) {
		return func(r *http.Request) { r.SetBasicAuth(u, p) }
	}
	do(t, h, "GET", "/healthz", "", 200)
	do(t, h, "GET", "/", "", 401)
	do(t, h, "POST", "/api/machines", nas, 401)
	do(t, h, "GET", "/", "", 401, creds("admin", "wrong"))
	do(t, h, "GET", "/", "", 401, creds("wrong", "secret"))
	do(t, h, "GET", "/", "", 200, creds("admin", "secret"))
}

func TestCrossOriginRejected(t *testing.T) {
	h := newServer(t).Handler()
	site := func(v string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", v) }
	}
	do(t, h, "POST", "/api/machines", nas, 403, site("cross-site"))
	do(t, h, "POST", "/api/machines", nas, 201, site("same-origin"))
}
