package main

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

func (db *postgresStore) overview(ctx context.Context, tenant string, w overviewWindow) (*chainOverview, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out := &chainOverview{Window: w.label, From: w.from, To: w.to}
	err := pgx.BeginTxFunc(ctx, db.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := fillOverviewKPIs(ctx, tx, tenant, w, out); err != nil {
			return err
		}
		return fillOverviewLeaderboards(ctx, tx, tenant, w, out)
	})
	if err != nil {
		return nil, err
	}
	normalizeOverviewSlices(out)
	return out, nil
}

func fillOverviewKPIs(ctx context.Context, tx pgx.Tx, tenant string, w overviewWindow, out *chainOverview) error {
	out.Freshness = queryOverviewFreshness(ctx, tx)
	var err error
	if err = queryOverviewCounts(ctx, tx, tenant, w, &out.KPIs); err != nil {
		return err
	}
	if out.KPIs.Infrastructure, err = queryOverviewInfrastructure(ctx, tx, tenant); err != nil {
		return err
	}
	out.KPIs.TotalEVE, err = queryOverviewTotalEVE(ctx, tx)
	if err != nil {
		return err
	}
	out.KPIs.EveFlow, err = queryOverviewEVEFlow(ctx, tx, w)
	return err
}

func fillOverviewLeaderboards(ctx context.Context, tx pgx.Tx, tenant string, w overviewWindow, out *chainOverview) error {
	var err error
	if out.TopKillers, err = queryOverviewFighters(ctx, tx, overviewTopKillersSQL, tenant, w.from, w.to); err != nil {
		return err
	}
	if out.TopVictims, err = queryOverviewFighters(ctx, tx, overviewTopVictimsSQL, tenant, w.from, w.to); err != nil {
		return err
	}
	if out.TopTribes, err = queryOverviewTopTribes(ctx, tx, tenant, w.from, w.to); err != nil {
		return err
	}
	if out.TopPowerTribes, err = queryOverviewPowerTribes(ctx, tx, tenant); err != nil {
		return err
	}
	return fillOverviewActivity(ctx, tx, tenant, w, out)
}

func fillOverviewActivity(ctx context.Context, tx pgx.Tx, tenant string, w overviewWindow, out *chainOverview) error {
	var err error
	if out.TopSystems, err = querySystemActivity(ctx, tx, overviewTopSystemsSQL, tenant, w.from, w.to); err != nil {
		return err
	}
	if out.RecentStructureKills, err = queryOverviewStructureKills(ctx, tx, tenant, w.from, w.to); err != nil {
		return err
	}
	if out.TribeMomentum, err = queryOverviewMomentum(ctx, tx, tenant, w.from, w.to); err != nil {
		return err
	}
	timing, err := queryCombatTiming(ctx, tx, overviewCombatHoursSQL, tenant, w.from, w.to)
	if err != nil {
		return err
	}
	out.CombatHours = timing.Hours
	out.CombatDays = timing.Days
	out.CombatHeatmap = timing.Heatmap
	if out.OpsTiming, err = queryTimingSeries(ctx, tx, overviewOpsTimingSQL, tenant, w.from, w.to); err != nil {
		return err
	}
	if out.EconomyTiming, err = queryTimingSeries(ctx, tx, overviewEconomyTimingSQL, tenant, w.from, w.to); err != nil {
		return err
	}
	return fillOverviewAlerts(ctx, tx, tenant, w, out)
}

func fillOverviewAlerts(ctx context.Context, tx pgx.Tx, tenant string, w overviewWindow, out *chainOverview) error {
	var err error
	if out.LowFuelAssemblies, err = queryLowFuelAssemblies(ctx, tx, overviewLowFuelSQL, tenant); err != nil {
		return err
	}
	out.RecentFuelSiphons, err = queryFuelSiphons(ctx, tx, overviewFuelSiphonsSQL, tenant, w.from, w.to)
	return err
}

func queryOverviewFreshness(ctx context.Context, tx pgx.Tx) *overviewFreshness {
	var (
		checkpoint int64
		tsMs       *int64
		pipelines  int64
	)
	if err := tx.QueryRow(ctx, overviewFreshnessSQL).Scan(&checkpoint, &tsMs, &pipelines); err != nil || pipelines <= 0 {
		return nil
	}
	return &overviewFreshness{
		CheckpointHi:    checkpoint,
		LatestTimestamp: millisToUTC(tsMs),
		PipelineCount:   pipelines,
	}
}

