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

func queryPage[T any](ctx context.Context, db *postgresStore, countSQL string, countArgs []any, listSQL string, listArgs []any) ([]T, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var (
		items []T
		total int64
	)
	err := pgx.BeginTxFunc(ctx, db.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, countSQL, countArgs...).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, listSQL, listArgs...)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[T])
		return err
	})
	return items, total, err
}

func pageOffset(q pageQuery) int {
	if q.page > 0 {
		return (q.page - 1) * q.limit
	}
	return 0
}

type characterRow struct {
	ID                  string
	ObjectID            string
	Name                *string
	TribeID             string
	SuiAddress          string
	AssemblyCount       int64
	OnlineAssemblyCount int64
	MaxOutputMw         int64
	OnlineMaxOutputMw   int64
	KillCount           int64
	LossCount           int64
	ManifestCount       int64
	EVEBalance          *string
	EVEDecimals         *int16
	EVESymbol           *string
	EVECoinCount        int64
}

func (db *postgresStore) characters(ctx context.Context, tenant string, q pageQuery) ([]character, int64, error) {
	countSQL, countArgs := buildCharactersCountQuery(tenant, q)
	listSQL, listArgs := buildCharactersQuery(tenant, q)
	rows, total, err := queryPage[characterRow](ctx, db, countSQL, countArgs, listSQL, listArgs)
	if err != nil {
		return nil, 0, err
	}
	items := make([]character, len(rows))
	for i, row := range rows {
		items[i] = row.toCharacter()
	}
	return items, total, nil
}

func (r characterRow) toCharacter() character {
	return character{
		ID:                  r.ID,
		ObjectID:            r.ObjectID,
		Name:                r.Name,
		TribeID:             r.TribeID,
		SuiAddress:          r.SuiAddress,
		AssemblyCount:       r.AssemblyCount,
		OnlineAssemblyCount: r.OnlineAssemblyCount,
		MaxOutputMw:         r.MaxOutputMw,
		OnlineMaxOutputMw:   r.OnlineMaxOutputMw,
		KillCount:           r.KillCount,
		LossCount:           r.LossCount,
		ManifestCount:       r.ManifestCount,
		EVE:                 buildCharacterEVE(r.EVEBalance, r.EVEDecimals, r.EVESymbol, r.EVECoinCount),
	}
}

// Matches currency::EVE::DECIMALS (SCALE = 10^9) in evefrontier/world-contracts.
const defaultEVEDecimals int16 = 9

func buildCharacterEVE(balance *string, decimals *int16, symbol *string, count int64) *characterEVE {
	if count <= 0 || balance == nil {
		return nil
	}
	dec := defaultEVEDecimals
	if decimals != nil {
		dec = *decimals
	}
	sym := "EVE"
	if symbol != nil && *symbol != "" {
		sym = *symbol
	}
	return &characterEVE{Balance: *balance, Decimals: dec, Symbol: sym, CoinCount: count}
}

const characterFilterWhere = `
WHERE e.tenant = $1
  AND ($2::text = '' OR e.item_id = $2 OR strpos(lower(m.name), lower($2)) > 0 OR strpos(lower(c.owner_address), lower($2)) > 0)
  AND ($3::varchar = '' OR c.tribe_id = $3)`

func buildCharactersCountQuery(tenant string, q pageQuery) (string, []any) {
	statement := `
SELECT count(*)::bigint
FROM indexer.character_identities AS c
JOIN indexer.entities AS e ON e.id = c.entity_id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id` + characterFilterWhere
	return statement, []any{tenant, q.filter, q.tribeID}
}

