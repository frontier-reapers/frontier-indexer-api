package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func sampleAssemblyDetail(status string) *assemblyDetail {
	settled := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	powerReq, activeDraw, fuelType := int64(10), int64(8), int64(98667)
	d := &assemblyDetail{
		ID: "9001", ObjectID: "0xabc1", Status: status,
		Name: strPtr("North Gate"), OwnerID: strPtr("11"), OwnerTribeID: strPtr("1"),
		Online: boolPtr(true), LastSettledAt: &settled,
		Sections: []assemblySection{{SectionID: "1", ModuleCount: 5}},
		Generators: []assemblyGenerator{
			{ComponentID: "100", FuelType: fuelType, MaxOutputMw: 50, Online: true},
			{ComponentID: "101", FuelType: fuelType, MaxOutputMw: 25, Online: false},
		},
		FuelBays: []assemblyFuelBay{
			{ComponentID: "200", Capacity: 1000, FuelType: &fuelType, FuelQuantity: 400, StashedFuels: []assemblyStashedFuel{{FuelType: &fuelType, Quantity: 100}}},
		},
		Inventories: []assemblyInventory{
			{ComponentID: "300", TypeID: 98662, Capacity: 500, Used: 10, PowerReq: &powerReq, ActiveDraw: &activeDraw, Balances: []assemblyInventoryItem{{TypeID: 96711, VariantID: "1", Quantity: 5}}},
		},
	}
	if status == "active" {
		d.Modules = []assemblyModule{{ComponentID: "400", TypeID: 95325, PowerReq: &powerReq, ActiveDraw: &activeDraw}}
	}
	d.Summary = computeAssemblySummary(d)
	return d
}

func newDetailFixtureStore(t *testing.T) fixtureStore {
	t.Helper()
	return fixtureStore{assemblyDetailFn: func(tenant, id string) (*assemblyDetail, error) {
		if tenant != "fixture" {
			t.Fatalf("unexpected tenant: %s", tenant)
		}
		switch id {
		case "9001", "0xabc1":
			return sampleAssemblyDetail("active"), nil
		case "9999":
			return nil, errNotFound
		default:
			return nil, errors.New("db boom")
		}
	}}
}

func TestAssemblyDetailRoutesAndErrors(t *testing.T) {
	store := newDetailFixtureStore(t)
	h := routes(nil, testDataConfig(authNone), store, nil)
	for _, id := range []string{"9001", "0xabc1"} {
		assertActiveDetailResponse(t, h, id)
	}
	assertAssemblyDetailErrors(t, h, store)
}

func assertActiveDetailResponse(t *testing.T, h http.Handler, id string) {
	t.Helper()
	res := readResult[assemblyDetail](t, callRoute(h, "GET", tenantRoute+"/assemblies/"+id, ""))
	if res.ID != "9001" || res.Status != "active" || res.Summary.TotalMaxOutputMw != 75 || res.Summary.OnlineMaxOutputMw != 50 {
		t.Fatalf("unexpected assembly detail for %s: %+v", id, res)
	}
}

