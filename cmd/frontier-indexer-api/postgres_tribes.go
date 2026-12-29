package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type tribeRow struct {
	ID                   string
	MemberCount          int64
	AssemblyCount        int64
	OnlineAssemblyCount  int64
	TotalMaxOutputMw     int64
	OnlineMaxOutputMw    int64
	ActiveCombatantCount int64
	KillCount            int64
	LossCount            int64
	ManifestCount        int64
	EVEBalance           *string
	EVEDecimals          *int16
	EVESymbol            *string
	EVECoinCount         int64
}

func (r tribeRow) toTribe() tribe {
	return tribe{
		ID:                   r.ID,
		MemberCount:          r.MemberCount,
		AssemblyCount:        r.AssemblyCount,
		OnlineAssemblyCount:  r.OnlineAssemblyCount,
		TotalMaxOutputMw:     r.TotalMaxOutputMw,
		OnlineMaxOutputMw:    r.OnlineMaxOutputMw,
		ActiveCombatantCount: r.ActiveCombatantCount,
		KillCount:            r.KillCount,
		LossCount:            r.LossCount,
		ManifestCount:        r.ManifestCount,
		EVE:                  buildCharacterEVE(r.EVEBalance, r.EVEDecimals, r.EVESymbol, r.EVECoinCount),
	}
}

const tribeBaseCTEs = `
WITH tribe_members AS (
    SELECT c.tribe_id, e.id AS entity_id, e.item_id, c.owner_address
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id <> ''
      AND ($2::varchar = '' OR c.tribe_id = $2)
), member_counts AS (
    SELECT tribe_id, count(*)::bigint AS member_count
    FROM tribe_members
    GROUP BY tribe_id
), gen_totals AS (
    SELECT grid_id,
           COALESCE(sum(max_output_mw), 0)::bigint AS total_mw,
           COALESCE(sum(max_output_mw) FILTER (WHERE online), 0)::bigint AS online_mw
    FROM indexer.power_grid_generators
    GROUP BY grid_id
), assembly_counts AS (
    SELECT tm.tribe_id,
           count(*)::bigint AS assembly_count,
           count(*) FILTER (WHERE pg.on_at_last_settled)::bigint AS online_assembly_count,
           COALESCE(sum(gt.total_mw), 0)::bigint AS total_max_output_mw,
           COALESCE(sum(gt.online_mw), 0)::bigint AS online_max_output_mw
    FROM indexer.entities AS ae
    LEFT JOIN indexer.character_identities AS aci ON aci.entity_id = ae.id
    JOIN indexer.access_caps AS ac ON ac.id = ae.access_cap_id
    JOIN tribe_members AS tm ON tm.entity_id = ac.owner_address
    LEFT JOIN indexer.power_grids AS pg ON pg.entity_id = ae.id
    LEFT JOIN gen_totals AS gt ON gt.grid_id = pg.id
    WHERE ae.tenant = $1 AND aci.entity_id IS NULL
    GROUP BY tm.tribe_id
), active_combatants AS (
    SELECT tribe_id, count(DISTINCT item_id)::bigint AS active_combatant_count
    FROM (
        SELECT tm.tribe_id, tm.item_id
        FROM indexer.killmails AS k
        JOIN tribe_members AS tm ON tm.item_id = k.killer_id
        WHERE k.tenant = $1
        UNION ALL
        SELECT tm.tribe_id, tm.item_id
        FROM indexer.killmails AS k
        JOIN tribe_members AS tm ON tm.item_id = k.victim_id
        WHERE k.tenant = $1
    ) AS ac
    GROUP BY tribe_id
), kill_counts AS (
    SELECT tm.tribe_id, count(DISTINCT k.kill_id)::bigint AS kill_count
    FROM indexer.killmails AS k
    JOIN tribe_members AS tm ON tm.item_id = k.killer_id
    WHERE k.tenant = $1
    GROUP BY tm.tribe_id
), loss_counts AS (
    SELECT tm.tribe_id, count(DISTINCT k.kill_id)::bigint AS loss_count
    FROM indexer.killmails AS k
    JOIN tribe_members AS tm ON tm.item_id = k.victim_id
    WHERE k.tenant = $1
    GROUP BY tm.tribe_id
), manifest_counts AS (
    SELECT tribe_id, count(DISTINCT manifest_id)::bigint AS manifest_count
    FROM (
        SELECT tm.tribe_id, cap.manifest_id
        FROM tribe_members AS tm
        JOIN indexer.manifest_caps AS cap ON cap.owner_address = tm.owner_address
        JOIN indexer.manifests AS m ON m.id = cap.manifest_id
        UNION ALL
        SELECT tm.tribe_id, mc.manifest_id
        FROM tribe_members AS tm
        JOIN indexer.manifest_characters AS mc ON mc.character_id = tm.entity_id
        JOIN indexer.manifests AS m ON m.id = mc.manifest_id
    ) AS u
    GROUP BY tribe_id
), eve_meta AS (
    SELECT decimals, symbol
    FROM indexer.eve_currency
    ORDER BY checkpoint_updated DESC
    LIMIT 1
), eve_balances AS (
    SELECT w.tribe_id, sum(ec.balance) AS balance_num, sum(ec.balance)::text AS balance_text, count(*)::bigint AS coin_count
    FROM (SELECT DISTINCT tribe_id, owner_address FROM tribe_members WHERE owner_address <> '') AS w
    JOIN indexer.eve_coins AS ec ON ec.owner_address = w.owner_address
    GROUP BY w.tribe_id
)`

