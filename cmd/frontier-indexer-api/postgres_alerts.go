package main

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func queryEVECounterparties(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]eveCounterparty, error) {
	type row struct {
		Address       string
		CharacterID   *string
		CharacterName *string
		TribeID       *string
		Inflow        string
		Outflow       string
		NetDelta      string
		TxCount       int64
		Decimals      *int16
		Symbol        *string
		LastAt        time.Time
	}
	rows, err := queryTxRows[row](ctx, tx, sql, args...)
	if err != nil {
		return nil, err
	}
	out := make([]eveCounterparty, len(rows))
	for i, r := range rows {
		dec := defaultEVEDecimals
		if r.Decimals != nil {
			dec = *r.Decimals
		}
		sym := "EVE"
		if r.Symbol != nil && *r.Symbol != "" {
			sym = *r.Symbol
		}
		out[i] = eveCounterparty{
			Address: r.Address, CharacterID: r.CharacterID, CharacterName: r.CharacterName,
			TribeID: r.TribeID, Inflow: r.Inflow, Outflow: r.Outflow, NetDelta: r.NetDelta,
			TxCount: r.TxCount, Decimals: dec, Symbol: sym, LastAt: r.LastAt.UTC(),
		}
	}
	return out, nil
}

func queryLowFuelAssemblies(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]lowFuelAssembly, error) {
	type row struct {
		ID           string
		ObjectID     string
		Name         *string
		OwnerID      *string
		OwnerName    *string
		OwnerTribeID *string
		FuelBayID    string
		FuelType     *int64
		FuelUsed     int64
		FuelCapacity int64
		FillPct      float64
	}
	rows, err := queryTxRows[row](ctx, tx, sql, args...)
	if err != nil {
		return nil, err
	}
	out := make([]lowFuelAssembly, len(rows))
	for i, r := range rows {
		out[i] = lowFuelAssembly{
			ID: r.ID, ObjectID: r.ObjectID, Name: r.Name,
			OwnerID: r.OwnerID, OwnerName: r.OwnerName, OwnerTribeID: r.OwnerTribeID,
			FuelBayID: r.FuelBayID, FuelType: r.FuelType,
			FuelUsed: r.FuelUsed, FuelCapacity: r.FuelCapacity, FillPct: r.FillPct,
		}
	}
	return out, nil
}

func queryFuelSiphons(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]fuelSiphonEvent, error) {
	type row struct {
		EventID          string
		OccurredAt       time.Time
		AssemblyID       string
		AssemblyObjectID string
		AssemblyName     *string
		OwnerID          *string
		OwnerName        *string
		OwnerTribeID     *string
		FuelBayID        string
		FuelType         int64
		Quantity         int64
		UnitVolume       int64
	}
	rows, err := queryTxRows[row](ctx, tx, sql, args...)
	if err != nil {
		return nil, err
	}
	out := make([]fuelSiphonEvent, len(rows))
	for i, r := range rows {
		out[i] = fuelSiphonEvent{
			EventID: r.EventID, OccurredAt: r.OccurredAt.UTC(),
			AssemblyID: r.AssemblyID, AssemblyObjectID: r.AssemblyObjectID, AssemblyName: r.AssemblyName,
			OwnerID: r.OwnerID, OwnerName: r.OwnerName, OwnerTribeID: r.OwnerTribeID,
			FuelBayID: r.FuelBayID, FuelType: r.FuelType,
			Quantity: r.Quantity, UnitVolume: r.UnitVolume,
		}
	}
	return out, nil
}

