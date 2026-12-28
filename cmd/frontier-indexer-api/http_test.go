package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAuthenticatedRouter(t *testing.T) {
	const audience = "https://indexer-api.example.invalid"
	expiry := time.Now().Add(time.Hour).Unix()
	active := func(aud, scope string, exp int64) string {
		return fmt.Sprintf(`{"active":true,"aud":%s,"exp":%d,"scope":%q}`, aud, exp, scope)
	}
	const header = "Bearer fixture-token"
	ok := active(fmt.Sprintf("%q", audience), "profile "+requiredScope, expiry)
	for _, tt := range []struct {
		name, method, path, auth, reply, challenge, response string
		status, issuerStatus                                 int
		calls                                                int
	}{
		{"no token", "GET", "/indexer/v1/status", "", "", "Bearer", "unauthorized", 401, 0, 0},
		{"malformed token", "GET", "/indexer/v1/status", "Bearer foo,bar", "", "Bearer", "unauthorized", 401, 0, 0},
		{"wrong scheme", "GET", "/indexer/v1/status", "Basic fixture-token", "", "Bearer", "unauthorized", 401, 0, 0},
		{"oversized token", "GET", "/indexer/v1/status", "Bearer " + strings.Repeat("x", 8192), "", "Bearer", "unauthorized", 401, 0, 0},
		{"unknown path without auth", "GET", "/nope", "", "", "Bearer", "unauthorized", 401, 0, 0},
		{"preflight without auth", "OPTIONS", "/indexer/v1/status", "", "", "Bearer", "unauthorized", 401, 0, 0},
		{"active", "GET", "/indexer/v1/status", "bEaReR  fixture-token", ok, "", "ok", 200, 200, 1},
		{"active audience array", "GET", "/indexer/v1/status", header, active(fmt.Sprintf(`["https://another.example.invalid",%q]`, audience), requiredScope, expiry), "", "ok", 200, 200, 1},
		{"HEAD", "HEAD", "/indexer/v1/status", header, ok, "", "", 200, 200, 1},
		{"unknown path after auth", "GET", "/nope", header, ok, "", "not_found", 404, 200, 1},
		{"legacy status removed", "GET", "/v1/status", header, ok, "", "not_found", 404, 200, 1},
		{"wrong method", "POST", "/indexer/v1/status", header, ok, "", "method_not_allowed", 405, 200, 1},
		{"inactive", "GET", "/indexer/v1/status", header, `{"active":false}`, `Bearer error="invalid_token"`, "invalid_token", 401, 200, 1},
		{"other audience", "GET", "/indexer/v1/status", header, active(`"https://other.example.invalid"`, requiredScope, expiry), `Bearer error="invalid_token"`, "invalid_token", 401, 200, 1},
		{"absent audience", "GET", "/indexer/v1/status", header, fmt.Sprintf(`{"active":true,"exp":%d,"scope":"indexer:read"}`, expiry), `Bearer error="invalid_token"`, "invalid_token", 401, 200, 1},
		{"expired", "GET", "/indexer/v1/status", header, active(fmt.Sprintf("%q", audience), requiredScope, expiry-7200), `Bearer error="invalid_token"`, "invalid_token", 401, 200, 1},
		{"wrong scope", "GET", "/indexer/v1/status", header, active(fmt.Sprintf("%q", audience), "indexer:reader", expiry), `Bearer error="insufficient_scope", scope="indexer:read"`, "insufficient_scope", 403, 200, 1},
		{"malformed reply", "GET", "/indexer/v1/status", header, ok + "{}", "", "auth_unavailable", 503, 200, 1},
		{"oversized reply", "GET", "/indexer/v1/status", header, ok + strings.Repeat(" ", maxReplyBytes), "", "auth_unavailable", 503, 200, 1},
		{"missing active", "GET", "/indexer/v1/status", header, `{}`, "", "auth_unavailable", 503, 200, 1},
		{"issuer rejects client", "GET", "/indexer/v1/status", header, "private issuer text", "", "auth_unavailable", 503, 401, 1},
		{"redirect", "GET", "/indexer/v1/status", header, "", "", "auth_unavailable", 503, 307, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := make(chan struct{}, 2)
			issuer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls <- struct{}{}
				if r.URL.Path != "/introspect" {
					t.Error("introspection redirect followed")
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				assertIntrospectionRequest(t, r)
				if tt.issuerStatus == 307 {
					w.Header().Set("Location", "/unexpected-redirect")
				}
				w.WriteHeader(tt.issuerStatus)
				_, _ = w.Write([]byte(tt.reply))
			}))
			defer issuer.Close()

			c := config{endpoint: issuer.URL + "/introspect", clientID: "fixture:id", clientSecret: "fixture secret", audience: audience}
			client := newAuthClient()
			client.Transport = issuer.Client().Transport // Trust the test CA.
			v := introspector{config: c, client: client}
			r := httptest.NewRequest(tt.method, tt.path, nil)
			if tt.auth != "" {
				r.Header.Set("Authorization", tt.auth)
			}
			w := httptest.NewRecorder()
			routes(v, c, nil, nil).ServeHTTP(w, r)

			if w.Code != tt.status || len(calls) != tt.calls {
				t.Errorf("status/calls: (%d,%d), want (%d,%d)", w.Code, len(calls), tt.status, tt.calls)
			}
			assertAuthResponse(t, w, tt.challenge, tt.response)
		})
	}
}

