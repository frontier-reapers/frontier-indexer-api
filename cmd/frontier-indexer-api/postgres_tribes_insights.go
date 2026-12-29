package main

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func fillTribeInsights(ctx context.Context, tx pgx.Tx, tenant, tribeID string, d *tribeDetail) error {
	var err error
	if d.Combat, err = queryTribeCombatStats(ctx, tx, tenant, tribeID); err != nil {
		return err
	}
	if d.Infrastructure, err = queryTribeInfrastructure(ctx, tx, tenant, tribeID); err != nil {
		return err
	}
	if d.Roster, err = queryTribeRosterStats(ctx, tx, tenant, tribeID); err != nil {
		return err
	}
	if d.ModuleMix, err = queryModuleMix(ctx, tx, tribeModuleMixSQL, tenant, tribeID); err != nil {
		return err
	}
	return fillTribeSocialAndFlow(ctx, tx, tenant, tribeID, d)
}

func fillTribeSocialAndFlow(ctx context.Context, tx pgx.Tx, tenant, tribeID string, d *tribeDetail) error {
	var err error
	if d.TopSystems, err = querySystemActivity(ctx, tx, tribeTopSystemsSQL, tenant, tribeID); err != nil {
		return err
	}
	if d.RivalTribes, err = queryTribeRivals(ctx, tx, tenant, tribeID); err != nil {
		return err
	}
	if d.ManifestAllies, err = queryManifestRelations(ctx, tx, tribeManifestAlliesSQL, tenant, tribeID); err != nil {
		return err
	}
	timing, err := queryCombatTiming(ctx, tx, tribeCombatHoursSQL, tenant, tribeID)
	if err != nil {
		return err
	}
	d.CombatHours = timing.Hours
	d.CombatDays = timing.Days
	d.CombatHeatmap = timing.Heatmap
	if d.OpsTiming, err = queryTimingSeries(ctx, tx, tribeOpsTimingSQL, tenant, tribeID); err != nil {
		return err
	}
	if d.EconomyTiming, err = queryTimingSeries(ctx, tx, tribeEconomyTimingSQL, tenant, tribeID); err != nil {
		return err
	}
	if d.EveFlow, err = queryEVEFlow(ctx, tx, tribeEVEFlowSQL, tenant, tribeID); err != nil {
		return err
	}
	return fillTribeAlertsAndFlows(ctx, tx, tenant, tribeID, d)
}

func fillTribeAlertsAndFlows(ctx context.Context, tx pgx.Tx, tenant, tribeID string, d *tribeDetail) error {
	var err error
	if d.EveCounterparties, err = queryEVECounterparties(ctx, tx, tribeEVECounterpartiesSQL, tenant, tribeID); err != nil {
		return err
	}
	if d.LowFuelAssemblies, err = queryLowFuelAssemblies(ctx, tx, tribeLowFuelSQL, tenant, tribeID); err != nil {
		return err
	}
	d.RecentFuelSiphons, err = queryFuelSiphons(ctx, tx, tribeFuelSiphonsSQL, tenant, tribeID)
	return err
}

func queryTribeCombatStats(ctx context.Context, tx pgx.Tx, tenant, tribeID string) (combatStats, error) {
	var c combatStats
	err := tx.QueryRow(ctx, tribeCombatStatsSQL, tenant, tribeID).Scan(
		&c.KillCount, &c.LossCount,
		&c.ShipKillCount, &c.StructureKillCount,
		&c.ShipLossCount, &c.StructureLossCount,
		&c.RecentKillCount, &c.RecentLossCount,
		&c.LastCombatAt,
	)
	if c.LastCombatAt != nil {
		utc := c.LastCombatAt.UTC()
		c.LastCombatAt = &utc
	}
	return c, err
}

