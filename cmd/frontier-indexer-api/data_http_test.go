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
	charactersFn       func(string, pageQuery) ([]character, int64, error)
	characterDetailFn  func(string, string) (*characterDetail, error)
	assembliesFn       func(string, pageQuery) ([]assembly, int64, error)
	assemblyDetailFn   func(string, string) (*assemblyDetail, error)
	manifestsFn        func(string, pageQuery) ([]manifest, int64, error)
	manifestDetailFn   func(string, string) (*manifestDetail, error)
	tribesFn           func(string, pageQuery) ([]tribe, int64, error)
	tribeDetailFn      func(string, string) (*tribeDetail, error)
	overviewFn         func(string, overviewWindow) (*chainOverview, error)
	searchFn           func(string, string) (*chainSearchResult, error)
	watchlistSummaryFn func(string, []string) (*watchlistSummaryResponse, error)
	killsFn            func(string, pageQuery) ([]kill, int64, error)
	systemsFn          func(string, timeWindow) ([]systemCount, error)
}

func (s fixtureStore) characters(_ context.Context, tenant string, q pageQuery) ([]character, int64, error) {
	return s.charactersFn(tenant, q)
}
func (s fixtureStore) characterDetail(_ context.Context, tenant, id string) (*characterDetail, error) {
	if s.characterDetailFn == nil {
		return nil, errNotFound
	}
	return s.characterDetailFn(tenant, id)
}
func (s fixtureStore) assemblies(_ context.Context, tenant string, q pageQuery) ([]assembly, int64, error) {
	if s.assembliesFn == nil {
		return nil, 0, nil
	}
	return s.assembliesFn(tenant, q)
}
func (s fixtureStore) assemblyDetail(_ context.Context, tenant, id string) (*assemblyDetail, error) {
	if s.assemblyDetailFn == nil {
		return nil, errNotFound
	}
	return s.assemblyDetailFn(tenant, id)
}
func (s fixtureStore) manifests(_ context.Context, tenant string, q pageQuery) ([]manifest, int64, error) {
	if s.manifestsFn == nil {
		return nil, 0, nil
	}
	return s.manifestsFn(tenant, q)
}
func (s fixtureStore) manifestDetail(_ context.Context, tenant, id string) (*manifestDetail, error) {
	if s.manifestDetailFn == nil {
		return nil, errNotFound
	}
	return s.manifestDetailFn(tenant, id)
}
func (s fixtureStore) tribes(_ context.Context, tenant string, q pageQuery) ([]tribe, int64, error) {
	if s.tribesFn == nil {
		return nil, 0, nil
	}
	return s.tribesFn(tenant, q)
}
func (s fixtureStore) tribeDetail(_ context.Context, tenant, id string) (*tribeDetail, error) {
	if s.tribeDetailFn == nil {
		return nil, errNotFound
	}
	return s.tribeDetailFn(tenant, id)
}
func (s fixtureStore) overview(_ context.Context, tenant string, w overviewWindow) (*chainOverview, error) {
	if s.overviewFn == nil {
		return nil, errors.New("unavailable")
	}
	return s.overviewFn(tenant, w)
}
func (s fixtureStore) search(_ context.Context, tenant, query string) (*chainSearchResult, error) {
	if s.searchFn == nil {
		return nil, errors.New("unavailable")
	}
	return s.searchFn(tenant, query)
}
func (s fixtureStore) watchlistSummary(_ context.Context, tenant string, ids []string) (*watchlistSummaryResponse, error) {
	if s.watchlistSummaryFn == nil {
		return nil, errors.New("unavailable")
	}
	return s.watchlistSummaryFn(tenant, ids)
}
func (s fixtureStore) kills(_ context.Context, tenant string, q pageQuery) ([]kill, int64, error) {
	return s.killsFn(tenant, q)
}
func (s fixtureStore) killsBySystem(_ context.Context, tenant string, window timeWindow) ([]systemCount, error) {
	return s.systemsFn(tenant, window)
}

