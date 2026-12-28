package main

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	testIssuer   = "https://auth.example.invalid"
	testAudience = "https://indexer.example.invalid"
	testKID      = "fixture-signing-key"
)

func TestJWTAccess(t *testing.T) {
	key := fixtureKey(t)
	untrustedKey := fixtureKey(t)
	body := fixtureJWKS(t, &key.PublicKey)
	var lookups atomic.Int32
	issuer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		lookups.Add(1)
		_, _ = w.Write(body)
	}))
	defer issuer.Close()
	const browserOrigin = "https://app.example.invalid"
	c := config{provider: authJWT, issuer: testIssuer, audience: testAudience, jwksURL: issuer.URL, origins: []string{browserOrigin}}
	v, err := newJWTVerifier(t.Context(), c, issuer.Client())
	if err != nil {
		t.Fatal(err)
	}
	app := newServer(c, v, nil, nil).Handler

	for _, tt := range []struct {
		name string
		edit func(*jwt.Token)
		key  any
		code int
	}{
		{"valid access token", nil, key, 200},
		{"registered type with application prefix", func(t *jwt.Token) { t.Header["typ"] = "application/at+jwt" }, key, 200},
		{"untrusted signing key", nil, untrustedKey, 401},
		{"generic JWT type", func(t *jwt.Token) { t.Header["typ"] = "JWT" }, key, 401},
		{"wrong issuer", claim("iss", "https://other.example.invalid"), key, 401},
		{"wrong audience", claim("aud", "https://other.example.invalid"), key, 401},
		{"missing expiration", claim("exp", nil), key, 401},
		{"expired", claim("exp", time.Now().Add(-time.Minute).Unix()), key, 401},
		{"not yet valid", claim("nbf", time.Now().Add(time.Minute).Unix()), key, 401},
		{"scope missing", claim("scope", nil), key, 403},
		{"legacy scope not accepted", claim("scope", "kills:read"), key, 403},
		{"scope not a substring", claim("scope", "indexer:reader"), key, 403},
		{"missing key ID", func(t *jwt.Token) { delete(t.Header, "kid") }, key, 401},
		{"unknown key ID with header URL", func(t *jwt.Token) { t.Header["kid"], t.Header["jku"] = "unknown", issuer.URL+"/other" }, key, 401},
		{"unrecognized critical header", func(t *jwt.Token) { t.Header["crit"] = []string{"example"} }, key, 401},
		{"wrong algorithm", func(t *jwt.Token) { t.Method, t.Header["alg"] = jwt.SigningMethodHS256, "HS256" }, []byte("fixture-secret"), 401},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/indexer/v1/status", nil)
			r.Header.Set("Authorization", "Bearer "+signedFixture(t, tt.key, tt.edit))
			r.Header.Set("Origin", browserOrigin)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			assertCORS(t, w, tt.code, browserOrigin)
		})
	}
	if calls := lookups.Load(); calls != 1 {
		t.Fatalf("JWKS requests = %d, want only the initial load", calls)
	}
}

func TestJWKSStartupRejectsRedirectAndOversize(t *testing.T) {
	key := fixtureKey(t)
	body := fixtureJWKS(t, &key.PublicKey)
	var redirected atomic.Bool
	issuer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/untrusted-path", http.StatusFound)
		case "/untrusted-path":
			redirected.Store(true)
			_, _ = w.Write(body)
		default:
			_, _ = w.Write(append([]byte(strings.Repeat(" ", maxJWKSBytes)), body...))
		}
	}))
	defer issuer.Close()
	client := newAuthClient()
	client.Transport = issuer.Client().Transport
	for _, path := range []string{"/redirect", "/oversized"} {
		c := config{issuer: testIssuer, audience: testAudience, jwksURL: issuer.URL + path}
		if _, err := newJWTVerifier(t.Context(), c, client); err == nil {
			t.Errorf("unexpectedly used keys from %s", path)
		}
	}
	if redirected.Load() {
		t.Error("JWKS redirect followed")
	}
}

func fixtureKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func fixtureJWKS(t *testing.T, key *rsa.PublicKey) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "kid": testKID, "use": "sig", "alg": "RS256",
		"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func claim(name string, value any) func(*jwt.Token) {
	return func(token *jwt.Token) {
		claims := token.Claims.(jwt.MapClaims)
		if value == nil {
			delete(claims, name)
		} else {
			claims[name] = value
		}
	}
}

func signedFixture(t *testing.T, key any, edit func(*jwt.Token)) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": testIssuer, "aud": testAudience, "scope": requiredScope, "exp": time.Now().Add(time.Minute).Unix(),
	})
	token.Header["typ"], token.Header["kid"] = "at+jwt", testKID
	if edit != nil {
		edit(token)
	}
	raw, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