func queryTribeInfrastructure(ctx context.Context, tx pgx.Tx, tenant, tribeID string) (infrastructureStats, error) {
	var s infrastructureStats
	err := tx.QueryRow(ctx, tribeInfraSQL, tenant, tribeID).Scan(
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

func queryTribeRosterStats(ctx context.Context, tx pgx.Tx, tenant, tribeID string) (tribeRosterStats, error) {
	var r tribeRosterStats
	err := tx.QueryRow(ctx, tribeRosterSQL, tenant, tribeID).Scan(
		&r.ActiveCombatantCount,
		&r.RecentActiveCombatantCount,
		&r.Joins30d,
		&r.TopWalletSharePct,
	)
	return r, err
}

func queryTribeRivals(ctx context.Context, tx pgx.Tx, tenant, tribeID string) ([]tribeRivalItem, error) {
	type row struct {
		TribeID   string
		KillCount int64
		LossCount int64
	}
	rows, err := queryTxRows[row](ctx, tx, tribeRivalsSQL, tenant, tribeID)
	if err != nil {
		return nil, err
	}
	out := make([]tribeRivalItem, len(rows))
	for i, r := range rows {
		out[i] = tribeRivalItem{TribeID: r.TribeID, KillCount: r.KillCount, LossCount: r.LossCount}
	}
	return out, nil
}

const tribeCombatStatsSQL = `
WITH members AS (
    SELECT e.item_id
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id = $2
), kills AS (
    SELECT DISTINCT ON (k.kill_id)
           k.kill_id, k.occurred_at, upper(k.loss_type) AS loss_type
    FROM indexer.killmails AS k
    JOIN members AS m ON m.item_id = k.killer_id
    WHERE k.tenant = $1
    ORDER BY k.kill_id, k.occurred_at DESC, k.id DESC
), losses AS (
    SELECT DISTINCT ON (k.kill_id)
           k.kill_id, k.occurred_at, upper(k.loss_type) AS loss_type
    FROM indexer.killmails AS k
    JOIN members AS m ON m.item_id = k.victim_id
    WHERE k.tenant = $1
    ORDER BY k.kill_id, k.occurred_at DESC, k.id DESC
)
SELECT (SELECT count(*)::bigint FROM kills),
       (SELECT count(*)::bigint FROM losses),
       (SELECT count(*) FILTER (WHERE loss_type = 'SHIP')::bigint FROM kills),
       (SELECT count(*) FILTER (WHERE loss_type = 'STRUCTURE')::bigint FROM kills),
       (SELECT count(*) FILTER (WHERE loss_type = 'SHIP')::bigint FROM losses),
       (SELECT count(*) FILTER (WHERE loss_type = 'STRUCTURE')::bigint FROM losses),
       (SELECT count(*) FILTER (WHERE occurred_at >= now() - INTERVAL '7 days')::bigint FROM kills),
       (SELECT count(*) FILTER (WHERE occurred_at >= now() - INTERVAL '7 days')::bigint FROM losses),
       GREATEST((SELECT max(occurred_at) FROM kills), (SELECT max(occurred_at) FROM losses))`

const tribeInfraSQL = `
WITH members AS (
    SELECT e.id AS entity_id
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id = $2
), owned AS (
    SELECT ae.id AS entity_id, pg.id AS grid_id,
           COALESCE(pg.on_at_last_settled, false) AS online,
           ep.open AS policy_open
    FROM indexer.entities AS ae
    LEFT JOIN indexer.character_identities AS aci ON aci.entity_id = ae.id
    JOIN indexer.access_caps AS ac ON ac.id = ae.access_cap_id
    JOIN members AS m ON m.entity_id = ac.owner_address
    LEFT JOIN indexer.power_grids AS pg ON pg.entity_id = ae.id
    LEFT JOIN indexer.entity_policies AS ep ON ep.entity_id = ae.id
    WHERE ae.tenant = $1 AND aci.entity_id IS NULL
), destroyed AS (
    SELECT count(DISTINCT d.entity_id)::bigint AS cnt
    FROM indexer.events_entity_deleted AS d
    JOIN indexer.access_caps AS ac ON ac.entity_id = d.entity_id
    JOIN members AS m ON m.entity_id = ac.owner_address
    WHERE d.tenant = $1
      AND NOT EXISTS (
          SELECT 1 FROM indexer.events_character_created AS cc
          WHERE cc.tenant = $1 AND cc.character_id = d.entity_id
      )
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
       (SELECT cnt FROM destroyed),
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

const tribeRosterSQL = `
WITH members AS (
    SELECT e.item_id, c.owner_address
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id = $2
), combat_events AS (
    SELECT m.item_id, k.occurred_at
    FROM indexer.killmails AS k
    JOIN members AS m ON m.item_id = k.killer_id
    WHERE k.tenant = $1
    UNION ALL
    SELECT m.item_id, k.occurred_at
    FROM indexer.killmails AS k
    JOIN members AS m ON m.item_id = k.victim_id
    WHERE k.tenant = $1
), joins AS (
    SELECT count(DISTINCT character_id)::bigint AS cnt
    FROM (
        SELECT character_id FROM indexer.events_character_created
        WHERE tenant = $1 AND tribe_id = $2 AND occurred_at >= now() - INTERVAL '30 days'
        UNION ALL
        SELECT character_id FROM indexer.events_character_updated
        WHERE tenant = $1 AND tribe_id = $2 AND occurred_at >= now() - INTERVAL '30 days'
    ) AS j
), wallets AS (
    SELECT ec.owner_address, sum(ec.balance) AS bal
    FROM (SELECT DISTINCT owner_address FROM members WHERE owner_address <> '') AS w
    JOIN indexer.eve_coins AS ec ON ec.owner_address = w.owner_address
    GROUP BY ec.owner_address
)
SELECT (SELECT count(DISTINCT item_id)::bigint FROM combat_events),
       (SELECT count(DISTINCT item_id) FILTER (WHERE occurred_at >= now() - INTERVAL '30 days')::bigint FROM combat_events),
       (SELECT cnt FROM joins),
       (SELECT CASE WHEN sum(bal) > 0 THEN round((max(bal) * 100.0 / sum(bal))::numeric, 2)::double precision ELSE NULL END FROM wallets)`

const tribeModuleMixSQL = `
WITH members AS (
    SELECT e.id AS entity_id
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id = $2
), owned AS (
    SELECT ae.id AS entity_id, pg.id AS grid_id
    FROM indexer.entities AS ae
    LEFT JOIN indexer.character_identities AS aci ON aci.entity_id = ae.id
    JOIN indexer.access_caps AS ac ON ac.id = ae.access_cap_id
    JOIN members AS m ON m.entity_id = ac.owner_address
    LEFT JOIN indexer.power_grids AS pg ON pg.entity_id = ae.id
    WHERE ae.tenant = $1 AND aci.entity_id IS NULL
)
SELECT gm.type_id,
       count(*)::bigint,
       COALESCE(sum(pm.power_req), 0)::bigint,
       COALESCE(sum(pm.active_draw_at_last_settled), 0)::bigint
FROM owned AS o
JOIN indexer.generic_modules AS gm ON gm.entity_id = o.entity_id
LEFT JOIN indexer.power_grid_modules AS pm ON pm.grid_id = o.grid_id AND pm.module_id = gm.component_id
GROUP BY gm.type_id
ORDER BY count(*) DESC, gm.type_id ASC
LIMIT 15`

const tribeTopSystemsSQL = `
WITH members AS (
    SELECT e.item_id
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id = $2
), kills AS (
    SELECT DISTINCT ON (k.kill_id) k.kill_id, k.solar_system_id, upper(k.loss_type) AS loss_type
    FROM indexer.killmails AS k
    JOIN members AS m ON m.item_id = k.killer_id
    WHERE k.tenant = $1
    ORDER BY k.kill_id, k.occurred_at DESC, k.id DESC
), losses AS (
    SELECT DISTINCT ON (k.kill_id) k.kill_id, k.solar_system_id
    FROM indexer.killmails AS k
    JOIN members AS m ON m.item_id = k.victim_id
    WHERE k.tenant = $1
    ORDER BY k.kill_id, k.occurred_at DESC, k.id DESC
), combined AS (
    SELECT solar_system_id, 1::bigint AS kills, 0::bigint AS losses,
           (CASE WHEN loss_type = 'SHIP' THEN 1 ELSE 0 END)::bigint AS ship_kills,
           (CASE WHEN loss_type = 'STRUCTURE' THEN 1 ELSE 0 END)::bigint AS struct_kills
    FROM kills
    UNION ALL
    SELECT solar_system_id, 0::bigint, 1::bigint, 0::bigint, 0::bigint FROM losses
)
SELECT solar_system_id,
       sum(kills)::bigint,
       sum(losses)::bigint,
       sum(ship_kills)::bigint,
       sum(struct_kills)::bigint
FROM combined
GROUP BY solar_system_id
ORDER BY sum(kills) + sum(losses) DESC, sum(kills) DESC, solar_system_id ASC
LIMIT 10`

const tribeRivalsSQL = `
WITH char_tribe AS (
    SELECT e.item_id, c.tribe_id
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id <> ''
), dedup AS (
    SELECT DISTINCT ON (kill_id) kill_id, killer_id, victim_id
    FROM indexer.killmails
    WHERE tenant = $1
    ORDER BY kill_id, occurred_at DESC, id DESC
), engagements AS (
    SELECT vt.tribe_id AS opp_tribe_id, 1::bigint AS kills, 0::bigint AS losses
    FROM dedup AS k
    JOIN char_tribe AS kt ON kt.item_id = k.killer_id AND kt.tribe_id = $2
    JOIN char_tribe AS vt ON vt.item_id = k.victim_id AND vt.tribe_id <> $2
    UNION ALL
    SELECT kt.tribe_id AS opp_tribe_id, 0::bigint AS kills, 1::bigint AS losses
    FROM dedup AS k
    JOIN char_tribe AS vt ON vt.item_id = k.victim_id AND vt.tribe_id = $2
    JOIN char_tribe AS kt ON kt.item_id = k.killer_id AND kt.tribe_id <> $2
)
SELECT opp_tribe_id,
       sum(kills)::bigint,
       sum(losses)::bigint
FROM engagements
GROUP BY opp_tribe_id
ORDER BY sum(kills) + sum(losses) DESC, sum(kills) DESC, opp_tribe_id ASC
LIMIT 10`

const tribeManifestAlliesSQL = `
WITH tribe_members AS (
    SELECT e.id AS entity_id, c.owner_address
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id = $2
), tribe_manifests AS (
    SELECT DISTINCT cap.manifest_id
    FROM tribe_members AS tm
    JOIN indexer.manifest_caps AS cap ON cap.owner_address = tm.owner_address
    WHERE tm.owner_address <> ''
    UNION
    SELECT DISTINCT mc.manifest_id
    FROM tribe_members AS tm
    JOIN indexer.manifest_characters AS mc ON mc.character_id = tm.entity_id
), external_participants AS (
    SELECT tm.manifest_id, oci.tribe_id, oc.id AS char_entity_id
    FROM tribe_manifests AS tm
    JOIN indexer.manifests AS m ON m.id = tm.manifest_id
    JOIN indexer.manifest_caps AS cap ON cap.id = m.cap_id
    JOIN indexer.character_identities AS oci ON oci.owner_address = cap.owner_address
    JOIN indexer.entities AS oc ON oc.id = oci.entity_id AND oc.tenant = $1
    WHERE oci.tribe_id <> '' AND oci.tribe_id <> $2
    UNION ALL
    SELECT tm.manifest_id, mci.tribe_id, me.id AS char_entity_id
    FROM tribe_manifests AS tm
    JOIN indexer.manifest_characters AS mc ON mc.manifest_id = tm.manifest_id
    JOIN indexer.entities AS me ON me.id = mc.character_id AND me.tenant = $1
    JOIN indexer.character_identities AS mci ON mci.entity_id = me.id
    WHERE mci.tribe_id <> '' AND mci.tribe_id <> $2
)
SELECT tribe_id,
       count(DISTINCT manifest_id)::bigint,
       count(DISTINCT char_entity_id)::bigint
FROM external_participants
GROUP BY tribe_id
ORDER BY count(DISTINCT manifest_id) DESC, count(DISTINCT char_entity_id) DESC, tribe_id ASC
LIMIT 10`

const tribeCombatHoursSQL = `
WITH members AS (
    SELECT e.item_id
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id = $2
), dedup AS (
    SELECT DISTINCT ON (k.kill_id) k.kill_id, k.occurred_at
    FROM indexer.killmails AS k
    WHERE k.tenant = $1
      AND k.occurred_at >= now() - INTERVAL '30 days'
      AND (
          EXISTS (SELECT 1 FROM members AS m WHERE m.item_id = k.killer_id)
          OR EXISTS (SELECT 1 FROM members AS m WHERE m.item_id = k.victim_id)
      )
    ORDER BY k.kill_id, k.occurred_at DESC, k.id DESC
)
SELECT (EXTRACT(ISODOW FROM occurred_at AT TIME ZONE 'UTC')::int - 1),
       EXTRACT(HOUR FROM occurred_at AT TIME ZONE 'UTC')::int,
       count(*)::bigint
FROM dedup
GROUP BY 1, 2
ORDER BY 1, 2`

const tribeEVEFlowSQL = `
WITH eve_meta AS (
    SELECT decimals, symbol FROM indexer.eve_currency ORDER BY checkpoint_updated DESC LIMIT 1
), wallets AS (
    SELECT DISTINCT c.owner_address
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id = $2 AND c.owner_address <> ''
), flows AS (
    SELECT sum(f.amount_in)::text AS inflow,
           sum(f.amount_out)::text AS outflow,
           sum(f.net_delta)::text AS net_delta,
           count(*)::bigint AS tx_count
    FROM indexer.eve_coin_flows AS f
    JOIN wallets AS w ON w.owner_address = f.owner_address
    WHERE f.occurred_at >= now() - INTERVAL '30 days'
)
SELECT f.inflow, f.outflow, f.net_delta, f.tx_count, em.decimals, em.symbol
FROM flows AS f
LEFT JOIN eve_meta AS em ON true`
