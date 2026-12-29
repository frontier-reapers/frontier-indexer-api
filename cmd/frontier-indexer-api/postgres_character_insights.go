package main

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

func fillCharacterInsights(ctx context.Context, tx pgx.Tx, tenant string, d *characterDetail) error {
	var err error
	if d.Combat, err = queryCharacterCombatStats(ctx, tx, tenant, d.ID); err != nil {
		return err
	}
	if d.Infrastructure, err = queryCharacterInfrastructure(ctx, tx, tenant, d.ObjectID); err != nil {
		return err
	}
	if d.ModuleMix, err = queryModuleMix(ctx, tx, characterModuleMixSQL, tenant, d.ObjectID); err != nil {
		return err
	}
	if d.TopSystems, err = querySystemActivity(ctx, tx, characterTopSystemsSQL, tenant, d.ID); err != nil {
		return err
	}
	return fillCharacterSocialAndFlow(ctx, tx, tenant, d)
}

func fillCharacterSocialAndFlow(ctx context.Context, tx pgx.Tx, tenant string, d *characterDetail) error {
	var err error
	if d.Rivals, err = queryCharacterRivals(ctx, tx, tenant, d.ID); err != nil {
		return err
	}
	if d.ExternalManifestTribes, err = queryManifestRelations(ctx, tx, characterExternalManifestTribesSQL, tenant, d.ObjectID, d.SuiAddress, d.TribeID); err != nil {
		return err
	}
	timing, err := queryCombatTiming(ctx, tx, characterCombatHoursSQL, tenant, d.ID)
	if err != nil {
		return err
	}
	d.CombatHours = timing.Hours
	d.CombatDays = timing.Days
	d.CombatHeatmap = timing.Heatmap
	if d.OpsTiming, err = queryTimingSeries(ctx, tx, characterOpsTimingSQL, tenant, d.ObjectID); err != nil {
		return err
	}
	if d.SuiAddress != "" {
		if d.EconomyTiming, err = queryTimingSeries(ctx, tx, characterEconomyTimingSQL, d.SuiAddress); err != nil {
			return err
		}
		if d.EveFlow, err = queryEVEFlow(ctx, tx, characterEVEFlowSQL, d.SuiAddress); err != nil {
			return err
		}
		if d.EveCounterparties, err = queryEVECounterparties(ctx, tx, characterEVECounterpartiesSQL, tenant, d.SuiAddress); err != nil {
			return err
		}
		if d.WalletAlts, err = queryCharacterWalletAlts(ctx, tx, tenant, d.SuiAddress, d.ID); err != nil {
			return err
		}
		d.WalletAliases, err = queryAddressAliases(ctx, tx, d.SuiAddress)
	}
	return err
}

func queryCharacterWalletAlts(ctx context.Context, tx pgx.Tx, tenant, address, selfID string) ([]characterAltRef, error) {
	type row struct {
		ID       string
		ObjectID string
		Name     *string
		TribeID  string
		Status   string
	}
	rows, err := queryTxRows[row](ctx, tx, characterWalletAltsSQL, tenant, address, selfID)
	if err != nil {
		return nil, err
	}
	out := make([]characterAltRef, len(rows))
	for i, r := range rows {
		out[i] = characterAltRef{ID: r.ID, ObjectID: r.ObjectID, Name: r.Name, TribeID: r.TribeID, Status: r.Status}
	}
	return out, nil
}

