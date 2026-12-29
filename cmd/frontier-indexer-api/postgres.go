package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type postgresStore struct{ pool *pgxpool.Pool }

func openPostgres(ctx context.Context, dsn string) (*postgresStore, error) {
	c, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL connection configuration")
	}
	c.MaxConns, c.MinConns, c.MinIdleConns = 4, 0, 0
	c.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	c.ConnConfig.RuntimeParams["statement_timeout"] = "1500ms"
	c.ConnConfig.RuntimeParams["lock_timeout"] = "500ms"
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, c)
	if err != nil {
		return nil, errors.New("could not initialize the PostgreSQL connection pool")
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, errors.New("could not connect to the indexer database")
	}
	return &postgresStore{pool}, nil
}

func queryRows[T any](ctx context.Context, db *postgresStore, statement string, args ...any) ([]T, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var items []T
	err := pgx.BeginTxFunc(ctx, db.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, statement, args...)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[T])
		return err
	})
	return items, err
}

type characterRow struct {
	ID       string
	ObjectID string
	Name     *string
	TribeID  string
}

type tribeIDRow struct {
	ID string
}

func (db *postgresStore) tribeIDs(ctx context.Context, tenant string) ([]string, error) {
	rows, err := queryRows[tribeIDRow](ctx, db, tribeIDsSQL, tenant)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	return ids, nil
}

func (db *postgresStore) characters(ctx context.Context, tenant string, q pageQuery) ([]character, error) {
	statement, args := buildCharactersQuery(tenant, q)
	rows, err := queryRows[characterRow](ctx, db, statement, args...)
	if err != nil {
		return nil, err
	}
	items := make([]character, len(rows))
	for i, row := range rows {
		items[i] = character{ID: row.ID, ObjectID: row.ObjectID, Name: row.Name, TribeID: row.TribeID}
	}
	return items, nil
}

func buildCharactersQuery(tenant string, q pageQuery) (string, []any) {
	sortBy := defaultIfEmpty(q.sortBy, "id")
	sortDir := defaultIfEmpty(q.sortDir, "asc")
	order := characterOrderSQL(sortBy, sortDir)
	hasCursor := q.after.ID != ""
	statement := `
SELECT e.item_id, e.id, NULLIF(btrim(m.name), ''), c.tribe_id
FROM indexer.character_identities AS c
JOIN indexer.entities AS e ON e.id = c.entity_id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
WHERE e.tenant = $1
  AND ($5::text = '' OR e.item_id = $5 OR strpos(lower(m.name), lower($5)) > 0)
  AND ($6::varchar = '' OR c.tribe_id = $6)
  AND (NOT $7::boolean OR ` + order.after + `)
ORDER BY ` + order.orderBy + `
LIMIT $4`
	args := []any{tenant, q.after.ItemID, q.after.ID, q.limit + 1, q.filter, q.tribeID, hasCursor}
	if sortBy != "id" {
		args = append(args, q.after.Key, q.after.Null)
	}
	return statement, args
}

type characterOrderClause struct {
	after   string
	orderBy string
}

func characterOrderSQL(sortBy, sortDir string) characterOrderClause {
	dir, op := orderDirOp(sortDir)
	switch sortBy {
	case "name":
		return nullLastOrder("(NULLIF(btrim(m.name), '') IS NULL)", "lower(COALESCE(NULLIF(btrim(m.name), ''), ''))", "e.item_id, e.id", "($2::varchar, $3::varchar)", dir, op)
	case "tribeId":
		return nullLastOrder("(NULLIF(c.tribe_id, '') IS NULL)", "COALESCE(NULLIF(c.tribe_id, ''), '')", "e.item_id, e.id", "($2::varchar, $3::varchar)", dir, op)
	default:
		return characterOrderClause{
			after:   "(e.item_id, e.id) " + op + " ($2::varchar, $3::varchar)",
			orderBy: "e.item_id " + dir + ", e.id " + dir,
		}
	}
}

func orderDirOp(sortDir string) (string, string) {
	if sortDir == "desc" {
		return "DESC", "<"
	}
	return "ASC", ">"
}

