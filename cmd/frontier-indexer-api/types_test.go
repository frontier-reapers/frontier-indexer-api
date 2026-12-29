package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTypeTestServer(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/types/95325":
			_, _ = w.Write([]byte(`{"name":"Capacitor","groupName":"Energy","categoryName":"Module"}`))
		case "/types/98667":
			_, _ = w.Write([]byte(`{"data":{"name":"D-Fuel","groupName":"Basic Fuel","categoryName":"Commodity"}}`))
		case "/types/404":
			w.WriteHeader(http.StatusNotFound)
		case "/types/500":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			_, _ = w.Write([]byte(`not-json`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTypeResolverCachingAndEnvelope(t *testing.T) {
	var hits atomic.Int32
	srv := newTypeTestServer(t, &hits)
	l2 := &memoryL2Backend{data: make(map[string][]byte)}
	r := newTypeResolver(srv.URL, l2, srv.Client())

	got := r.resolveMany(t.Context(), []int64{95325, 98667, 95325, 0, -1, 404, 500, 999})
	assertResolvedTypes(t, got)
	before := hits.Load()
	got2 := r.resolveMany(t.Context(), []int64{95325, 98667, 404})
	if len(got2) != 2 || hits.Load() != before {
		t.Fatalf("expected memory cache hits, before=%d after=%d", before, hits.Load())
	}
	assertTypeL2Hit(t, srv, l2, &hits)
}

func assertResolvedTypes(t *testing.T, got map[int64]typeInfo) {
	t.Helper()
	if len(got) != 2 || got[95325].Name != "Capacitor" || got[95325].GroupName != "Energy" || got[98667].Name != "D-Fuel" {
		t.Fatalf("unexpected resolved types: %+v", got)
	}
}

func assertTypeL2Hit(t *testing.T, srv *httptest.Server, l2 *memoryL2Backend, hits *atomic.Int32) {
	t.Helper()
	r2 := newTypeResolver(srv.URL, l2, srv.Client())
	before := hits.Load()
	info, ok := r2.lookup(t.Context(), 95325)
	if !ok || info.Name != "Capacitor" || hits.Load() != before {
		t.Fatalf("expected L2 cache hit, ok=%v info=%+v before=%d after=%d", ok, info, before, hits.Load())
	}
}

func TestTypeResolverNilAndCanceled(t *testing.T) {
	var nilResolver *typeResolver
	if _, ok := nilResolver.lookup(t.Context(), 1); ok || len(nilResolver.resolveMany(t.Context(), []int64{1})) != 0 {
		t.Fatal("nil resolver should return empty")
	}
	r := newTypeResolver("https://example.invalid", nil, nil)
	if len(r.resolveMany(t.Context(), []int64{0, -5})) != 0 {
		t.Fatal("invalid type IDs should be ignored")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, ok := r.lookup(canceled, 1); ok {
		t.Fatal("canceled lookup should return false")
	}
}

func TestTypeResolverDecodeAndEviction(t *testing.T) {
	r := newTypeResolver("https://example.invalid", nil, nil)
	r.mem[1] = cachedType{found: true, info: typeInfo{Name: "Old"}, expires: time.Now().Add(-time.Second)}
	if _, ok := r.readMem(1); ok {
		t.Fatal("expired entry should miss")
	}
	if _, ok := decodeTypeInfo([]byte(`{"name":"   "}`)); ok {
		t.Fatal("empty name should fail decode")
	}
	info, ok := decodeTypeInfo([]byte(`{"name":"Valid","groupName":"` + strings.Repeat("g", 200) + `"}`))
	if !ok || len(info.GroupName) != typeMaxTextLen {
		t.Fatalf("expected truncated groupName, ok=%v len=%d", ok, len(info.GroupName))
	}
	for i := int64(1); i <= typeCacheMaxEntries; i++ {
		r.mem[i] = cachedType{found: true, info: typeInfo{Name: "x"}, expires: time.Now().Add(time.Hour)}
	}
	r.writeMem(typeCacheMaxEntries+1, cachedType{found: true, info: typeInfo{Name: "y"}, expires: time.Now().Add(time.Hour)})
	if len(r.mem) != 1 {
		t.Fatalf("expected map reset on cap, got len=%d", len(r.mem))
	}
}
