package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBrowserCORS(t *testing.T) {
	const approved = "https://app.example.invalid"
	c := config{provider: authJWT, origins: []string{approved}}
	handler := newServer(c, nil, nil, nil).Handler
	for _, tt := range []struct {
		name, method, origin, requestMethod, requestHeaders, allow string
		status                                                     int
	}{
		{"bearer preflight", "OPTIONS", approved, "GET", "authorization", approved, 204},
		{"method not allowed", "OPTIONS", approved, "POST", "authorization", "", 204},
		{"unlisted origin", "OPTIONS", approved + ".example.invalid", "GET", "authorization", "", 204},
		{"unlisted header", "OPTIONS", approved, "GET", "x-foreign-header", "", 204},
		{"ordinary OPTIONS requires authentication", "OPTIONS", approved, "", "", approved, 401},
		{"API request still requires authentication", "GET", approved, "", "", approved, 401},
		{"unlisted actual origin", "GET", "https://other.example.invalid", "", "", "", 401},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, "/indexer/v1/status", nil)
			r.Header.Set("Origin", tt.origin)
			if tt.requestMethod != "" {
				r.Header.Set("Access-Control-Request-Method", tt.requestMethod)
				r.Header.Set("Access-Control-Request-Headers", tt.requestHeaders)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			assertCORS(t, w, tt.status, tt.allow)
		})
	}
}

func assertCORS(t *testing.T, w *httptest.ResponseRecorder, status int, allow string) {
	t.Helper()
	if w.Code != status || w.Header().Get("Access-Control-Allow-Origin") != allow {
		t.Fatalf("status = %d, allowed origin = %q; want %d, %q", w.Code, w.Header().Get("Access-Control-Allow-Origin"), status, allow)
	}
	if w.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Error("credentialed CORS must stay disabled")
	}
	if status == 204 && allow != "" && !strings.EqualFold(w.Header().Get("Access-Control-Allow-Headers"), "authorization") {
		t.Error("approved preflight did not permit the Authorization header")
	}
}

func TestNoneMode(t *testing.T) {
	c := config{provider: authNone}
	v, err := newVerifier(t.Context(), c)
	if err != nil || v != nil {
		t.Fatalf("none should not instantiate a verifier: %v", err)
	}
	r := httptest.NewRequest(http.MethodGet, "/indexer/v1/status", nil)
	w := httptest.NewRecorder()
	newServer(c, v, nil, nil).Handler.ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Header().Get("WWW-Authenticate") != "" {
		t.Fatalf("none mode did not allow anonymous access: %d", w.Code)
	}
}