func buildLowFuelSQL(ownerFilter string) string {
	return `
SELECT e.item_id, e.id, NULLIF(btrim(m.name), ''),
       oc.item_id, NULLIF(btrim(om.name), ''), NULLIF(oci.tribe_id, ''),
       fb.fuel_bay_id::text, fb.fuel_type,
       GREATEST(0, trunc((fb.fuel_quantity::numeric / 1000000000.0) * fb.fuel_unit_volume::numeric))::bigint AS fuel_used,
       fb.capacity::bigint,
       round((GREATEST(0, (fb.fuel_quantity::numeric / 1000000000.0) * fb.fuel_unit_volume::numeric) * 100.0 / fb.capacity::numeric), 2)::double precision AS fill_pct
FROM indexer.entities AS e
LEFT JOIN indexer.character_identities AS self_char ON self_char.entity_id = e.id
JOIN indexer.power_grids AS pg ON pg.entity_id = e.id AND pg.on_at_last_settled = true
JOIN indexer.power_grid_fuel_bays AS fb ON fb.grid_id = pg.id AND fb.capacity > 0
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
LEFT JOIN indexer.access_caps AS ac ON ac.id = e.access_cap_id
LEFT JOIN indexer.entities AS oc ON oc.id = ac.owner_address AND oc.tenant = e.tenant
LEFT JOIN indexer.character_identities AS oci ON oci.entity_id = oc.id
LEFT JOIN indexer.entity_metadata AS om ON om.entity_id = oc.id
WHERE e.tenant = $1
  AND self_char.entity_id IS NULL
  AND ` + ownerFilter + `
  AND GREATEST(0, (fb.fuel_quantity::numeric / 1000000000.0) * fb.fuel_unit_volume::numeric) * 4 < fb.capacity::numeric
ORDER BY fill_pct ASC, e.item_id ASC, fb.fuel_bay_id ASC
LIMIT 10`
}

func buildFuelSiphonsSQL(ownerFilter, timeFilter string) string {
	return `
SELECT s.event_id, s.occurred_at,
       COALESCE(e.item_id, del.item_id, s.entity_id),
       s.entity_id,
       COALESCE(NULLIF(btrim(m.name), ''), NULLIF(btrim(dm.name), '')),
       oc.item_id, NULLIF(btrim(om.name), ''), NULLIF(oci.tribe_id, ''),
       s.fuel_bay_id::text, s.fuel_type, s.quantity, s.unit_volume
FROM indexer.events_fuel_siphoned AS s
LEFT JOIN indexer.entities AS e ON e.id = s.entity_id AND e.tenant = $1
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
LEFT JOIN LATERAL (
    SELECT d.item_id FROM indexer.events_entity_deleted AS d
    WHERE d.entity_id = s.entity_id AND d.tenant = $1
    ORDER BY d.occurred_at DESC, d.event_id DESC LIMIT 1
) AS del ON e.id IS NULL
LEFT JOIN LATERAL (
    SELECT em.name FROM indexer.events_metadata_changed AS em
    WHERE em.entity_id = s.entity_id
    ORDER BY em.occurred_at DESC, em.event_id DESC LIMIT 1
) AS dm ON e.id IS NULL
LEFT JOIN indexer.access_caps AS ac ON ac.entity_id = s.entity_id
LEFT JOIN indexer.entities AS oc ON oc.id = ac.owner_address AND oc.tenant = $1
LEFT JOIN indexer.character_identities AS oci ON oci.entity_id = oc.id
LEFT JOIN indexer.entity_metadata AS om ON om.entity_id = oc.id
WHERE s.tenant = $1
  AND ` + strings.ReplaceAll(timeFilter, "occurred_at", "s.occurred_at") + `
  AND ` + ownerFilter + `
ORDER BY s.occurred_at DESC, s.event_id DESC
LIMIT 10`
}

var (
	tribeLowFuelSQL        = buildLowFuelSQL("oci.tribe_id = $2")
	overviewLowFuelSQL     = buildLowFuelSQL("true")
	tribeFuelSiphonsSQL    = buildFuelSiphonsSQL("oci.tribe_id = $2", "occurred_at >= now() - INTERVAL '30 days'")
	overviewFuelSiphonsSQL = buildFuelSiphonsSQL("true", "occurred_at >= $2 AND occurred_at <= $3")
)

