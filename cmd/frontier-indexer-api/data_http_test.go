package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const tenantRoute = "/indexer/v1/fixture"

func testDataConfig(provider string) config {
	return config{provider: provider, tenants: map[string]struct{}{"fixture": {}, "other": {}}}
}

type fixtureStore struct {
	charactersFn func(string, pageQuery) ([]character, error)
	tribeIDsFn   func(string) ([]string, error)
	killsFn      func(string, pageQuery) ([]kill, error)
	systemsFn    func(string, timeWindow) ([]systemCount, error)
}

func (s fixtureStore) characters(_ context.Context, tenant string, q pageQuery) ([]character, error) {
	return s.charactersFn(tenant, q)
}
func (s fixtureStore) tribeIDs(_ context.Context, tenant string) ([]string, error) {
	if s.tribeIDsFn == nil {
		return nil, nil
	}
	return s.tribeIDsFn(tenant)
}
func (s fixtureStore) kills(_ context.Context, tenant string, q pageQuery) ([]kill, error) {
	return s.killsFn(tenant, q)
}
func (s fixtureStore) killsBySystem(_ context.Context, tenant string, window timeWindow) ([]systemCount, error) {
	return s.systemsFn(tenant, window)
}

func characterFixture(t *testing.T) fixtureStore {
	t.Helper()
	data := []character{{ID: "11", ObjectID: "object-a"}, {ID: "12", ObjectID: "object-b"}}
	return fixtureStore{charactersFn: func(tenant string, q pageQuery) ([]character, error) {
		if tenant != "fixture" || q.limit != 1 {
			t.Fatal("unexpected query")
		}
		if q.after.ID == "" {
			return data, nil
		}
		if q.after.ID != "object-a" || q.after.ItemID != "11" {
			t.Fatal("unexpected cursor anchor")
		}
		return data[1:], nil
	}}
}

func TestCharacterPagination(t *testing.T) {
	h := routes(nil, testDataConfig(authNone), characterFixture(t), nil)
	path := tenantRoute + "/characters?limit=1"
	first := readResult[page[character]](t, callRoute(h, "GET", path, ""))
	if len(first.Items) != 1 || first.Items[0].ID != "11" || first.NextCursor == nil {
		t.Fatalf("unexpected first page: %+v", first)
	}
	next := readResult[page[character]](t, callRoute(h, "GET", path+"&cursor="+*first.NextCursor, ""))
	if len(next.Items) != 1 || next.Items[0].ID != "12" || next.NextCursor != nil {
		t.Fatalf("unexpected next page: %+v", next)
	}
	for _, target := range []string{"/indexer/v1/other/characters", tenantRoute + "/kills"} {
		w := callRoute(h, "GET", target+"?cursor="+*first.NextCursor, "")
		if w.Code != 400 {
			t.Errorf("foreign cursor accepted for %s: %d", target, w.Code)
		}
	}
}

func TestCharacterCursorRequiresSameFilter(t *testing.T) {
	h := routes(nil, testDataConfig(authNone), characterFixture(t), nil)
	path := tenantRoute + "/characters?limit=1"
	first := readResult[page[character]](t, callRoute(h, "GET", path+"&q=Pilot", ""))
	if first.NextCursor == nil {
		t.Fatal("missing cursor")
	}
	for _, tc := range []struct {
		filter string
		status int
	}{{"&q=Pilot", 200}, {"&q=Other", 400}, {"", 400}} {
		res := callRoute(h, "GET", path+tc.filter+"&cursor="+*first.NextCursor, "")
		if res.Code != tc.status {
			t.Errorf("filter %q: got %d, want %d", tc.filter, res.Code, tc.status)
		}
	}
}