func assertAssemblyDetailErrors(t *testing.T, h http.Handler, store fixtureStore) {
	t.Helper()
	cases := []struct {
		method, path string
		want         int
	}{
		{"GET", tenantRoute + "/assemblies/bad!id", 400},
		{"GET", tenantRoute + "/assemblies/9001?extra=1", 400},
		{"GET", tenantRoute + "/assemblies/9999", 404},
		{"GET", tenantRoute + "/assemblies/5555", 503},
		{"GET", "/indexer/v1/unknown/assemblies/9001", 404},
		{"POST", tenantRoute + "/assemblies/9001", 405},
	}
	for _, tc := range cases {
		if w := callRoute(h, tc.method, tc.path, ""); w.Code != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
	authH := routes(nil, testDataConfig(authJWT), store, nil)
	if w := callRoute(authH, "GET", tenantRoute+"/assemblies/9001", ""); w.Code != 401 {
		t.Fatalf("expected 401 without bearer, got %d", w.Code)
	}
}

func newDetailEnrichServer(t *testing.T) *httptest.Server {
	t.Helper()
	responses := map[string]string{
		"/tribes/1":    `{"name":"Vanguard"}`,
		"/types/95325": `{"name":"Capacitor","groupName":"Energy"}`,
		"/types/98667": `{"name":"D-Fuel"}`,
		"/types/98662": `{"name":"Cargo Hold"}`,
		"/types/96711": `{"name":"Carbon"}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := responses[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestEnrichAssemblyDetail(t *testing.T) {
	srv := newDetailEnrichServer(t)
	d := sampleAssemblyDetail("active")
	enrichAssemblyDetail(t.Context(), newTribeResolver(srv.URL, nil, srv.Client()), newTypeResolver(srv.URL, nil, srv.Client()), d)
	assertName(t, d.OwnerTribeName, "Vanguard")
	assertName(t, d.Modules[0].TypeName, "Capacitor")
	assertName(t, d.Modules[0].GroupName, "Energy")
	assertName(t, d.Generators[0].FuelTypeName, "D-Fuel")
	assertName(t, d.FuelBays[0].FuelTypeName, "D-Fuel")
	assertName(t, d.FuelBays[0].StashedFuels[0].FuelTypeName, "D-Fuel")
	assertName(t, d.Inventories[0].TypeName, "Cargo Hold")
	assertName(t, d.Inventories[0].Balances[0].TypeName, "Carbon")
}

func TestDestroyedSummaryAndHelpers(t *testing.T) {
	destroyed := sampleAssemblyDetail("destroyed")
	if destroyed.Summary.ModuleCount != 1 {
		t.Fatalf("expected inferred module count 1, got %d", destroyed.Summary.ModuleCount)
	}
	destroyed.Sections[0].ModuleCount = 1
	if got := inferredDestroyedModuleCount(destroyed); got != 0 {
		t.Fatalf("expected clamped 0, got %d", got)
	}
	enrichAssemblyDetail(t.Context(), nil, nil, nil)
	if optionalString("") != nil || ptrStr(nil) != "" || ptrStr(strPtr("ok")) != "ok" {
		t.Fatal("unexpected helper output for empty/nil strings")
	}
	assertAssemblyRowMappers(t)
}

func assertAssemblyRowMappers(t *testing.T) {
	t.Helper()
	zero, ts := int64(0), int64(1700000000000)
	if millisToUTC(nil) != nil || millisToUTC(&zero) != nil || millisToUTC(&ts).UnixMilli() != ts {
		t.Fatal("unexpected millisToUTC output")
	}
	if len(mapActiveModules([]activeModuleRow{{ComponentID: "1", TypeID: 95325}})) != 1 {
		t.Fatal("unexpected mapActiveModules result")
	}
	if len(mapActiveGenerators([]activeGeneratorRow{{ComponentID: "2", FuelType: 98667}})) != 1 {
		t.Fatal("unexpected mapActiveGenerators result")
	}
	bays := mapActiveFuelBays([]activeFuelBayRow{{ComponentID: "3"}}, []stashedFuelRow{{FuelBayID: "3", Quantity: 5}})
	if len(bays) != 1 || len(bays[0].StashedFuels) != 1 {
		t.Fatal("unexpected mapActiveFuelBays result")
	}
	invs := mapActiveInventories([]activeInventoryRow{{ComponentID: "4", BalancesTbl: "t1"}}, []inventoryBalanceRow{{TableID: "t1", TypeID: 96711, Quantity: 2}})
	if len(invs) != 1 || len(invs[0].Balances) != 1 {
		t.Fatal("unexpected mapActiveInventories result")
	}
	assertDestroyedRowMappers(t)
}

func assertDestroyedRowMappers(t *testing.T) {
	t.Helper()
	dock := mapActiveDockings([]dockingRow{{Direction: "to", ID: "1"}, {Direction: "from", ID: "2"}})
	if len(dock.DockedTo) != 1 || len(dock.DockedEntities) != 1 {
		t.Fatal("unexpected mapActiveDockings result")
	}
	if len(mapDestroyedGenerators([]destroyedGenRow{{ComponentID: "1", MaxOutputMw: 40}})) != 1 {
		t.Fatal("unexpected mapDestroyedGenerators result")
	}
	ft := int64(98667)
	fb := mapDestroyedFuelBays([]destroyedFuelBayRow{{ComponentID: "2"}}, []destroyedFuelLoadRow{{FuelBayID: "2", FuelType: &ft, Quantity: 10}})
	if len(fb) != 1 || fb[0].FuelQuantity != 10 {
		t.Fatal("unexpected mapDestroyedFuelBays result")
	}
	inv := mapDestroyedInventories([]destroyedInvRow{{ComponentID: "3"}}, []destroyedItemRow{{ComponentID: "3", TypeID: 96711, Quantity: 7}})
	if len(inv) != 1 || len(inv[0].Balances) != 1 {
		t.Fatal("unexpected mapDestroyedInventories result")
	}
}
