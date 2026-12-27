package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	"manualmate/internal/store"
)

type limiter struct {
	mu       sync.Mutex
	attempts map[string]int
	total    int
	until    time.Time
}

func (l *limiter) allow(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Now().After(l.until) {
		l.attempts = make(map[string]int)
		l.total = 0
		l.until = time.Now().Add(time.Minute)
	}
	if l.total >= 60 || l.attempts[name] >= 10 {
		return false
	}
	l.attempts[name]++
	l.total++
	return true
}

type userKey struct{}

func username(r *http.Request) string {
	return r.Context().Value(userKey{}).(string)
}

// Only the browser holds the raw token. Rotating either secret revokes sessions.
func (s *Server) sessionHash(token string) []byte {
	mac := hmac.New(sha256.New, []byte(s.Config.SessionSecret))
	mac.Write([]byte(s.Config.Password + "\x00" + token))
	return mac.Sum(nil)
}

func (s *Server) cookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: "manualmate_session", Value: value, Path: "/", HttpOnly: true, Secure: s.Config.SecureCookies, SameSite: http.SameSiteStrictMode, MaxAge: maxAge})
}

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{2,31}$`)

func (s *Server) login(w http.ResponseWriter, r *http.Request)    { s.authenticate(w, r, false) }
func (s *Server) register(w http.ResponseWriter, r *http.Request) { s.authenticate(w, r, true) }

func (s *Server) authenticate(w http.ResponseWriter, r *http.Request, register bool) {
	var input struct{ Username, Password string }
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if json.NewDecoder(r.Body).Decode(&input) != nil {
		fail(w, 400, "Enter a username and password.")
		return
	}
	name := strings.ToLower(strings.TrimSpace(input.Username))
	if !validName.MatchString(name) {
		fail(w, 400, "Use 3–32 letters, numbers, underscores or hyphens. Start with a letter or number.")
		return
	}
	if !s.loginLimit.allow(name) {
		fail(w, 429, "Too many attempts. Try again in a minute.")
		return
	}
	ctx := r.Context()
	var newHash []byte
	var err error
	if register {
		if name == "owner" {
			fail(w, 409, "That username is taken.")
			return
		}
		if len([]rune(input.Password)) < 12 || len(input.Password) > 72 || strings.TrimSpace(input.Password) == "" {
			fail(w, 400, "Choose a password with at least 12 characters and at most 72 bytes.")
			return
		}
		newHash, err = bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
		if err != nil {
			serverError(w, err)
			return
		}
	} else {
		hash := s.passwordHash
		unknown := false
		if name != "owner" {
			hash, err = s.Store.PasswordHash(ctx, name)
			if errors.Is(err, store.ErrNotFound) {
				// Use the same work factor for unknown usernames.
				unknown = true
				hash = s.passwordHash
			} else if err != nil {
				serverError(w, err)
				return
			}
		}
		if bcrypt.CompareHashAndPassword(hash, []byte(input.Password)) != nil || unknown || len(input.Password) > 72 {
			fail(w, 401, "Incorrect username or password.")
			return
		}
	}
	token := store.ID() + store.ID()
	err = s.Store.StartSession(ctx, name, newHash, s.sessionHash(token))
	if errors.Is(err, store.ErrUsernameTaken) {
		fail(w, 409, "That username is taken.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	s.cookie(w, token, 12*3600)
	writeJSON(w, 200, map[string]string{"username": name})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	c, _ := r.Cookie("manualmate_session")
	if err := s.Store.EndSession(r.Context(), s.sessionHash(c.Value)); err != nil {
		serverError(w, err)
		return
	}
	s.cookie(w, "", -1)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) protect(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("manualmate_session")
		if err != nil || len(c.Value) != 64 {
			fail(w, 401, "Sign in to your workspace.")
			return
		}
		name, err := s.Store.SessionUser(r.Context(), s.sessionHash(c.Value))
		if err != nil {
			serverError(w, err)
			return
		}
		if name == "" || (r.Header.Get("X-ManualMate-User") != "" && r.Header.Get("X-ManualMate-User") != name) {
			fail(w, 401, "Sign in to your workspace.")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), userKey{}, name)))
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
