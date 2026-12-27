// Package web serves the UI and the JSON API.
package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/dth0/web-wol/internal/status"
	"github.com/dth0/web-wol/internal/store"
	"github.com/dth0/web-wol/internal/wol"
)

//go:embed templates static
var files embed.FS

var pages = template.Must(template.ParseFS(files, "templates/*.html"))

// Server handles HTTP requests. Send and Check are fields so tests can replace them.
type Server struct {
	Store *store.Store
	Send  func(context.Context, net.HardwareAddr, netip.AddrPort) error
	Check func(ctx context.Context, host string, port int) status.Status

	// A login is required when Username is not empty.
	Username, Password string

	sessions sessions
}

// New returns a Server that sends real packets and runs real checks.
func New(s *store.Store, username, password string) *Server {
	return &Server{Store: s, Send: wol.Send, Check: status.Check, Username: username, Password: password}
}

func (s *Server) Handler() http.Handler {
	app := http.NewServeMux()
	app.HandleFunc("GET /{$}", s.index)
	app.HandleFunc("GET /api/machines", s.list)
	app.HandleFunc("POST /api/machines", s.create)
	app.HandleFunc("PUT /api/machines/{id}", s.update)
	app.HandleFunc("DELETE /api/machines/{id}", s.delete)
	app.HandleFunc("POST /api/machines/{id}/wake", s.wake)
	app.HandleFunc("GET /api/machines/{id}/status", s.status)

	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", s.healthz)            // no auth, for Kubernetes probes
	root.Handle("GET /static/", http.FileServerFS(files)) // no auth, for the login page
	root.HandleFunc("GET /login", s.loginForm)
	root.HandleFunc("POST /login", s.login)
	root.HandleFunc("POST /logout", s.logout)
	root.Handle("/", s.auth(app))
	return logRequests(headers(http.NewCrossOriginProtection().Handler(root)))
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.Ping(r.Context()); err != nil {
		s.fail(w, r, err)
		return
	}
	w.Write([]byte("ok\n"))
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	ms, err := s.Store.List(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, r, http.StatusOK, "index.html", struct {
		Machines []store.Machine
		Login    bool
	}{ms, s.authEnabled()})
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, code int, page string, data any) {
	var buf bytes.Buffer
	if err := pages.ExecuteTemplate(&buf, page, data); err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	buf.WriteTo(w)
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	ms, err := s.Store.List(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ms)
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	m, ok := decode(w, r)
	if !ok {
		return
	}
	if err := s.Store.Create(r.Context(), &m); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (s *Server) update(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	m, ok := decode(w, r)
	if !ok {
		return
	}
	m.ID = id
	if err := s.Store.Update(r.Context(), m); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.Store.Delete(r.Context(), id); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) wake(w http.ResponseWriter, r *http.Request) {
	m, ok := s.machine(w, r)
	if !ok {
		return
	}
	mac, err := wol.ParseMAC(m.MAC)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	addr, err := netip.ParseAddr(m.Broadcast)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Send(r.Context(), mac, netip.AddrPortFrom(addr, uint16(m.Port))); err != nil {
		slog.Error("wake failed", "machine", m.Name, "mac", m.MAC, "broadcast", m.Broadcast, "err", err)
		writeError(w, http.StatusBadGateway, "could not send the packet: "+err.Error())
		return
	}
	slog.Info("magic packet sent", "machine", m.Name, "mac", m.MAC, "broadcast", m.Broadcast, "port", m.Port)
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	m, ok := s.machine(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]status.Status{"status": s.Check(r.Context(), m.Host, m.CheckPort)})
}

// machine loads the machine named in the path, or writes an error response.
func (s *Server) machine(w http.ResponseWriter, r *http.Request) (store.Machine, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return store.Machine{}, false
	}
	m, err := s.Store.Get(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return m, false
	}
	return m, true
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, store.ErrNotFound.Error())
		return 0, false
	}
	return id, true
}

func decode(w http.ResponseWriter, r *http.Request) (m store.Machine, ok bool) {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return m, false
	}
	if err := m.Normalize(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return m, false
	}
	return m, true
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrDuplicateMAC):
		writeError(w, http.StatusConflict, err.Error())
	default:
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) {
	w.code = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// logRequests logs every request that can change something, and any that fail
// or are slow. Other requests are mostly probes and polling.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{w, http.StatusOK}
		next.ServeHTTP(sw, r)
		took := time.Since(start)
		if r.Method != http.MethodGet || sw.code >= 500 || took > 5*time.Second {
			slog.Info("request", "method", r.Method, "path", strings.ToValidUTF8(r.URL.Path, "?"),
				"status", sw.code, "took", took.Round(time.Millisecond), "remote", r.RemoteAddr)
		}
	})
}