func TestKillsPaginationAndOutage(t *testing.T) {
	occurred := time.Date(2030, 1, 1, 2, 3, 4, 123456000, time.UTC)
	store := fixtureStore{killsFn: func(_ string, q pageQuery) ([]kill, error) {
		if q.after.At == 0 {
			return []kill{{ID: "b", OccurredAt: occurred}, {ID: "a", OccurredAt: occurred}}, nil
		}
		if q.after.ID != "b" || q.after.At != occurred.UnixMicro() {
			t.Fatal("lost timestamp precision or tie-breaker")
		}
		return nil, nil
	}}
	h := routes(nil, testDataConfig(authNone), store, nil)
	path := tenantRoute + "/kills?limit=1"
	first := readResult[page[kill]](t, callRoute(h, "GET", path, ""))
	if len(first.Items) != 1 || first.Items[0].ID != "b" || first.NextCursor == nil {
		t.Fatal("unexpected first kill page")
	}
	empty := callRoute(h, "GET", path+"&cursor="+*first.NextCursor, "")
	if empty.Body.String() != "{\"items\":[],\"nextCursor\":null}\n" {
		t.Fatalf("unexpected empty result: %s", empty.Body.String())
	}
	store.killsFn = func(string, pageQuery) ([]kill, error) { return nil, errors.New("private database error") }
	failed := callRoute(routes(nil, testDataConfig(authNone), store, nil), "GET", path, "")
	if failed.Code != 503 || failed.Body.String() != "{\"error\":\"indexer_unavailable\"}\n" {
		t.Fatalf("unexpected database failure response: %d %s", failed.Code, failed.Body.String())
	}
}

func TestSystemsWindow(t *testing.T) {
	store := fixtureStore{systemsFn: func(tenant string, window timeWindow) ([]systemCount, error) {
		if tenant != "fixture" || window.to.Sub(window.from) != 24*time.Hour || window.from.Format(time.RFC3339) != "2030-01-01T00:00:00Z" {
			t.Fatal("unexpected normalized time range")
		}
		return []systemCount{{SolarSystemID: "300001", KillCount: 3}}, nil
	}}
	h := routes(nil, testDataConfig(authNone), store, nil)
	path := tenantRoute + "/kills/by-solarsystem"
	values := url.Values{"from": {"2030-01-01T01:00:00+01:00"}, "to": {"2030-01-02T00:00:00Z"}}
	result := callRoute(h, "GET", path+"?"+values.Encode(), "")
	if result.Code != 200 || !strings.Contains(result.Body.String(), `"solarSystemId":"300001","killCount":3`) {
		t.Fatalf("unexpected aggregate: %s", result.Body.String())
	}
	store.systemsFn = func(string, timeWindow) ([]systemCount, error) { return nil, errors.New("private failure") }
	if w := callRoute(routes(nil, testDataConfig(authNone), store, nil), "GET", path, ""); w.Code != 503 {
		t.Fatalf("status = %d, want 503", w.Code)
	}
}

func TestDataRoutesProtectTenantAndMethod(t *testing.T) {
	for _, path := range []string{"/characters", "/kills", "/kills/by-solarsystem"} {
		h := routes(nil, testDataConfig(authJWT), fixtureStore{}, nil)
		if w := callRoute(h, "GET", tenantRoute+path, ""); w.Code != 401 {
			t.Errorf("unprotected route %s: %d", path, w.Code)
		}
	}
	for _, tt := range []struct {
		method, path string
		store        indexerStore
		status       int
	}{
		{"GET", tenantRoute + "/kills", nil, 503},
		{"GET", "/indexer/v1/unlisted/kills", fixtureStore{}, 404},
		{"GET", "/indexer/v1/fixture%2Funlisted/kills", fixtureStore{}, 404},
		{"POST", tenantRoute + "/kills", fixtureStore{}, 405},
		{"HEAD", tenantRoute + "/kills", fixtureStore{killsFn: func(string, pageQuery) ([]kill, error) { return nil, nil }}, 200},
	} {
		h := routes(nil, testDataConfig(authNone), tt.store, nil)
		if w := callRoute(h, tt.method, tt.path, ""); w.Code != tt.status {
			t.Errorf("%s %s = %d, want %d", tt.method, tt.path, w.Code, tt.status)
		}
	}
}

