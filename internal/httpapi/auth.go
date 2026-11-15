package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	"manualmate/internal/store"
)

type limiter struct {
	mu    sync.Mutex
	count int
	until time.Time
}

func (l *limiter) allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Now().After(l.until) {
		l.count = 0
		l.until = time.Now().Add(time.Minute)
	}
	l.count++
	return l.count <= 10
}

func (s *Server) signature(payload string) string {
	mac := hmac.New(sha256.New, []byte(s.Config.SessionSecret+s.Config.Password))
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}
func (s *Server) authenticated(r *http.Request) bool {
	c, err := r.Cookie("manualmate_session")
	if err != nil {
		return false
	}
	parts := strings.Split(c.Value, ".")
	if len(parts) != 3 {
		return false
	}
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	return hmac.Equal([]byte(s.signature(parts[0]+"."+parts[1])), []byte(parts[2]))
}
func (s *Server) cookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: "manualmate_session", Value: value, Path: "/", HttpOnly: true, Secure: s.Config.SecureCookies, SameSite: http.SameSiteStrictMode, MaxAge: maxAge})
}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.loginLimit.allow() {
		fail(w, 429, "Too many sign-in attempts. Try again in a minute.")
		return
	}
	var input struct {
		Password string `json:"password"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if json.NewDecoder(r.Body).Decode(&input) != nil {
		fail(w, 400, "Enter your workspace password.")
		return
	}
	if bcrypt.CompareHashAndPassword(s.passwordHash, []byte(input.Password)) != nil {
		fail(w, 401, "That password is incorrect.")
		return
	}
	payload := fmt.Sprintf("%d.%s", time.Now().Add(12*time.Hour).Unix(), store.ID())
	s.cookie(w, payload+"."+s.signature(payload), 12*3600)
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func (s *Server) protect(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authenticated(r) {
			fail(w, 401, "Sign in to your workspace.")
			return
		}
		next(w, r)
	}
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; frame-ancestors 'self'; base-uri 'none'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		if r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" {
			if r.Header.Get("Origin") != s.Config.Origin {
				fail(w, 403, "Request origin is not allowed. Check APP_ORIGIN on the server.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
