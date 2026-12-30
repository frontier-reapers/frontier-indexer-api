package main

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDatabaseConfiguration(t *testing.T) {
	const dsn = "postgres://fixture@127.0.0.1/frontier_indexer_test"
	for _, tt := range []struct {
		dsn, tenants string
		valid        bool
	}{
		{"", "", true}, {dsn, "fixture, other", true},
		{dsn, "", false}, {"", "fixture", false},
		{dsn, "fixture,*", false}, {"%", "fixture", false},
		{"https://example.invalid", "fixture", false},
		{dsn + "#fragment", "fixture", false},
	} {
		env := map[string]string{"AUTH_PROVIDER": authNone, "INDEXER_DATABASE_URL": tt.dsn, "INDEXER_TENANTS": tt.tenants}
		if _, err := loadConfig(func(key string) string { return env[key] }); (err == nil) != tt.valid {
			t.Errorf("configuration validity for tenants %q: %v", tt.tenants, err)
		}
	}
}

func TestPostgresInvalidConnection(t *testing.T) {
	if _, err := openPostgres(t.Context(), "postgres://example.invalid/test?sslmode=invalid"); err == nil {
		t.Fatal("invalid PostgreSQL configuration accepted")
	}
}

func TestPostgresUnavailable(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := openPostgres(ctx, "postgres://fixture@127.0.0.1:1/frontier_indexer_test?sslmode=disable"); err == nil {
		t.Fatal("unavailable PostgreSQL connection accepted")
	}
}

func TestPostgresReadQueries(t *testing.T) {
	db := setupPostgresFixture(t)
	t.Run("characters", func(t *testing.T) { assertPostgresCharacters(t, db) })
	t.Run("character detail", func(t *testing.T) { assertPostgresCharacterDetail(t, db) })
	t.Run("assemblies", func(t *testing.T) { assertPostgresAssemblies(t, db) })
	t.Run("assembly detail", func(t *testing.T) { assertPostgresAssemblyDetail(t, db) })
	t.Run("manifests", func(t *testing.T) { assertPostgresManifests(t, db) })
	t.Run("tribes", func(t *testing.T) { assertPostgresTribes(t, db) })
	t.Run("overview", func(t *testing.T) { assertPostgresOverview(t, db) })
	t.Run("search", func(t *testing.T) { assertPostgresSearch(t, db) })
	t.Run("watchlists", func(t *testing.T) { assertPostgresWatchlists(t, db) })
	t.Run("kills", func(t *testing.T) { assertPostgresKills(t, db) })
	t.Run("filtered pages", func(t *testing.T) { assertPostgresFilters(t, db) })
	t.Run("systems", func(t *testing.T) { assertPostgresSystems(t, db) })
	t.Run("HTTP payloads", func(t *testing.T) { assertPostgresHTTPPayloads(t, db) })
	t.Run("read only", func(t *testing.T) {
		_, err := queryRows[character](t.Context(), db, "DELETE FROM indexer.entities")
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "25006" {
			t.Fatalf("write not rejected as read-only: %v", err)
		}
	})
}

