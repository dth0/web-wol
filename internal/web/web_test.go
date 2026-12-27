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
	"time"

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

func TestCrossOriginRejected(t *testing.T) {
	h := newServer(t).Handler()
	site := func(v string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", v) }
	}
	do(t, h, "POST", "/api/machines", nas, 403, site("cross-site"))
	do(t, h, "POST", "/api/machines", nas, 201, site("same-origin"))
}

func TestAuth(t *testing.T) {
	s := newServer(t)
	s.Username, s.Password = "admin", "secret"
	h := s.Handler()
	send := func(method, path, body string, edit func(*http.Request)) *http.Response {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if edit != nil {
			edit(r)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Result()
	}
	expect := func(res *http.Response, code int, location string) {
		t.Helper()
		if res.StatusCode != code || res.Header.Get("Location") != location {
			t.Errorf("got %d to %q, want %d to %q", res.StatusCode, res.Header.Get("Location"), code, location)
		}
	}

	// Without a session: the page redirects, and the API refuses without
	// triggering the browser's own login prompt.
	expect(send("GET", "/healthz", "", nil), 200, "")
	expect(send("GET", "/static/style.css", "", nil), 200, "")
	expect(send("GET", "/login", "", nil), 200, "")
	expect(send("GET", "/", "", nil), 303, "/login")
	res := send("POST", "/api/machines", nas, nil)
	expect(res, 401, "")
	if res.Header.Get("WWW-Authenticate") != "" {
		t.Error("API asks for basic auth")
	}
	forged := &http.Cookie{Name: sessionCookie, Value: "forged"}
	expect(send("GET", "/", "", func(r *http.Request) { r.AddCookie(forged) }), 303, "/login")

	// Failed logins get no cookie.
	for _, body := range []string{"username=admin&password=x", "username=x&password=secret", ""} {
		res := send("POST", "/login", body, nil)
		expect(res, 401, "")
		if len(res.Cookies()) != 0 {
			t.Errorf("login %q set a cookie", body)
		}
	}

	res = send("POST", "/login", "username=admin&password=secret", func(r *http.Request) {
		r.Header.Set("X-Forwarded-Proto", "https")
	})
	expect(res, 303, "/")
	if len(res.Cookies()) != 1 {
		t.Fatal("login did not set a cookie")
	}
	c := res.Cookies()[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie flags: %+v", c)
	}
	session := func(r *http.Request) { r.AddCookie(c) }
	expect(send("GET", "/", "", session), 200, "")
	expect(send("GET", "/login", "", session), 303, "/")
	expect(send("POST", "/api/machines", nas, session), 201, "")

	// Logging out must end the session on the server, not just drop the cookie.
	expect(send("POST", "/logout", "", session), 303, "/login")
	expect(send("GET", "/api/machines", "", session), 401, "")

	expired := s.sessions.create()
	s.sessions.expires[expired] = time.Now().Add(-time.Second)
	if s.sessions.valid(expired) {
		t.Error("expired session accepted")
	}

	// Scripts can still use basic auth on the API, but not on the page.
	basic := func(pass string) func(*http.Request) {
		return func(r *http.Request) { r.SetBasicAuth("admin", pass) }
	}
	expect(send("GET", "/api/machines", "", basic("secret")), 200, "")
	expect(send("GET", "/api/machines", "", basic("wrong")), 401, "")
	expect(send("GET", "/", "", basic("secret")), 303, "/login")
}

func TestAuthDisabled(t *testing.T) {
	h := newServer(t).Handler()
	do(t, h, "GET", "/login", "", 303)
	if page := do(t, h, "GET", "/", "", 200); strings.Contains(page, "Log out") {
		t.Error("log out shown without a login")
	}
}
