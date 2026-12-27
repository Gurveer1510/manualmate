package httpapi

import (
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
	for _, path := range []string{"/api/login", "/api/register"} {
		r := httptest.NewRequest("POST", path, strings.NewReader(`{"username":"alice","password":"test-password-only"}`))
		r.Header.Set("Origin", "https://attacker.test")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("foreign origin accepted: %d", w.Code)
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
		s.loginLimit.allow("alice")
	}
	if s.loginLimit.allow("alice") {
		t.Fatal("login attempts are unbounded")
	}
	if !s.loginLimit.allow("bob") {
		t.Fatal("another user was locked out")
	}
}