func queryOverviewCounts(ctx context.Context, tx pgx.Tx, tenant string, w overviewWindow, kpis *overviewKPIs) error {
	return tx.QueryRow(ctx, overviewCountsSQL, tenant, w.from, w.to).Scan(
		&kpis.TotalCharacters,
		&kpis.TotalTribes,
		&kpis.TotalKills,
		&kpis.ShipKills,
		&kpis.StructureKills,
		&kpis.ActiveCombatants,
		&kpis.ActiveTribes,
		&kpis.ActiveSystems,
	)
}

func queryOverviewInfrastructure(ctx context.Context, tx pgx.Tx, tenant string) (infrastructureStats, error) {
	var s infrastructureStats
	err := tx.QueryRow(ctx, overviewInfraSQL, tenant).Scan(
		&s.AssemblyCount, &s.OnlineAssemblyCount, &s.DestroyedAssemblyCount,
		&s.OpenAssemblyCount, &s.RestrictedAssemblyCount,
		&s.GeneratorCount, &s.ModuleCount, &s.FuelBayCount, &s.InventoryCount,
		&s.TotalMaxOutputMw, &s.OnlineMaxOutputMw,
		&s.TotalPowerReq, &s.TotalActiveDraw,
		&s.TotalFuelCapacity, &s.TotalFuelUsed,
		&s.TotalInventoryCapacity, &s.TotalInventoryUsed,
	)
	return s, err
}

func queryOverviewTotalEVE(ctx context.Context, tx pgx.Tx) (*characterEVE, error) {
	var (
		bal      *string
		decimals *int16
		symbol   *string
		count    int64
	)
	if err := tx.QueryRow(ctx, overviewTotalEVESQL).Scan(&bal, &decimals, &symbol, &count); err != nil {
		return nil, err
	}
	return buildCharacterEVE(bal, decimals, symbol, count), nil
}

func queryOverviewEVEFlow(ctx context.Context, tx pgx.Tx, w overviewWindow) (*eveFlowStats, error) {
	var (
		inflow, outflow, netDelta *string
		txCount                   int64
		decimals                  *int16
		symbol                    *string
	)
	if err := tx.QueryRow(ctx, overviewEVEFlowSQL, w.from, w.to).Scan(&inflow, &outflow, &netDelta, &txCount, &decimals, &symbol); err != nil {
		return nil, err
	}
	return buildEVEFlow(w.days, inflow, outflow, netDelta, txCount, decimals, symbol), nil
}

func queryOverviewFighters(ctx context.Context, tx pgx.Tx, sql, tenant string, from, to time.Time) ([]overviewKiller, error) {
	type row struct {
		ID                 string
		Name               *string
		TribeID            *string
		KillCount          int64
		LossCount          int64
		ShipKillCount      int64
		StructureKillCount int64
	}
	rows, err := queryTxRows[row](ctx, tx, sql, tenant, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]overviewKiller, len(rows))
	for i, r := range rows {
		out[i] = overviewKiller{
			ID: r.ID, Name: r.Name, TribeID: r.TribeID,
			KillCount: r.KillCount, LossCount: r.LossCount,
			ShipKillCount: r.ShipKillCount, StructureKillCount: r.StructureKillCount,
		}
	}
	return out, nil
}

func queryOverviewTopTribes(ctx context.Context, tx pgx.Tx, tenant string, from, to time.Time) ([]overviewTribe, error) {
	type row struct {
		ID                 string
		MemberCount        int64
		KillCount          int64
		LossCount          int64
		ShipKillCount      int64
		StructureKillCount int64
		OnlineMaxOutputMw  int64
	}
	rows, err := queryTxRows[row](ctx, tx, overviewTopTribesSQL, tenant, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]overviewTribe, len(rows))
	for i, r := range rows {
		out[i] = overviewTribe{
			ID: r.ID, MemberCount: r.MemberCount,
			KillCount: r.KillCount, LossCount: r.LossCount,
			ShipKillCount: r.ShipKillCount, StructureKillCount: r.StructureKillCount,
			OnlineMaxOutputMw: r.OnlineMaxOutputMw,
		}
	}
	return out, nil
}

