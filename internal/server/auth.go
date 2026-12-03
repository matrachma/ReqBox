package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/matrachma/reqbox/internal/store"
)

const (
	sessionCookie   = "reqbox_session"
	sessionTTL      = 30 * 24 * time.Hour
	secretKey       = "_session_secret"
	maxFreeAttempts = 5
)

// pinAuth implements the optional REQBOX_PIN lock. Sessions are stateless
// HMAC-signed cookies keyed by a persisted random secret plus the PIN, so
// changing the PIN invalidates every existing session.
type pinAuth struct {
	pin string
	key []byte

	mu       sync.Mutex
	failures map[string]*failure
}

type failure struct {
	count       int
	lockedUntil time.Time
}

func newPinAuth(pin string, st *store.Store) (*pinAuth, error) {
	a := &pinAuth{pin: pin, failures: map[string]*failure{}}
	if pin == "" {
		return a, nil
	}
	ctx := context.Background()
	secret, err := st.GetSetting(ctx, secretKey)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		secret = hex.EncodeToString(b)
		if err := st.SetSetting(ctx, secretKey, secret); err != nil {
			return nil, err
		}
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(pin))
	a.key = m.Sum(nil)
	return a, nil
}

func (a *pinAuth) enabled() bool { return a.pin != "" }

func (a *pinAuth) sign(expiry int64) string {
	m := hmac.New(sha256.New, a.key)
	m.Write([]byte(strconv.FormatInt(expiry, 10)))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (a *pinAuth) newToken() string {
	exp := time.Now().Add(sessionTTL).Unix()
	return strconv.FormatInt(exp, 10) + "." + a.sign(exp)
}

func (a *pinAuth) validToken(tok string) bool {
	expStr, sig, ok := strings.Cut(tok, ".")
	if !ok {
		return false
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(a.sign(exp)))
}

func (a *pinAuth) authenticated(r *http.Request) bool {
	if !a.enabled() {
		return true
	}
	c, err := r.Cookie(sessionCookie)
	return err == nil && a.validToken(c.Value)
}

// allow reports whether an API request may proceed.
func (a *pinAuth) allow(r *http.Request) bool {
	if !a.enabled() {
		return true
	}
	switch r.URL.Path {
	case "/api/health", "/api/auth/status", "/api/auth/login":
		return true
	}
	return a.authenticated(r)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// checkLock returns how long the client must wait before trying again.
func (a *pinAuth) checkLock(ip string) time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	if f, ok := a.failures[ip]; ok && time.Now().Before(f.lockedUntil) {
		return time.Until(f.lockedUntil)
	}
	return 0
}

func (a *pinAuth) recordFailure(ip string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f, ok := a.failures[ip]
	if !ok {
		f = &failure{}
		a.failures[ip] = f
	}
	f.count++
	if f.count >= maxFreeAttempts {
		// 30s, 60s, 120s ... capped at 15 minutes
		shift := min(f.count-maxFreeAttempts, 5)
		f.lockedUntil = time.Now().Add(time.Duration(30<<shift) * time.Second)
	}
}

func (a *pinAuth) recordSuccess(ip string) {
	a.mu.Lock()
	delete(a.failures, ip)
	a.mu.Unlock()
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{
		"pinRequired":   s.auth.enabled(),
		"authenticated": s.auth.authenticated(r),
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.auth.enabled() {
		writeJSON(w, http.StatusOK, map[string]bool{"authenticated": true})
		return
	}
	ip := clientIP(r)
	if wait := s.auth.checkLock(ip); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "too many attempts, try again in "+wait.Round(time.Second).String())
		return
	}
	var in struct {
		PIN string `json:"pin"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if subtle.ConstantTimeCompare([]byte(in.PIN), []byte(s.auth.pin)) != 1 {
		s.auth.recordFailure(ip)
		time.Sleep(300 * time.Millisecond)
		writeError(w, http.StatusUnauthorized, "incorrect PIN")
		return
	}
	s.auth.recordSuccess(ip)
	s.setSessionCookie(w, r, s.auth.newToken(), int(sessionTTL.Seconds()))
	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.setSessionCookie(w, r, "", -1)
	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": false})
}