func assertIntrospectionRequest(t *testing.T, r *http.Request) {
	t.Helper()
	user, secret, basic := r.BasicAuth()
	if r.Method != "POST" || r.URL.RawQuery != "" || !basic || user != "fixture%3Aid" || secret != "fixture+secret" {
		t.Error("unexpected introspection request")
	}
	if err := r.ParseForm(); err != nil || r.PostForm.Get("token") != "fixture-token" ||
		r.PostForm.Get("token_type_hint") != "access_token" {
		t.Error("unexpected introspection form")
	}
}

func assertAuthResponse(t *testing.T, w *httptest.ResponseRecorder, challenge, response string) {
	t.Helper()
	if w.Header().Get("WWW-Authenticate") != challenge {
		t.Errorf("challenge = %q", w.Header().Get("WWW-Authenticate"))
	}
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Type") != "application/json" {
		t.Error("response lacks JSON or no-store header")
	}
	if !strings.Contains(w.Body.String(), response) || strings.Contains(w.Body.String(), "private issuer text") {
		t.Error("unexpected response body")
	}
	if w.Code == 405 && w.Header().Get("Allow") != "GET, HEAD" {
		t.Error("method rejected without Allow")
	}
}

func TestDuplicateAuthorizationRejected(t *testing.T) {
	h := http.Header{}
	h.Add("Authorization", "Bearer first")
	h.Add("Authorization", "Bearer second")
	if bearerToken(h) != "" {
		t.Fatal("duplicate Authorization accepted")
	}
}

func TestOptionsStarRequiresAuthorization(t *testing.T) {
	s := httptest.NewUnstartedServer(nil)
	s.Config = newServer(config{}, nil, nil, nil)
	s.Start()
	defer s.Close()

	r, err := http.NewRequest(http.MethodOptions, s.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.URL.Path = "*"
	res, err := s.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("OPTIONS * status = %d, want 401", res.StatusCode)
	}
}

func TestTransportFailureIsUnavailable(t *testing.T) {
	issuer := httptest.NewTLSServer(nil)
	issuer.Close()
	c := config{provider: authIntrospection, endpoint: issuer.URL}
	v, err := newVerifier(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	app := newServer(c, v, nil, nil)
	r := httptest.NewRequest("GET", "/indexer/v1/status", nil)
	r.Header.Set("Authorization", "Bearer fixture-token")
	w := httptest.NewRecorder()
	app.Handler.ServeHTTP(w, r)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
}
