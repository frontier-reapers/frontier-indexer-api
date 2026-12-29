package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type memoryL2Backend struct {
	data map[string][]byte
	hits atomic.Int32
	sets atomic.Int32
}

func (m *memoryL2Backend) read(_ context.Context, key string) ([]byte, error) {
	raw, ok := m.data[key]
	if !ok {
		return nil, errors.New("miss")
	}
	m.hits.Add(1)
	return raw, nil
}

func (m *memoryL2Backend) write(_ context.Context, key string, value []byte, _ time.Duration) error {
	m.data[key] = append([]byte(nil), value...)
	m.sets.Add(1)
	return nil
}

func newTribeTestServer(t *testing.T, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/tribes/100":
			_, _ = w.Write([]byte(`{"id":100,"name":"Vanguard"}`))
		case "/tribes/200":
			_, _ = w.Write([]byte(`{"data":{"id":200,"name":" Outriders "}}`))
		case "/tribes/404":
			w.WriteHeader(http.StatusNotFound)
		case "/tribes/500":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			_, _ = w.Write([]byte(`{invalid`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func assertTribeLookup(t *testing.T, r *tribeResolver, id, want string) {
	t.Helper()
	got := r.lookup(t.Context(), id)
	if want == "" {
		if got != nil {
			t.Fatalf("id=%s: got %q, want nil", id, *got)
		}
		return
	}
	if got == nil || *got != want {
		t.Fatalf("id=%s: got %v, want %q", id, got, want)
	}
}

func TestTribeResolverCachingAndErrors(t *testing.T) {
	var calls atomic.Int32
	srv := newTribeTestServer(t, &calls)
	l2 := &memoryL2Backend{data: map[string][]byte{}}
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	r := newTribeResolver(srv.URL, l2, srv.Client())
	r.now = func() time.Time { return now }

	assertTribeLookup(t, r, "0", "")
	if calls.Load() != 0 {
		t.Fatalf("invalid tribe id called upstream: %d", calls.Load())
	}
	assertTribeLookup(t, r, "100", "Vanguard")
	assertTribeLookup(t, r, "100", "Vanguard")
	if calls.Load() != 1 {
		t.Fatalf("expected L1 cache hit, calls=%d", calls.Load())
	}
	assertTribeLookup(t, r, "200", "Outriders")
	assertTribeLookup(t, r, "404", "")
	assertTribeLookup(t, r, "404", "")
	if calls.Load() != 3 {
		t.Fatalf("expected negative cache hit for 404, calls=%d", calls.Load())
	}
	assertTribeLookup(t, r, "500", "")
	assertTribeLookup(t, r, "999", "")
	if l2.sets.Load() != 3 {
		t.Fatalf("expected only 200 and 404 cached in L2, got %d", l2.sets.Load())
	}
	assertTribeL2Hit(t, srv, l2, now, &calls)
}

func assertTribeL2Hit(t *testing.T, srv *httptest.Server, l2 *memoryL2Backend, now time.Time, calls *atomic.Int32) {
	t.Helper()
	before := calls.Load()
	r2 := newTribeResolver(srv.URL, l2, srv.Client())
	r2.now = func() time.Time { return now }
	assertTribeLookup(t, r2, "100", "Vanguard")
	if calls.Load() != before {
		t.Fatalf("expected L2 cache hit, calls=%d/%d", calls.Load(), before)
	}
}

func TestWorldAPIConfigValidation(t *testing.T) {
	for _, tt := range []struct {
		raw   string
		valid bool
	}{
		{"", true},
		{"https://world-api.example.invalid/v2/", true},
		{"http://world-api.example.invalid/v2", false},
		{"https://world-api.example.invalid/v2?x=1", false},
	} {
		env := map[string]string{"AUTH_PROVIDER": authNone, "WORLD_API_BASE_URL": tt.raw}
		cfg, err := loadConfig(func(k string) string { return env[k] })
		if (err == nil) != tt.valid {
			t.Errorf("WORLD_API_BASE_URL=%q: err=%v valid=%v", tt.raw, err, tt.valid)
		}
		if tt.raw == "" && (err != nil || cfg.worldAPIURL != defaultWorldAPIURL) {
			t.Errorf("expected default world API URL, got %q err=%v", cfg.worldAPIURL, err)
		}
	}
}

func newTribeRouteFixture(t *testing.T, captured *pageQuery) http.Handler {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tribes/1":
			_, _ = w.Write([]byte(`{"id":1,"name":"Vanguard"}`))
		case "/tribes/2":
			_, _ = w.Write([]byte(`{"id":2,"name":"Outriders"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	store := fixtureStore{
		tribeIDsFn: func(string) ([]string, error) { return []string{"1", "2", "3"}, nil },
		charactersFn: func(_ string, q pageQuery) ([]character, error) {
			*captured = q
			name := "Alice"
			return []character{
				{ID: "11", ObjectID: "o1", Name: &name, TribeID: "1"},
				{ID: "12", ObjectID: "o2", Name: nil, TribeID: "2"},
			}, nil
		},
	}
	mux := http.NewServeMux()
	registerDataRoutes(mux, map[string]struct{}{"fixture": {}}, store, nil, newTribeResolver(srv.URL, nil, srv.Client()))
	return mux
}

func TestTribesListEndpoint(t *testing.T) {
	var captured pageQuery
	mux := newTribeRouteFixture(t, &captured)
	w := callRoute(mux, "GET", tenantRoute+"/tribes", "")
	if w.Code != 200 {
		t.Fatalf("GET /tribes: status %d", w.Code)
	}
	var tl struct {
		Items []tribe `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &tl); err != nil {
		t.Fatal(err)
	}
	if len(tl.Items) != 3 || *tl.Items[0].Name != "Outriders" || *tl.Items[1].Name != "Vanguard" || tl.Items[2].Name != nil {
		t.Fatalf("unexpected tribes order: %+v", tl.Items)
	}
	if callRoute(mux, "GET", tenantRoute+"/tribes?q=x", "").Code != 400 {
		t.Error("unexpected query param accepted on /tribes")
	}
}

func TestCharacterTribeFilterAndSort(t *testing.T) {
	var captured pageQuery
	mux := newTribeRouteFixture(t, &captured)
	res := readResult[page[character]](t, callRoute(mux, "GET", tenantRoute+"/characters?limit=1&tribeId=1&sort=tribeId&dir=desc", ""))
	if len(res.Items) != 1 || res.Items[0].TribeName == nil || *res.Items[0].TribeName != "Vanguard" || res.NextCursor == nil {
		t.Fatalf("unexpected enriched page: %+v", res)
	}
	if captured.sortBy != "tribeId" || captured.sortDir != "desc" || captured.tribeID != "1" {
		t.Fatalf("unexpected captured query: %+v", captured)
	}
	assertBadCharacterCursors(t, mux, *res.NextCursor)
	assertBadCharacterQueries(t, mux)
}

func assertBadCharacterCursors(t *testing.T, mux http.Handler, cursor string) {
	t.Helper()
	for _, bad := range []string{"&tribeId=2&sort=tribeId&dir=desc", "&tribeId=1&sort=name&dir=desc", "&tribeId=1&sort=tribeId&dir=asc"} {
		if code := callRoute(mux, "GET", tenantRoute+"/characters?limit=1"+bad+"&cursor="+cursor, "").Code; code != 400 {
			t.Errorf("cursor mismatch %q: got %d want 400", bad, code)
		}
	}
}

func assertBadCharacterQueries(t *testing.T, mux http.Handler) {
	t.Helper()
	for _, bad := range []string{"sort=bogus", "sort=tribe", "dir=sideways", "tribe=1", "tribeId=vangu", "tribeId=" + strings.Repeat("1", 21)} {
		if code := callRoute(mux, "GET", tenantRoute+"/characters?"+bad, "").Code; code != 400 {
			t.Errorf("bad query %q: got %d want 400", bad, code)
		}
	}
}

func TestBuildCharactersQuerySQL(t *testing.T) {
	for _, sortBy := range []string{"id", "name", "tribeId"} {
		for _, sortDir := range []string{"asc", "desc"} {
			sql, args := buildCharactersQuery("stillness", pageQuery{
				limit: 25, filter: "pi", tribeID: "1",
				sortBy: sortBy, sortDir: sortDir,
				after: cursor{ID: "obj-1", ItemID: "10", Key: "alpha"},
			})
			wantArgs := 9
			if sortBy == "id" {
				wantArgs = 7
			}
			if !strings.Contains(sql, "ORDER BY") || strings.Contains(sql, "unnest") || len(args) != wantArgs {
				t.Fatalf("unexpected query for %s %s: %d args (want %d)\n%s", sortBy, sortDir, len(args), wantArgs, sql)
			}
		}
	}
}
