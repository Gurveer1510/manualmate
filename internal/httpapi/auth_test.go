package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"manualmate/internal/config"
)

func testServer(t *testing.T) *Server {
	t.Helper()
	s, err := New(config.Config{Password: "test-password-only", SessionSecret: strings.Repeat("x", 32), Origin: "https://manualmate.test", SecureCookies: true}, nil, nil, make(chan struct{}, 1), nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func TestAuthAndOrigin(t *testing.T) {
	s := testServer(t)
	handler := s.Handler()
	for _, tc := range []struct {
		origin, password string
		status           int
	}{
		{"https://attacker.test", "test-password-only", 403},
		{"https://manualmate.test", "incorrect", 401},
		{"https://manualmate.test", "test-password-only", 200},
	} {
		r := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"`+tc.password+`"}`))
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("got %d want %d", w.Code, tc.status)
		}
		if w.Code == 200 {
			cookies := w.Result().Cookies()
			if len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteStrictMode {
				t.Fatal("insecure cookie")
			}
			check := httptest.NewRequest("GET", "/", nil)
			check.AddCookie(cookies[0])
			if !s.authenticated(check) {
				t.Fatal("session rejected")
			}
			cookies[0].Value += "tampered"
			check = httptest.NewRequest("GET", "/", nil)
			check.AddCookie(cookies[0])
			if s.authenticated(check) {
				t.Fatal("tampered session accepted")
			}
		}
	}
}
func TestPrivateRoutesRequireSession(t *testing.T) {
	s := testServer(t)
	for _, path := range []string{"/api/appliances", "/api/appliances/abc/manual", "/api/chats/abc/messages", "/api/status"} {
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 401 {
			t.Fatalf("%s exposed: %d", path, w.Code)
		}
	}
}
func TestLoginRateLimit(t *testing.T) {
	s := testServer(t)
	for range 10 {
		s.loginLimit.allow()
	}
	if s.loginLimit.allow() {
		t.Fatal("login attempts are unbounded")
	}
}