func buildCharactersQuery(tenant string, q pageQuery) (string, []any) {
	sortBy := defaultIfEmpty(q.sortBy, "id")
	sortDir := defaultIfEmpty(q.sortDir, "asc")
	order := characterOrderSQL(sortBy, sortDir)
	hasCursor := q.after.ID != ""
	statement := `
WITH gen_totals AS (
    SELECT grid_id,
           COALESCE(sum(max_output_mw), 0)::bigint AS total_mw,
           COALESCE(sum(max_output_mw) FILTER (WHERE online), 0)::bigint AS online_mw
    FROM indexer.power_grid_generators
    GROUP BY grid_id
), assembly_counts AS (
    SELECT ac.owner_address AS char_entity_id,
           count(*)::bigint AS assembly_count,
           count(*) FILTER (WHERE pg.on_at_last_settled)::bigint AS online_assembly_count,
           COALESCE(sum(gt.total_mw), 0)::bigint AS max_output_mw,
           COALESCE(sum(gt.online_mw), 0)::bigint AS online_max_output_mw
    FROM indexer.entities AS ae
    LEFT JOIN indexer.character_identities AS aci ON aci.entity_id = ae.id
    JOIN indexer.access_caps AS ac ON ac.id = ae.access_cap_id
    LEFT JOIN indexer.power_grids AS pg ON pg.entity_id = ae.id
    LEFT JOIN gen_totals AS gt ON gt.grid_id = pg.id
    WHERE ae.tenant = $1 AND aci.entity_id IS NULL
    GROUP BY ac.owner_address
), kill_counts AS (
    SELECT killer_id, count(DISTINCT kill_id)::bigint AS kill_count
    FROM indexer.killmails
    WHERE tenant = $1
    GROUP BY killer_id
), loss_counts AS (
    SELECT victim_id, count(DISTINCT kill_id)::bigint AS loss_count
    FROM indexer.killmails
    WHERE tenant = $1
    GROUP BY victim_id
), manifest_counts AS (
    SELECT char_entity_id, count(DISTINCT manifest_id)::bigint AS manifest_count
    FROM (
        SELECT oc.id AS char_entity_id, cap.manifest_id
        FROM indexer.entities AS oc
        JOIN indexer.character_identities AS oci ON oci.entity_id = oc.id
        JOIN indexer.manifest_caps AS cap ON cap.owner_address = oci.owner_address
        JOIN indexer.manifests AS m ON m.id = cap.manifest_id
        WHERE oc.tenant = $1 AND oci.owner_address <> ''
        UNION ALL
        SELECT mc.character_id AS char_entity_id, mc.manifest_id
        FROM indexer.manifest_characters AS mc
        JOIN indexer.manifests AS m ON m.id = mc.manifest_id
    ) AS mu
    GROUP BY char_entity_id
), eve_meta AS (
    SELECT decimals, symbol
    FROM indexer.eve_currency
    ORDER BY checkpoint_updated DESC
    LIMIT 1
), eve_balances AS (
    SELECT owner_address, sum(balance) AS balance_num, sum(balance)::text AS balance_text, count(*)::bigint AS coin_count
    FROM indexer.eve_coins
    GROUP BY owner_address
)
SELECT e.item_id, e.id, NULLIF(btrim(m.name), ''), c.tribe_id, c.owner_address,
       COALESCE(acnt.assembly_count, 0), COALESCE(acnt.online_assembly_count, 0),
       COALESCE(acnt.max_output_mw, 0), COALESCE(acnt.online_max_output_mw, 0),
       COALESCE(kcnt.kill_count, 0), COALESCE(lcnt.loss_count, 0), COALESCE(mncnt.manifest_count, 0),
       eb.balance_text, em.decimals, em.symbol, COALESCE(eb.coin_count, 0)
FROM indexer.character_identities AS c
JOIN indexer.entities AS e ON e.id = c.entity_id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
LEFT JOIN assembly_counts AS acnt ON acnt.char_entity_id = e.id
LEFT JOIN kill_counts AS kcnt ON kcnt.killer_id = e.item_id
LEFT JOIN loss_counts AS lcnt ON lcnt.victim_id = e.item_id
LEFT JOIN manifest_counts AS mncnt ON mncnt.char_entity_id = e.id
LEFT JOIN eve_balances AS eb ON eb.owner_address = c.owner_address
LEFT JOIN eve_meta AS em ON true` + characterFilterWhere + `
  AND (NOT $6::boolean OR ` + order.after + `)
ORDER BY ` + order.orderBy + `
LIMIT $4 OFFSET $5`
	args := []any{tenant, q.filter, q.tribeID, q.limit + 1, pageOffset(q), hasCursor, q.after.ItemID, q.after.ID}
	return statement, appendCharacterCursorArgs(args, sortBy, q.after)
}