func queryAddressAliases(ctx context.Context, tx pgx.Tx, address string) ([]string, error) {
	rows, err := tx.Query(ctx, characterWalletAliasesSQL, address)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func queryCharacterCombatStats(ctx context.Context, tx pgx.Tx, tenant, charItemID string) (combatStats, error) {
	var c combatStats
	err := tx.QueryRow(ctx, characterCombatStatsSQL, tenant, charItemID).Scan(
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

func queryCharacterInfrastructure(ctx context.Context, tx pgx.Tx, tenant, charEntityID string) (infrastructureStats, error) {
	var s infrastructureStats
	err := tx.QueryRow(ctx, characterInfraSQL, tenant, charEntityID).Scan(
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

func queryModuleMix(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]moduleMixItem, error) {
	type row struct {
		TypeID          int64
		Count           int64
		TotalPowerReq   int64
		TotalActiveDraw int64
	}
	rows, err := queryTxRows[row](ctx, tx, sql, args...)
	if err != nil {
		return nil, err
	}
	out := make([]moduleMixItem, len(rows))
	for i, r := range rows {
		out[i] = moduleMixItem{
			TypeID: r.TypeID, Count: r.Count,
			TotalPowerReq: r.TotalPowerReq, TotalActiveDraw: r.TotalActiveDraw,
		}
	}
	return out, nil
}

func querySystemActivity(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]systemActivityItem, error) {
	return queryTxRows[systemActivityItem](ctx, tx, sql, args...)
}

func queryCharacterRivals(ctx context.Context, tx pgx.Tx, tenant, charItemID string) ([]characterRivalItem, error) {
	type row struct {
		ID        string
		Name      *string
		TribeID   *string
		KillCount int64
		LossCount int64
	}
	rows, err := queryTxRows[row](ctx, tx, characterRivalsSQL, tenant, charItemID)
	if err != nil {
		return nil, err
	}
	out := make([]characterRivalItem, len(rows))
	for i, r := range rows {
		out[i] = characterRivalItem{
			ID: r.ID, Name: r.Name, TribeID: r.TribeID,
			KillCount: r.KillCount, LossCount: r.LossCount,
		}
	}
	return out, nil
}

func queryManifestRelations(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]manifestRelationItem, error) {
	type row struct {
		TribeID             string
		SharedManifestCount int64
		MemberCount         int64
	}
	rows, err := queryTxRows[row](ctx, tx, sql, args...)
	if err != nil {
		return nil, err
	}
	out := make([]manifestRelationItem, len(rows))
	for i, r := range rows {
		out[i] = manifestRelationItem{
			TribeID: r.TribeID, SharedManifestCount: r.SharedManifestCount, MemberCount: r.MemberCount,
		}
	}
	return out, nil
}

func queryCombatTiming(ctx context.Context, tx pgx.Tx, sql string, args ...any) (combatTiming, error) {
	rows, err := queryTxRows[combatSlotRow](ctx, tx, sql, args...)
	if err != nil {
		return combatTiming{}, err
	}
	return normalizeCombatTiming(rows), nil
}

func queryEVEFlow(ctx context.Context, tx pgx.Tx, sql string, args ...any) (*eveFlowStats, error) {
	var (
		inflow, outflow, netDelta *string
		txCount                   int64
		decimals                  *int16
		symbol                    *string
	)
	err := tx.QueryRow(ctx, sql, args...).Scan(&inflow, &outflow, &netDelta, &txCount, &decimals, &symbol)
	if err != nil {
		return nil, err
	}
	return buildEVEFlow(30, inflow, outflow, netDelta, txCount, decimals, symbol), nil
}

// Keep unused time import check satisfied if refactored.
var _ = time.UTC

const characterCombatStatsSQL = `
WITH dedup AS (
    SELECT DISTINCT ON (kill_id)
           kill_id, occurred_at, upper(loss_type) AS loss_type, killer_id, victim_id
    FROM indexer.killmails
    WHERE tenant = $1 AND (killer_id = $2 OR victim_id = $2)
    ORDER BY kill_id, occurred_at DESC, id DESC
)
SELECT count(*) FILTER (WHERE killer_id = $2)::bigint,
       count(*) FILTER (WHERE victim_id = $2)::bigint,
       count(*) FILTER (WHERE killer_id = $2 AND loss_type = 'SHIP')::bigint,
       count(*) FILTER (WHERE killer_id = $2 AND loss_type = 'STRUCTURE')::bigint,
       count(*) FILTER (WHERE victim_id = $2 AND loss_type = 'SHIP')::bigint,
       count(*) FILTER (WHERE victim_id = $2 AND loss_type = 'STRUCTURE')::bigint,
       count(*) FILTER (WHERE killer_id = $2 AND occurred_at >= now() - INTERVAL '7 days')::bigint,
       count(*) FILTER (WHERE victim_id = $2 AND occurred_at >= now() - INTERVAL '7 days')::bigint,
       max(occurred_at)
FROM dedup`

const characterInfraSQL = `
WITH owned AS (
    SELECT ae.id AS entity_id, pg.id AS grid_id,
           COALESCE(pg.on_at_last_settled, false) AS online,
           ep.open AS policy_open
    FROM indexer.entities AS ae
    LEFT JOIN indexer.character_identities AS aci ON aci.entity_id = ae.id
    JOIN indexer.access_caps AS ac ON ac.id = ae.access_cap_id
    LEFT JOIN indexer.power_grids AS pg ON pg.entity_id = ae.id
    LEFT JOIN indexer.entity_policies AS ep ON ep.entity_id = ae.id
    WHERE ae.tenant = $1 AND aci.entity_id IS NULL AND ac.owner_address = $2
), destroyed AS (
    SELECT count(DISTINCT d.entity_id)::bigint AS cnt
    FROM indexer.events_entity_deleted AS d
    JOIN indexer.access_caps AS ac ON ac.entity_id = d.entity_id
    WHERE d.tenant = $1 AND ac.owner_address = $2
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

const characterModuleMixSQL = `
WITH owned AS (
    SELECT ae.id AS entity_id, pg.id AS grid_id
    FROM indexer.entities AS ae
    LEFT JOIN indexer.character_identities AS aci ON aci.entity_id = ae.id
    JOIN indexer.access_caps AS ac ON ac.id = ae.access_cap_id
    LEFT JOIN indexer.power_grids AS pg ON pg.entity_id = ae.id
    WHERE ae.tenant = $1 AND aci.entity_id IS NULL AND ac.owner_address = $2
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

const characterTopSystemsSQL = `
WITH dedup AS (
    SELECT DISTINCT ON (kill_id)
           kill_id, solar_system_id, upper(loss_type) AS loss_type, killer_id, victim_id
    FROM indexer.killmails
    WHERE tenant = $1 AND (killer_id = $2 OR victim_id = $2)
    ORDER BY kill_id, occurred_at DESC, id DESC
)
SELECT solar_system_id,
       count(*) FILTER (WHERE killer_id = $2)::bigint,
       count(*) FILTER (WHERE victim_id = $2)::bigint,
       count(*) FILTER (WHERE killer_id = $2 AND loss_type = 'SHIP')::bigint,
       count(*) FILTER (WHERE killer_id = $2 AND loss_type = 'STRUCTURE')::bigint
FROM dedup
GROUP BY solar_system_id
ORDER BY count(*) DESC, solar_system_id ASC
LIMIT 10`

const characterRivalsSQL = `
WITH dedup AS (
    SELECT DISTINCT ON (kill_id)
           kill_id, killer_id, victim_id
    FROM indexer.killmails
    WHERE tenant = $1 AND (killer_id = $2 OR victim_id = $2) AND killer_id <> victim_id
    ORDER BY kill_id, occurred_at DESC, id DESC
), engagements AS (
    SELECT victim_id AS opp_id, 1::bigint AS kills, 0::bigint AS losses FROM dedup WHERE killer_id = $2
    UNION ALL
    SELECT killer_id AS opp_id, 0::bigint AS kills, 1::bigint AS losses FROM dedup WHERE victim_id = $2
), agg AS (
    SELECT opp_id, sum(kills)::bigint AS kill_count, sum(losses)::bigint AS loss_count
    FROM engagements
    GROUP BY opp_id
    ORDER BY sum(kills) + sum(losses) DESC, sum(kills) DESC, opp_id ASC
    LIMIT 10
)
SELECT a.opp_id,
       NULLIF(btrim(em.name), ''),
       NULLIF(ci.tribe_id, ''),
       a.kill_count,
       a.loss_count
FROM agg AS a
LEFT JOIN indexer.entities AS e ON e.tenant = $1 AND e.item_id = a.opp_id
LEFT JOIN indexer.character_identities AS ci ON ci.entity_id = e.id
LEFT JOIN indexer.entity_metadata AS em ON em.entity_id = e.id
ORDER BY a.kill_count + a.loss_count DESC, a.kill_count DESC, a.opp_id ASC`

const characterExternalManifestTribesSQL = `
WITH member_of AS (
    SELECT mc.manifest_id, NULLIF(oci.tribe_id, '') AS tribe_id, oc.id AS char_entity_id
    FROM indexer.manifest_characters AS mc
    JOIN indexer.manifests AS m ON m.id = mc.manifest_id
    JOIN indexer.manifest_caps AS cap ON cap.id = m.cap_id
    JOIN indexer.character_identities AS oci ON oci.owner_address = cap.owner_address
    JOIN indexer.entities AS oc ON oc.id = oci.entity_id AND oc.tenant = $1
    WHERE mc.character_id = $2 AND oci.tribe_id <> '' AND oci.tribe_id <> $4
), owned_with AS (
    SELECT m.id AS manifest_id, NULLIF(mci.tribe_id, '') AS tribe_id, me.id AS char_entity_id
    FROM indexer.manifest_caps AS cap
    JOIN indexer.manifests AS m ON m.id = cap.manifest_id
    JOIN indexer.manifest_characters AS mc ON mc.manifest_id = m.id
    JOIN indexer.entities AS me ON me.id = mc.character_id AND me.tenant = $1
    JOIN indexer.character_identities AS mci ON mci.entity_id = me.id
    WHERE $3::varchar <> '' AND cap.owner_address = $3 AND mci.tribe_id <> '' AND mci.tribe_id <> $4
), combined AS (
    SELECT manifest_id, tribe_id, char_entity_id FROM member_of
    UNION ALL
    SELECT manifest_id, tribe_id, char_entity_id FROM owned_with
)
SELECT tribe_id,
       count(DISTINCT manifest_id)::bigint,
       count(DISTINCT char_entity_id)::bigint
FROM combined
WHERE tribe_id IS NOT NULL
GROUP BY tribe_id
ORDER BY count(DISTINCT manifest_id) DESC, count(DISTINCT char_entity_id) DESC, tribe_id ASC
LIMIT 10`

const characterCombatHoursSQL = `
WITH dedup AS (
    SELECT DISTINCT ON (kill_id)
           kill_id, occurred_at
    FROM indexer.killmails
    WHERE tenant = $1 AND (killer_id = $2 OR victim_id = $2)
      AND occurred_at >= now() - INTERVAL '30 days'
    ORDER BY kill_id, occurred_at DESC, id DESC
)
SELECT (EXTRACT(ISODOW FROM occurred_at AT TIME ZONE 'UTC')::int - 1),
       EXTRACT(HOUR FROM occurred_at AT TIME ZONE 'UTC')::int,
       count(*)::bigint
FROM dedup
GROUP BY 1, 2
ORDER BY 1, 2`

const characterEVEFlowSQL = `
WITH eve_meta AS (
    SELECT decimals, symbol FROM indexer.eve_currency ORDER BY checkpoint_updated DESC LIMIT 1
), flows AS (
    SELECT sum(amount_in)::text AS inflow,
           sum(amount_out)::text AS outflow,
           sum(net_delta)::text AS net_delta,
           count(*)::bigint AS tx_count
    FROM indexer.eve_coin_flows
    WHERE owner_address = $1 AND occurred_at >= now() - INTERVAL '30 days'
)
SELECT f.inflow, f.outflow, f.net_delta, f.tx_count, em.decimals, em.symbol
FROM flows AS f
LEFT JOIN eve_meta AS em ON true`

const characterWalletAltsSQL = `
SELECT e.item_id, e.id, NULLIF(btrim(m.name), ''), c.tribe_id, 'active'
FROM indexer.character_identities AS c
JOIN indexer.entities AS e ON e.id = c.entity_id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
WHERE e.tenant = $1 AND c.owner_address = $2 AND e.item_id <> $3
ORDER BY e.item_id ASC
LIMIT 25`

const characterWalletAliasesSQL = `
SELECT alias
FROM indexer.address_aliases
WHERE address = $1
ORDER BY alias ASC
LIMIT 25`