const tribeSelectFromSQL = `
FROM member_counts AS mc
LEFT JOIN assembly_counts AS ac ON ac.tribe_id = mc.tribe_id
LEFT JOIN active_combatants AS act ON act.tribe_id = mc.tribe_id
LEFT JOIN kill_counts AS kc ON kc.tribe_id = mc.tribe_id
LEFT JOIN loss_counts AS lc ON lc.tribe_id = mc.tribe_id
LEFT JOIN manifest_counts AS mnc ON mnc.tribe_id = mc.tribe_id
LEFT JOIN eve_balances AS eb ON eb.tribe_id = mc.tribe_id
LEFT JOIN eve_meta AS em ON true`

func (db *postgresStore) tribes(ctx context.Context, tenant string, q pageQuery) ([]tribe, int64, error) {
	countSQL, countArgs := buildTribesCountQuery(tenant, q)
	listSQL, listArgs := buildTribesQuery(tenant, q)
	rows, total, err := queryPage[tribeRow](ctx, db, countSQL, countArgs, listSQL, listArgs)
	if err != nil {
		return nil, 0, err
	}
	items := make([]tribe, len(rows))
	for i, row := range rows {
		items[i] = row.toTribe()
	}
	return items, total, nil
}

func buildTribesCountQuery(tenant string, q pageQuery) (string, []any) {
	statement := `SELECT count(DISTINCT c.tribe_id)::bigint
FROM indexer.character_identities AS c
JOIN indexer.entities AS e ON e.id = c.entity_id
WHERE e.tenant = $1 AND c.tribe_id <> ''
  AND ($2::varchar = '' OR c.tribe_id = $2)`
	return statement, []any{tenant, q.tribeID}
}

func buildTribesQuery(tenant string, q pageQuery) (string, []any) {
	sortBy := defaultIfEmpty(q.sortBy, "memberCount")
	sortDir := defaultIfEmpty(q.sortDir, "desc")
	order := tribeOrderSQL(sortBy, sortDir)
	hasCursor := q.after.ID != ""
	statement := tribeBaseCTEs + `
SELECT mc.tribe_id, mc.member_count,
       COALESCE(ac.assembly_count, 0),
       COALESCE(ac.online_assembly_count, 0),
       COALESCE(ac.total_max_output_mw, 0),
       COALESCE(ac.online_max_output_mw, 0),
       COALESCE(act.active_combatant_count, 0),
       COALESCE(kc.kill_count, 0),
       COALESCE(lc.loss_count, 0),
       COALESCE(mnc.manifest_count, 0),
       eb.balance_text, em.decimals, em.symbol, COALESCE(eb.coin_count, 0)
` + tribeSelectFromSQL + `
WHERE (NOT $5::boolean OR ` + order.after + `)
ORDER BY ` + order.orderBy + `
LIMIT $3 OFFSET $4`
	args := []any{tenant, q.tribeID, q.limit + 1, pageOffset(q), hasCursor, q.after.ID}
	return statement, appendTribeCursorArgs(args, sortBy, q.after)
}