func queryOverviewPowerTribes(ctx context.Context, tx pgx.Tx, tenant string) ([]overviewPowerTribe, error) {
	type row struct {
		ID                  string
		MemberCount         int64
		AssemblyCount       int64
		OnlineAssemblyCount int64
		OnlineMaxOutputMw   int64
		TotalMaxOutputMw    int64
	}
	rows, err := queryTxRows[row](ctx, tx, overviewPowerTribesSQL, tenant)
	if err != nil {
		return nil, err
	}
	out := make([]overviewPowerTribe, len(rows))
	for i, r := range rows {
		out[i] = overviewPowerTribe{
			ID: r.ID, MemberCount: r.MemberCount,
			AssemblyCount: r.AssemblyCount, OnlineAssemblyCount: r.OnlineAssemblyCount,
			OnlineMaxOutputMw: r.OnlineMaxOutputMw, TotalMaxOutputMw: r.TotalMaxOutputMw,
		}
	}
	return out, nil
}

func queryOverviewStructureKills(ctx context.Context, tx pgx.Tx, tenant string, from, to time.Time) ([]kill, error) {
	rows, err := queryTxRows[killRow](ctx, tx, overviewStructureKillsSQL, tenant, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]kill, len(rows))
	for i, r := range rows {
		out[i] = r.toKill()
	}
	return out, nil
}

func queryOverviewMomentum(ctx context.Context, tx pgx.Tx, tenant string, from, to time.Time) ([]overviewTribeMomentum, error) {
	type row struct {
		TribeID     string
		MemberCount int64
		Joins       int64
	}
	rows, err := queryTxRows[row](ctx, tx, overviewMomentumSQL, tenant, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]overviewTribeMomentum, len(rows))
	for i, r := range rows {
		out[i] = overviewTribeMomentum{TribeID: r.TribeID, MemberCount: r.MemberCount, Joins: r.Joins}
	}
	return out, nil
}

const overviewFreshnessSQL = `
SELECT COALESCE(max(checkpoint_hi_inclusive), 0)::bigint,
       max(timestamp_ms_hi_inclusive)::bigint,
       count(*)::bigint
FROM indexer.watermarks`

const overviewCountsSQL = `
WITH dedup AS (
    SELECT DISTINCT ON (kill_id)
           kill_id, occurred_at, solar_system_id, upper(loss_type) AS loss_type, killer_id, victim_id
    FROM indexer.killmails
    WHERE tenant = $1 AND occurred_at >= $2 AND occurred_at <= $3
    ORDER BY kill_id, occurred_at DESC, id DESC
), participants AS (
    SELECT killer_id AS item_id FROM dedup
    UNION
    SELECT victim_id AS item_id FROM dedup
), active_tribes AS (
    SELECT DISTINCT c.tribe_id
    FROM participants AS p
    JOIN indexer.entities AS e ON e.tenant = $1 AND e.item_id = p.item_id
    JOIN indexer.character_identities AS c ON c.entity_id = e.id
    WHERE c.tribe_id <> ''
)
SELECT (SELECT count(*)::bigint FROM indexer.character_identities AS c JOIN indexer.entities AS e ON e.id = c.entity_id WHERE e.tenant = $1),
       (SELECT count(DISTINCT c.tribe_id)::bigint FROM indexer.character_identities AS c JOIN indexer.entities AS e ON e.id = c.entity_id WHERE e.tenant = $1 AND c.tribe_id <> ''),
       (SELECT count(*)::bigint FROM dedup),
       (SELECT count(*) FILTER (WHERE loss_type = 'SHIP')::bigint FROM dedup),
       (SELECT count(*) FILTER (WHERE loss_type = 'STRUCTURE')::bigint FROM dedup),
       (SELECT count(*)::bigint FROM participants),
       (SELECT count(*)::bigint FROM active_tribes),
       (SELECT count(DISTINCT solar_system_id)::bigint FROM dedup)`

