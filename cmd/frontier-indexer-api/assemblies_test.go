package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func strPtr(v string) *string { return &v }
func boolPtr(v bool) *bool    { return &v }

func sampleAssemblies() []assembly {
	settled := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	return []assembly{
		{
			ID: "9001", ObjectID: "asm-a", Name: strPtr("North Gate"),
			OwnerID: strPtr("11"), OwnerName: strPtr("First Pilot"),
			OwnerTribeID: strPtr("1"), OwnerAddress: strPtr("char-a"),
			Online: boolPtr(true), LastSettledAt: &settled,
		},
		{
			ID: "9002", ObjectID: "asm-b", Name: nil,
			OwnerID: strPtr("12"), OwnerName: nil,
			OwnerTribeID: strPtr("2"), OwnerAddress: strPtr("char-b"),
			Online: boolPtr(false), LastSettledAt: nil,
		},
	}
}

func TestAssembliesPaginationAndErrors(t *testing.T) {
	items := sampleAssemblies()
	store := fixtureStore{assembliesFn: func(tenant string, q pageQuery) ([]assembly, int64, error) {
		if tenant != "fixture" {
			t.Fatal("unexpected tenant")
		}
		if q.page == 2 || q.after.ID == "asm-a" {
			return items[1:], 2, nil
		}
		return items, 2, nil
	}}
	h := routes(nil, testDataConfig(authNone), store, nil)
	first := readResult[page[assembly]](t, callRoute(h, "GET", tenantRoute+"/assemblies?limit=1", ""))
	assertAssemblyPageItem(t, first, "9001", true)
	next := readResult[page[assembly]](t, callRoute(h, "GET", tenantRoute+"/assemblies?limit=1&cursor="+*first.NextCursor, ""))
	assertAssemblyPageItem(t, next, "9002", false)
	numbered := readResult[page[assembly]](t, callRoute(h, "GET", tenantRoute+"/assemblies?limit=1&page=2", ""))
	assertAssemblyPageItem(t, numbered, "9002", false)
	assertAssembliesUnavailableAndMethods(t, store)
}

func assertAssemblyPageItem(t *testing.T, res page[assembly], wantID string, wantCursor bool) {
	t.Helper()
	if len(res.Items) != 1 || res.Items[0].ID != wantID || res.Total != 2 || (res.NextCursor != nil) != wantCursor {
		t.Fatalf("unexpected assembly page (want id=%s cursor=%v): %+v", wantID, wantCursor, res)
	}
}