func appendTribeCursorArgs(args []any, sortBy string, after cursor) []any {
	switch sortBy {
	case "id":
		return args
	case "eveBalance":
		return append(args, defaultIfEmpty(after.Key, "0"), after.Null)
	default:
		return append(args, defaultIfEmpty(after.Key, "0"))
	}
}

func tribeOrderSQL(sortBy, sortDir string) orderClause {
	dir, op := orderDirOp(sortDir)
	switch sortBy {
	case "id":
		return orderClause{after: "mc.tribe_id " + op + " $6::varchar", orderBy: "mc.tribe_id " + dir}
	case "assemblyCount":
		return tribeDirectOrder("COALESCE(ac.assembly_count, 0)", dir, op)
	case "onlineMaxOutputMw":
		return tribeDirectOrder("COALESCE(ac.online_max_output_mw, 0)", dir, op)
	case "activeCombatantCount":
		return tribeDirectOrder("COALESCE(act.active_combatant_count, 0)", dir, op)
	case "killCount":
		return tribeDirectOrder("COALESCE(kc.kill_count, 0)", dir, op)
	case "lossCount":
		return tribeDirectOrder("COALESCE(lc.loss_count, 0)", dir, op)
	case "manifestCount":
		return tribeDirectOrder("COALESCE(mnc.manifest_count, 0)", dir, op)
	case "eveBalance":
		return orderClause{
			after: "((eb.balance_num IS NULL) > $8::boolean OR ((eb.balance_num IS NULL) = $8::boolean AND " +
				"(COALESCE(eb.balance_num, 0), mc.tribe_id) " + op + " ($7::numeric, $6::varchar)))",
			orderBy: "(eb.balance_num IS NULL) ASC, COALESCE(eb.balance_num, 0) " + dir + ", mc.tribe_id ASC",
		}
	default:
		return tribeDirectOrder("mc.member_count", dir, op)
	}
}

func tribeDirectOrder(keyExpr, dir, op string) orderClause {
	return orderClause{
		after:   "(" + keyExpr + ", mc.tribe_id) " + op + " ($7::bigint, $6::varchar)",
		orderBy: keyExpr + " " + dir + ", mc.tribe_id ASC",
	}
}

func (db *postgresStore) tribeDetail(ctx context.Context, tenant, tribeID string) (*tribeDetail, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var detail *tribeDetail
	err := pgx.BeginTxFunc(ctx, db.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		summary, err := loadTribeSummary(ctx, tx, tenant, tribeID)
		if err != nil {
			return err
		}
		detail = &tribeDetail{
			ID: summary.ID, MemberCount: summary.MemberCount, AssemblyCount: summary.AssemblyCount,
			KillCount: summary.KillCount, LossCount: summary.LossCount,
			ManifestCount: summary.ManifestCount, EVE: summary.EVE,
		}
		return fillTribeCollections(ctx, tx, tenant, tribeID, detail)
	})
	if err != nil {
		return nil, err
	}
	normalizeTribeDetailSlices(detail)
	return detail, nil
}

