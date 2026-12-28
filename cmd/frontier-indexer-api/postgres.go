package main

import (
	"context"
	"errors"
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

func (db *postgresStore) characters(ctx context.Context, tenant string, q pageQuery) ([]character, error) {
	return queryRows[character](ctx, db, charactersSQL, tenant, q.after.ItemID, q.after.ID, q.limit+1, q.filter)
}

func (db *postgresStore) kills(ctx context.Context, tenant string, q pageQuery) ([]kill, error) {
	var at *time.Time
	if q.after.At != 0 {
		t := time.UnixMicro(q.after.At).UTC()
		at = &t
	}
	items, err := queryRows[kill](ctx, db, killsSQL, tenant, at, q.after.ID, q.limit+1, q.filter)
	for i := range items {
		items[i].OccurredAt = items[i].OccurredAt.UTC()
	}
	return items, err
}

func (db *postgresStore) killsBySystem(ctx context.Context, tenant string, window timeWindow) ([]systemCount, error) {
	return queryRows[systemCount](ctx, db, killsBySystemSQL, tenant, window.from, window.to)
}

const charactersSQL = `
SELECT e.item_id, e.id, NULLIF(btrim(m.name), ''), c.tribe_id
FROM indexer.character_identities AS c
JOIN indexer.entities AS e ON e.id = c.entity_id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
WHERE e.tenant = $1 AND ($2::varchar = '' OR (e.item_id, e.id) > ($2::varchar, $3::varchar))
  AND ($5::text = '' OR e.item_id = $5 OR strpos(lower(m.name), lower($5)) > 0)
ORDER BY e.item_id, e.id
LIMIT $4`

const killsSQL = `
WITH page AS MATERIALIZED (
    SELECT id, kill_id, occurred_at, solar_system_id, loss_type, killer_id, victim_id
    FROM indexer.killmails
    WHERE tenant = $1 AND ($2::timestamptz IS NULL OR (occurred_at, id) < ($2::timestamptz, $3::varchar))
      AND ($5::varchar = '' OR solar_system_id = $5)
    ORDER BY occurred_at DESC, id DESC
    LIMIT $4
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
ORDER BY p.occurred_at DESC, p.id DESC`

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
