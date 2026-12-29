package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func sampleCharacterDetail() *characterDetail {
	now := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	return &characterDetail{
		ID: "10", ObjectID: "0xaa01", Status: "active", Name: strPtr("Fixture Pilot"),
		TribeID: "1", SuiAddress: "0x1111", CreatedAt: &now,
		AssemblyCount: 1, KillCount: 2, LossCount: 1, ManifestCount: 1,
		TribeHistory:           []characterTribeEvent{{TribeID: "1", Event: "created", OccurredAt: now}},
		ModuleMix:              []moduleMixItem{{TypeID: 95325, Count: 2}},
		Rivals:                 []characterRivalItem{{ID: "11", TribeID: strPtr("1"), KillCount: 2}},
		ExternalManifestTribes: []manifestRelationItem{{TribeID: "1", SharedManifestCount: 1, MemberCount: 2}},
		Assemblies:             []assembly{{ID: "12", ObjectID: "0xdd01", OwnerTribeID: strPtr("1")}},
		Manifests:              []characterManifestRef{{ID: "0x11aa", Name: strPtr("Docking List"), Role: "owner"}},
		Kills:                  []kill{{ID: "k1", OccurredAt: now}},
		Losses:                 []kill{{ID: "k2", OccurredAt: now}},
	}
}

func TestCharacterDetailRoutesAndErrors(t *testing.T) {
	store := fixtureStore{characterDetailFn: func(tenant, id string) (*characterDetail, error) {
		if tenant != "fixture" {
			t.Fatalf("unexpected tenant: %s", tenant)
		}
		switch id {
		case "10", "0xaa01":
			return sampleCharacterDetail(), nil
		case "9999":
			return nil, errNotFound
		default:
			return nil, errors.New("boom")
		}
	}}
	h := routes(nil, testDataConfig(authNone), store, nil)
	for _, id := range []string{"10", "0xaa01"} {
		res := readResult[characterDetail](t, callRoute(h, "GET", tenantRoute+"/characters/"+id, ""))
		if res.ID != "10" || res.ManifestCount != 1 || len(res.TribeHistory) != 1 {
			t.Fatalf("unexpected character detail for %s: %+v", id, res)
		}
	}
	assertCharacterDetailErrors(t, h, store)
}

func assertCharacterDetailErrors(t *testing.T, h http.Handler, store fixtureStore) {
	t.Helper()
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", tenantRoute + "/characters/bad!id", 400},
		{"GET", tenantRoute + "/characters/10?extra=1", 400},
		{"GET", tenantRoute + "/characters/9999", 404},
		{"GET", tenantRoute + "/characters/5555", 503},
		{"POST", tenantRoute + "/characters/10", 405},
	} {
		if w := callRoute(h, tc.method, tc.path, ""); w.Code != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
	authH := routes(nil, testDataConfig(authJWT), store, nil)
	if w := callRoute(authH, "GET", tenantRoute+"/characters/10", ""); w.Code != 401 {
		t.Fatalf("expected 401 without bearer, got %d", w.Code)
	}
}

func TestEnrichCharacterDetailAndHelpers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tribes/1" {
			_, _ = w.Write([]byte(`{"name":"Vanguard"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	typeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/types/95325" {
			_, _ = w.Write([]byte(`{"name":"Turret Array","groupName":"Defense"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(typeSrv.Close)
	resolver := newTribeResolver(srv.URL, nil, srv.Client())
	types := newTypeResolver(typeSrv.URL, nil, typeSrv.Client())
	d := sampleCharacterDetail()
	enrichCharacterDetail(t.Context(), resolver, types, d)
	assertName(t, d.TribeName, "Vanguard")
	assertName(t, d.TribeHistory[0].TribeName, "Vanguard")
	assertName(t, d.Assemblies[0].OwnerTribeName, "Vanguard")
	assertName(t, d.Rivals[0].TribeName, "Vanguard")
	assertName(t, d.ExternalManifestTribes[0].TribeName, "Vanguard")
	assertName(t, d.ModuleMix[0].TypeName, "Turret Array")
	enrichCharacterDetail(t.Context(), nil, nil, nil)
	enrichCharacterDetail(t.Context(), nil, nil, d)
	if manifestRole(true, true) != "owner_and_member" || manifestRole(true, false) != "owner" || manifestRole(false, true) != "member" {
		t.Fatal("unexpected manifestRole mapping")
	}
	created := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	if mapped := mapCharacterManifests([]characterManifestRefRow{{ID: "0x1", IsOwner: true, CreatedAt: &created}}); len(mapped) != 1 || mapped[0].Role != "owner" {
		t.Fatalf("unexpected mapCharacterManifests output: %+v", mapped)
	}
}
