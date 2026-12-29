package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func sampleTribes() []tribe {
	return []tribe{
		{ID: "1", MemberCount: 10, AssemblyCount: 5, KillCount: 3, LossCount: 1, ManifestCount: 2, EVE: &characterEVE{Balance: "1500", Decimals: 2, Symbol: "EVE", CoinCount: 1}},
		{ID: "2", MemberCount: 4, AssemblyCount: 2, KillCount: 0, LossCount: 2, ManifestCount: 0, EVE: nil},
	}
}

func TestTribesPaginationSortAndCursors(t *testing.T) {
	items := sampleTribes()
	store := fixtureStore{tribesFn: func(tenant string, q pageQuery) ([]tribe, int64, error) {
		if tenant != "fixture" {
			t.Fatal("unexpected tenant")
		}
		if q.page == 2 || q.after.ID == "1" {
			return items[1:], 2, nil
		}
		return items, 2, nil
	}}
	h := routes(nil, testDataConfig(authNone), store, nil)
	first := readResult[page[tribe]](t, callRoute(h, "GET", tenantRoute+"/tribes?limit=1", ""))
	assertTribePageItem(t, first, "1", true)
	next := readResult[page[tribe]](t, callRoute(h, "GET", tenantRoute+"/tribes?limit=1&cursor="+*first.NextCursor, ""))
	assertTribePageItem(t, next, "2", false)
	assertTribeSortCursors(t, h)
	assertTribeErrors(t, h, store)
}

func assertTribePageItem(t *testing.T, res page[tribe], wantID string, wantCursor bool) {
	t.Helper()
	if len(res.Items) != 1 || res.Items[0].ID != wantID || res.Total != 2 || (res.NextCursor != nil) != wantCursor {
		t.Fatalf("unexpected tribe page (want id=%s cursor=%v): %+v", wantID, wantCursor, res)
	}
}

func assertTribeSortCursors(t *testing.T, h http.Handler) {
	t.Helper()
	for _, tc := range []struct{ sort, wantKey string }{
		{"id", ""},
		{"memberCount", "10"},
		{"assemblyCount", "5"},
		{"onlineMaxOutputMw", "0"},
		{"activeCombatantCount", "0"},
		{"killCount", "3"},
		{"lossCount", "1"},
		{"manifestCount", "2"},
		{"eveBalance", "1500"},
	} {
		path := tenantRoute + "/tribes?limit=1&sort=" + tc.sort + "&dir=desc"
		res := readResult[page[tribe]](t, callRoute(h, "GET", path, ""))
		if res.NextCursor == nil {
			t.Fatalf("sort=%s missing cursor", tc.sort)
		}
		c, err := decodeCursor(*res.NextCursor, "fixture", "tribes")
		if err != nil || c.Key != tc.wantKey {
			t.Fatalf("sort=%s bad cursor %+v err=%v", tc.sort, c, err)
		}
	}
}

func assertTribeErrors(t *testing.T, h http.Handler, store fixtureStore) {
	t.Helper()
	for _, bad := range []string{"/tribes?sort=bogus", "/tribes?dir=up", "/tribes?tribeId=abc", "/tribes?page=1&cursor=YmFk"} {
		if w := callRoute(h, "GET", tenantRoute+bad, ""); w.Code != 400 {
			t.Errorf("bad tribes query %s accepted: %d", bad, w.Code)
		}
	}
	store.tribesFn = func(string, pageQuery) ([]tribe, int64, error) { return nil, 0, errors.New("boom") }
	errH := routes(nil, testDataConfig(authNone), store, nil)
	if w := callRoute(errH, "GET", tenantRoute+"/tribes?limit=10", ""); w.Code != 503 {
		t.Fatalf("expected 503, got %d", w.Code)
	}
	if w := callRoute(errH, "GET", tenantRoute+"/tribes", ""); w.Code != 503 {
		t.Fatalf("expected 503 on bare tribes, got %d", w.Code)
	}
}

func TestTribeDetailAndEnrichment(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tribes/1" {
			_, _ = w.Write([]byte(`{"name":"Vanguard"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	store := fixtureStore{tribeDetailFn: func(tenant, id string) (*tribeDetail, error) {
		if tenant != "fixture" {
			t.Fatalf("unexpected tenant: %s", tenant)
		}
		if id == "1" {
			return &tribeDetail{
				ID: "1", MemberCount: 1,
				Members:        []character{{ID: "10", TribeID: "1"}},
				Assemblies:     []assembly{{ID: "12", OwnerTribeID: strPtr("1")}},
				Manifests:      []manifest{{ID: "0x11aa", OwnerTribeID: strPtr("1")}},
				RivalTribes:    []tribeRivalItem{{TribeID: "1", KillCount: 1}},
				ManifestAllies: []manifestRelationItem{{TribeID: "1", SharedManifestCount: 1, MemberCount: 1}},
				ModuleMix:      []moduleMixItem{{TypeID: 95325, Count: 1}},
			}, nil
		}
		if id == "999" {
			return nil, errNotFound
		}
		return nil, errors.New("boom")
	}}
	cfg := testDataConfig(authNone)
	cfg.worldAPIURL = srv.URL
	h := routes(nil, cfg, store, nil)
	res := readResult[tribeDetail](t, callRoute(h, "GET", tenantRoute+"/tribes/1", ""))
	assertName(t, res.Name, "Vanguard")
	assertName(t, res.Members[0].TribeName, "Vanguard")
	assertName(t, res.Assemblies[0].OwnerTribeName, "Vanguard")
	assertName(t, res.Manifests[0].OwnerTribeName, "Vanguard")
	assertTribeDetailErrors(t, h)
	assertTribesQuerySQL(t)
}

func assertTribeDetailErrors(t *testing.T, h http.Handler) {
	t.Helper()
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", tenantRoute + "/tribes/0", 400},
		{"GET", tenantRoute + "/tribes/abc", 400},
		{"GET", tenantRoute + "/tribes/1?extra=1", 400},
		{"GET", tenantRoute + "/tribes/999", 404},
		{"GET", tenantRoute + "/tribes/555", 503},
		{"POST", tenantRoute + "/tribes/1", 405},
	} {
		if w := callRoute(h, tc.method, tc.path, ""); w.Code != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
	enrichTribeDetail(t.Context(), nil, nil, nil)
}

func assertTribesQuerySQL(t *testing.T) {
	t.Helper()
	for _, sortBy := range []string{"id", "memberCount", "assemblyCount", "onlineMaxOutputMw", "activeCombatantCount", "killCount", "lossCount", "manifestCount", "eveBalance"} {
		sql, args := buildTribesQuery("stillness", pageQuery{limit: 25, sortBy: sortBy, sortDir: "desc", after: cursor{ID: "1", Key: "5"}})
		wantArgs := 7
		if sortBy == "id" {
			wantArgs = 6
		} else if sortBy == "eveBalance" {
			wantArgs = 8
		}
		if !strings.Contains(sql, "tribe_members") || len(args) != wantArgs {
			t.Fatalf("unexpected tribes query for %s: got %d want %d", sortBy, len(args), wantArgs)
		}
	}
	if cs, ca := buildTribesCountQuery("stillness", pageQuery{}); !strings.Contains(cs, "DISTINCT") || len(ca) != 2 {
		t.Fatalf("unexpected tribes count query: %d args", len(ca))
	}
	if got := capRows([]int{1, 2, 3}, 2); len(got) != 2 {
		t.Fatalf("expected capped slice len 2, got %d", len(got))
	}
}
