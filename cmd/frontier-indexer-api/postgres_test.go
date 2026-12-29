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
	if err != nil || total != 2 || len(first) != 2 || first[0].ID != "10" {
		t.Fatalf("unexpected character page: %+v, total=%d, %v", first, total, err)
	}
	assertCharacterEnrichment(t, first[0])
	assertSecondCharacterPage(t, db, first[0])
}

func assertSecondCharacterPage(t *testing.T, db *postgresStore, first character) {
	t.Helper()
	next, total, err := db.characters(t.Context(), "fixture", pageQuery{limit: 2, after: cursor{ID: first.ObjectID, ItemID: first.ID}})
	if err != nil || total != 2 || len(next) != 1 || next[0].ID != "11" {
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
	if _, err := db.characterDetail(t.Context(), "fixture", "999999"); !errors.Is(err, errNotFound) {
		t.Fatalf("expected errNotFound, got %v", err)
	}
}

func assertPostgresTribes(t *testing.T, db *postgresStore) {
	rows, total, err := db.tribes(t.Context(), "fixture", pageQuery{limit: 10, sortBy: "memberCount", sortDir: "desc"})
	if err != nil || total != 2 || len(rows) != 2 {
		t.Fatalf("unexpected tribes page: %+v, total=%d, %v", rows, total, err)
	}
	detail, err := db.tribeDetail(t.Context(), "fixture", "1")
	if err != nil || detail.MemberCount != 1 || detail.AssemblyCount != 1 || detail.KillCount != 3 || detail.ManifestCount != 1 {
		t.Fatalf("unexpected tribe detail: %+v, %v", detail, err)
	}
	if _, err := db.tribeDetail(t.Context(), "fixture", "3"); !errors.Is(err, errNotFound) {
		t.Fatalf("cross-tenant tribe leak: %v", err)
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
	if len(active.Inventories) != 1 || len(active.Inventories[0].Balances) != 1 {
		t.Fatalf("unexpected active inventories: %+v", active.Inventories)
	}
	if active.Manifest == nil || active.Manifest.ID != "0x11aa" {
		t.Fatalf("unexpected active assembly manifest link: %+v", active.Manifest)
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
CREATE TABLE indexer.entity_policies (id varchar(66) PRIMARY KEY, entity_id varchar(66) UNIQUE NOT NULL, manifest_id varchar(66));
CREATE TABLE indexer.events_access_manifest_attached (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL, manifest_id varchar(66) NOT NULL);
CREATE TABLE indexer.events_access_manifest_detached (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, entity_id varchar(66) NOT NULL);
CREATE TABLE indexer.events_manifest_created (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, manifest_id varchar(66) NOT NULL, cap_id varchar(66) NOT NULL, name text NOT NULL);
CREATE TABLE indexer.events_manifest_deleted (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, manifest_id varchar(66) NOT NULL);
CREATE TABLE indexer.events_manifest_renamed (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, manifest_id varchar(66) NOT NULL, name text NOT NULL);
CREATE TABLE indexer.events_manifest_characters_added (event_id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, manifest_id varchar(66) NOT NULL, characters text[] NOT NULL);
CREATE TABLE indexer.eve_currency (id varchar(66) PRIMARY KEY, decimals smallint NOT NULL, symbol text NOT NULL, checkpoint_updated bigint NOT NULL);
CREATE TABLE indexer.eve_coins (id varchar(66) PRIMARY KEY, balance numeric NOT NULL, owner_address varchar(66) NOT NULL);
CREATE TABLE indexer.killmails (
    id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, kill_id varchar(20) NOT NULL,
    tenant text NOT NULL, solar_system_id varchar(20) NOT NULL, loss_type text NOT NULL,
    killer_id varchar(20) NOT NULL, victim_id varchar(20) NOT NULL, PRIMARY KEY (id, occurred_at)
);
INSERT INTO indexer.access_caps VALUES ('cap-d','d','a'), ('cap-del','0xdead','b');
INSERT INTO indexer.entities VALUES ('a','fixture','10',NULL), ('b','fixture','11',NULL), ('c','other','10',NULL), ('d','fixture','12','cap-d');
INSERT INTO indexer.character_identities VALUES ('a','1','0x1111'), ('b','2','0x2222'), ('c','3','0x3333');
INSERT INTO indexer.entity_metadata VALUES ('a','Fixture Pilot','',''), ('c','Other Tenant Pilot','',''), ('d','Not a character','Desc','https://example.invalid');
INSERT INTO indexer.power_grids VALUES ('grid-d', 'd', true, 1893456000000);
INSERT INTO indexer.creation_layouts VALUES ('d', '{1}', 'sec-tbl', 'mod-tbl');
INSERT INTO indexer.creation_layout_sections VALUES ('sec-tbl', 1, '{10,20,30,40}');
INSERT INTO indexer.creation_layout_modules VALUES ('mod-tbl', 10, 1), ('mod-tbl', 20, 1), ('mod-tbl', 30, 1), ('mod-tbl', 40, 1);
INSERT INTO indexer.generic_modules VALUES ('gm-1', 'd', 10, NULL, 95325);
INSERT INTO indexer.power_grid_modules VALUES ('grid-d', 10, 12, 'FIRM', 1, 0, true, 12);
INSERT INTO indexer.generators VALUES ('gen-1', 'd', 20, NULL);
INSERT INTO indexer.power_grid_generators VALUES ('grid-d', 'd', 20, 98667, '{98667}', 50, 100, 10, true);
INSERT INTO indexer.fuel_bays VALUES ('fb-1', 'd', 30, NULL);
INSERT INTO indexer.power_grid_fuel_bays VALUES ('grid-d', 'd', 30, 1000, 50, true, 98667, 250, 1, 5, 1, 1, 1);
INSERT INTO indexer.inventories VALUES ('inv-1', 'd', 40, 'Cargo', 98662, 500, 10, 'bal-tbl');
INSERT INTO indexer.inventory_balances VALUES ('bal-tbl', 'fixture', 96711, 1, 10, 1, 0);
INSERT INTO indexer.events_entity_created VALUES ('ev-c1', '2030-01-01T00:00:00Z', 'd');
INSERT INTO indexer.events_entity_deleted VALUES ('ev-d1', '2030-01-02T00:00:02Z', '0xdead', '99', 'fixture');
INSERT INTO indexer.events_metadata_changed VALUES ('ev-m1', '2030-01-01T23:55:00Z', '0xdead', 'Lost Hull', '', '');
INSERT INTO indexer.events_layout_section_added VALUES ('ev-ls1', '2030-01-01T23:55:00Z', '0xdead', 1, '{1,2}');
INSERT INTO indexer.events_generator_connected VALUES ('ev-gc1', '2030-01-01T23:55:00Z', '0xdead', 1, 98667, '{98667}', 40, 100, 10);
INSERT INTO indexer.events_fuel_bay_attached VALUES ('ev-fb1', '2030-01-01T23:55:00Z', '0xdead', 2, 500, 20);
INSERT INTO indexer.events_fuel_load_destroyed VALUES ('ev-fl1', '2030-01-02T00:00:02Z', '0xdead', 2, 98667, 100, 5, 1, 1, 1, 1);
INSERT INTO indexer.manifests VALUES ('0x11aa', 1, '0xca01', 'Docking List', '0x1ab1', 2), ('0x33cc', 1, '0xca03', 'Other List', '0x1ab3', 1);
INSERT INTO indexer.manifest_caps VALUES ('0xca01', '0x11aa', '0x1111', 'address'), ('0xca03', '0x33cc', '0x3333', 'address'), ('0xca02', '0x22bb', '0x1111', 'address');
INSERT INTO indexer.manifest_characters VALUES ('0x1ab1', '0x11aa', 'b');
INSERT INTO indexer.events_manifest_created VALUES ('ev-mc1', '2030-01-01T00:00:00Z', '0x11aa', '0xca01', 'Docking List'), ('ev-mc2', '2030-01-01T00:00:00Z', '0x22bb', '0xca02', 'Draft List');
INSERT INTO indexer.events_manifest_renamed VALUES ('ev-mr1', '2030-01-01T01:00:00Z', '0x22bb', 'Old List');
INSERT INTO indexer.events_manifest_deleted VALUES ('ev-md1', '2030-01-02T00:00:00Z', '0x22bb');
INSERT INTO indexer.events_access_manifest_attached VALUES ('ev-ma1', '2030-01-01T02:00:00Z', 'd', '0x11aa');
INSERT INTO indexer.eve_currency VALUES ('curr-1', 6, 'EVE', 100);
INSERT INTO indexer.eve_coins VALUES ('coin-1', 1000000, '0x1111'), ('coin-2', 1500000, '0x1111');
INSERT INTO indexer.killmails VALUES
    ('a', '2030-01-01T00:00:00Z', '1', 'fixture', '300001', 'SHIP', '10', '11'),
    ('y', '2030-01-01T01:00:00.123456Z', '2', 'fixture', '300002', 'STRUCTURE', '10', '12'),
    ('z', '2030-01-01T01:00:00.123456Z', '1', 'fixture', '300002', 'SHIP', '10', '12'),
    ('end', '2030-01-02T00:00:00Z', '3', 'fixture', '300003', 'SHIP', '10', '11'),
    ('other', '2030-01-01T01:00:00Z', '4', 'other', '300004', 'SHIP', '10', '11');
COMMIT;`
