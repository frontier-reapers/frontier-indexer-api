package main

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestProviderConfiguration(t *testing.T) {
	for _, tt := range []struct {
		name string
		env  map[string]string
		want string // Empty means configuration must fail.
	}{
		{"default", map[string]string{"API_AUDIENCE": testAudience, "JWT_ISSUER": testIssuer, "JWT_JWKS_URL": "https://auth.example.invalid/jwks"}, authJWT},
		{"missing JWT settings", nil, ""},
		{"introspection not auto-selected", introspectionEnv(""), ""},
		{"opaque introspection", introspectionEnv(authIntrospection), authIntrospection},
		{"explicit none needs no auth settings", map[string]string{"AUTH_PROVIDER": authNone}, authNone},
		{"typo is never none", introspectionEnv("None"), ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, err := loadConfig(func(key string) string { return tt.env[key] })
			if tt.want == "" {
				if err == nil {
					t.Fatal("configuration unexpectedly accepted")
				}
				return
			}
			if err != nil || c.provider != tt.want || c.addr != "127.0.0.1:8080" {
				t.Fatalf("got provider %q, addr %q, error %v", c.provider, c.addr, err)
			}
		})
	}
}

func introspectionEnv(provider string) map[string]string {
	return map[string]string{
		"AUTH_PROVIDER": provider, "API_AUDIENCE": testAudience,
		"ARSENAL_INTROSPECTION_URL": "https://auth.example.invalid/introspect",
		"ARSENAL_CLIENT_ID":         "fixture-client",
		"ARSENAL_CLIENT_SECRET":     "fixture-secret",
	}
}

func TestInvalidAuthSettings(t *testing.T) {
	for _, tt := range []struct{ provider, key, value string }{
		{authJWT, "JWT_ISSUER", ""},
		{authJWT, "JWT_JWKS_URL", "http://auth.example.invalid/jwks"},
		{authJWT, "JWT_JWKS_URL", "https://auth.example.invalid/jwks?query=1"},
		{authJWT, "JWT_JWKS_URL", "https://auth.example.invalid/jwks#"},
		{authIntrospection, "ARSENAL_INTROSPECTION_URL", "https://fixture@auth.example.invalid/introspect"},
		{authIntrospection, "API_AUDIENCE", "indexer.example.invalid"},
		{authIntrospection, "ARSENAL_CLIENT_ID", ""},
	} {
		t.Run(tt.key+"/"+tt.value, func(t *testing.T) {
			env := introspectionEnv(tt.provider)
			env["JWT_ISSUER"] = testIssuer
			env["JWT_JWKS_URL"] = "https://auth.example.invalid/jwks"
			env[tt.key] = tt.value
			if _, err := loadConfig(func(key string) string { return env[key] }); err == nil {
				t.Fatal("unexpectedly accepted invalid configuration")
			}
		})
	}
}

func TestInvalidVerifierProvider(t *testing.T) {
	if _, err := newVerifier(t.Context(), config{provider: "unexpected"}); err == nil {
		t.Fatal("unrecognized verifier accepted")
	}
	if _, err := newVerifier(t.Context(), config{provider: authJWT, jwksURL: "%"}); err == nil {
		t.Fatal("JWT verifier accepted an invalid key URL")
	}
}

func TestServeRejectsUnavailableListener(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := serve(config{addr: listener.Addr().String(), provider: authNone}, nil); err == nil {
		t.Fatal("listener conflict not reported")
	}
	if err := serve(config{databaseURL: "postgres://fixture@127.0.0.1/test?sslmode=invalid"}, nil); err == nil {
		t.Fatal("invalid database configuration did not block startup")
	}
}

func TestCORSOriginConfiguration(t *testing.T) {
	for _, value := range []string{"*", "https://*.example.invalid", "null", "https://example.invalid/", "https://example.invalid?", "http://example.invalid", "https://example.invalid,"} {
		if _, err := parseOrigins(value); err == nil {
			t.Errorf("invalid origin %q accepted", value)
		}
	}
	origins, err := parseOrigins("https://app.example.invalid, http://localhost:5173, http://[::1]:3000")
	want := []string{"https://app.example.invalid", "http://localhost:5173", "http://[::1]:3000"}
	if err != nil || !slices.Equal(origins, want) {
		t.Fatalf("origins = %v, error %v", origins, err)
	}
}

func TestStartupMessage(t *testing.T) {
	minimal := startupMessage("127.0.0.1:8080", config{provider: authNone})
	wantMinimal := "frontier-indexer-api listening on 127.0.0.1:8080 (auth=none, db=disabled, tenants=none, cache=disabled)"
	if minimal != wantMinimal {
		t.Fatalf("got %q, want %q", minimal, wantMinimal)
	}

	dsn := "postgres://fixture-user:fixture-secret@127.0.0.1:5432/frontier"
	secret := "super-secret-client-value"
	socket := "/run/private/kill-cache.sock"
	full := startupMessage("127.0.0.1:9090", config{
		provider:        authJWT,
		databaseURL:     dsn,
		clientSecret:    secret,
		killCacheSocket: socket,
		tenants: map[string]struct{}{
			"stillness": {},
			"alpha":     {},
		},
	})
	wantFull := "frontier-indexer-api listening on 127.0.0.1:9090 (auth=jwt, db=enabled, tenants=alpha,stillness, cache=enabled)"
	if full != wantFull {
		t.Fatalf("got %q, want %q", full, wantFull)
	}
	for _, forbidden := range []string{dsn, "fixture-secret", secret, socket} {
		if strings.Contains(full, forbidden) {
			t.Errorf("startup message leaked %q: %q", forbidden, full)
		}
	}
}

func TestServeServerLogsListeningAndStops(t *testing.T) {
	c := config{addr: "127.0.0.1:0", provider: authNone}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	logged := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		errCh <- serveServer(ctx, newServer(c, nil, nil, nil), c, func(format string, args ...any) {
			logged <- fmt.Sprintf(format, args...)
		})
	}()

	select {
	case msg := <-logged:
		if !strings.Contains(msg, "frontier-indexer-api listening on 127.0.0.1:") || !strings.Contains(msg, "auth=none") {
			t.Fatalf("unexpected startup message: %q", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for listening log")
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("serveServer returned unexpected error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for serveServer to stop")
	}
}