func characterFixture(t *testing.T) fixtureStore {
	t.Helper()
	data := []character{
		{ID: "11", ObjectID: "object-a", SuiAddress: "0x" + strings.Repeat("a", 64), AssemblyCount: 2, KillCount: 3, EVE: &characterEVE{Balance: "1500000", Decimals: 6, Symbol: "EVE", CoinCount: 1}},
		{ID: "12", ObjectID: "object-b", SuiAddress: "0x" + strings.Repeat("b", 64)},
	}
	return fixtureStore{charactersFn: func(tenant string, q pageQuery) ([]character, int64, error) {
		if tenant != "fixture" || q.limit != 1 {
			t.Fatal("unexpected query")
		}
		if q.page == 2 {
			return data[1:], int64(len(data)), nil
		}
		if q.after.ID == "" {
			return data, int64(len(data)), nil
		}
		if q.after.ID != "object-a" || q.after.ItemID != "11" {
			t.Fatal("unexpected cursor anchor")
		}
		return data[1:], int64(len(data)), nil
	}}
}

func TestCharacterPagination(t *testing.T) {
	h := routes(nil, testDataConfig(authNone), characterFixture(t), nil)
	path := tenantRoute + "/characters?limit=1"
	first := readResult[page[character]](t, callRoute(h, "GET", path, ""))
	assertFirstCharacterPage(t, first)
	next := readResult[page[character]](t, callRoute(h, "GET", path+"&cursor="+*first.NextCursor, ""))
	if len(next.Items) != 1 || next.Items[0].ID != "12" || next.NextCursor != nil || next.Total != 2 {
		t.Fatalf("unexpected next page: %+v", next)
	}
	numbered := readResult[page[character]](t, callRoute(h, "GET", path+"&page=2", ""))
	if len(numbered.Items) != 1 || numbered.Items[0].ID != "12" || numbered.Total != 2 {
		t.Fatalf("unexpected numbered page: %+v", numbered)
	}
	assertForeignCursorRejected(t, h, *first.NextCursor)
}

func assertFirstCharacterPage(t *testing.T, first page[character]) {
	t.Helper()
	if len(first.Items) != 1 || first.Items[0].ID != "11" || first.NextCursor == nil || first.Total != 2 {
		t.Fatalf("unexpected first page: %+v", first)
	}
	if first.Items[0].AssemblyCount != 2 || first.Items[0].KillCount != 3 || first.Items[0].EVE == nil {
		t.Fatalf("missing character enrichment: %+v", first.Items[0])
	}
}

