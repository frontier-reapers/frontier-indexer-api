package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseWatchlistIDs(t *testing.T) {
	t.Run("valid dedup preserves order", func(t *testing.T) {
		ids, err := parseWatchlistIDs("ids=10,0xabc,10,20")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"10", "0xabc", "20"}
		if len(ids) != len(want) {
			t.Fatalf("got %v, want %v", ids, want)
		}
		for i := range want {
			if ids[i] != want[i] {
				t.Fatalf("ids[%d] = %q, want %q", i, ids[i], want[i])
			}
		}
	})
	t.Run("rejects empty, extra param, invalid id, over limit, oversized", func(t *testing.T) {
		over := make([]string, watchlistMaxIDs+1)
		for i := range over {
			over[i] = fmt.Sprintf("%d", i+1)
		}
		cases := []string{
			"",
			"ids=",
			"ids=10&extra=1",
			"ids=10,bad!",
			"ids=,,",
			"ids=" + strings.Join(over, ","),
			"ids=" + strings.Repeat("1", watchlistMaxQueryBytes+1),
		}
		for _, raw := range cases {
			if _, err := parseWatchlistIDs(raw); err == nil {
				t.Errorf("expected error for query %q", raw[:min(len(raw), 40)])
			}
		}
	})
}

func TestDeriveShieldState(t *testing.T) {
	cases := []struct {
		name           string
		count, up, off int64
		want           string
	}{
		{"unfitted", 0, 0, 0, shieldStateUnfitted},
		{"up", 2, 1, 1, shieldStateUp},
		{"down", 1, 0, 1, shieldStateDown},
		{"starved", 1, 0, 0, shieldStateStarved},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := deriveShieldState(tc.count, tc.up, tc.off); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTopPeakUTCHours(t *testing.T) {
	var counts [24]int64
	counts[2] = 5
	counts[19] = 10
	counts[20] = 10
	counts[23] = 1
	got := topPeakUTCHours(counts)
	want := []int{19, 20, 2}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if empty := topPeakUTCHours([24]int64{}); len(empty) != 0 {
		t.Fatalf("expected empty slice, got %v", empty)
	}
}

func TestAppendWatchlistAssemblyCounters(t *testing.T) {
	item := &watchlistCharacterSummary{OnlineAssemblies: []watchlistOnlineAssembly{}}
	low, okFuel, settled := 12.5, 80.0, int64(1700000000000)
	rows := []watchlistAssemblyRow{
		{ID: "1", ObjectID: "0x1", IsShip: true, AnchorFitted: true, Anchored: false, ShieldCount: 1, ShieldsUp: 1, LowestFuelPct: &okFuel, LastSettledMs: &settled},
		{ID: "2", ObjectID: "0x2", IsShip: true, AnchorFitted: true, Anchored: true, ShieldCount: 1, ShieldsOff: 1, LowestFuelPct: &low, LastSettledMs: &settled},
		{ID: "3", ObjectID: "0x3", IsShip: true, ShieldCount: 0},
		{ID: "4", ObjectID: "0x4", IsShip: true, ShieldCount: 1, ShieldsUp: 0, ShieldsOff: 0},
		{ID: "5", ObjectID: "0x5", IsShip: false, ShieldCount: 0},
	}
	for _, r := range rows {
		appendWatchlistAssembly(item, r)
	}
	assertWatchlistCounters(t, item)
	assertWatchlistShieldStates(t, item.OnlineAssemblies)
}

func assertWatchlistCounters(t *testing.T, item *watchlistCharacterSummary) {
	t.Helper()
	want := []int64{5, 4, 3, 1, 1}
	got := []int64{item.OnlineAssemblyCount, item.OnlineShipCount, item.OnlineUnshieldedShipCount, item.AnchoredOnlineCount, item.LowFuelAssemblyCount}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("counters = %v, want %v", got, want)
		}
	}
}

func assertWatchlistShieldStates(t *testing.T, assemblies []watchlistOnlineAssembly) {
	t.Helper()
	want := []string{shieldStateUp, shieldStateDown, shieldStateUnfitted, shieldStateStarved, shieldStateUnfitted}
	for i, w := range want {
		if assemblies[i].ShieldState != w {
			t.Fatalf("assemblies[%d].ShieldState = %q, want %q", i, assemblies[i].ShieldState, w)
		}
	}
}

func TestWatchlistOrderingAndMissing(t *testing.T) {
	rows := []watchlistCharRow{
		{ID: "10", ObjectID: "0xAa", Status: "active", TribeID: "1", SuiAddress: "0x1"},
		{ID: "11", ObjectID: "0xBb", Status: "active", TribeID: "2", SuiAddress: "0x2"},
	}
	missing := missingWatchlistIDs([]string{"10", "0xbb", "99"}, rows)
	if len(missing) != 1 || missing[0] != "99" {
		t.Fatalf("unexpected missing: %v", missing)
	}
	ordered := orderWatchlistCharacters([]string{"0xbb", "10", "0xaa", "99"}, rows)
	if len(ordered) != 2 || ordered[0].ID != "11" || ordered[1].ID != "10" {
		t.Fatalf("unexpected order: %+v", ordered)
	}
}