const overviewInfraSQL = `
WITH owned AS (
    SELECT ae.id AS entity_id, pg.id AS grid_id,
           COALESCE(pg.on_at_last_settled, false) AS online,
           ep.open AS policy_open
    FROM indexer.entities AS ae
    LEFT JOIN indexer.character_identities AS aci ON aci.entity_id = ae.id
    LEFT JOIN indexer.power_grids AS pg ON pg.entity_id = ae.id
    LEFT JOIN indexer.entity_policies AS ep ON ep.entity_id = ae.id
    WHERE ae.tenant = $1 AND aci.entity_id IS NULL
), gens AS (
    SELECT count(*)::bigint AS cnt,
           COALESCE(sum(g.max_output_mw), 0)::bigint AS total_mw,
           COALESCE(sum(g.max_output_mw) FILTER (WHERE g.online), 0)::bigint AS online_mw
    FROM owned AS o
    JOIN indexer.power_grid_generators AS g ON g.grid_id = o.grid_id
), mods AS (
    SELECT count(*)::bigint AS cnt,
           COALESCE(sum(pm.power_req), 0)::bigint AS power_req,
           COALESCE(sum(pm.active_draw_at_last_settled), 0)::bigint AS active_draw
    FROM owned AS o
    JOIN indexer.power_grid_modules AS pm ON pm.grid_id = o.grid_id
), bays AS (
    SELECT count(*)::bigint AS cnt,
           COALESCE(sum(fb.capacity), 0)::bigint AS cap,
           COALESCE(sum(GREATEST(0, trunc((fb.fuel_quantity::numeric / 1000000000.0) * fb.fuel_unit_volume::numeric))), 0)::bigint AS used
    FROM owned AS o
    JOIN indexer.power_grid_fuel_bays AS fb ON fb.grid_id = o.grid_id
), invs AS (
    SELECT count(*)::bigint AS cnt,
           COALESCE(sum(i.capacity), 0)::bigint AS cap,
           COALESCE(sum(i.used), 0)::bigint AS used
    FROM owned AS o
    JOIN indexer.inventories AS i ON i.entity_id = o.entity_id
)
SELECT (SELECT count(*)::bigint FROM owned),
       (SELECT count(*) FILTER (WHERE online)::bigint FROM owned),
       0::bigint,
       (SELECT count(*) FILTER (WHERE policy_open IS TRUE)::bigint FROM owned),
       (SELECT count(*) FILTER (WHERE policy_open IS FALSE)::bigint FROM owned),
       (SELECT cnt FROM gens),
       (SELECT cnt FROM mods),
       (SELECT cnt FROM bays),
       (SELECT cnt FROM invs),
       (SELECT total_mw FROM gens),
       (SELECT online_mw FROM gens),
       (SELECT power_req FROM mods),
       (SELECT active_draw FROM mods),
       (SELECT cap FROM bays),
       (SELECT used FROM bays),
       (SELECT cap FROM invs),
       (SELECT used FROM invs)`

const overviewTotalEVESQL = `
WITH eve_meta AS (
    SELECT decimals, symbol FROM indexer.eve_currency ORDER BY checkpoint_updated DESC LIMIT 1
), totals AS (
    SELECT sum(balance)::text AS balance_text, count(*)::bigint AS coin_count
    FROM indexer.eve_coins
)
SELECT t.balance_text, em.decimals, em.symbol, COALESCE(t.coin_count, 0)
FROM totals AS t
LEFT JOIN eve_meta AS em ON true`

const overviewEVEFlowSQL = `
WITH eve_meta AS (
    SELECT decimals, symbol FROM indexer.eve_currency ORDER BY checkpoint_updated DESC LIMIT 1
), flows AS (
    SELECT sum(amount_in)::text AS inflow,
           sum(amount_out)::text AS outflow,
           sum(net_delta)::text AS net_delta,
           count(*)::bigint AS tx_count
    FROM indexer.eve_coin_flows
    WHERE occurred_at >= $1 AND occurred_at <= $2
)
SELECT f.inflow, f.outflow, f.net_delta, f.tx_count, em.decimals, em.symbol
FROM flows AS f
LEFT JOIN eve_meta AS em ON true`

const overviewTopKillersSQL = `
WITH dedup AS (
    SELECT DISTINCT ON (kill_id)
           kill_id, upper(loss_type) AS loss_type, killer_id, victim_id
    FROM indexer.killmails
    WHERE tenant = $1 AND occurred_at >= $2 AND occurred_at <= $3
    ORDER BY kill_id, occurred_at DESC, id DESC
), kills AS (
    SELECT killer_id AS item_id,
           count(*)::bigint AS kill_count,
           count(*) FILTER (WHERE loss_type = 'SHIP')::bigint AS ship_kills,
           count(*) FILTER (WHERE loss_type = 'STRUCTURE')::bigint AS struct_kills
    FROM dedup
    GROUP BY killer_id
    ORDER BY count(*) DESC, killer_id ASC
    LIMIT 5
), losses AS (
    SELECT victim_id AS item_id, count(*)::bigint AS loss_count
    FROM dedup
    GROUP BY victim_id
)
SELECT k.item_id,
       NULLIF(btrim(m.name), ''),
       NULLIF(c.tribe_id, ''),
       k.kill_count,
       COALESCE(l.loss_count, 0),
       k.ship_kills,
       k.struct_kills
FROM kills AS k
LEFT JOIN losses AS l ON l.item_id = k.item_id
LEFT JOIN indexer.entities AS e ON e.tenant = $1 AND e.item_id = k.item_id
LEFT JOIN indexer.character_identities AS c ON c.entity_id = e.id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
ORDER BY k.kill_count DESC, k.item_id ASC`

