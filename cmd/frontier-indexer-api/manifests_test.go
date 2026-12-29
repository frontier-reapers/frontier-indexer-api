package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func sampleManifests() []manifest {
	created := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	return []manifest{
		{
			ID: "0xmanifest1", CapID: "0xcap1", Name: strPtr("Docking List"),
			Version: 1, RosterVersion: 3, OwnerID: strPtr("11"), OwnerName: strPtr("First Pilot"),
			OwnerTribeID: strPtr("1"), OwnerAddress: strPtr("0x1111"),
			MemberCount: 2, AssemblyCount: 1, CreatedAt: &created,
		},
		{
			ID: "0xmanifest2", CapID: "0xcap2", Name: nil,
			Version: 1, RosterVersion: 0, OwnerID: nil, OwnerName: nil,
			OwnerTribeID: nil, OwnerAddress: nil,
			MemberCount: 0, AssemblyCount: 0, CreatedAt: nil,
		},
	}
}

func sampleManifestDetail(status string) *manifestDetail {
	created := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	d := &manifestDetail{
		ID: "0xmanifest1", CapID: "0xcap1", CharactersTableID: strPtr("0xtable1"),
		Status: status, Name: strPtr("Docking List"), Version: 1, RosterVersion: 3,
		OwnerID: strPtr("11"), OwnerName: strPtr("First Pilot"), OwnerTribeID: strPtr("1"),
		OwnerAddress: strPtr("0x1111"), CreatedAt: &created,
		Members: []manifestMember{
			{ID: strPtr("12"), ObjectID: "0xchar2", Name: strPtr("Member Pilot"), TribeID: strPtr("2"), SuiAddress: strPtr("0x2222"), Status: "active"},
		},
		Assemblies: []manifestAssemblyRef{
			{ID: "9001", ObjectID: "0xasm1", Name: strPtr("North Gate"), OwnerID: strPtr("11"), Online: boolPtr(true), AttachedAt: &created},
		},
	}
	if status == "deleted" {
		deleted := created.Add(time.Hour)
		d.DeletedAt = &deleted
		d.Members = nil
		d.Assemblies = nil
	}
	d.MemberCount = int64(len(d.Members))
	d.AssemblyCount = int64(len(d.Assemblies))
	return d
}

func TestManifestsPaginationAndErrors(t *testing.T) {
	items := sampleManifests()
	store := fixtureStore{manifestsFn: func(tenant string, q pageQuery) ([]manifest, int64, error) {
		if tenant != "fixture" {
			t.Fatal("unexpected tenant")
		}
		if q.page == 2 || q.after.ID == "0xmanifest1" {
			return items[1:], 2, nil
		}
		return items, 2, nil
	}}
	h := routes(nil, testDataConfig(authNone), store, nil)
	first := readResult[page[manifest]](t, callRoute(h, "GET", tenantRoute+"/manifests?limit=1", ""))
	assertManifestPageItem(t, first, "0xmanifest1", true)
	next := readResult[page[manifest]](t, callRoute(h, "GET", tenantRoute+"/manifests?limit=1&cursor="+*first.NextCursor, ""))
	assertManifestPageItem(t, next, "0xmanifest2", false)
	numbered := readResult[page[manifest]](t, callRoute(h, "GET", tenantRoute+"/manifests?limit=1&page=2", ""))
	assertManifestPageItem(t, numbered, "0xmanifest2", false)
	assertManifestsUnavailableAndMethods(t, store)
}

func assertManifestPageItem(t *testing.T, res page[manifest], wantID string, wantCursor bool) {
	t.Helper()
	if len(res.Items) != 1 || res.Items[0].ID != wantID || res.Total != 2 || (res.NextCursor != nil) != wantCursor {
		t.Fatalf("unexpected manifest page (want id=%s cursor=%v): %+v", wantID, wantCursor, res)
	}
}