func appendCharacterCursorArgs(args []any, sortBy string, after cursor) []any {
	switch sortBy {
	case "id":
		return args
	case "assemblyCount", "onlineMaxOutputMw", "killCount", "lossCount", "manifestCount":
		return append(args, defaultIfEmpty(after.Key, "0"))
	case "eveBalance":
		return append(args, defaultIfEmpty(after.Key, "0"), after.Null)
	default:
		return append(args, after.Key, after.Null)
	}
}

type orderClause struct {
	after   string
	orderBy string
}

func characterOrderSQL(sortBy, sortDir string) orderClause {
	dir, op := orderDirOp(sortDir)
	switch sortBy {
	case "name":
		return nullLastOrder("(NULLIF(btrim(m.name), '') IS NULL)", "lower(COALESCE(NULLIF(btrim(m.name), ''), ''))", "text", dir, op)
	case "tribeId":
		return nullLastOrder("(NULLIF(c.tribe_id, '') IS NULL)", "COALESCE(NULLIF(c.tribe_id, ''), '')", "text", dir, op)
	case "suiAddress":
		return nullLastOrder("(NULLIF(c.owner_address, '') IS NULL)", "lower(COALESCE(NULLIF(c.owner_address, ''), ''))", "text", dir, op)
	case "assemblyCount":
		return directOrder("COALESCE(acnt.assembly_count, 0)", "bigint", dir, op)
	case "onlineMaxOutputMw":
		return directOrder("COALESCE(acnt.online_max_output_mw, 0)", "bigint", dir, op)
	case "killCount":
		return directOrder("COALESCE(kcnt.kill_count, 0)", "bigint", dir, op)
	case "lossCount":
		return directOrder("COALESCE(lcnt.loss_count, 0)", "bigint", dir, op)
	case "manifestCount":
		return directOrder("COALESCE(mncnt.manifest_count, 0)", "bigint", dir, op)
	case "eveBalance":
		return nullLastOrder("(eb.balance_num IS NULL)", "COALESCE(eb.balance_num, 0)", "numeric", dir, op)
	default:
		return orderClause{
			after:   "(e.item_id, e.id) " + op + " ($7::varchar, $8::varchar)",
			orderBy: "e.item_id " + dir + ", e.id " + dir,
		}
	}
}

func directOrder(keyExpr, cast, dir, op string) orderClause {
	return orderClause{
		after:   "(" + keyExpr + ", e.item_id, e.id) " + op + " ($9::" + cast + ", $7::varchar, $8::varchar)",
		orderBy: keyExpr + " " + dir + ", e.item_id " + dir + ", e.id " + dir,
	}
}

func orderDirOp(sortDir string) (string, string) {
	if sortDir == "desc" {
		return "DESC", "<"
	}
	return "ASC", ">"
}

func nullLastOrder(isNullExpr, keyExpr, cast, dir, op string) orderClause {
	return orderClause{
		after: "(" + isNullExpr + " > $10::boolean OR (" + isNullExpr + " = $10::boolean AND (" +
			keyExpr + ", e.item_id, e.id) " + op + " ($9::" + cast + ", $7::varchar, $8::varchar)))",
		orderBy: isNullExpr + " ASC, " + keyExpr + " " + dir + ", e.item_id " + dir + ", e.id " + dir,
	}
}