const overviewTopVictimsSQL = `
WITH dedup AS (
    SELECT DISTINCT ON (kill_id)
           kill_id, upper(loss_type) AS loss_type, killer_id, victim_id
    FROM indexer.killmails
    WHERE tenant = $1 AND occurred_at >= $2 AND occurred_at <= $3
    ORDER BY kill_id, occurred_at DESC, id DESC
), losses AS (
    SELECT victim_id AS item_id, count(*)::bigint AS loss_count
    FROM dedup
    GROUP BY victim_id
    ORDER BY count(*) DESC, victim_id ASC
    LIMIT 5
), kills AS (
    SELECT killer_id AS item_id,
           count(*)::bigint AS kill_count,
           count(*) FILTER (WHERE loss_type = 'SHIP')::bigint AS ship_kills,
           count(*) FILTER (WHERE loss_type = 'STRUCTURE')::bigint AS struct_kills
    FROM dedup
    GROUP BY killer_id
)
SELECT l.item_id,
       NULLIF(btrim(m.name), ''),
       NULLIF(c.tribe_id, ''),
       COALESCE(k.kill_count, 0),
       l.loss_count,
       COALESCE(k.ship_kills, 0),
       COALESCE(k.struct_kills, 0)
FROM losses AS l
LEFT JOIN kills AS k ON k.item_id = l.item_id
LEFT JOIN indexer.entities AS e ON e.tenant = $1 AND e.item_id = l.item_id
LEFT JOIN indexer.character_identities AS c ON c.entity_id = e.id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
ORDER BY l.loss_count DESC, l.item_id ASC`

const overviewTopTribesSQL = `
WITH members AS (
    SELECT c.tribe_id, e.id AS entity_id, e.item_id
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id <> ''
), member_counts AS (
    SELECT tribe_id, count(*)::bigint AS member_count FROM members GROUP BY tribe_id
), dedup AS (
    SELECT DISTINCT ON (kill_id)
           kill_id, upper(loss_type) AS loss_type, killer_id, victim_id
    FROM indexer.killmails
    WHERE tenant = $1 AND occurred_at >= $2 AND occurred_at <= $3
    ORDER BY kill_id, occurred_at DESC, id DESC
), kills AS (
    SELECT m.tribe_id,
           count(*)::bigint AS kill_count,
           count(*) FILTER (WHERE d.loss_type = 'SHIP')::bigint AS ship_kills,
           count(*) FILTER (WHERE d.loss_type = 'STRUCTURE')::bigint AS struct_kills
    FROM dedup AS d
    JOIN members AS m ON m.item_id = d.killer_id
    GROUP BY m.tribe_id
), losses AS (
    SELECT m.tribe_id, count(*)::bigint AS loss_count
    FROM dedup AS d
    JOIN members AS m ON m.item_id = d.victim_id
    GROUP BY m.tribe_id
), gen_totals AS (
    SELECT grid_id, COALESCE(sum(max_output_mw) FILTER (WHERE online), 0)::bigint AS online_mw
    FROM indexer.power_grid_generators
    GROUP BY grid_id
), power AS (
    SELECT m.tribe_id, COALESCE(sum(gt.online_mw), 0)::bigint AS online_mw
    FROM indexer.entities AS ae
    LEFT JOIN indexer.character_identities AS aci ON aci.entity_id = ae.id
    JOIN indexer.access_caps AS ac ON ac.id = ae.access_cap_id
    JOIN members AS m ON m.entity_id = ac.owner_address
    LEFT JOIN indexer.power_grids AS pg ON pg.entity_id = ae.id
    LEFT JOIN gen_totals AS gt ON gt.grid_id = pg.id
    WHERE ae.tenant = $1 AND aci.entity_id IS NULL
    GROUP BY m.tribe_id
)
SELECT k.tribe_id,
       mc.member_count,
       k.kill_count,
       COALESCE(l.loss_count, 0),
       k.ship_kills,
       k.struct_kills,
       COALESCE(p.online_mw, 0)
FROM kills AS k
JOIN member_counts AS mc ON mc.tribe_id = k.tribe_id
LEFT JOIN losses AS l ON l.tribe_id = k.tribe_id
LEFT JOIN power AS p ON p.tribe_id = k.tribe_id
ORDER BY k.kill_count DESC, COALESCE(l.loss_count, 0) ASC, k.tribe_id ASC
LIMIT 5`