func TestWatchlistApplyHelpers(t *testing.T) {
	items := initWatchlistItems([]watchlistCharRow{
		{ID: "10", ObjectID: "0xAa", Status: "active", TribeID: "1", SuiAddress: "0x1"},
	})
	now := time.Date(2030, 1, 2, 14, 0, 0, 0, time.UTC)
	lk := buildWatchlistLookup(items)
	applyWatchlistActivity(lk.byItemID, []watchlistActivityBucketRow{
		{WatchedID: "99", Kind: "ops", Hour: 1, Count: 50, LastAt: now.Add(time.Hour)},
		{WatchedID: "10", Kind: "ops", Hour: -1, Count: 5, LastAt: now.Add(-2 * time.Hour)},
		{WatchedID: "10", Kind: "ops", Hour: 14, Count: 4, LastAt: now.Add(-time.Hour)},
		{WatchedID: "10", Kind: "combat", Hour: 14, Count: 5, LastAt: now},
		{WatchedID: "10", Kind: "ops", Hour: 15, Count: 7, LastAt: now.Add(-30 * time.Minute)},
	})
	assertWatchlistActivityResult(t, lk.byItemID["10"], now)
	applyWatchlistLatestKills(lk.byItemID, []watchlistKillAggRow{
		{WatchedID: "10", Kind: "kill", ID: "k1", KillID: "1", OccurredAt: now, SolarSystemID: "300001", LossType: "SHIP", CounterpartyID: "11"},
		{WatchedID: "10", Kind: "loss", ID: "k2", KillID: "2", OccurredAt: now, SolarSystemID: "300002", LossType: "SHIP", CounterpartyID: "11"},
	})
	if lk.byItemID["10"].LastKill == nil || lk.byItemID["10"].LastLoss == nil {
		t.Fatalf("expected last kill and loss: %+v", lk.byItemID["10"])
	}
}

func assertWatchlistActivityResult(t *testing.T, item *watchlistCharacterSummary, wantAt time.Time) {
	t.Helper()
	if item.LastChainActivityKind == nil || *item.LastChainActivityKind != "combat" {
		t.Fatalf("unexpected last activity kind: %+v", item)
	}
	if item.LastChainActivityAt == nil || !item.LastChainActivityAt.Equal(wantAt) {
		t.Fatalf("unexpected last activity time: %+v", item)
	}
	if len(item.PeakUtcHours) != 2 || item.PeakUtcHours[0] != 14 || item.PeakUtcHours[1] != 15 {
		t.Fatalf("unexpected peak hours: %v", item.PeakUtcHours)
	}
}

func watchlistTestStore(t *testing.T) fixtureStore {
	t.Helper()
	oppTribe := "2"
	now := time.Date(2030, 1, 2, 12, 0, 0, 0, time.UTC)
	return fixtureStore{watchlistSummaryFn: func(tenant string, ids []string) (*watchlistSummaryResponse, error) {
		if tenant != "fixture" || len(ids) != 1 || ids[0] != "10" {
			return nil, errors.New("unexpected args")
		}
		return &watchlistSummaryResponse{
			Items: []watchlistCharacterSummary{{
				ID: "10", ObjectID: "0xa", Status: "active", TribeID: "1",
				LastKill: &watchlistKillRef{ID: "k1", KillID: "1", OccurredAt: now, SolarSystemID: "300001", LossType: "SHIP", CounterpartyID: "11", CounterpartyTribeID: &oppTribe},
				LastLoss: &watchlistKillRef{ID: "k2", KillID: "2", OccurredAt: now, SolarSystemID: "300002", LossType: "SHIP", CounterpartyID: "11", CounterpartyTribeID: &oppTribe},
			}},
		}, nil
	}}
}

func TestWatchlistSummaryHTTP(t *testing.T) {
	store := watchlistTestStore(t)
	h := routes(nil, testDataConfig(authNone), store, nil)
	t.Run("bad query", func(t *testing.T) { assertHTTPStatus(t, h, tenantRoute+"/watchlists/summary", http.StatusBadRequest) })
	t.Run("store error", func(t *testing.T) {
		assertHTTPStatus(t, routes(nil, testDataConfig(authNone), fixtureStore{}, nil), tenantRoute+"/watchlists/summary?ids=10", http.StatusServiceUnavailable)
	})
	t.Run("nil response normalized", func(t *testing.T) {
		nilStore := fixtureStore{watchlistSummaryFn: func(string, []string) (*watchlistSummaryResponse, error) { return nil, nil }}
		w := httptest.NewRecorder()
		routes(nil, testDataConfig(authNone), nilStore, nil).ServeHTTP(w, httptest.NewRequest(http.MethodGet, tenantRoute+"/watchlists/summary?ids=10", nil))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"items":[]`) {
			t.Fatalf("unexpected response: %d %s", w.Code, w.Body.String())
		}
	})
	t.Run("happy path with tribe enrichment", func(t *testing.T) { assertWatchlistEnrichedResponse(t, store) })
}

func assertHTTPStatus(t *testing.T, h http.Handler, path string, want int) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	if w.Code != want {
		t.Fatalf("status = %d, want %d", w.Code, want)
	}
}

func assertWatchlistEnrichedResponse(t *testing.T, store fixtureStore) {
	t.Helper()
	resolver := newTribeResolver("https://world.example.invalid", nil, nil)
	resolver.writeMem("1", cachedTribe{found: true, name: "Reapers", expires: time.Now().Add(time.Hour)})
	resolver.writeMem("2", cachedTribe{found: true, name: "Hostiles", expires: time.Now().Add(time.Hour)})
	mux := http.NewServeMux()
	registerDataRoutes(mux, testDataConfig(authNone).tenants, store, nil, resolver, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tenantRoute+"/watchlists/summary?ids=10", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var out watchlistSummaryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	assertEnrichedWatchlistItem(t, out.Items[0])
}

func assertEnrichedWatchlistItem(t *testing.T, item watchlistCharacterSummary) {
	t.Helper()
	if item.TribeName == nil || *item.TribeName != "Reapers" {
		t.Fatalf("unexpected tribe enrichment: %+v", item)
	}
	if item.LastKill.CounterpartyTribeName == nil || *item.LastKill.CounterpartyTribeName != "Hostiles" {
		t.Fatalf("unexpected kill tribe enrichment: %+v", item.LastKill)
	}
}
