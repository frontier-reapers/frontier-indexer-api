package main

import (
	"net/http"
	"strings"
	"testing"
)

// This exercises HTTP serialization, routing, pagination and SQL together.
func assertPostgresHTTPPayloads(t *testing.T, db *postgresStore) {
	t.Helper()
	h := routes(nil, testDataConfig(authNone), db, nil)
	t.Run("characters", func(t *testing.T) { assertHTTPCharacters(t, h) })
	t.Run("assemblies", func(t *testing.T) { assertHTTPAssemblies(t, h) })
	t.Run("manifests", func(t *testing.T) { assertHTTPManifests(t, h) })
	t.Run("tribes", func(t *testing.T) { assertHTTPTribes(t, h) })
	t.Run("kills", func(t *testing.T) { assertHTTPKills(t, h) })
	t.Run("system counts and boundaries", func(t *testing.T) { assertHTTPSystems(t, h) })
}

func assertHTTPCharacters(t *testing.T, h http.Handler) {
	t.Helper()
	first := readResult[page[character]](t, callRoute(h, "GET", tenantRoute+"/characters?limit=1", ""))
	if len(first.Items) != 1 || first.NextCursor == nil || first.Items[0].ID != "10" || first.Items[0].TribeID != "1" {
		t.Fatalf("unexpected first character page: %+v", first)
	}
	assertName(t, first.Items[0].Name, "Fixture Pilot")
	assertHTTPCharacterFollowup(t, h, *first.NextCursor)
}

func assertHTTPCharacterFollowup(t *testing.T, h http.Handler, cursor string) {
	t.Helper()
	second := readResult[page[character]](t, callRoute(h, "GET", tenantRoute+"/characters?limit=1&cursor="+cursor, ""))
	if len(second.Items) != 1 || second.Items[0].ID != "11" || second.Items[0].Name != nil || second.NextCursor == nil {
		t.Fatalf("unexpected second character page: %+v", second)
	}
	third := readResult[page[character]](t, callRoute(h, "GET", tenantRoute+"/characters?limit=1&cursor="+*second.NextCursor, ""))
	if len(third.Items) != 1 || third.Items[0].ID != "13" || third.NextCursor != nil {
		t.Fatalf("unexpected final character page: %+v", third)
	}
	other := readResult[page[character]](t, callRoute(h, "GET", "/indexer/v1/other/characters", ""))
	if len(other.Items) != 1 {
		t.Fatalf("unexpected other tenant characters: %+v", other)
	}
	assertName(t, other.Items[0].Name, "Other Tenant Pilot")
}

func assertHTTPAssemblies(t *testing.T, h http.Handler) {
	t.Helper()
	res := readResult[page[assembly]](t, callRoute(h, "GET", tenantRoute+"/assemblies?limit=5", ""))
	if res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != "12" {
		t.Fatalf("unexpected assemblies payload: %+v", res)
	}
	assertName(t, res.Items[0].Name, "Not a character")
	assertName(t, res.Items[0].OwnerID, "10")
	active := readResult[assemblyDetail](t, callRoute(h, "GET", tenantRoute+"/assemblies/12", ""))
	if active.Status != "active" || active.Summary.ModuleCount != 1 || active.Summary.TotalMaxOutputMw != 50 {
		t.Fatalf("unexpected active assembly HTTP detail: %+v", active)
	}
	destroyed := readResult[assemblyDetail](t, callRoute(h, "GET", tenantRoute+"/assemblies/99", ""))
	if destroyed.Status != "destroyed" || destroyed.Killmail == nil || destroyed.Killmail.ID != "end" {
		t.Fatalf("unexpected destroyed assembly HTTP detail: %+v", destroyed)
	}
}

func assertHTTPManifests(t *testing.T, h http.Handler) {
	t.Helper()
	res := readResult[page[manifest]](t, callRoute(h, "GET", tenantRoute+"/manifests?limit=5", ""))
	if res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != "0x11aa" {
		t.Fatalf("unexpected manifests payload: %+v", res)
	}
	assertName(t, res.Items[0].Name, "Docking List")
	active := readResult[manifestDetail](t, callRoute(h, "GET", tenantRoute+"/manifests/0x11aa", ""))
	if active.Status != "active" || active.MemberCount != 1 || active.AssemblyCount != 1 {
		t.Fatalf("unexpected active manifest HTTP detail: %+v", active)
	}
	if w := callRoute(h, "GET", tenantRoute+"/manifests/0x33cc", ""); w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-tenant manifest, got %d", w.Code)
	}
}

func assertHTTPTribes(t *testing.T, h http.Handler) {
	t.Helper()
	res := readResult[page[tribe]](t, callRoute(h, "GET", tenantRoute+"/tribes?limit=5", ""))
	if res.Total != 2 || len(res.Items) != 2 {
		t.Fatalf("unexpected tribes payload: %+v", res)
	}
	detail := readResult[tribeDetail](t, callRoute(h, "GET", tenantRoute+"/tribes/1", ""))
	if detail.MemberCount != 2 || detail.AssemblyCount != 1 || detail.KillCount != 3 || detail.ManifestCount != 1 {
		t.Fatalf("unexpected tribe HTTP detail: %+v", detail)
	}
	charDetail := readResult[characterDetail](t, callRoute(h, "GET", tenantRoute+"/characters/10", ""))
	if charDetail.ID != "10" || charDetail.ManifestCount != 1 {
		t.Fatalf("unexpected character HTTP detail: %+v", charDetail)
	}
}

func assertHTTPKills(t *testing.T, h http.Handler) {
	t.Helper()
	first := readResult[page[kill]](t, callRoute(h, "GET", tenantRoute+"/kills?limit=2", ""))
	if len(first.Items) != 2 || first.Items[0].ID != "end" || first.Items[1].ID != "z" || first.NextCursor == nil {
		t.Fatalf("unexpected first kill page: %+v", first)
	}
	second := readResult[page[kill]](t, callRoute(h, "GET", tenantRoute+"/kills?limit=2&cursor="+*first.NextCursor, ""))
	if len(second.Items) != 2 || second.Items[0].ID != "y" || second.Items[1].ID != "a" || second.NextCursor != nil {
		t.Fatalf("unexpected final kill page: %+v", second)
	}
	assertName(t, first.Items[1].KillerName, "Fixture Pilot")
	if first.Items[1].VictimName != nil {
		t.Fatalf("unexpected victim name: %+v", first.Items[1])
	}
}

func assertName(t *testing.T, actual *string, want string) {
	t.Helper()
	if actual == nil || *actual != want {
		t.Fatalf("name %v, want %q", actual, want)
	}
}

func assertHTTPSystems(t *testing.T, h http.Handler) {
	t.Helper()
	path := tenantRoute + "/kills/by-solarsystem?from=2030-01-01T00:00:00Z&to=2030-01-02T00:00:00Z"
	w := callRoute(h, "GET", path, "")
	want := `{"from":"2030-01-01T00:00:00Z","to":"2030-01-02T00:00:00Z","items":[{"solarSystemId":"300002","killCount":2}]}`
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != want {
		t.Fatalf("unexpected unique counts: %d %s", w.Code, w.Body.String())
	}
	empty := callRoute(h, "GET", "/indexer/v1/other/kills/by-solarsystem?from=2030-01-03T00:00:00Z&to=2030-01-04T00:00:00Z", "")
	if empty.Code != http.StatusOK || !strings.Contains(empty.Body.String(), `"items":[]`) {
		t.Fatalf("unexpected empty aggregate: %d %s", empty.Code, empty.Body.String())
	}
}
