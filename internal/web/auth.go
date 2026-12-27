package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookie = "web_wol_session"
	sessionTTL    = 30 * 24 * time.Hour
)

// sessions holds logged-in browser sessions. They are kept in memory, so a
// restart, which is also how the password gets changed, logs everyone out.
// The zero value is ready to use.
type sessions struct {
	mu      sync.Mutex
	expires map[string]time.Time
}

func (s *sessions) create() string {
	token, now := rand.Text(), time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.expires == nil {
		s.expires = map[string]time.Time{}
	}
	for t, exp := range s.expires {
		if now.After(exp) {
			delete(s.expires, t)
		}
	}
	s.expires[token] = now.Add(sessionTTL)
	return token
}

func (s *sessions) valid(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.expires[token]
	return ok && time.Now().Before(exp)
}

func (s *sessions) remove(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.expires, token)
}

func (s *Server) authEnabled() bool { return s.Username != "" }

func (s *Server) validLogin(username, password string) bool {
	same := func(a, b string) int {
		x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
		return subtle.ConstantTimeCompare(x[:], y[:])
	}
	return same(username, s.Username)&same(password, s.Password) == 1
}

func (s *Server) loggedIn(r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	return err == nil && s.sessions.valid(c.Value)
}

// auth requires a session. The API also accepts basic auth, for scripts, but
// never asks for it, so browsers do not show their own login prompt.
func (s *Server) auth(next http.Handler) http.Handler {
	if !s.authEnabled() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api := strings.HasPrefix(r.URL.Path, "/api/")
		ok := s.loggedIn(r)
		if user, pass, hasBasic := r.BasicAuth(); !ok && api && hasBasic {
			ok = s.validLogin(user, pass)
		}
		switch {
		case ok:
			next.ServeHTTP(w, r)
		case api:
			writeError(w, http.StatusUnauthorized, "login required")
		default:
			http.Redirect(w, r, "/login", http.StatusSeeOther)
		}
	})
}

type loginPage struct{ Username, Error string }

func (s *Server) loginForm(w http.ResponseWriter, r *http.Request) {
	if !s.authEnabled() || s.loggedIn(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.render(w, r, http.StatusOK, "login.html", loginPage{})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.authEnabled() {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	username := r.PostFormValue("username")
	if !s.validLogin(username, r.PostFormValue("password")) {
		slog.Warn("login failed", "remote", r.RemoteAddr)
		s.render(w, r, http.StatusUnauthorized, "login.html", loginPage{username, "Wrong username or password"})
		return
	}
	setSession(w, r, s.sessions.create(), int(sessionTTL.Seconds()))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.sessions.remove(c.Value)
	}
	setSession(w, r, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func setSession(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		// The app itself speaks plain HTTP; an Ingress reports TLS in this header.
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}