func loadTribeSummary(ctx context.Context, tx pgx.Tx, tenant, tribeID string) (tribe, error) {
	sql, args := buildTribesQuery(tenant, pageQuery{limit: 1, tribeID: tribeID, sortBy: "id", sortDir: "asc"})
	var r tribeRow
	err := tx.QueryRow(ctx, sql, args...).Scan(
		&r.ID, &r.MemberCount, &r.AssemblyCount,
		&r.OnlineAssemblyCount, &r.TotalMaxOutputMw, &r.OnlineMaxOutputMw, &r.ActiveCombatantCount,
		&r.KillCount, &r.LossCount, &r.ManifestCount,
		&r.EVEBalance, &r.EVEDecimals, &r.EVESymbol, &r.EVECoinCount,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return tribe{}, errNotFound
	}
	return r.toTribe(), err
}

func fillTribeCollections(ctx context.Context, tx pgx.Tx, tenant, tribeID string, d *tribeDetail) error {
	var err error
	if d.Members, err = loadCharacterList(ctx, tx, tenant, pageQuery{limit: detailListLimit, tribeID: tribeID, sortBy: "assemblyCount", sortDir: "desc"}); err != nil {
		return err
	}
	if d.Assemblies, err = loadAssemblyList(ctx, tx, tenant, pageQuery{limit: detailListLimit, tribeID: tribeID, sortBy: "lastSettledAt", sortDir: "desc"}); err != nil {
		return err
	}
	if d.Manifests, err = loadManifestList(ctx, tx, tenant, pageQuery{limit: detailListLimit, tribeID: tribeID, sortBy: "memberCount", sortDir: "desc"}); err != nil {
		return err
	}
	if d.Kills, err = loadKillList(ctx, tx, tenant, pageQuery{limit: detailListLimit, killerTribeID: tribeID, sortBy: "occurredAt", sortDir: "desc"}); err != nil {
		return err
	}
	if d.Losses, err = loadKillList(ctx, tx, tenant, pageQuery{limit: detailListLimit, victimTribeID: tribeID, sortBy: "occurredAt", sortDir: "desc"}); err != nil {
		return err
	}
	return fillTribeInsights(ctx, tx, tenant, tribeID, d)
}

func capRows[T any](items []T, limit int) []T {
	if len(items) > limit {
		return items[:limit]
	}
	return items
}

func loadCharacterList(ctx context.Context, tx pgx.Tx, tenant string, q pageQuery) ([]character, error) {
	sql, args := buildCharactersQuery(tenant, q)
	rows, err := queryTxRows[characterRow](ctx, tx, sql, args...)
	if err != nil {
		return nil, err
	}
	rows = capRows(rows, q.limit)
	out := make([]character, len(rows))
	for i, r := range rows {
		out[i] = r.toCharacter()
	}
	return out, nil
}

func loadAssemblyList(ctx context.Context, tx pgx.Tx, tenant string, q pageQuery) ([]assembly, error) {
	sql, args := buildAssembliesQuery(tenant, q)
	rows, err := queryTxRows[assemblyRow](ctx, tx, sql, args...)
	if err != nil {
		return nil, err
	}
	rows = capRows(rows, q.limit)
	out := make([]assembly, len(rows))
	for i, r := range rows {
		out[i] = r.toAssembly()
	}
	return out, nil
}

func loadManifestList(ctx context.Context, tx pgx.Tx, tenant string, q pageQuery) ([]manifest, error) {
	sql, args := buildManifestsQuery(tenant, q)
	rows, err := queryTxRows[manifestRow](ctx, tx, sql, args...)
	if err != nil {
		return nil, err
	}
	rows = capRows(rows, q.limit)
	out := make([]manifest, len(rows))
	for i, r := range rows {
		out[i] = r.toManifest()
	}
	return out, nil
}

func loadKillList(ctx context.Context, tx pgx.Tx, tenant string, q pageQuery) ([]kill, error) {
	sql, args := buildKillsQuery(tenant, q)
	rows, err := queryTxRows[killRow](ctx, tx, sql, args...)
	if err != nil {
		return nil, err
	}
	rows = capRows(rows, q.limit)
	out := make([]kill, len(rows))
	for i, r := range rows {
		out[i] = r.toKill()
	}
	return out, nil
}