func assertAssembliesUnavailableAndMethods(t *testing.T, store fixtureStore) {
	t.Helper()
	store.assembliesFn = func(string, pageQuery) ([]assembly, int64, error) {
		return nil, 0, errors.New("boom")
	}
	h := routes(nil, testDataConfig(authNone), store, nil)
	if w := callRoute(h, "GET", tenantRoute+"/assemblies", ""); w.Code != 503 {
		t.Fatalf("expected 503, got %d", w.Code)
	}
	if w := callRoute(h, "POST", tenantRoute+"/assemblies", ""); w.Code != 405 {
		t.Fatalf("expected 405, got %d", w.Code)
	}
	if w := callRoute(h, "GET", "/indexer/v1/unknown/assemblies", ""); w.Code != 404 {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestAssembliesRejectBadQueries(t *testing.T) {
	h := routes(nil, testDataConfig(authNone), fixtureStore{}, nil)
	for _, part := range []string{
		"/assemblies?ownerId=abc",
		"/assemblies?tribeId=abc",
		"/assemblies?online=maybe",
		"/assemblies?sort=bogus",
		"/assemblies?dir=sideways",
		"/assemblies?page=1&cursor=YmFk",
		"/assemblies?q=" + strings.Repeat("x", 81),
	} {
		if w := callRoute(h, "GET", tenantRoute+part, ""); w.Code != 400 {
			t.Errorf("bad assemblies query accepted: %s (%d)", part, w.Code)
		}
	}
}

func TestAssembliesSortAndCursor(t *testing.T) {
	items := sampleAssemblies()
	store := fixtureStore{assembliesFn: func(_ string, q pageQuery) ([]assembly, int64, error) {
		if q.after.ID != "" {
			return items[1:], 2, nil
		}
		return items, 2, nil
	}}
	h := routes(nil, testDataConfig(authNone), store, nil)
	for _, tc := range []struct {
		sort    string
		wantKey string
		wantAt  int64
	}{
		{"name", "north gate", 0},
		{"ownerId", "11", 0},
		{"tribeId", "1", 0},
		{"online", "true", 0},
		{"lastSettledAt", "", items[0].LastSettledAt.UnixMicro()},
	} {
		path := tenantRoute + "/assemblies?limit=1&sort=" + tc.sort + "&dir=asc&online=true"
		first := readResult[page[assembly]](t, callRoute(h, "GET", path, ""))
		if first.NextCursor == nil {
			t.Fatalf("sort=%s missing cursor", tc.sort)
		}
		c, err := decodeCursor(*first.NextCursor, "fixture", "assemblies")
		if err != nil || c.Key != tc.wantKey || c.At != tc.wantAt {
			t.Fatalf("sort=%s bad cursor %+v err=%v", tc.sort, c, err)
		}
		if w := callRoute(h, "GET", path+"&cursor="+*first.NextCursor, ""); w.Code != 200 {
			t.Fatalf("sort=%s valid cursor rejected: %d", tc.sort, w.Code)
		}
		if w := callRoute(h, "GET", tenantRoute+"/assemblies?limit=1&sort="+tc.sort+"&dir=asc&online=false&cursor="+*first.NextCursor, ""); w.Code != 400 {
			t.Fatalf("sort=%s online mismatch cursor accepted: %d", tc.sort, w.Code)
		}
	}
}

func TestEnrichAssemblies(t *testing.T) {
	items := sampleAssemblies()
	enrichAssemblies(t.Context(), nil, map[string]string{"1": "Vanguard"}, items)
	if items[0].OwnerTribeName == nil || *items[0].OwnerTribeName != "Vanguard" {
		t.Fatalf("expected OwnerTribeName Vanguard, got %+v", items[0].OwnerTribeName)
	}
	if items[1].OwnerTribeName != nil {
		t.Fatalf("expected nil OwnerTribeName, got %+v", items[1].OwnerTribeName)
	}
	enrichAssemblies(t.Context(), nil, nil, nil)
	row := assemblyRow{
		ID: "1", ObjectID: "obj", LastSettledMs: int64Ptr(1700000000000),
		SectionCount: 2, ModuleCount: 10, GeneratorCount: 1, FuelBayCount: 2, InventoryCount: 1, MaxOutputMw: 45,
	}
	got := row.toAssembly()
	if got.LastSettledAt == nil || got.LastSettledAt.UnixMilli() != 1700000000000 || got.ModuleCount != 10 || got.MaxOutputMw != 45 {
		t.Fatalf("unexpected assembly conversion: %+v", got)
	}
}

func int64Ptr(v int64) *int64 { return &v }

func TestBuildAssembliesQuerySQL(t *testing.T) {
	online := true
	for _, sortBy := range []string{"id", "name", "ownerId", "tribeId", "online", "lastSettledAt"} {
		for _, sortDir := range []string{"asc", "desc"} {
			sql, args := buildAssembliesQuery("stillness", pageQuery{
				limit: 25, page: 2, ownerID: "11", online: &online, sortBy: sortBy, sortDir: sortDir,
				after: cursor{ID: "a1", ItemID: "9001", Key: "true", At: 1700000000000000},
			})
			wantArgs := 13
			if sortBy == "id" {
				wantArgs = 11
			}
			if !strings.Contains(sql, "self_char.entity_id IS NULL") || len(args) != wantArgs {
				t.Fatalf("unexpected assemblies query for %s %s: got %d want %d", sortBy, sortDir, len(args), wantArgs)
			}
		}
	}
	countSQL, countArgs := buildAssembliesCountQuery("stillness", pageQuery{filter: "gate"})
	if !strings.Contains(countSQL, "count(*)::bigint") || len(countArgs) != 6 {
		t.Fatalf("unexpected assemblies count query: %d args", len(countArgs))
	}
}