func nullLastOrder(isNullExpr, keyExpr, tieCols, tieParams, dir, op string) characterOrderClause {
	return characterOrderClause{
		after: "(" + isNullExpr + " > $9::boolean OR (" + isNullExpr + " = $9::boolean AND (" +
			keyExpr + ", " + tieCols + ") " + op + " ($8::text, " + strings.TrimPrefix(strings.TrimSuffix(tieParams, ")"), "(") + ")))",
		orderBy: isNullExpr + " ASC, " + keyExpr + " " + dir + ", e.item_id " + dir + ", e.id " + dir,
	}
}

func (db *postgresStore) kills(ctx context.Context, tenant string, q pageQuery) ([]kill, error) {
	statement, args := buildKillsQuery(tenant, q)
	items, err := queryRows[kill](ctx, db, statement, args...)
	for i := range items {
		items[i].OccurredAt = items[i].OccurredAt.UTC()
	}
	return items, err
}

func buildKillsQuery(tenant string, q pageQuery) (string, []any) {
	sortBy := defaultIfEmpty(q.sortBy, "occurredAt")
	sortDir := defaultIfEmpty(q.sortDir, "desc")
	col, cast := killOrderColumn(sortBy)
	dir, op := orderDirOp(sortDir)
	hasCursor := q.after.ID != ""
	var cursorVal any = q.after.Key
	if sortBy == "occurredAt" {
		var at *time.Time
		if q.after.At != 0 {
			t := time.UnixMicro(q.after.At).UTC()
			at = &t
		}
		cursorVal = at
	}
	statement := `
WITH page AS MATERIALIZED (
    SELECT id, kill_id, occurred_at, solar_system_id, loss_type, killer_id, victim_id
    FROM indexer.killmails
    WHERE tenant = $1
      AND ($4::varchar = '' OR solar_system_id = $4)
      AND (NOT $5::boolean OR (` + col + `, id) ` + op + ` ($6::` + cast + `, $2::varchar))
    ORDER BY ` + col + ` ` + dir + `, id ` + dir + `
    LIMIT $3
), participants AS (
    SELECT DISTINCT p.item_id FROM page CROSS JOIN LATERAL (VALUES(killer_id), (victim_id)) AS p(item_id)
), names AS (
    SELECT e.item_id, min(NULLIF(btrim(m.name), '')) AS name
    FROM participants AS p
    JOIN indexer.entities AS e ON e.tenant = $1 AND e.item_id = p.item_id
    LEFT JOIN indexer.character_identities AS c ON c.entity_id = e.id
    LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = c.entity_id
    GROUP BY e.item_id
    HAVING count(*) = 1
)
SELECT p.id, p.kill_id, p.occurred_at, p.solar_system_id, p.loss_type, p.killer_id, p.victim_id, k.name, v.name
FROM page AS p
LEFT JOIN names AS k ON k.item_id = p.killer_id
LEFT JOIN names AS v ON v.item_id = p.victim_id
ORDER BY p.` + col + ` ` + dir + `, p.id ` + dir
	return statement, []any{tenant, q.after.ID, q.limit + 1, q.filter, hasCursor, cursorVal}
}

func killOrderColumn(sortBy string) (string, string) {
	switch sortBy {
	case "solarSystemId":
		return "solar_system_id", "varchar"
	case "killerId":
		return "killer_id", "varchar"
	case "victimId":
		return "victim_id", "varchar"
	case "lossType":
		return "loss_type", "text"
	case "killId":
		return "kill_id", "varchar"
	default:
		return "occurred_at", "timestamptz"
	}
}

func (db *postgresStore) killsBySystem(ctx context.Context, tenant string, window timeWindow) ([]systemCount, error) {
	return queryRows[systemCount](ctx, db, killsBySystemSQL, tenant, window.from, window.to)
}

const tribeIDsSQL = `
SELECT DISTINCT c.tribe_id
FROM indexer.character_identities AS c
JOIN indexer.entities AS e ON e.id = c.entity_id
WHERE e.tenant = $1 AND c.tribe_id <> ''
ORDER BY c.tribe_id
LIMIT 500`

const killsBySystemSQL = `
SELECT solar_system_id, count(*) AS kill_count
FROM (
    SELECT DISTINCT ON (kill_id) solar_system_id
    FROM indexer.killmails
    WHERE tenant = $1 AND occurred_at >= $2 AND occurred_at < $3
    ORDER BY kill_id, occurred_at DESC, id DESC
) AS unique_kills
GROUP BY solar_system_id
ORDER BY kill_count DESC, solar_system_id`
