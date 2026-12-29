package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func sampleOverview(w overviewWindow) *chainOverview {
	timing := normalizeCombatTiming([]combatSlotRow{{Day: 2, Hour: 14, Count: 3}, {Day: 7, Hour: 1, Count: 9}, {Day: 0, Hour: 25, Count: 9}})
	return &chainOverview{
		Window: w.label,
		From:   w.from,
		To:     w.to,
		KPIs: overviewKPIs{
			TotalCharacters: 10, TotalTribes: 2, TotalKills: 4, ShipKills: 3, StructureKills: 1,
		},
		TopKillers:     []overviewKiller{{ID: "10", TribeID: strPtr("1"), KillCount: 3}},
		TopVictims:     []overviewKiller{{ID: "11", TribeID: strPtr("1"), LossCount: 2}},
		TopTribes:      []overviewTribe{{ID: "1", MemberCount: 5, KillCount: 3}},
		TopPowerTribes: []overviewPowerTribe{{ID: "1", MemberCount: 5, OnlineMaxOutputMw: 50}},
		TopSystems:     []systemActivityItem{{SolarSystemID: "300001", KillCount: 2}},
		TribeMomentum:  []overviewTribeMomentum{{TribeID: "1", MemberCount: 5, Joins: 2}},
		CombatHours:    timing.Hours,
		CombatDays:     timing.Days,
		CombatHeatmap:  timing.Heatmap,
	}
}

func TestOverviewRouteAndEnrichment(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tribes/1" {
			_, _ = w.Write([]byte(`{"name":"Vanguard"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	store := fixtureStore{overviewFn: func(tenant string, w overviewWindow) (*chainOverview, error) {
		if tenant != "fixture" {
			t.Fatalf("unexpected tenant: %s", tenant)
		}
		return sampleOverview(w), nil
	}}
	cfg := testDataConfig(authNone)
	cfg.worldAPIURL = srv.URL
	h := routes(nil, cfg, store, nil)
	res := readResult[chainOverview](t, callRoute(h, "GET", tenantRoute+"/overview?window=30d", ""))
	if res.Window != "30d" || len(res.CombatHours) != 24 || res.CombatHours[14] != 3 {
		t.Fatalf("unexpected overview response: %+v", res)
	}
	assertOverviewTiming(t, res)
	assertOverviewNames(t, res)
	assertOverviewDefaultsAndErrors(t, h, store)
}

func assertOverviewTiming(t *testing.T, res chainOverview) {
	t.Helper()
	if len(res.CombatDays) != 7 || res.CombatDays[2] != 3 || !validHeatmap(res.CombatHeatmap) || res.CombatHeatmap[2][14] != 3 {
		t.Fatalf("unexpected overview combat timing: days=%+v heatmap=%+v", res.CombatDays, res.CombatHeatmap)
	}
	if len(res.OpsTiming.Hours) != 24 || len(res.EconomyTiming.Days) != 7 {
		t.Fatalf("unexpected overview ops/economy timing: ops=%+v econ=%+v", res.OpsTiming, res.EconomyTiming)
	}
}

func assertOverviewNames(t *testing.T, res chainOverview) {
	t.Helper()
	assertName(t, res.TopKillers[0].TribeName, "Vanguard")
	assertName(t, res.TopVictims[0].TribeName, "Vanguard")
	assertName(t, res.TopTribes[0].Name, "Vanguard")
	assertName(t, res.TopPowerTribes[0].Name, "Vanguard")
	assertName(t, res.TribeMomentum[0].TribeName, "Vanguard")
}

func assertOverviewDefaultsAndErrors(t *testing.T, h http.Handler, store fixtureStore) {
	t.Helper()
	def := readResult[chainOverview](t, callRoute(h, "GET", tenantRoute+"/overview", ""))
	if def.Window != "7d" {
		t.Fatalf("expected default window 7d, got %s", def.Window)
	}
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", tenantRoute + "/overview?window=90d", 400},
		{"GET", tenantRoute + "/overview?extra=1", 400},
		{"POST", tenantRoute + "/overview", 405},
	} {
		if w := callRoute(h, tc.method, tc.path, ""); w.Code != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
	store.overviewFn = func(string, overviewWindow) (*chainOverview, error) { return nil, errors.New("boom") }
	errH := routes(nil, testDataConfig(authNone), store, nil)
	if w := callRoute(errH, "GET", tenantRoute+"/overview?window=24h", ""); w.Code != 503 {
		t.Fatalf("expected 503, got %d", w.Code)
	}
}

func TestAnalyticsHelpers(t *testing.T) {
	assertEVEFlowHelpers(t)
	if ids := collectModuleMixTypeIDs(nil); ids != nil {
		t.Fatalf("expected nil ids, got %+v", ids)
	}
	mix := []moduleMixItem{{TypeID: 42}}
	applyModuleMixTypes(mix, nil)
	applyModuleMixTypes(mix, map[int64]typeInfo{42: {Name: "Cannon", GroupName: "Weapon"}})
	assertName(t, mix[0].TypeName, "Cannon")
	assertName(t, mix[0].GroupName, "Weapon")
	if _, err := parseOverviewWindow("bad", time.Now()); err == nil {
		t.Fatal("expected error for invalid overview window")
	}
	if key := overviewCacheKey("stillness", "7d"); key != "frontier:overview:v1|stillness|7d" {
		t.Fatalf("unexpected overview cache key: %s", key)
	}
	if got := normalizeHours([]hourCountRow{{Hour: 1, Count: 2}, {Hour: 25, Count: 1}}); got[1] != 2 {
		t.Fatalf("unexpected normalizeHours: %+v", got)
	}
	enrichOverview(t.Context(), nil, nil, nil)
	assertCombatTimingHelpers(t)
}

func assertCombatTimingHelpers(t *testing.T) {
	t.Helper()
	timing := normalizeCombatTiming([]combatSlotRow{{Day: 0, Hour: 8, Count: 2}, {Day: 6, Hour: 23, Count: 5}, {Day: -1, Hour: 0, Count: 9}})
	if timing.Days[0] != 2 || timing.Days[6] != 5 || timing.Hours[8] != 2 || timing.Hours[23] != 5 {
		t.Fatalf("unexpected combat timing sums: %+v", timing)
	}
	var badGrid = [][]int64{{1}}
	var h, d []int64
	ensureCombatTimingSlices(&h, &d, &badGrid)
	if len(h) != 24 || len(d) != 7 || !validHeatmap(badGrid) {
		t.Fatalf("ensureCombatTimingSlices failed: h=%d d=%d grid=%d", len(h), len(d), len(badGrid))
	}
}

func assertEVEFlowHelpers(t *testing.T) {
	t.Helper()
	inflow, outflow, net := "100", "40", "60"
	if got := buildEVEFlow(30, &inflow, &outflow, &net, 0, nil, nil); got != nil {
		t.Fatalf("expected nil flow when txCount=0, got %+v", got)
	}
	flow := buildEVEFlow(30, &inflow, &outflow, &net, 2, nil, nil)
	if flow == nil || flow.Decimals != defaultEVEDecimals || flow.Symbol != "EVE" {
		t.Fatalf("unexpected default EVE flow: %+v", flow)
	}
	dec := int16(6)
	sym := "TST"
	if custom := buildEVEFlow(7, &inflow, &outflow, &net, 1, &dec, &sym); custom == nil || custom.Symbol != "TST" || custom.Decimals != 6 {
		t.Fatalf("unexpected custom EVE flow: %+v", custom)
	}
}