const killFilterWhere = `
WHERE tenant = $1
  AND ($2::varchar = '' OR solar_system_id = $2)
  AND ($3::varchar = '' OR killer_id = $3)
  AND ($4::varchar = '' OR victim_id = $4)
  AND ($5::text = '' OR killer_id = $5 OR EXISTS (
      SELECT 1 FROM indexer.entities AS ke
      LEFT JOIN indexer.character_identities AS kc ON kc.entity_id = ke.id
      LEFT JOIN indexer.entity_metadata AS km ON km.entity_id = kc.entity_id
      WHERE ke.tenant = $1 AND ke.item_id = killmails.killer_id
        AND strpos(lower(km.name), lower($5)) > 0
  ))
  AND ($6::text = '' OR victim_id = $6 OR EXISTS (
      SELECT 1 FROM indexer.entities AS ve
      LEFT JOIN indexer.character_identities AS vc ON vc.entity_id = ve.id
      LEFT JOIN indexer.entity_metadata AS vm ON vm.entity_id = vc.entity_id
      WHERE ve.tenant = $1 AND ve.item_id = killmails.victim_id
        AND strpos(lower(vm.name), lower($6)) > 0
  ))
  AND ($7::timestamptz IS NULL OR occurred_at >= $7)
  AND ($8::timestamptz IS NULL OR occurred_at <= $8)
  AND ($9::varchar = '' OR EXISTS (
      SELECT 1 FROM indexer.entities AS kte
      JOIN indexer.character_identities AS ktc ON ktc.entity_id = kte.id
      WHERE kte.tenant = $1 AND kte.item_id = killmails.killer_id AND ktc.tribe_id = $9
  ))
  AND ($10::varchar = '' OR EXISTS (
      SELECT 1 FROM indexer.entities AS vte
      JOIN indexer.character_identities AS vtc ON vtc.entity_id = vte.id
      WHERE vte.tenant = $1 AND vte.item_id = killmails.victim_id AND vtc.tribe_id = $10
  ))
  AND ($11::text = '' OR upper(loss_type) = $11)`

type killRow struct {
	ID               string
	KillID           string
	OccurredAt       time.Time
	SolarSystemID    string
	LossType         string
	KillerID         string
	VictimID         string
	KillerName       *string
	VictimName       *string
	KillerTribeID    *string
	VictimTribeID    *string
	AssemblyID       *string
	AssemblyObjectID *string
	AssemblyName     *string
}

func (r killRow) toKill() kill {
	var asm *killAssembly
	if r.AssemblyID != nil && r.AssemblyObjectID != nil {
		asm = &killAssembly{
			ID:       *r.AssemblyID,
			ObjectID: *r.AssemblyObjectID,
			Name:     r.AssemblyName,
			Match:    "inferred",
		}
	}
	return kill{
		ID:            r.ID,
		KillID:        r.KillID,
		OccurredAt:    r.OccurredAt.UTC(),
		SolarSystemID: r.SolarSystemID,
		LossType:      r.LossType,
		KillerID:      r.KillerID,
		VictimID:      r.VictimID,
		KillerName:    r.KillerName,
		VictimName:    r.VictimName,
		KillerTribeID: r.KillerTribeID,
		VictimTribeID: r.VictimTribeID,
		Assembly:      asm,
	}
}

func (db *postgresStore) kills(ctx context.Context, tenant string, q pageQuery) ([]kill, int64, error) {
	countSQL, countArgs := buildKillsCountQuery(tenant, q)
	listSQL, listArgs := buildKillsQuery(tenant, q)
	rows, total, err := queryPage[killRow](ctx, db, countSQL, countArgs, listSQL, listArgs)
	if err != nil {
		return nil, 0, err
	}
	items := make([]kill, len(rows))
	for i, row := range rows {
		items[i] = row.toKill()
	}
	return items, total, nil
}

func buildKillsCountQuery(tenant string, q pageQuery) (string, []any) {
	statement := `SELECT count(*)::bigint FROM indexer.killmails` + killFilterWhere
	return statement, []any{tenant, q.filter, q.killerID, q.victimID, q.killer, q.victim, q.from, q.to, q.killerTribeID, q.victimTribeID, q.lossType}
}