func assertManifestsUnavailableAndMethods(t *testing.T, store fixtureStore) {
	t.Helper()
	store.manifestsFn = func(string, pageQuery) ([]manifest, int64, error) {
		return nil, 0, errors.New("boom")
	}
	h := routes(nil, testDataConfig(authNone), store, nil)
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", tenantRoute + "/manifests", 503},
		{"POST", tenantRoute + "/manifests", 405},
		{"GET", "/indexer/v1/unknown/manifests", 404},
	} {
		if w := callRoute(h, tc.method, tc.path, ""); w.Code != tc.want {
			t.Fatalf("%s %s = %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
}

func TestManifestsRejectBadQueries(t *testing.T) {
	h := routes(nil, testDataConfig(authNone), fixtureStore{}, nil)
	for _, part := range []string{
		"/manifests?ownerId=abc",
		"/manifests?tribeId=abc",
		"/manifests?memberId=abc",
		"/manifests?sort=bogus",
		"/manifests?dir=sideways",
		"/manifests?page=1&cursor=YmFk",
		"/manifests?q=" + strings.Repeat("x", 81),
		"/manifests?owner=" + strings.Repeat("x", 81),
	} {
		if w := callRoute(h, "GET", tenantRoute+part, ""); w.Code != 400 {
			t.Errorf("bad manifests query accepted: %s (%d)", part, w.Code)
		}
	}
}

func TestManifestsSortAndCursor(t *testing.T) {
	items := sampleManifests()
	store := fixtureStore{manifestsFn: func(_ string, q pageQuery) ([]manifest, int64, error) {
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
		{"name", "docking list", 0},
		{"ownerId", "11", 0},
		{"tribeId", "1", 0},
		{"memberCount", "2", 0},
		{"assemblyCount", "1", 0},
		{"rosterVersion", "3", 0},
		{"createdAt", "", items[0].CreatedAt.UnixMicro()},
	} {
		path := tenantRoute + "/manifests?limit=1&sort=" + tc.sort + "&dir=asc&memberId=12"
		first := readResult[page[manifest]](t, callRoute(h, "GET", path, ""))
		if first.NextCursor == nil {
			t.Fatalf("sort=%s missing cursor", tc.sort)
		}
		c, err := decodeCursor(*first.NextCursor, "fixture", "manifests")
		if err != nil || c.Key != tc.wantKey || c.At != tc.wantAt {
			t.Fatalf("sort=%s bad cursor %+v err=%v", tc.sort, c, err)
		}
		if w := callRoute(h, "GET", path+"&cursor="+*first.NextCursor, ""); w.Code != 200 {
			t.Fatalf("sort=%s valid cursor rejected: %d", tc.sort, w.Code)
		}
		if w := callRoute(h, "GET", tenantRoute+"/manifests?limit=1&sort="+tc.sort+"&dir=asc&memberId=99&cursor="+*first.NextCursor, ""); w.Code != 400 {
			t.Fatalf("sort=%s memberId mismatch cursor accepted: %d", tc.sort, w.Code)
		}
	}
}

func TestManifestDetailRoutesAndErrors(t *testing.T) {
	store := fixtureStore{manifestDetailFn: func(tenant, id string) (*manifestDetail, error) {
		if tenant != "fixture" {
			t.Fatalf("unexpected tenant: %s", tenant)
		}
		switch id {
		case "0xabc1":
			return sampleManifestDetail("active"), nil
		case "0xdead1":
			return sampleManifestDetail("deleted"), nil
		case "0x9999":
			return nil, errNotFound
		default:
			return nil, errors.New("db boom")
		}
	}}
	h := routes(nil, testDataConfig(authNone), store, nil)
	assertManifestDetailPayloads(t, h)
	assertManifestDetailErrors(t, h, store)
}

func assertManifestDetailPayloads(t *testing.T, h http.Handler) {
	t.Helper()
	active := readResult[manifestDetail](t, callRoute(h, "GET", tenantRoute+"/manifests/0xabc1", ""))
	if active.Status != "active" || active.MemberCount != 1 || active.AssemblyCount != 1 {
		t.Fatalf("unexpected active manifest detail: %+v", active)
	}
	deleted := readResult[manifestDetail](t, callRoute(h, "GET", tenantRoute+"/manifests/0xdead1", ""))
	if deleted.Status != "deleted" || deleted.DeletedAt == nil || deleted.Members == nil || deleted.Assemblies == nil {
		t.Fatalf("unexpected deleted manifest detail: %+v", deleted)
	}
}

func assertManifestDetailErrors(t *testing.T, h http.Handler, store fixtureStore) {
	t.Helper()
	cases := []struct {
		method, path string
		want         int
	}{
		{"GET", tenantRoute + "/manifests/12345", 400},
		{"GET", tenantRoute + "/manifests/bad!id", 400},
		{"GET", tenantRoute + "/manifests/0xabc1?extra=1", 400},
		{"GET", tenantRoute + "/manifests/0x9999", 404},
		{"GET", tenantRoute + "/manifests/0x5555", 503},
		{"GET", "/indexer/v1/unknown/manifests/0xabc1", 404},
		{"POST", tenantRoute + "/manifests/0xabc1", 405},
	}
	for _, tc := range cases {
		if w := callRoute(h, tc.method, tc.path, ""); w.Code != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
	authH := routes(nil, testDataConfig(authJWT), store, nil)
	if w := callRoute(authH, "GET", tenantRoute+"/manifests/0xabc1", ""); w.Code != 401 {
		t.Fatalf("expected 401 without bearer, got %d", w.Code)
	}
}

func TestEnrichManifestsAndDetail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tribes/1":
			_, _ = w.Write([]byte(`{"name":"Vanguard"}`))
		case "/tribes/2":
			_, _ = w.Write([]byte(`{"name":"Outriders"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	resolver := newTribeResolver(srv.URL, nil, srv.Client())
	list := sampleManifests()
	enrichManifests(t.Context(), resolver, nil, list)
	assertName(t, list[0].OwnerTribeName, "Vanguard")
	if list[1].OwnerTribeName != nil {
		t.Fatalf("expected nil OwnerTribeName, got %+v", list[1].OwnerTribeName)
	}
	enrichManifests(t.Context(), nil, nil, nil)
	d := sampleManifestDetail("active")
	enrichManifestDetail(t.Context(), resolver, d)
	assertName(t, d.OwnerTribeName, "Vanguard")
	assertName(t, d.Members[0].TribeName, "Outriders")
	enrichManifestDetail(t.Context(), nil, nil)
	enrichManifestDetail(t.Context(), nil, d)
	empty := &manifestDetail{ID: "0xempty"}
	enrichManifestDetail(t.Context(), resolver, empty)
	if empty.Members == nil || empty.Assemblies == nil {
		t.Fatal("expected normalized empty slices on manifest detail")
	}
}

func TestManifestRowMappersAndSQL(t *testing.T) {
	created := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	m := (manifestRow{ID: "0xm1", CapID: "0xc1", Version: 1, RosterVersion: 2, MemberCount: 3, AssemblyCount: 4, CreatedAt: &created}).toManifest()
	if m.CreatedAt == nil || !m.CreatedAt.Equal(created) || m.MemberCount != 3 || m.AssemblyCount != 4 {
		t.Fatalf("unexpected manifest row conversion: %+v", m)
	}
	if len(mapManifestMembers([]manifestMemberRow{{ObjectID: "0x1", Status: "active"}})) != 1 {
		t.Fatal("unexpected mapManifestMembers output")
	}
	if mapped := mapManifestAssemblies([]manifestAssemblyRow{{ID: "1", ObjectID: "0xa1", AttachedAt: &created}}); len(mapped) != 1 || mapped[0].AttachedAt == nil {
		t.Fatalf("unexpected mapManifestAssemblies output: %+v", mapped)
	}
	assertManifestQuerySQL(t, created)
}

func expectedManifestQueryArgs(sortBy string) int {
	switch sortBy {
	case "id":
		return 11
	case "memberCount", "assemblyCount", "rosterVersion":
		return 12
	default:
		return 13
	}
}

func assertManifestQuerySQL(t *testing.T, created time.Time) {
	t.Helper()
	for _, sortBy := range []string{"id", "name", "ownerId", "tribeId", "memberCount", "assemblyCount", "rosterVersion", "createdAt"} {
		for _, sortDir := range []string{"asc", "desc"} {
			sql, args := buildManifestsQuery("stillness", pageQuery{
				limit: 25, page: 2, ownerID: "11", memberID: "12", characterID: "11", sortBy: sortBy, sortDir: sortDir,
				after: cursor{ID: "0xm1", Key: "1", At: created.UnixMicro()},
			})
			wantArgs := expectedManifestQueryArgs(sortBy)
			if !strings.Contains(sql, "tenant_owners") || !strings.Contains(sql, "active_attachments") || len(args) != wantArgs {
				t.Fatalf("unexpected manifests query for %s %s: got %d want %d", sortBy, sortDir, len(args), wantArgs)
			}
		}
	}
	countSQL, countArgs := buildManifestsCountQuery("stillness", pageQuery{filter: "dock"})
	if !strings.Contains(countSQL, "count(*)::bigint") || len(countArgs) != 7 {
		t.Fatalf("unexpected manifests count query: %d args", len(countArgs))
	}
}
