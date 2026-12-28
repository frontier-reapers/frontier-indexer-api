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
	first, err := db.characters(t.Context(), "fixture", pageQuery{limit: 1})
	if err != nil || len(first) != 2 || first[0].ID != "10" || first[0].Name == nil || *first[0].Name != "Fixture Pilot" {
		t.Fatalf("unexpected character page: %+v, %v", first, err)
	}
	next, err := db.characters(t.Context(), "fixture", pageQuery{limit: 2, after: cursor{ID: first[0].ObjectID, ItemID: first[0].ID}})
	if err != nil || len(next) != 1 || next[0].ID != "11" || next[0].Name != nil {
		t.Fatalf("unexpected second character page: %+v, %v", next, err)
	}
}

func assertPostgresKills(t *testing.T, db *postgresStore) {
	rows, err := db.kills(t.Context(), "fixture", pageQuery{limit: 2})
	if err != nil || len(rows) != 3 || rows[0].ID != "end" || rows[1].ID != "z" || rows[2].ID != "y" {
		t.Fatalf("unexpected kill page: %+v, %v", rows, err)
	}
	assertKillEnrichment(t, rows[1])
	assertNextKillPage(t, db, rows[1])
}

func assertKillEnrichment(t *testing.T, row kill) {
	t.Helper()
	if row.KillerName == nil || *row.KillerName != "Fixture Pilot" || row.VictimName != nil {
		t.Fatal("kill names are not tenant-scoped and optional")
	}
}

func assertNextKillPage(t *testing.T, db *postgresStore, row kill) {
	t.Helper()
	next, err := db.kills(t.Context(), "fixture", pageQuery{limit: 1, after: cursor{ID: row.ID, At: row.OccurredAt.UnixMicro()}})
	if err != nil || len(next) != 2 || next[0].ID != "y" || next[1].ID != "a" {
		t.Fatalf("unexpected next kill page: %+v, %v", next, err)
	}
}

func assertPostgresFilters(t *testing.T, db *postgresStore) {
	t.Helper()
	pilots, err := db.characters(t.Context(), "fixture", pageQuery{limit: 1, filter: "PILOT"})
	if err != nil || len(pilots) != 1 || pilots[0].ID != "10" {
		t.Fatalf("unexpected filtered characters: %+v, %v", pilots, err)
	}
	kills, err := db.kills(t.Context(), "fixture", pageQuery{limit: 1, filter: "300002"})
	if err != nil || len(kills) != 2 || kills[0].ID != "z" || kills[1].ID != "y" {
		t.Fatalf("unexpected filtered kills: %+v, %v", kills, err)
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
CREATE TABLE indexer.entities (id varchar(66) PRIMARY KEY, tenant text NOT NULL, item_id varchar(20) NOT NULL);
CREATE TABLE indexer.character_identities (entity_id varchar(66) UNIQUE NOT NULL, tribe_id varchar(20) NOT NULL);
CREATE TABLE indexer.entity_metadata (entity_id varchar(66) UNIQUE NOT NULL, name text NOT NULL);
CREATE TABLE indexer.killmails (
    id varchar(66) NOT NULL, occurred_at timestamptz NOT NULL, kill_id varchar(20) NOT NULL,
    tenant text NOT NULL, solar_system_id varchar(20) NOT NULL, loss_type text NOT NULL,
    killer_id varchar(20) NOT NULL, victim_id varchar(20) NOT NULL, PRIMARY KEY (id, occurred_at)
);
INSERT INTO indexer.entities VALUES ('a','fixture','10'), ('b','fixture','11'), ('c','other','10'), ('d','fixture','12');
INSERT INTO indexer.character_identities VALUES ('a','1'), ('b','2'), ('c','3');
INSERT INTO indexer.entity_metadata VALUES ('a','Fixture Pilot'), ('c','Other Tenant Pilot'), ('d','Not a character');
INSERT INTO indexer.killmails VALUES
    ('a', '2030-01-01T00:00:00Z', '1', 'fixture', '300001', 'SHIP', '10', '11'),
    ('y', '2030-01-01T01:00:00.123456Z', '2', 'fixture', '300002', 'STRUCTURE', '10', '12'),
    ('z', '2030-01-01T01:00:00.123456Z', '1', 'fixture', '300002', 'SHIP', '10', '12'),
    ('end', '2030-01-02T00:00:00Z', '3', 'fixture', '300003', 'SHIP', '10', '11'),
    ('other', '2030-01-01T01:00:00Z', '4', 'other', '300004', 'SHIP', '10', '11');
COMMIT;`