const overviewPowerTribesSQL = `
WITH members AS (
    SELECT c.tribe_id, e.id AS entity_id
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id <> ''
), member_counts AS (
    SELECT tribe_id, count(*)::bigint AS member_count FROM members GROUP BY tribe_id
), gen_totals AS (
    SELECT grid_id,
           COALESCE(sum(max_output_mw), 0)::bigint AS total_mw,
           COALESCE(sum(max_output_mw) FILTER (WHERE online), 0)::bigint AS online_mw
    FROM indexer.power_grid_generators
    GROUP BY grid_id
), power AS (
    SELECT m.tribe_id,
           count(*)::bigint AS assembly_count,
           count(*) FILTER (WHERE pg.on_at_last_settled)::bigint AS online_count,
           COALESCE(sum(gt.online_mw), 0)::bigint AS online_mw,
           COALESCE(sum(gt.total_mw), 0)::bigint AS total_mw
    FROM indexer.entities AS ae
    LEFT JOIN indexer.character_identities AS aci ON aci.entity_id = ae.id
    JOIN indexer.access_caps AS ac ON ac.id = ae.access_cap_id
    JOIN members AS m ON m.entity_id = ac.owner_address
    LEFT JOIN indexer.power_grids AS pg ON pg.entity_id = ae.id
    LEFT JOIN gen_totals AS gt ON gt.grid_id = pg.id
    WHERE ae.tenant = $1 AND aci.entity_id IS NULL
    GROUP BY m.tribe_id
)
SELECT p.tribe_id,
       mc.member_count,
       p.assembly_count,
       p.online_count,
       p.online_mw,
       p.total_mw
FROM power AS p
JOIN member_counts AS mc ON mc.tribe_id = p.tribe_id
ORDER BY p.online_mw DESC, p.total_mw DESC, p.assembly_count DESC, p.tribe_id ASC
LIMIT 5`

const overviewTopSystemsSQL = `
WITH dedup AS (
    SELECT DISTINCT ON (kill_id)
           kill_id, solar_system_id, upper(loss_type) AS loss_type
    FROM indexer.killmails
    WHERE tenant = $1 AND occurred_at >= $2 AND occurred_at <= $3
    ORDER BY kill_id, occurred_at DESC, id DESC
)
SELECT solar_system_id,
       count(*)::bigint,
       0::bigint,
       count(*) FILTER (WHERE loss_type = 'SHIP')::bigint,
       count(*) FILTER (WHERE loss_type = 'STRUCTURE')::bigint
FROM dedup
GROUP BY solar_system_id
ORDER BY count(*) DESC, solar_system_id ASC
LIMIT 5`

