package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type memoryKillCache struct {
	entries map[string][]byte
	ttl     time.Duration
	failure error
}

func (m *memoryKillCache) read(_ context.Context, key string) ([]byte, error) {
	return m.entries[key], m.failure
}

func (m *memoryKillCache) write(_ context.Context, key string, payload []byte, ttl time.Duration) error {
	if m.failure != nil {
		return m.failure
	}
	m.entries[key], m.ttl = payload, ttl
	return nil
}

func TestSystemKillsCache(t *testing.T) {
	backend := &memoryKillCache{entries: make(map[string][]byte)}
	var reads int
	store := fixtureStore{systemsFn: func(string, timeWindow) ([]systemCount, error) {
		reads++
		return nil, nil
	}}
	path := tenantRoute + "/kills/by-solarsystem"
	api := func(provider string) http.Handler {
		return routes(nil, testDataConfig(provider), store, &killCache{backend: backend})
	}
	first := callRoute(api(authNone), "GET", path, "")
	second := callRoute(api(authNone), "GET", path, "") // New API instance, same cache.
	if first.Code != 200 || second.Body.String() != first.Body.String() || reads != 1 || backend.ttl != 15*time.Minute {
		t.Fatalf("expected a shared 15-minute snapshot, got %d, %d, %d reads, %v TTL", first.Code, second.Code, reads, backend.ttl)
	}
	for _, target := range []string{
		strings.Replace(path, "/fixture/", "/other/", 1),
		path + "?to=2030-01-01T00:00:00Z",
		path + "?to=2029-12-31T19:00:00-05:00",
		path + "?from=2029-12-30T00:00:00Z&to=2030-01-01T00:00:00Z",
	} {
		if w := callRoute(api(authNone), "GET", target, ""); w.Code != 200 {
			t.Fatalf("%s: %d", target, w.Code)
		}
	}
	if reads != 4 {
		t.Fatalf("timezone aliases must hit; distinct tenants and bounds must miss: %d reads", reads)
	}
	if w := callRoute(api(authJWT), "GET", path, ""); w.Code != 401 {
		t.Fatal("cache hit must not bypass authorization")
	}
}

func TestKillCacheFallback(t *testing.T) {
	bad := errors.New("offline")
	backend := &memoryKillCache{entries: map[string][]byte{"key": []byte(`{}`)}}
	cache := &killCache{backend: backend}
	load := func(context.Context) (systemKills, error) {
		return systemKills{time.Unix(0, 0), time.Unix(1, 0), []systemCount{}}, nil
	}
	if got, err := cache.get(t.Context(), "key", load); err != nil || got.Items == nil || backend.ttl != killCacheTTL {
		t.Fatalf("bad payload must be replaced: %+v, %v", got, err)
	}
	backend.failure = bad
	if got, err := cache.get(t.Context(), "key", load); err != nil || got.Items == nil {
		t.Fatalf("Valkey outage must not prevent PostgreSQL reads: %+v, %v", got, err)
	}
	backend.failure = nil
	_, err := cache.get(t.Context(), "failure", func(context.Context) (systemKills, error) { return systemKills{}, bad })
	if !errors.Is(err, bad) || backend.entries["failure"] != nil {
		t.Fatalf("query failure should propagate and not be cached: %v", err)
	}
}

func TestKillCacheCoalesces(t *testing.T) {
	backend := &memoryKillCache{entries: make(map[string][]byte)}
	cache := &killCache{backend: backend}
	var reads atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	load := func(context.Context) (systemKills, error) {
		if reads.Add(1) == 1 {
			close(started)
		}
		<-release
		return systemKills{time.Unix(0, 0), time.Unix(1, 0), []systemCount{}}, nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	leader := make(chan error, 1)
	go func() { _, err := cache.get(ctx, "key", load); leader <- err }()
	<-started
	cancel()
	if err := <-leader; err != context.Canceled {
		t.Fatalf("disconnected caller should return: %v", err)
	}
	waiter := make(chan error, 1)
	go func() { _, err := cache.get(t.Context(), "key", load); waiter <- err }()
	close(release)
	if err := <-waiter; err != nil || reads.Load() != 1 {
		t.Fatalf("expected one shared successful load, got %d reads, %v", reads.Load(), err)
	}
}

func TestValkeyKillCache(t *testing.T) {
	socket := os.Getenv("TEST_VALKEY_SOCKET")
	if socket == "" {
		t.Skip("set TEST_VALKEY_SOCKET to an isolated Valkey Unix socket")
	}
	key := "frontier:system-kills:v1|integration||"
	client := newKillCacheClient(socket)
	if err := (valkeyKillCache{client}).write(t.Context(), key, []byte("fixture"), killCacheTTL); err != nil {
		t.Fatal(err)
	}
	_ = client.Close()

	client = newKillCacheClient(socket)
	defer client.Close()
	if got, err := (valkeyKillCache{client}).read(t.Context(), key); err != nil || string(got) != "fixture" {
		t.Fatalf("cache unavailable after reconnect: %q, %v", got, err)
	}
	if ttl, err := client.PTTL(t.Context(), key).Result(); err != nil || ttl <= 0 || ttl > killCacheTTL {
		t.Fatalf("unexpected Valkey expiry: %v, %v", ttl, err)
	}
}