func buildKillsQuery(tenant string, q pageQuery) (string, []any) {
	sortBy := defaultIfEmpty(q.sortBy, "occurredAt")
	sortDir := defaultIfEmpty(q.sortDir, "desc")
	col, cast := killOrderColumn(sortBy)
	dir, op := orderDirOp(sortDir)
	hasCursor := q.after.ID != ""
	cursorVal := killCursorValue(sortBy, q.after)
	statement := `
WITH page AS MATERIALIZED (
    SELECT id, kill_id, occurred_at, solar_system_id, loss_type, killer_id, victim_id
    FROM indexer.killmails` + killFilterWhere + `
      AND (NOT $14::boolean OR (` + col + `, id) ` + op + ` ($15::` + cast + `, $16::varchar))
    ORDER BY ` + col + ` ` + dir + `, id ` + dir + `
    LIMIT $12 OFFSET $13
), page_bounds AS (
    SELECT min(occurred_at) - INTERVAL '5 seconds' AS min_at,
           max(occurred_at) + INTERVAL '30 seconds' AS max_at
    FROM page
), participants AS (
    SELECT DISTINCT p.item_id FROM page CROSS JOIN LATERAL (VALUES(killer_id), (victim_id)) AS p(item_id)
), names AS (
    SELECT e.item_id, min(NULLIF(btrim(m.name), '')) AS name, min(NULLIF(c.tribe_id, '')) AS tribe_id
    FROM participants AS p
    JOIN indexer.entities AS e ON e.tenant = $1 AND e.item_id = p.item_id
    LEFT JOIN indexer.character_identities AS c ON c.entity_id = e.id
    LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = c.entity_id
    GROUP BY e.item_id
    HAVING count(*) = 1
), victim_entities AS (
    SELECT DISTINCT p.victim_id, COALESCE(e.id, dc.entity_id) AS entity_id
    FROM page AS p
    LEFT JOIN indexer.entities AS e ON e.tenant = $1 AND e.item_id = p.victim_id
    LEFT JOIN indexer.events_entity_deleted AS dc ON dc.tenant = $1 AND dc.item_id = p.victim_id
), linked_assemblies AS (
    SELECT DISTINCT ON (p.id)
        p.id AS kill_record_id,
        d.item_id AS assembly_id,
        d.entity_id AS assembly_object_id
    FROM page AS p
    CROSS JOIN page_bounds AS pb
    JOIN victim_entities AS ve ON ve.victim_id = p.victim_id
    JOIN indexer.access_caps AS ac ON ac.owner_address = ve.entity_id
    JOIN indexer.events_entity_deleted AS d
      ON d.entity_id = ac.entity_id
     AND d.tenant = $1
     AND d.occurred_at >= pb.min_at
     AND d.occurred_at <= pb.max_at
     AND d.occurred_at BETWEEN p.occurred_at - INTERVAL '5 seconds' AND p.occurred_at + INTERVAL '30 seconds'
    ORDER BY p.id, abs(EXTRACT(EPOCH FROM (d.occurred_at - p.occurred_at))), d.entity_id
), assembly_names AS (
    SELECT DISTINCT ON (m.entity_id)
        m.entity_id,
        NULLIF(btrim(m.name), '') AS name
    FROM indexer.events_metadata_changed AS m
    CROSS JOIN page_bounds AS pb
    WHERE m.entity_id IN (SELECT assembly_object_id FROM linked_assemblies)
      AND m.occurred_at <= pb.max_at
    ORDER BY m.entity_id, m.occurred_at DESC
)
SELECT p.id, p.kill_id, p.occurred_at, p.solar_system_id, p.loss_type, p.killer_id, p.victim_id,
       k.name, v.name, k.tribe_id, v.tribe_id, la.assembly_id, la.assembly_object_id, an.name
FROM page AS p
LEFT JOIN names AS k ON k.item_id = p.killer_id
LEFT JOIN names AS v ON v.item_id = p.victim_id
LEFT JOIN linked_assemblies AS la ON la.kill_record_id = p.id
LEFT JOIN assembly_names AS an ON an.entity_id = la.assembly_object_id
ORDER BY p.` + col + ` ` + dir + `, p.id ` + dir
	args := []any{
		tenant, q.filter, q.killerID, q.victimID, q.killer, q.victim, q.from, q.to, q.killerTribeID, q.victimTribeID, q.lossType,
		q.limit + 1, pageOffset(q), hasCursor, cursorVal, q.after.ID,
	}
	return statement, args
}

func killCursorValue(sortBy string, after cursor) any {
	if sortBy != "occurredAt" {
		return after.Key
	}
	if after.At == 0 {
		return (*time.Time)(nil)
	}
	t := time.UnixMicro(after.At).UTC()
	return &t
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