func TestRejectBadQueriesBeforeReadingData(t *testing.T) {
	h := routes(nil, testDataConfig(authNone), fixtureStore{}, nil)
	for _, part := range []string{
		"/characters?limit=0", "/characters?limit=101", "/characters?limit=x", "/characters?limit=1&limit=2",
		"/characters?limit=", "/characters?offset=1", "/characters?cursor=%ZZ", "/characters?cursor=!!!",
		"/characters?cursor=" + strings.Repeat("a", 513), "/characters?cursor=YmFk", "/characters?cursor=e30",
		"/kills?sort=bogus", "/kills?dir=sideways", "/kills?solarSystemId=abc",
		"/kills/by-solarsystem?from=2030-01-01", "/kills/by-solarsystem?to=tomorrow", "/kills/by-solarsystem?limit=1",
		"/kills/by-solarsystem?from=2030-01-01T00:00:00.000000001Z",
		"/kills/by-solarsystem?from=2030-01-02T00:00:00Z&to=2030-01-01T00:00:00Z",
		"/kills/by-solarsystem?from=2030-01-01T00:00:00Z&to=2030-02-02T00:00:00Z",
	} {
		if w := callRoute(h, "GET", tenantRoute+part, ""); w.Code != 400 {
			t.Errorf("bad query accepted: %s (status %d)", part, w.Code)
		}
	}
}

func TestKillSortAndCursor(t *testing.T) {
	occurred := time.Date(2030, 1, 1, 2, 3, 4, 0, time.UTC)
	items := []kill{
		{ID: "k1", KillID: "100", OccurredAt: occurred, SolarSystemID: "300001", KillerID: "11", VictimID: "12", LossType: "SHIP"},
		{ID: "k2", KillID: "200", OccurredAt: occurred, SolarSystemID: "300002", KillerID: "13", VictimID: "14", LossType: "STRUCTURE"},
	}
	store := fixtureStore{killsFn: func(_ string, q pageQuery) ([]kill, error) {
		if q.after.ID == "" {
			return items, nil
		}
		return items[1:], nil
	}}
	h := routes(nil, testDataConfig(authNone), store, nil)
	for _, tc := range []struct{ sort, wantKey string }{
		{"solarSystemId", "300001"},
		{"killerId", "11"},
		{"victimId", "12"},
		{"lossType", "SHIP"},
		{"killId", "100"},
	} {
		path := tenantRoute + "/kills?limit=1&sort=" + tc.sort + "&dir=asc"
		first := readResult[page[kill]](t, callRoute(h, "GET", path, ""))
		if first.NextCursor == nil {
			t.Fatalf("sort=%s missing cursor", tc.sort)
		}
		c, err := decodeCursor(*first.NextCursor, "fixture", "kills")
		if err != nil || c.Key != tc.wantKey || c.Sort != tc.sort || c.Dir != "asc" {
			t.Fatalf("sort=%s bad cursor %+v err=%v", tc.sort, c, err)
		}
		if w := callRoute(h, "GET", path+"&cursor="+*first.NextCursor, ""); w.Code != 200 {
			t.Fatalf("sort=%s valid cursor rejected: %d", tc.sort, w.Code)
		}
		if w := callRoute(h, "GET", tenantRoute+"/kills?limit=1&sort="+tc.sort+"&dir=desc&cursor="+*first.NextCursor, ""); w.Code != 400 {
			t.Fatalf("sort=%s mismatched dir cursor accepted: %d", tc.sort, w.Code)
		}
	}
}

func TestBuildKillsQuerySQL(t *testing.T) {
	occurred := time.Date(2030, 1, 1, 2, 3, 4, 0, time.UTC)
	for _, sortBy := range []string{"occurredAt", "solarSystemId", "killerId", "victimId", "lossType", "killId"} {
		for _, sortDir := range []string{"asc", "desc"} {
			sql, args := buildKillsQuery("stillness", pageQuery{
				limit: 25, filter: "300001", sortBy: sortBy, sortDir: sortDir,
				after: cursor{ID: "k1", Key: "val", At: occurred.UnixMicro()},
			})
			if !strings.Contains(sql, "WITH page AS MATERIALIZED") || len(args) != 6 {
				t.Fatalf("unexpected kills query for %s %s: %d args\n%s", sortBy, sortDir, len(args), sql)
			}
		}
	}
}

func callRoute(h http.Handler, method, target, bearer string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func readResult[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var result T
	if w.Code != 200 {
		t.Fatalf("unexpected status: %d (%s)", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}