func assertForeignCursorRejected(t *testing.T, h http.Handler, cur string) {
	t.Helper()
	for _, target := range []string{"/indexer/v1/other/characters", tenantRoute + "/kills", tenantRoute + "/assemblies", tenantRoute + "/manifests"} {
		if w := callRoute(h, "GET", target+"?cursor="+cur, ""); w.Code != 400 {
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

func TestCharacterSortAndAnchors(t *testing.T) {
	items := []character{
		{ID: "11", ObjectID: "obj-1", SuiAddress: "0xABC", AssemblyCount: 4, KillCount: 9, LossCount: 2, EVE: &characterEVE{Balance: "2500", Decimals: 2, Symbol: "EVE", CoinCount: 1}},
		{ID: "12", ObjectID: "obj-2", SuiAddress: "0xDEF"},
	}
	store := fixtureStore{charactersFn: func(_ string, q pageQuery) ([]character, int64, error) {
		if q.after.ID != "" {
			return items[1:], 2, nil
		}
		return items, 2, nil
	}}
	h := routes(nil, testDataConfig(authNone), store, nil)
	for _, tc := range []struct{ sort, wantKey string }{
		{"suiAddress", "0xabc"},
		{"assemblyCount", "4"},
		{"killCount", "9"},
		{"lossCount", "2"},
		{"manifestCount", "0"},
		{"eveBalance", "2500"},
	} {
		path := tenantRoute + "/characters?limit=1&sort=" + tc.sort + "&dir=desc"
		first := readResult[page[character]](t, callRoute(h, "GET", path, ""))
		if first.NextCursor == nil {
			t.Fatalf("sort=%s missing cursor", tc.sort)
		}
		c, err := decodeCursor(*first.NextCursor, "fixture", "characters")
		if err != nil || c.Key != tc.wantKey || c.Sort != tc.sort || c.Dir != "desc" {
			t.Fatalf("sort=%s bad cursor %+v err=%v", tc.sort, c, err)
		}
		if w := callRoute(h, "GET", path+"&cursor="+*first.NextCursor, ""); w.Code != 200 {
			t.Fatalf("sort=%s valid cursor rejected: %d", tc.sort, w.Code)
		}
	}
}

func TestKillsPaginationAndOutage(t *testing.T) {
	occurred := time.Date(2030, 1, 1, 2, 3, 4, 123456000, time.UTC)
	store := fixtureStore{killsFn: func(_ string, q pageQuery) ([]kill, int64, error) {
		if q.after.At == 0 {
			return []kill{{ID: "b", OccurredAt: occurred}, {ID: "a", OccurredAt: occurred}}, 2, nil
		}
		if q.after.ID != "b" || q.after.At != occurred.UnixMicro() {
			t.Fatal("lost timestamp precision or tie-breaker")
		}
		return nil, 0, nil
	}}
	h := routes(nil, testDataConfig(authNone), store, nil)
	path := tenantRoute + "/kills?limit=1"
	first := readResult[page[kill]](t, callRoute(h, "GET", path, ""))
	assertFirstKillPage(t, first)
	empty := callRoute(h, "GET", path+"&cursor="+*first.NextCursor, "")
	if empty.Body.String() != "{\"items\":[],\"nextCursor\":null,\"total\":0}\n" {
		t.Fatalf("unexpected empty result: %s", empty.Body.String())
	}
	store.killsFn = func(string, pageQuery) ([]kill, int64, error) { return nil, 0, errors.New("private database error") }
	failed := callRoute(routes(nil, testDataConfig(authNone), store, nil), "GET", path, "")
	if failed.Code != 503 || failed.Body.String() != "{\"error\":\"indexer_unavailable\"}\n" {
		t.Fatalf("unexpected database failure response: %d %s", failed.Code, failed.Body.String())
	}
}

func assertFirstKillPage(t *testing.T, first page[kill]) {
	t.Helper()
	if len(first.Items) != 1 || first.Items[0].ID != "b" || first.NextCursor == nil || first.Total != 2 {
		t.Fatal("unexpected first kill page")
	}
}

func TestKillFiltersAndCursorBinding(t *testing.T) {
	occurred := time.Date(2030, 1, 1, 2, 3, 4, 0, time.UTC)
	store := fixtureStore{killsFn: func(_ string, q pageQuery) ([]kill, int64, error) {
		if q.after.ID != "" {
			return []kill{{ID: "k2", OccurredAt: occurred}}, 2, nil
		}
		return []kill{{ID: "k1", OccurredAt: occurred}, {ID: "k2", OccurredAt: occurred}}, 2, nil
	}}
	h := routes(nil, testDataConfig(authNone), store, nil)
	query := "limit=1&killerId=11&victimId=12&killer=Alpha&victim=Beta&from=2030-01-01T00:00:00Z&to=2030-01-02T00:00:00Z"
	first := readResult[page[kill]](t, callRoute(h, "GET", tenantRoute+"/kills?"+query, ""))
	if first.NextCursor == nil {
		t.Fatal("missing cursor")
	}
	if w := callRoute(h, "GET", tenantRoute+"/kills?"+query+"&cursor="+*first.NextCursor, ""); w.Code != 200 {
		t.Fatalf("matching filter cursor rejected: %d", w.Code)
	}
	for _, mismatch := range []string{
		"limit=1&killerId=99", "limit=1&victimId=12", "limit=1&killer=Other",
		"limit=1&from=2030-01-01T00:00:00Z", "limit=1",
	} {
		if w := callRoute(h, "GET", tenantRoute+"/kills?"+mismatch+"&cursor="+*first.NextCursor, ""); w.Code != 400 {
			t.Errorf("mismatched filter cursor accepted for %s: %d", mismatch, w.Code)
		}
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
	for _, path := range []string{"/characters", "/assemblies", "/manifests", "/tribes", "/kills", "/kills/by-solarsystem"} {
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
		{"HEAD", tenantRoute + "/kills", fixtureStore{killsFn: func(string, pageQuery) ([]kill, int64, error) { return nil, 0, nil }}, 200},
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
		"/characters?limit=", "/characters?offset=1", "/characters?page=0", "/characters?page=10001",
		"/characters?page=1&cursor=YmFk", "/characters?cursor=%ZZ", "/characters?cursor=!!!",
		"/characters?cursor=" + strings.Repeat("a", 1025), "/characters?cursor=YmFk", "/characters?cursor=e30",
		"/kills?sort=bogus", "/kills?dir=sideways", "/kills?solarSystemId=abc",
		"/kills?killerId=abc", "/kills?victimId=abc",
		"/kills?from=2030-01-02T00:00:00Z&to=2030-01-01T00:00:00Z",
		"/kills?from=not-a-time", "/kills?to=not-a-time",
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
	store := fixtureStore{killsFn: func(_ string, q pageQuery) ([]kill, int64, error) {
		if q.after.ID == "" {
			return items, 2, nil
		}
		return items[1:], 2, nil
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
			if !strings.Contains(sql, "WITH page AS MATERIALIZED") || !strings.Contains(sql, "linked_assemblies") || len(args) != 16 {
				t.Fatalf("unexpected kills query for %s %s: %d args\n%s", sortBy, sortDir, len(args), sql)
			}
		}
	}
	asmID, asmObj, asmName := "9001", "0xabc", "North Gate"
	k := (killRow{ID: "k1", KillID: "1", AssemblyID: &asmID, AssemblyObjectID: &asmObj, AssemblyName: &asmName}).toKill()
	if k.Assembly == nil || k.Assembly.ID != "9001" || k.Assembly.Match != "inferred" {
		t.Fatalf("unexpected kill assembly conversion: %+v", k.Assembly)
	}
}

func assertCharacterEVEFallback(t *testing.T, bal string) {
	t.Helper()
	fallbackEVE := buildCharacterEVE(&bal, nil, nil, 1)
	if fallbackEVE == nil || fallbackEVE.Decimals != 9 || fallbackEVE.Symbol != "EVE" {
		t.Fatalf("unexpected default EVE metadata: %+v", fallbackEVE)
	}
}

func TestCharacterAndCountHelpers(t *testing.T) {
	bal, sym, dec := "1000", "EVE", int16(2)
	c := (characterRow{ID: "11", ObjectID: "o1", KillCount: 3, LossCount: 1, EVEBalance: &bal, EVEDecimals: &dec, EVESymbol: &sym, EVECoinCount: 1}).toCharacter()
	if c.LossCount != 1 || c.EVE == nil || c.EVE.Symbol != "EVE" || c.EVE.Decimals != 2 || buildCharacterEVE(nil, nil, nil, 0) != nil {
		t.Fatalf("unexpected character row conversion: %+v", c)
	}
	assertCharacterEVEFallback(t, bal)
	if cs, ca := buildCharactersCountQuery("stillness", pageQuery{}); !strings.Contains(cs, "count(*)") || len(ca) != 3 {
		t.Fatalf("unexpected characters count query: %d args", len(ca))
	}
	if ks, ka := buildKillsCountQuery("stillness", pageQuery{}); !strings.Contains(ks, "count(*)") || len(ka) != 11 {
		t.Fatalf("unexpected kills count query: %d args", len(ka))
	}
}

func expectedCharacterQueryArgs(sortBy string) int {
	switch sortBy {
	case "id":
		return 8
	case "assemblyCount", "killCount", "lossCount", "manifestCount":
		return 9
	default:
		return 10
	}
}

func TestBuildCharactersQuerySQL(t *testing.T) {
	for _, sortBy := range []string{"id", "name", "tribeId", "suiAddress", "assemblyCount", "killCount", "lossCount", "manifestCount", "eveBalance"} {
		for _, sortDir := range []string{"asc", "desc"} {
			sql, args := buildCharactersQuery("stillness", pageQuery{
				limit: 25, page: 2, sortBy: sortBy, sortDir: sortDir,
				after: cursor{ID: "c1", ItemID: "10", Key: "1"},
			})
			wantArgs := expectedCharacterQueryArgs(sortBy)
			if !strings.Contains(sql, "loss_counts") || !strings.Contains(sql, "manifest_counts") || len(args) != wantArgs {
				t.Fatalf("unexpected characters query for %s %s: got %d want %d", sortBy, sortDir, len(args), wantArgs)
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
