package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSearchRouteAndEnrichment(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tribes/1" {
			_, _ = w.Write([]byte(`{"name":"Vanguard"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	tribeID := "1"
	store := fixtureStore{searchFn: func(tenant, q string) (*chainSearchResult, error) {
		if tenant != "fixture" || q != "pilot" {
			t.Fatalf("unexpected search args: tenant=%s q=%s", tenant, q)
		}
		return &chainSearchResult{
			Query:      q,
			Characters: []searchCharacterHit{{ID: "10", TribeID: "1"}},
			Tribes:     []searchTribeHit{{ID: "1", MemberCount: 5}},
			Assemblies: []searchAssemblyHit{{ID: "12", ObjectID: "d", OwnerTribeID: &tribeID}},
			Manifests:  []searchManifestHit{{ID: "0x11aa", OwnerTribeID: &tribeID}},
		}, nil
	}}
	cfg := testDataConfig(authNone)
	cfg.worldAPIURL = srv.URL
	h := routes(nil, cfg, store, nil)
	res := readResult[chainSearchResult](t, callRoute(h, "GET", tenantRoute+"/search?q=pilot", ""))
	assertSearchHits(t, res)
	assertSearchErrors(t, h, store)
}

func assertSearchHits(t *testing.T, res chainSearchResult) {
	t.Helper()
	assertName(t, res.Characters[0].TribeName, "Vanguard")
	assertName(t, res.Tribes[0].Name, "Vanguard")
	assertName(t, res.Assemblies[0].OwnerTribeName, "Vanguard")
	assertName(t, res.Manifests[0].OwnerTribeName, "Vanguard")
}

func assertSearchErrors(t *testing.T, h http.Handler, store fixtureStore) {
	t.Helper()
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", tenantRoute + "/search", 400},
		{"GET", tenantRoute + "/search?q=", 400},
		{"GET", tenantRoute + "/search?q=a&extra=1", 400},
		{"POST", tenantRoute + "/search?q=a", 405},
	} {
		if w := callRoute(h, tc.method, tc.path, ""); w.Code != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
	store.searchFn = func(string, string) (*chainSearchResult, error) { return nil, errors.New("boom") }
	errH := routes(nil, testDataConfig(authNone), store, nil)
	if w := callRoute(errH, "GET", tenantRoute+"/search?q=pilot", ""); w.Code != 503 {
		t.Fatalf("expected 503, got %d", w.Code)
	}
	enrichSearchResult(t.Context(), nil, nil)
}

func TestKillLossTypeQueryValidation(t *testing.T) {
	q, err := parseKillPage("lossType=structure", "fixture")
	if err != nil || q.lossType != "STRUCTURE" {
		t.Fatalf("expected STRUCTURE lossType, got %q (%v)", q.lossType, err)
	}
	if _, err := parseKillPage("lossType=INVALID", "fixture"); err == nil {
		t.Fatal("expected error for invalid lossType")
	}
	c := cursor{Tenant: "fixture", Kind: "kills", ID: "k1", At: 100, LossType: "SHIP"}
	if cursorMatchesKillQuery(c, q) {
		t.Fatal("cursor with mismatched lossType should be rejected")
	}
}