const characterEVECounterpartiesSQL = `
WITH eve_meta AS (
    SELECT decimals, symbol FROM indexer.eve_currency ORDER BY checkpoint_updated DESC LIMIT 1
), flows AS (
    SELECT f.owner_address AS counterparty,
           0::numeric AS inflow,
           f.amount_in::numeric AS outflow,
           f.occurred_at
    FROM indexer.eve_coin_flows AS f
    WHERE f.sender = $2 AND f.owner_address <> $2 AND f.owner_address <> '' AND f.amount_in > 0
      AND f.occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT f.sender AS counterparty,
           f.amount_in::numeric AS inflow,
           0::numeric AS outflow,
           f.occurred_at
    FROM indexer.eve_coin_flows AS f
    WHERE f.owner_address = $2 AND f.sender <> $2 AND f.sender <> '' AND f.amount_in > 0
      AND f.occurred_at >= now() - INTERVAL '30 days'
), agg AS (
    SELECT counterparty,
           sum(inflow)::text AS inflow,
           sum(outflow)::text AS outflow,
           (sum(inflow) - sum(outflow))::text AS net_delta,
           count(*)::bigint AS tx_count,
           max(occurred_at) AS last_at,
           sum(inflow) + sum(outflow) AS volume
    FROM flows
    GROUP BY counterparty
    ORDER BY volume DESC, count(*) DESC, counterparty ASC
    LIMIT 10
), char_lookup AS (
    SELECT DISTINCT ON (c.owner_address)
           c.owner_address, e.item_id, NULLIF(btrim(m.name), '') AS name, NULLIF(c.tribe_id, '') AS tribe_id
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
    WHERE e.tenant = $1 AND c.owner_address <> ''
    ORDER BY c.owner_address, e.item_id ASC
)
SELECT a.counterparty, cl.item_id, cl.name, cl.tribe_id,
       a.inflow, a.outflow, a.net_delta, a.tx_count,
       em.decimals, em.symbol, a.last_at
FROM agg AS a
LEFT JOIN char_lookup AS cl ON cl.owner_address = a.counterparty
LEFT JOIN eve_meta AS em ON true
ORDER BY a.volume DESC, a.tx_count DESC, a.counterparty ASC`

const tribeEVECounterpartiesSQL = `
WITH eve_meta AS (
    SELECT decimals, symbol FROM indexer.eve_currency ORDER BY checkpoint_updated DESC LIMIT 1
), wallets AS (
    SELECT DISTINCT c.owner_address
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id = $2 AND c.owner_address <> ''
), flows AS (
    SELECT f.owner_address AS counterparty,
           0::numeric AS inflow,
           f.amount_in::numeric AS outflow,
           f.occurred_at
    FROM indexer.eve_coin_flows AS f
    JOIN wallets AS w ON w.owner_address = f.sender
    WHERE f.owner_address <> '' AND f.amount_in > 0
      AND f.occurred_at >= now() - INTERVAL '30 days'
      AND NOT EXISTS (SELECT 1 FROM wallets AS w2 WHERE w2.owner_address = f.owner_address)
    UNION ALL
    SELECT f.sender AS counterparty,
           f.amount_in::numeric AS inflow,
           0::numeric AS outflow,
           f.occurred_at
    FROM indexer.eve_coin_flows AS f
    JOIN wallets AS w ON w.owner_address = f.owner_address
    WHERE f.sender <> '' AND f.amount_in > 0
      AND f.occurred_at >= now() - INTERVAL '30 days'
      AND NOT EXISTS (SELECT 1 FROM wallets AS w2 WHERE w2.owner_address = f.sender)
), agg AS (
    SELECT counterparty,
           sum(inflow)::text AS inflow,
           sum(outflow)::text AS outflow,
           (sum(inflow) - sum(outflow))::text AS net_delta,
           count(*)::bigint AS tx_count,
           max(occurred_at) AS last_at,
           sum(inflow) + sum(outflow) AS volume
    FROM flows
    GROUP BY counterparty
    ORDER BY volume DESC, count(*) DESC, counterparty ASC
    LIMIT 10
), char_lookup AS (
    SELECT DISTINCT ON (c.owner_address)
           c.owner_address, e.item_id, NULLIF(btrim(m.name), '') AS name, NULLIF(c.tribe_id, '') AS tribe_id
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
    WHERE e.tenant = $1 AND c.owner_address <> ''
    ORDER BY c.owner_address, e.item_id ASC
)
SELECT a.counterparty, cl.item_id, cl.name, cl.tribe_id,
       a.inflow, a.outflow, a.net_delta, a.tx_count,
       em.decimals, em.symbol, a.last_at
FROM agg AS a
LEFT JOIN char_lookup AS cl ON cl.owner_address = a.counterparty
LEFT JOIN eve_meta AS em ON true
ORDER BY a.volume DESC, a.tx_count DESC, a.counterparty ASC`