func setupPostgresFixture(t *testing.T) *postgresStore {
	t.Helper()
	dsn := os.Getenv("INDEXER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("INDEXER_TEST_DATABASE_URL is not configured")
	}
	c, err := pgx.ParseConfig(dsn)
	if err != nil || c.Database != "frontier_indexer_test" || c.Host != "127.0.0.1" || len(c.Fallbacks) != 0 {
		t.Fatal("integration tests require a fresh database named frontier_indexer_test on 127.0.0.1 with sslmode=disable")
	}
	conn, err := pgx.ConnectConfig(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(t.Context())
	if _, err := conn.Exec(t.Context(), pgFixture, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	db, err := openPostgres(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.pool.Close)
	return db
}

func assertPostgresCharacters(t *testing.T, db *postgresStore) {
	first, total, err := db.characters(t.Context(), "fixture", pageQuery{limit: 1})
	if err != nil || total != 3 || len(first) != 2 || first[0].ID != "10" {
		t.Fatalf("unexpected character page: %+v, total=%d, %v", first, total, err)
	}
	assertCharacterEnrichment(t, first[0])
	assertSecondCharacterPage(t, db, first[0])
}

func assertSecondCharacterPage(t *testing.T, db *postgresStore, first character) {
	t.Helper()
	next, total, err := db.characters(t.Context(), "fixture", pageQuery{limit: 2, after: cursor{ID: first.ObjectID, ItemID: first.ID}})
	if err != nil || total != 3 || len(next) != 2 || next[0].ID != "11" {
		t.Fatalf("unexpected second character page: %+v, %v", next, err)
	}
	if next[0].Name != nil || next[0].EVE != nil {
		t.Fatalf("unexpected optional fields on second character: %+v", next[0])
	}
}

func assertCharacterEnrichment(t *testing.T, c character) {
	t.Helper()
	if c.Name == nil || *c.Name != "Fixture Pilot" {
		t.Fatalf("unexpected character name: %+v", c)
	}
	if c.AssemblyCount != 1 || c.KillCount != 3 || c.LossCount != 0 || c.ManifestCount != 1 || c.EVE == nil || c.EVE.Balance != "2500000" {
		t.Fatalf("unexpected character enrichment: %+v", c)
	}
}

func assertPostgresCharacterDetail(t *testing.T, db *postgresStore) {
	detail, err := db.characterDetail(t.Context(), "fixture", "10")
	if err != nil || detail.Status != "active" || detail.AssemblyCount != 1 || detail.KillCount != 3 || detail.ManifestCount != 1 {
		t.Fatalf("unexpected character detail: %+v, %v", detail, err)
	}
	if len(detail.Manifests) != 1 || detail.Manifests[0].Role != "owner" {
		t.Fatalf("unexpected character manifests: %+v", detail.Manifests)
	}
	assertPostgresCharacterInsights(t, detail)
	if _, err := db.characterDetail(t.Context(), "fixture", "999999"); !errors.Is(err, errNotFound) {
		t.Fatalf("expected errNotFound, got %v", err)
	}
}

func assertPostgresCharacterInsights(t *testing.T, detail *characterDetail) {
	t.Helper()
	if detail.Combat.KillCount != 3 || detail.Combat.ShipKillCount != 2 || detail.Combat.StructureKillCount != 1 {
		t.Fatalf("unexpected character combat stats: %+v", detail.Combat)
	}
	if detail.Infrastructure.AssemblyCount != 1 || detail.Infrastructure.OnlineMaxOutputMw != 50 || detail.Infrastructure.TotalFuelCapacity != 1000 {
		t.Fatalf("unexpected character infrastructure: %+v", detail.Infrastructure)
	}
	assertPostgresCharacterSlices(t, detail)
}

func assertPostgresCharacterSlices(t *testing.T, detail *characterDetail) {
	t.Helper()
	if len(detail.ModuleMix) != 1 || detail.ModuleMix[0].TypeID != 95325 || len(detail.TopSystems) == 0 || len(detail.Rivals) == 0 {
		t.Fatalf("unexpected character insight slices: mix=%+v sys=%+v rivals=%+v", detail.ModuleMix, detail.TopSystems, detail.Rivals)
	}
	assertPostgresCharacterRelationsAndFlow(t, detail)
}

func assertPostgresCharacterRelationsAndFlow(t *testing.T, detail *characterDetail) {
	t.Helper()
	assertTimingShape(t, "character combat", detail.CombatHours, detail.CombatDays, detail.CombatHeatmap)
	if len(detail.ExternalManifestTribes) != 1 || detail.ExternalManifestTribes[0].TribeID != "2" {
		t.Fatalf("unexpected external manifest tribes: %+v", detail.ExternalManifestTribes)
	}
	if detail.EveFlow == nil || detail.EveFlow.TxCount != 1 || detail.EveFlow.NetDelta != "400000" {
		t.Fatalf("unexpected character EVE flow: %+v", detail.EveFlow)
	}
	assertPostgresCharacterAltsAndPeers(t, detail)
	assertTimingShape(t, "character ops", detail.OpsTiming.Hours, detail.OpsTiming.Days, detail.OpsTiming.Heatmap)
	assertTimingShape(t, "character economy", detail.EconomyTiming.Hours, detail.EconomyTiming.Days, detail.EconomyTiming.Heatmap)
	if sumSlice(detail.OpsTiming.Days) < 2 {
		t.Fatalf("expected non-zero character ops timing: %+v", detail.OpsTiming.Days)
	}
}

func assertPostgresCharacterAltsAndPeers(t *testing.T, detail *characterDetail) {
	t.Helper()
	if len(detail.WalletAlts) != 1 || detail.WalletAlts[0].ID != "13" {
		t.Fatalf("unexpected wallet alts: %+v", detail.WalletAlts)
	}
	if len(detail.WalletAliases) != 1 || detail.WalletAliases[0] != "pilot.sui" {
		t.Fatalf("unexpected wallet aliases: %+v", detail.WalletAliases)
	}
	if len(detail.EveCounterparties) != 1 || detail.EveCounterparties[0].Address != "0x2222" {
		t.Fatalf("unexpected character EVE counterparties: %+v", detail.EveCounterparties)
	}
}

func sumSlice(values []int64) int64 {
	var total int64
	for _, v := range values {
		total += v
	}
	return total
}

func assertPostgresTribes(t *testing.T, db *postgresStore) {
	rows, total, err := db.tribes(t.Context(), "fixture", pageQuery{limit: 10, sortBy: "memberCount", sortDir: "desc"})
	if err != nil || total != 2 || len(rows) != 2 {
		t.Fatalf("unexpected tribes page: %+v, total=%d, %v", rows, total, err)
	}
	detail, err := db.tribeDetail(t.Context(), "fixture", "1")
	if err != nil || detail.MemberCount != 2 || detail.AssemblyCount != 1 || detail.KillCount != 3 || detail.ManifestCount != 1 {
		t.Fatalf("unexpected tribe detail: %+v, %v", detail, err)
	}
	assertPostgresTribeInsights(t, detail)
	if _, err := db.tribeDetail(t.Context(), "fixture", "3"); !errors.Is(err, errNotFound) {
		t.Fatalf("cross-tenant tribe leak: %v", err)
	}
}

func assertPostgresTribeInsights(t *testing.T, detail *tribeDetail) {
	t.Helper()
	if detail.Combat.KillCount != 3 || detail.Infrastructure.OnlineMaxOutputMw != 50 || detail.Roster.ActiveCombatantCount != 1 {
		t.Fatalf("unexpected tribe insights: combat=%+v infra=%+v roster=%+v", detail.Combat, detail.Infrastructure, detail.Roster)
	}
	if len(detail.ModuleMix) != 1 || len(detail.TopSystems) == 0 || len(detail.RivalTribes) != 1 || len(detail.ManifestAllies) != 1 {
		t.Fatalf("unexpected tribe insight slices: mix=%+v sys=%+v rivals=%+v allies=%+v", detail.ModuleMix, detail.TopSystems, detail.RivalTribes, detail.ManifestAllies)
	}
	assertPostgresTribeFlowAndTiming(t, detail)
}

func assertPostgresTribeFlowAndTiming(t *testing.T, detail *tribeDetail) {
	t.Helper()
	if detail.EveFlow == nil || detail.EveFlow.TxCount != 1 {
		t.Fatalf("unexpected tribe EVE flow: %+v", detail.EveFlow)
	}
	if len(detail.LowFuelAssemblies) != 1 || len(detail.RecentFuelSiphons) != 1 || len(detail.EveCounterparties) != 1 {
		t.Fatalf("unexpected tribe alerts/counterparties: low=%+v siphons=%+v peers=%+v", detail.LowFuelAssemblies, detail.RecentFuelSiphons, detail.EveCounterparties)
	}
	assertTimingShape(t, "tribe", detail.CombatHours, detail.CombatDays, detail.CombatHeatmap)
	assertTimingShape(t, "tribe ops", detail.OpsTiming.Hours, detail.OpsTiming.Days, detail.OpsTiming.Heatmap)
	assertTimingShape(t, "tribe economy", detail.EconomyTiming.Hours, detail.EconomyTiming.Days, detail.EconomyTiming.Heatmap)
}

func assertTimingShape(t *testing.T, label string, hours, days []int64, grid [][]int64) {
	t.Helper()
	if len(hours) != 24 || len(days) != 7 || !validHeatmap(grid) {
		t.Fatalf("unexpected %s combat timing: h=%d d=%d grid=%d", label, len(hours), len(days), len(grid))
	}
}

func assertPostgresOverview(t *testing.T, db *postgresStore) {
	from := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2030, 1, 3, 0, 0, 0, 0, time.UTC)
	ov, err := db.overview(t.Context(), "fixture", overviewWindow{label: "7d", days: 7, from: from, to: to})
	if err != nil {
		t.Fatalf("unexpected overview error: %v", err)
	}
	assertPostgresOverviewStats(t, ov)
	assertPostgresOverviewLists(t, ov)
}

func assertPostgresOverviewStats(t *testing.T, ov *chainOverview) {
	t.Helper()
	if ov.KPIs.TotalKills != 3 || ov.KPIs.ShipKills != 2 || ov.KPIs.StructureKills != 1 || ov.KPIs.Infrastructure.OnlineMaxOutputMw != 50 {
		t.Fatalf("unexpected overview KPIs: %+v", ov.KPIs)
	}
	if ov.KPIs.Infrastructure.OpenAssemblyCount != 0 || ov.KPIs.Infrastructure.RestrictedAssemblyCount != 1 {
		t.Fatalf("unexpected overview policy posture: %+v", ov.KPIs.Infrastructure)
	}
	if len(ov.LowFuelAssemblies) != 1 {
		t.Fatalf("expected 1 low-fuel assembly in overview: %+v", ov.LowFuelAssemblies)
	}
	if ov.Freshness == nil || ov.Freshness.PipelineCount != 1 {
		t.Fatalf("unexpected overview freshness: %+v", ov.Freshness)
	}
}

func assertPostgresOverviewLists(t *testing.T, ov *chainOverview) {
	t.Helper()
	if len(ov.TopKillers) == 0 || len(ov.TopPowerTribes) == 0 {
		t.Fatalf("unexpected overview leaderboards: %+v", ov)
	}
	if len(ov.RecentStructureKills) != 1 || ov.RecentStructureKills[0].LossType != "STRUCTURE" {
		t.Fatalf("unexpected recent structure kills: %+v", ov.RecentStructureKills)
	}
	assertPostgresOverviewTiming(t, ov)
}

func assertPostgresOverviewTiming(t *testing.T, ov *chainOverview) {
	t.Helper()
	assertTimingShape(t, "overview", ov.CombatHours, ov.CombatDays, ov.CombatHeatmap)
	// 2030-01-01 is a Tuesday (ISODOW 2 -> index 1), 2030-01-02 is a Wednesday (ISODOW 3 -> index 2).
	if ov.CombatHours[0] == 0 || ov.CombatDays[1] != 2 || ov.CombatDays[2] != 1 {
		t.Fatalf("unexpected overview combat buckets: hours[0]=%d days=%+v", ov.CombatHours[0], ov.CombatDays)
	}
	if ov.CombatHeatmap[1][1] != 2 || ov.CombatHeatmap[2][0] != 1 {
		t.Fatalf("unexpected overview combat heatmap: %+v", ov.CombatHeatmap)
	}
	assertTimingShape(t, "overview ops", ov.OpsTiming.Hours, ov.OpsTiming.Days, ov.OpsTiming.Heatmap)
	assertTimingShape(t, "overview economy", ov.EconomyTiming.Hours, ov.EconomyTiming.Days, ov.EconomyTiming.Heatmap)
	if sumSlice(ov.OpsTiming.Days) < 3 {
		t.Fatalf("expected non-zero overview ops timing: %+v", ov.OpsTiming.Days)
	}
}

func assertPostgresSearch(t *testing.T, db *postgresStore) {
	res, err := db.search(t.Context(), "fixture", "Pilot")
	if err != nil || len(res.Characters) == 0 || res.Characters[0].ID != "10" {
		t.Fatalf("unexpected search characters: %+v, %v", res, err)
	}
	asmRes, err := db.search(t.Context(), "fixture", "Not a")
	if err != nil || len(asmRes.Assemblies) != 1 || asmRes.Assemblies[0].ID != "12" {
		t.Fatalf("unexpected search assemblies: %+v, %v", asmRes, err)
	}
}

func assertPostgresAssemblies(t *testing.T, db *postgresStore) {
	rows, total, err := db.assemblies(t.Context(), "fixture", pageQuery{limit: 10})
	if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != "12" {
		t.Fatalf("unexpected assemblies: %+v, total=%d, %v", rows, total, err)
	}
	if rows[0].OwnerID == nil || *rows[0].OwnerID != "10" || rows[0].Online == nil || !*rows[0].Online {
		t.Fatalf("unexpected assembly owner/power: %+v", rows[0])
	}
	assertAssemblySummaryRow(t, rows[0])
}

func assertAssemblySummaryRow(t *testing.T, row assembly) {
	t.Helper()
	if row.SectionCount != 1 || row.ModuleCount != 1 || row.GeneratorCount != 1 || row.FuelBayCount != 1 || row.InventoryCount != 1 || row.MaxOutputMw != 50 {
		t.Fatalf("unexpected assembly summary: %+v", row)
	}
}

func assertPostgresAssemblyDetail(t *testing.T, db *postgresStore) {
	assertActiveAssemblyPG(t, db)
	assertDestroyedAssemblyPG(t, db)
	if _, err := db.assemblyDetail(t.Context(), "fixture", "999999"); !errors.Is(err, errNotFound) {
		t.Fatalf("expected errNotFound, got %v", err)
	}
}

func assertActiveAssemblyPG(t *testing.T, db *postgresStore) {
	t.Helper()
	active, err := db.assemblyDetail(t.Context(), "fixture", "12")
	if err != nil || active.Status != "active" || active.Summary.ModuleCount != 1 || active.Summary.TotalMaxOutputMw != 50 {
		t.Fatalf("unexpected active assembly detail: %+v, %v", active, err)
	}
	assertActiveAssemblyRelations(t, active)
}

func assertActiveAssemblyRelations(t *testing.T, active *assemblyDetail) {
	t.Helper()
	if len(active.Inventories) != 1 || len(active.Inventories[0].Balances) != 1 {
		t.Fatalf("unexpected active inventories: %+v", active.Inventories)
	}
	if active.Manifest == nil || active.Manifest.ID != "0x11aa" {
		t.Fatalf("unexpected active assembly manifest link: %+v", active.Manifest)
	}
	if active.PolicyOpen == nil || *active.PolicyOpen || len(active.PolicyRules) != 1 || len(active.RecentEvents) == 0 {
		t.Fatalf("unexpected assembly policy/events: open=%v rules=%+v events=%+v", active.PolicyOpen, active.PolicyRules, active.RecentEvents)
	}
}

func assertDestroyedAssemblyPG(t *testing.T, db *postgresStore) {
	t.Helper()
	destroyed, err := db.assemblyDetail(t.Context(), "fixture", "99")
	if err != nil || destroyed.Status != "destroyed" || destroyed.Killmail == nil || destroyed.Killmail.ID != "end" {
		t.Fatalf("unexpected destroyed assembly detail: %+v, %v", destroyed, err)
	}
	assertName(t, destroyed.Name, "Lost Hull")
}

func assertPostgresManifests(t *testing.T, db *postgresStore) {
	rows, total, err := db.manifests(t.Context(), "fixture", pageQuery{limit: 10})
	if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != "0x11aa" {
		t.Fatalf("unexpected manifests: %+v, total=%d, %v", rows, total, err)
	}
	if rows[0].OwnerID == nil || *rows[0].OwnerID != "10" || rows[0].MemberCount != 1 || rows[0].AssemblyCount != 1 {
		t.Fatalf("unexpected manifest enrichment: %+v", rows[0])
	}
	assertActiveManifestPG(t, db)
	assertDeletedManifestPG(t, db)
	if _, err := db.manifestDetail(t.Context(), "fixture", "0x33cc"); !errors.Is(err, errNotFound) {
		t.Fatalf("cross-tenant manifest leak: %v", err)
	}
}

func assertActiveManifestPG(t *testing.T, db *postgresStore) {
	t.Helper()
	active, err := db.manifestDetail(t.Context(), "fixture", "0x11aa")
	if err != nil || active.Status != "active" || active.MemberCount != 1 || active.AssemblyCount != 1 {
		t.Fatalf("unexpected active manifest detail: %+v, %v", active, err)
	}
	if len(active.History) < 2 {
		t.Fatalf("unexpected active manifest history: %+v", active.History)
	}
}

func assertDeletedManifestPG(t *testing.T, db *postgresStore) {
	t.Helper()
	deleted, err := db.manifestDetail(t.Context(), "fixture", "0x22bb")
	if err != nil || deleted.Status != "deleted" || deleted.DeletedAt == nil {
		t.Fatalf("unexpected deleted manifest detail: %+v, %v", deleted, err)
	}
	assertName(t, deleted.Name, "Old List")
}

func assertPostgresKills(t *testing.T, db *postgresStore) {
	rows, total, err := db.kills(t.Context(), "fixture", pageQuery{limit: 2})
	if err != nil || total != 4 || len(rows) != 3 || rows[0].ID != "end" || rows[1].ID != "z" || rows[2].ID != "y" {
		t.Fatalf("unexpected kill page: %+v, total=%d, %v", rows, total, err)
	}
	assertKillEnrichment(t, rows[1])
	assertNextKillPage(t, db, rows[1])
}

func assertKillEnrichment(t *testing.T, row kill) {
	t.Helper()
	if row.KillerName == nil || *row.KillerName != "Fixture Pilot" || row.VictimName != nil {
		t.Fatal("kill names are not tenant-scoped and optional")
	}
	if row.ID == "end" && (row.Assembly == nil || row.Assembly.ID != "99" || row.Assembly.Name == nil || *row.Assembly.Name != "Lost Hull") {
		t.Fatalf("expected inferred assembly link on kill end: %+v", row.Assembly)
	}
}

func assertNextKillPage(t *testing.T, db *postgresStore, row kill) {
	t.Helper()
	next, _, err := db.kills(t.Context(), "fixture", pageQuery{limit: 1, after: cursor{ID: row.ID, At: row.OccurredAt.UnixMicro()}})
	if err != nil || len(next) != 2 || next[0].ID != "y" || next[1].ID != "a" {
		t.Fatalf("unexpected next kill page: %+v, %v", next, err)
	}
}

func assertPostgresFilters(t *testing.T, db *postgresStore) {
	t.Helper()
	pilots, total, err := db.characters(t.Context(), "fixture", pageQuery{limit: 1, filter: "PILOT"})
	if err != nil || total != 1 || len(pilots) != 1 || pilots[0].ID != "10" {
		t.Fatalf("unexpected filtered characters: %+v, total=%d, %v", pilots, total, err)
	}
	kills, total, err := db.kills(t.Context(), "fixture", pageQuery{limit: 1, filter: "300002", killer: "Fixture"})
	if err != nil || total != 2 || len(kills) != 2 || kills[0].ID != "z" || kills[1].ID != "y" {
		t.Fatalf("unexpected filtered kills: %+v, total=%d, %v", kills, total, err)
	}
	assertPostgresKillLossTypeFilter(t, db)
}

func assertPostgresKillLossTypeFilter(t *testing.T, db *postgresStore) {
	t.Helper()
	structs, stTotal, err := db.kills(t.Context(), "fixture", pageQuery{limit: 5, lossType: "STRUCTURE"})
	if err != nil || stTotal != 1 || len(structs) != 1 || structs[0].ID != "y" {
		t.Fatalf("unexpected lossType filtered kills: %+v, total=%d, %v", structs, stTotal, err)
	}
	if structs[0].KillerTribeID == nil || *structs[0].KillerTribeID != "1" {
		t.Fatalf("expected killer tribe id on kill row: %+v", structs[0])
	}
}

func assertPostgresWatchlists(t *testing.T, db *postgresStore) {
	res, err := db.watchlistSummary(t.Context(), "fixture", []string{"10", "11", "999"})
	if err != nil {
		t.Fatalf("watchlistSummary failed: %v", err)
	}
	if len(res.Items) != 2 || res.Items[0].ID != "10" || res.Items[1].ID != "11" {
		t.Fatalf("unexpected watchlist items: %+v", res.Items)
	}
	assertPostgresWatchlistChar10(t, res.Items[0])
	if res.Items[1].LastLoss == nil || res.Items[1].LastLoss.KillID != "3" {
		t.Fatalf("expected last loss kill 3 for char 11: %+v", res.Items[1])
	}
}

func assertPostgresWatchlistChar10(t *testing.T, p10 watchlistCharacterSummary) {
	t.Helper()
	if p10.WalletAltCount != 1 {
		t.Fatalf("expected 1 wallet alt for char 10, got %d", p10.WalletAltCount)
	}
	if p10.OnlineAssemblyCount != 1 || p10.LastKill == nil || p10.LastKill.KillID != "3" {
		t.Fatalf("unexpected assembly/kill summary for char 10: %+v", p10)
	}
	if p10.OnlineAssemblies[0].ShieldState != shieldStateUnfitted {
		t.Fatalf("expected unfitted shield state on fixture assembly, got %+v", p10.OnlineAssemblies[0])
	}
}

func assertPostgresSystems(t *testing.T, db *postgresStore) {
	from := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	rows, err := db.killsBySystem(t.Context(), "fixture", timeWindow{from, from.AddDate(0, 0, 1)})
	if err != nil || len(rows) != 1 || rows[0] != (systemCount{SolarSystemID: "300002", KillCount: 2}) {
		t.Fatalf("unexpected distinct, windowed counts: %+v, %v", rows, err)
	}
}

const pgFixture = `
BEGIN;
CREATE SCHEMA indexer;
CREATE TABLE indexer.entities (id varchar(66) PRIMARY KEY, tenant text NOT NULL, item_id varchar(20) NOT NULL, access_cap_id varchar(66));
CREATE TABLE indexer.character_identities (entity_id varchar(66) UNIQUE NOT NULL, tribe_id varchar(20) NOT NULL, owner_address varchar(66) NOT NULL DEFAULT '');
CREATE TABLE indexer.entity_metadata (entity_id varchar(66) UNIQUE NOT NULL, name text NOT NULL, description text NOT NULL DEFAULT '', url text NOT NULL DEFAULT '');
CREATE TABLE indexer.access_caps (id varchar(66) PRIMARY KEY, entity_id varchar(66) NOT NULL DEFAULT '', owner_address varchar(66) NOT NULL);
CREATE TABLE indexer.entity_dockings (entity_id varchar(66) NOT NULL, docked_entity_id varchar(66) NOT NULL, PRIMARY KEY (entity_id, docked_entity_id));
CREATE TABLE indexer.power_grids (id varchar(66) PRIMARY KEY, entity_id varchar(66) UNIQUE NOT NULL, on_at_last_settled boolean NOT NULL, last_settled_ms bigint NOT NULL);
CREATE TABLE indexer.creation_layouts (entity_id varchar(66) UNIQUE NOT NULL, section_ids numeric[] NOT NULL DEFAULT '{}', sections_table_id varchar(66) NOT NULL, module_to_section_table_id varchar(66) NOT NULL);
CREATE TABLE indexer.creation_layout_sections (table_id varchar(66) NOT NULL, section_id numeric NOT NULL, module_ids numeric[] NOT NULL DEFAULT '{}', PRIMARY KEY (table_id, section_id));
CREATE TABLE indexer.creation_layout_modules (table_id varchar(66) NOT NULL, module_id numeric NOT NULL, section_id numeric NOT NULL, PRIMARY KEY (table_id, module_id));
CREATE TABLE indexer.generic_modules (id varchar(66) PRIMARY KEY, entity_id varchar(66) NOT NULL, component_id numeric NOT NULL, name text, type_id bigint NOT NULL);
CREATE TABLE indexer.power_grid_modules (grid_id varchar(66) NOT NULL, module_id numeric NOT NULL, power_req bigint NOT NULL, draw_kind text NOT NULL, priority bigint NOT NULL, line_loss bigint NOT NULL, desired_online boolean NOT NULL, active_draw_at_last_settled bigint NOT NULL, PRIMARY KEY (grid_id, module_id));
CREATE TABLE indexer.generators (id varchar(66) PRIMARY KEY, entity_id varchar(66) NOT NULL, component_id numeric NOT NULL, name text);
CREATE TABLE indexer.power_grid_generators (grid_id varchar(66) NOT NULL, entity_id varchar(66) NOT NULL, generator_id numeric NOT NULL, fuel_type bigint NOT NULL, selectable_fuel_types bigint[] NOT NULL DEFAULT '{}', max_output_mw bigint NOT NULL, impulse_limit bigint NOT NULL, volatility_limit bigint NOT NULL, online boolean NOT NULL, PRIMARY KEY (grid_id, generator_id));
CREATE TABLE indexer.fuel_bays (id varchar(66) PRIMARY KEY, entity_id varchar(66) NOT NULL, component_id numeric NOT NULL, name text);
CREATE TABLE indexer.power_grid_fuel_bays (grid_id varchar(66) NOT NULL, entity_id varchar(66) NOT NULL, fuel_bay_id numeric NOT NULL, capacity bigint NOT NULL, containment_rating bigint NOT NULL, online boolean NOT NULL, fuel_type bigint, fuel_quantity bigint NOT NULL, fuel_unit_volume bigint NOT NULL, fuel_impulse bigint NOT NULL, fuel_volatility bigint NOT NULL, fuel_containment_burden bigint NOT NULL, fuel_thermal_inefficiency bigint NOT NULL, PRIMARY KEY (grid_id, fuel_bay_id));
CREATE TABLE indexer.power_grid_stashed_fuels (grid_id varchar(66) NOT NULL, fuel_bay_id numeric NOT NULL, fuel_type bigint, quantity bigint NOT NULL, unit_volume bigint NOT NULL);
CREATE TABLE indexer.inventories (id varchar(66) PRIMARY KEY, entity_id varchar(66) NOT NULL, component_id numeric NOT NULL, name text, type_id bigint NOT NULL, capacity bigint NOT NULL, used bigint NOT NULL, balances_table_id varchar(66) NOT NULL);
CREATE TABLE indexer.inventory_balances (table_id varchar(66) NOT NULL, tenant text NOT NULL, type_id bigint NOT NULL, variant_id numeric NOT NULL, quantity bigint NOT NULL, unit_volume bigint NOT NULL, decimals smallint NOT NULL);
CREATE TABLE indexer.events_entity_created (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL);
CREATE TABLE indexer.events_entity_deleted (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, item_id varchar(20) NOT NULL, tenant text NOT NULL);
CREATE TABLE indexer.events_entity_docked (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, target_id varchar(66) NOT NULL, chaser_id varchar(66) NOT NULL);
CREATE TABLE indexer.events_entity_undocked (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, target_id varchar(66) NOT NULL, chaser_id varchar(66) NOT NULL);
CREATE TABLE indexer.events_power_toggled (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, is_on boolean NOT NULL);
CREATE TABLE indexer.events_module_desired_state_changed (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, module_id numeric NOT NULL, online boolean NOT NULL);
CREATE TABLE indexer.address_aliases (address varchar(66) NOT NULL, alias varchar(128) NOT NULL, PRIMARY KEY (address, alias));
CREATE TABLE indexer.events_fuel_siphoned (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, tenant text NOT NULL DEFAULT 'fixture', entity_id varchar(66) NOT NULL, fuel_bay_id numeric NOT NULL DEFAULT 30, fuel_type bigint NOT NULL DEFAULT 98667, quantity bigint NOT NULL DEFAULT 50, unit_volume bigint NOT NULL DEFAULT 1);
CREATE TABLE indexer.events_access_open_changed (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, open boolean NOT NULL);
CREATE TABLE indexer.events_access_status_changed (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, status text NOT NULL);
CREATE TABLE indexer.events_access_rule_changed (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, permission text NOT NULL, action text, is_set boolean NOT NULL);
CREATE TABLE indexer.events_fuel_added (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, fuel_bay_id numeric NOT NULL DEFAULT 30, amount bigint NOT NULL DEFAULT 100);
CREATE TABLE indexer.events_fuel_withdrawn (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, quantity bigint NOT NULL DEFAULT 10);
CREATE TABLE indexer.events_item_deposited (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, quantity bigint NOT NULL DEFAULT 1);
CREATE TABLE indexer.events_item_withdrawn (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, quantity bigint NOT NULL DEFAULT 1);
CREATE TABLE indexer.events_items_deposited (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, quantity bigint NOT NULL DEFAULT 1);
CREATE TABLE indexer.events_items_withdrawn (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, quantity bigint NOT NULL DEFAULT 1);
CREATE TABLE indexer.events_character_created (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, character_id varchar(66) NOT NULL, item_id varchar(20) NOT NULL, tenant text NOT NULL, tribe_id varchar(20) NOT NULL, owner_address varchar(66) NOT NULL DEFAULT '');
CREATE TABLE indexer.events_character_updated (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, character_id varchar(66) NOT NULL, tenant text NOT NULL DEFAULT '', tribe_id varchar(20) NOT NULL);
CREATE TABLE indexer.events_metadata_changed (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, name text NOT NULL, description text NOT NULL DEFAULT '', url text NOT NULL DEFAULT '');
CREATE TABLE indexer.events_layout_section_added (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, section_id numeric NOT NULL, module_ids numeric[] NOT NULL DEFAULT '{}');
CREATE TABLE indexer.events_layout_section_removed (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, section_id numeric NOT NULL);
CREATE TABLE indexer.events_generator_connected (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, generator_id numeric NOT NULL, fuel_type bigint NOT NULL, selectable_fuel_types bigint[] NOT NULL DEFAULT '{}', max_output_mw bigint NOT NULL, impulse_limit bigint NOT NULL, volatility_limit bigint NOT NULL);
CREATE TABLE indexer.events_generator_disconnected (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, generator_id numeric NOT NULL);
CREATE TABLE indexer.events_fuel_bay_attached (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, fuel_bay_id numeric NOT NULL, capacity bigint NOT NULL, containment_rating bigint NOT NULL);
CREATE TABLE indexer.events_fuel_bay_detached (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, fuel_bay_id numeric NOT NULL);
CREATE TABLE indexer.events_fuel_load_destroyed (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, fuel_bay_id numeric NOT NULL, fuel_type bigint, quantity bigint NOT NULL, impulse bigint NOT NULL, containment_burden bigint NOT NULL, volatility bigint NOT NULL, thermal_inefficiency bigint NOT NULL, unit_volume bigint NOT NULL);
CREATE TABLE indexer.events_inventory_installed (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, component_id numeric NOT NULL, inventory_type_id bigint NOT NULL, name text, capacity bigint NOT NULL);
CREATE TABLE indexer.events_inventory_uninstalled (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, component_id numeric NOT NULL);
CREATE TABLE indexer.events_items_destroyed (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, component_id numeric NOT NULL, type_id bigint NOT NULL, variant_id numeric NOT NULL, quantity bigint NOT NULL, volume bigint NOT NULL);
CREATE TABLE indexer.manifests (id varchar(66) PRIMARY KEY, version bigint NOT NULL, cap_id varchar(66) NOT NULL, name text NOT NULL, characters_table_id varchar(66) NOT NULL, roster_version bigint NOT NULL);
CREATE TABLE indexer.manifest_caps (id varchar(66) PRIMARY KEY, manifest_id varchar(66) NOT NULL, owner_address varchar(66) NOT NULL, owner_kind text NOT NULL);
CREATE TABLE indexer.manifest_characters (table_id varchar(66) NOT NULL, manifest_id varchar(66) NOT NULL, character_id varchar(66) NOT NULL, PRIMARY KEY (table_id, character_id));
CREATE TABLE indexer.entity_policies (id varchar(66) PRIMARY KEY, entity_id varchar(66) UNIQUE NOT NULL, open boolean NOT NULL DEFAULT false, status text NOT NULL DEFAULT 'active', manifest_id varchar(66));
CREATE TABLE indexer.entity_policy_rules (policy_id varchar(66) NOT NULL, entity_id varchar(66) NOT NULL, permission text NOT NULL, action text NOT NULL, requirement_index int4 NOT NULL, type_name text NOT NULL, module_name text NOT NULL, struct_name text NOT NULL);
CREATE TABLE indexer.events_access_manifest_attached (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, manifest_id varchar(66) NOT NULL);
CREATE TABLE indexer.events_access_manifest_detached (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL);
CREATE TABLE indexer.events_manifest_created (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, manifest_id varchar(66) NOT NULL, cap_id varchar(66) NOT NULL, name text NOT NULL);
CREATE TABLE indexer.events_manifest_deleted (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, manifest_id varchar(66) NOT NULL);
CREATE TABLE indexer.events_manifest_renamed (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, manifest_id varchar(66) NOT NULL, name text NOT NULL);
CREATE TABLE indexer.events_manifest_characters_added (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, manifest_id varchar(66) NOT NULL, characters text[] NOT NULL);
CREATE TABLE indexer.events_manifest_characters_removed (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, manifest_id varchar(66) NOT NULL, characters text[] NOT NULL, roster_version bigint NOT NULL);
CREATE TABLE indexer.eve_currency (id varchar(66) PRIMARY KEY, decimals smallint NOT NULL, symbol text NOT NULL, checkpoint_updated bigint NOT NULL);
CREATE TABLE indexer.eve_coins (id varchar(66) PRIMARY KEY, balance numeric NOT NULL, owner_address varchar(66) NOT NULL);
CREATE TABLE indexer.eve_coin_flows (flow_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, tx_digest varchar(66) NOT NULL, sender varchar(66) NOT NULL, owner_address varchar(66) NOT NULL, owner_kind text NOT NULL, amount_in numeric NOT NULL, amount_out numeric NOT NULL, net_delta numeric NOT NULL, checkpoint bigint NOT NULL, PRIMARY KEY (flow_id, occurred_at));
CREATE TABLE indexer.watermarks (pipeline text PRIMARY KEY, epoch_hi_inclusive bigint NOT NULL, checkpoint_hi_inclusive bigint NOT NULL, tx_hi bigint NOT NULL, timestamp_ms_hi_inclusive bigint NOT NULL, reader_lo bigint NOT NULL, pruner_timestamp timestamp NOT NULL, pruner_hi bigint NOT NULL);
CREATE TABLE indexer.killmails (
    id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, kill_id varchar(20) NOT NULL,
    tenant text NOT NULL, solar_system_id varchar(20) NOT NULL, loss_type text NOT NULL,
    killer_id varchar(20) NOT NULL, victim_id varchar(20) NOT NULL, PRIMARY KEY (id, occurred_at)
);
INSERT INTO indexer.access_caps VALUES ('cap-d','d','a'), ('cap-del','0xdead','b');
INSERT INTO indexer.entities VALUES ('a','fixture','10',NULL), ('b','fixture','11',NULL), ('c','other','10',NULL), ('d','fixture','12','cap-d'), ('e','fixture','13',NULL);
INSERT INTO indexer.character_identities VALUES ('a','1','0x1111'), ('b','2','0x2222'), ('c','3','0x3333'), ('e','1','0x1111');
INSERT INTO indexer.address_aliases VALUES ('0x1111','pilot.sui');
INSERT INTO indexer.entity_metadata VALUES ('a','Fixture Pilot','',''), ('c','Other Tenant Pilot','',''), ('d','Not a character','Desc','https://example.invalid'), ('e','Fixture Alt','','');
INSERT INTO indexer.entity_policies VALUES ('pol-d','d',false,'active','0x11aa');
INSERT INTO indexer.entity_policy_rules VALUES ('pol-d','d','dock','enter',0,'ManifestRule','access','ManifestRule');
INSERT INTO indexer.power_grids VALUES ('grid-d', 'd', true, 1893456000000);
INSERT INTO indexer.creation_layouts VALUES ('d', '{1}', 'sec-tbl', 'mod-tbl');
INSERT INTO indexer.creation_layout_sections VALUES ('sec-tbl', 1, '{10,20,30,40}');
INSERT INTO indexer.creation_layout_modules VALUES ('mod-tbl', 10, 1), ('mod-tbl', 20, 1), ('mod-tbl', 30, 1), ('mod-tbl', 40, 1);
INSERT INTO indexer.generic_modules VALUES ('gm-1', 'd', 10, NULL, 95325);
INSERT INTO indexer.power_grid_modules VALUES ('grid-d', 10, 12, 'FIRM', 1, 0, true, 12);
INSERT INTO indexer.generators VALUES ('gen-1', 'd', 20, NULL);
INSERT INTO indexer.power_grid_generators VALUES ('grid-d', 'd', 20, 98667, '{98667}', 50, 100, 10, true);
INSERT INTO indexer.fuel_bays VALUES ('fb-1', 'd', 30, NULL);
INSERT INTO indexer.power_grid_fuel_bays VALUES ('grid-d', 'd', 30, 1000, 50, true, 98667, 100000000000, 1, 5, 1, 1, 1);
INSERT INTO indexer.inventories VALUES ('inv-1', 'd', 40, 'Cargo', 98662, 500, 10, 'bal-tbl');
INSERT INTO indexer.inventory_balances VALUES ('bal-tbl', 'fixture', 96711, 1, 10, 1, 0);
INSERT INTO indexer.events_entity_created VALUES ('ev-c1', '2030-01-01T00:00:00Z', 'd');
INSERT INTO indexer.events_entity_deleted VALUES ('ev-d1', '2030-01-02T00:00:02Z', '0xdead', '99', 'fixture');
INSERT INTO indexer.events_entity_docked VALUES ('ev-dk1', now() - INTERVAL '2 days', 'd', 'b');
INSERT INTO indexer.events_power_toggled VALUES ('ev-pt1', '2030-01-01T05:00:00Z', 'd', true);
INSERT INTO indexer.events_fuel_added VALUES ('ev-fa1', now() - INTERVAL '1 day', 'd', 30, 100);
INSERT INTO indexer.events_fuel_siphoned VALUES ('ev-fs1', now() - INTERVAL '2 days', 'fixture', 'd', 30, 98667, 50, 1);
INSERT INTO indexer.events_item_deposited VALUES ('ev-id1', '2030-01-01T08:00:00Z', 'd', 1);
INSERT INTO indexer.events_metadata_changed VALUES ('ev-m1', '2030-01-01T23:55:00Z', '0xdead', 'Lost Hull', '', '');
INSERT INTO indexer.events_layout_section_added VALUES ('ev-ls1', '2030-01-01T23:55:00Z', '0xdead', 1, '{1,2}');
INSERT INTO indexer.events_generator_connected VALUES ('ev-gc1', '2030-01-01T23:55:00Z', '0xdead', 1, 98667, '{98667}', 40, 100, 10);
INSERT INTO indexer.events_fuel_bay_attached VALUES ('ev-fb1', '2030-01-01T23:55:00Z', '0xdead', 2, 500, 20);
INSERT INTO indexer.events_fuel_load_destroyed VALUES ('ev-fl1', '2030-01-02T00:00:02Z', '0xdead', 2, 98667, 100, 5, 1, 1, 1, 1);
INSERT INTO indexer.manifests VALUES ('0x11aa', 1, '0xca01', 'Docking List', '0x1ab1', 2), ('0x33cc', 1, '0xca03', 'Other List', '0x1ab3', 1);
INSERT INTO indexer.manifest_caps VALUES ('0xca01', '0x11aa', '0x1111', 'address'), ('0xca03', '0x33cc', '0x3333', 'address'), ('0xca02', '0x22bb', '0x1111', 'address');
INSERT INTO indexer.manifest_characters VALUES ('0x1ab1', '0x11aa', 'b');
INSERT INTO indexer.events_manifest_created VALUES ('ev-mc1', '2030-01-01T00:00:00Z', '0x11aa', '0xca01', 'Docking List'), ('ev-mc2', '2030-01-01T00:00:00Z', '0x22bb', '0xca02', 'Draft List');
INSERT INTO indexer.events_manifest_characters_added VALUES ('ev-ma-c1', '2030-01-01T00:30:00Z', '0x11aa', '{b}');
INSERT INTO indexer.events_manifest_characters_removed VALUES ('ev-mr-c1', '2030-01-01T00:45:00Z', '0x11aa', '{e}', 2);
INSERT INTO indexer.events_manifest_renamed VALUES ('ev-mr1', '2030-01-01T01:00:00Z', '0x22bb', 'Old List');
INSERT INTO indexer.events_manifest_deleted VALUES ('ev-md1', '2030-01-02T00:00:00Z', '0x22bb');
INSERT INTO indexer.events_access_manifest_attached VALUES ('ev-ma1', '2030-01-01T02:00:00Z', 'd', '0x11aa');
INSERT INTO indexer.eve_currency VALUES ('curr-1', 6, 'EVE', 100);
INSERT INTO indexer.eve_coins VALUES ('coin-1', 1000000, '0x1111'), ('coin-2', 1500000, '0x1111');
INSERT INTO indexer.eve_coin_flows VALUES ('flow-1', now() - INTERVAL '1 day', 'tx-1', '0x2222', '0x1111', 'address', 500000, 100000, 400000, 100);
INSERT INTO indexer.watermarks VALUES ('killmails', 1, 12345, 99, 1893456000000, 1, '2030-01-01T00:00:00', 1);
INSERT INTO indexer.killmails VALUES
    ('a', '2030-01-01T00:00:00Z', '1', 'fixture', '300001', 'SHIP', '10', '11'),
    ('y', '2030-01-01T01:00:00.123456Z', '2', 'fixture', '300002', 'STRUCTURE', '10', '12'),
    ('z', '2030-01-01T01:00:00.123456Z', '1', 'fixture', '300002', 'SHIP', '10', '12'),
    ('end', '2030-01-02T00:00:00Z', '3', 'fixture', '300003', 'SHIP', '10', '11'),
    ('other', '2030-01-01T01:00:00Z', '4', 'other', '300004', 'SHIP', '10', '11');
COMMIT;`