const overviewStructureKillsSQL = `
WITH page AS MATERIALIZED (
    SELECT DISTINCT ON (kill_id)
           id, kill_id, occurred_at, solar_system_id, loss_type, killer_id, victim_id
    FROM indexer.killmails
    WHERE tenant = $1 AND upper(loss_type) = 'STRUCTURE'
      AND occurred_at >= $2 AND occurred_at <= $3
    ORDER BY kill_id, occurred_at DESC, id DESC
), recent AS (
    SELECT * FROM page ORDER BY occurred_at DESC, id DESC LIMIT 5
), page_bounds AS (
    SELECT min(occurred_at) - INTERVAL '5 seconds' AS min_at,
           max(occurred_at) + INTERVAL '30 seconds' AS max_at
    FROM recent
), participants AS (
    SELECT DISTINCT p.item_id FROM recent CROSS JOIN LATERAL (VALUES(killer_id), (victim_id)) AS p(item_id)
), names AS (
    SELECT e.item_id, min(NULLIF(btrim(m.name), '')) AS name, min(NULLIF(c.tribe_id, '')) AS tribe_id
    FROM participants AS p
    JOIN indexer.entities AS e ON e.tenant = $1 AND e.item_id = p.item_id
    LEFT JOIN indexer.character_identities AS c ON c.entity_id = e.id
    LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = c.entity_id
    GROUP BY e.item_id
    HAVING count(*) = 1
), victim_entities AS (
    SELECT DISTINCT r.victim_id, COALESCE(e.id, dc.entity_id) AS entity_id
    FROM recent AS r
    LEFT JOIN indexer.entities AS e ON e.tenant = $1 AND e.item_id = r.victim_id
    LEFT JOIN indexer.events_entity_deleted AS dc ON dc.tenant = $1 AND dc.item_id = r.victim_id
), linked_assemblies AS (
    SELECT DISTINCT ON (r.id)
        r.id AS kill_record_id,
        d.item_id AS assembly_id,
        d.entity_id AS assembly_object_id
    FROM recent AS r
    CROSS JOIN page_bounds AS pb
    JOIN victim_entities AS ve ON ve.victim_id = r.victim_id
    JOIN indexer.access_caps AS ac ON ac.owner_address = ve.entity_id
    JOIN indexer.events_entity_deleted AS d
      ON d.entity_id = ac.entity_id
     AND d.tenant = $1
     AND d.occurred_at >= pb.min_at
     AND d.occurred_at <= pb.max_at
     AND d.occurred_at BETWEEN r.occurred_at - INTERVAL '5 seconds' AND r.occurred_at + INTERVAL '30 seconds'
    ORDER BY r.id, abs(EXTRACT(EPOCH FROM (d.occurred_at - r.occurred_at))), d.entity_id
), assembly_names AS (
    SELECT DISTINCT ON (m.entity_id) m.entity_id, NULLIF(btrim(m.name), '') AS name
    FROM indexer.events_metadata_changed AS m
    CROSS JOIN page_bounds AS pb
    WHERE m.entity_id IN (SELECT assembly_object_id FROM linked_assemblies)
      AND m.occurred_at <= pb.max_at
    ORDER BY m.entity_id, m.occurred_at DESC
)
SELECT r.id, r.kill_id, r.occurred_at, r.solar_system_id, r.loss_type, r.killer_id, r.victim_id,
       k.name, v.name, k.tribe_id, v.tribe_id, la.assembly_id, la.assembly_object_id, an.name
FROM recent AS r
LEFT JOIN names AS k ON k.item_id = r.killer_id
LEFT JOIN names AS v ON v.item_id = r.victim_id
LEFT JOIN linked_assemblies AS la ON la.kill_record_id = r.id
LEFT JOIN assembly_names AS an ON an.entity_id = la.assembly_object_id
ORDER BY r.occurred_at DESC, r.id DESC`

const overviewMomentumSQL = `
WITH member_counts AS (
    SELECT c.tribe_id, count(*)::bigint AS member_count
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id <> ''
    GROUP BY c.tribe_id
), joins AS (
    SELECT tribe_id, count(DISTINCT character_id)::bigint AS join_count
    FROM (
        SELECT tribe_id, character_id
        FROM indexer.events_character_created
        WHERE tenant = $1 AND tribe_id <> '' AND occurred_at >= $2 AND occurred_at <= $3
        UNION ALL
        SELECT tribe_id, character_id
        FROM indexer.events_character_updated
        WHERE tenant = $1 AND tribe_id <> '' AND occurred_at >= $2 AND occurred_at <= $3
    ) AS j
    GROUP BY tribe_id
)
SELECT j.tribe_id,
       COALESCE(mc.member_count, 0),
       j.join_count
FROM joins AS j
LEFT JOIN member_counts AS mc ON mc.tribe_id = j.tribe_id
ORDER BY j.join_count DESC, COALESCE(mc.member_count, 0) DESC, j.tribe_id ASC
LIMIT 5`

const overviewCombatHoursSQL = `
WITH dedup AS (
    SELECT DISTINCT ON (kill_id) kill_id, occurred_at
    FROM indexer.killmails
    WHERE tenant = $1 AND occurred_at >= $2 AND occurred_at <= $3
    ORDER BY kill_id, occurred_at DESC, id DESC
)
SELECT (EXTRACT(ISODOW FROM occurred_at AT TIME ZONE 'UTC')::int - 1),
       EXTRACT(HOUR FROM occurred_at AT TIME ZONE 'UTC')::int,
       count(*)::bigint
FROM dedup
GROUP BY 1, 2
ORDER BY 1, 2`
