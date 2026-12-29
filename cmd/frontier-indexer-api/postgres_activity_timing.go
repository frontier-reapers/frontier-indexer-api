package main

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

const opsEventsUnionTemplate = `
    SELECT entity_id, occurred_at FROM indexer.events_entity_created WHERE __FILTER__
    UNION ALL
    SELECT entity_id, occurred_at FROM indexer.events_entity_deleted WHERE __FILTER__
    UNION ALL
    SELECT target_id AS entity_id, occurred_at FROM indexer.events_entity_docked WHERE __FILTER__
    UNION ALL
    SELECT target_id AS entity_id, occurred_at FROM indexer.events_entity_undocked WHERE __FILTER__
    UNION ALL
    SELECT entity_id, occurred_at FROM indexer.events_power_toggled WHERE __FILTER__
    UNION ALL
    SELECT entity_id, occurred_at FROM indexer.events_fuel_added WHERE __FILTER__
    UNION ALL
    SELECT entity_id, occurred_at FROM indexer.events_fuel_withdrawn WHERE __FILTER__
    UNION ALL
    SELECT entity_id, occurred_at FROM indexer.events_fuel_siphoned WHERE __FILTER__
    UNION ALL
    SELECT entity_id, occurred_at FROM indexer.events_item_deposited WHERE __FILTER__
    UNION ALL
    SELECT entity_id, occurred_at FROM indexer.events_item_withdrawn WHERE __FILTER__
    UNION ALL
    SELECT entity_id, occurred_at FROM indexer.events_items_deposited WHERE __FILTER__
    UNION ALL
    SELECT entity_id, occurred_at FROM indexer.events_items_withdrawn WHERE __FILTER__
    UNION ALL
    SELECT entity_id, occurred_at FROM indexer.events_access_manifest_attached WHERE __FILTER__
    UNION ALL
    SELECT entity_id, occurred_at FROM indexer.events_access_manifest_detached WHERE __FILTER__`

func buildOpsTimingSQL(ownedCTE, timeFilter string) string {
	events := strings.ReplaceAll(opsEventsUnionTemplate, "__FILTER__", timeFilter)
	return "WITH " + ownedCTE + `, ops_events AS (` + events + `
)
SELECT (EXTRACT(ISODOW FROM ev.occurred_at AT TIME ZONE 'UTC')::int - 1),
       EXTRACT(HOUR FROM ev.occurred_at AT TIME ZONE 'UTC')::int,
       count(*)::bigint
FROM ops_events AS ev
JOIN owned AS o ON o.entity_id = ev.entity_id
GROUP BY 1, 2
ORDER BY 1, 2`
}

func queryTimingSeries(ctx context.Context, tx pgx.Tx, sql string, args ...any) (timingSeries, error) {
	timing, err := queryCombatTiming(ctx, tx, sql, args...)
	if err != nil {
		return timingSeries{}, err
	}
	return timing.toSeries(), nil
}

const characterOwnedAssembliesCTE = `owned AS (
    SELECT ae.id AS entity_id
    FROM indexer.entities AS ae
    LEFT JOIN indexer.character_identities AS aci ON aci.entity_id = ae.id
    JOIN indexer.access_caps AS ac ON ac.id = ae.access_cap_id
    WHERE ae.tenant = $1 AND aci.entity_id IS NULL AND ac.owner_address = $2
    UNION
    SELECT d.entity_id
    FROM indexer.events_entity_deleted AS d
    JOIN indexer.access_caps AS ac ON ac.entity_id = d.entity_id
    WHERE d.tenant = $1 AND ac.owner_address = $2
      AND NOT EXISTS (
          SELECT 1 FROM indexer.events_character_created AS cc
          WHERE cc.tenant = $1 AND cc.character_id = d.entity_id
      )
)`

const tribeOwnedAssembliesCTE = `members AS (
    SELECT e.id AS entity_id
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id = $2
), owned AS (
    SELECT ae.id AS entity_id
    FROM indexer.entities AS ae
    LEFT JOIN indexer.character_identities AS aci ON aci.entity_id = ae.id
    JOIN indexer.access_caps AS ac ON ac.id = ae.access_cap_id
    JOIN members AS m ON m.entity_id = ac.owner_address
    WHERE ae.tenant = $1 AND aci.entity_id IS NULL
    UNION
    SELECT d.entity_id
    FROM indexer.events_entity_deleted AS d
    JOIN indexer.access_caps AS ac ON ac.entity_id = d.entity_id
    JOIN members AS m ON m.entity_id = ac.owner_address
    WHERE d.tenant = $1
      AND NOT EXISTS (
          SELECT 1 FROM indexer.events_character_created AS cc
          WHERE cc.tenant = $1 AND cc.character_id = d.entity_id
      )
)`

const overviewOwnedAssembliesCTE = `owned AS (
    SELECT ae.id AS entity_id
    FROM indexer.entities AS ae
    LEFT JOIN indexer.character_identities AS aci ON aci.entity_id = ae.id
    WHERE ae.tenant = $1 AND aci.entity_id IS NULL
    UNION
    SELECT d.entity_id
    FROM indexer.events_entity_deleted AS d
    WHERE d.tenant = $1
      AND NOT EXISTS (
          SELECT 1 FROM indexer.events_character_created AS cc
          WHERE cc.tenant = $1 AND cc.character_id = d.entity_id
      )
)`

var (
	characterOpsTimingSQL = buildOpsTimingSQL(characterOwnedAssembliesCTE, "occurred_at >= now() - INTERVAL '30 days'")
	tribeOpsTimingSQL     = buildOpsTimingSQL(tribeOwnedAssembliesCTE, "occurred_at >= now() - INTERVAL '30 days'")
	overviewOpsTimingSQL  = buildOpsTimingSQL(overviewOwnedAssembliesCTE, "occurred_at >= $2 AND occurred_at <= $3")
)

const characterEconomyTimingSQL = `
WITH txs AS (
    SELECT DISTINCT ON (tx_digest) tx_digest, occurred_at
    FROM indexer.eve_coin_flows
    WHERE sender = $1 AND occurred_at >= now() - INTERVAL '30 days'
    ORDER BY tx_digest, occurred_at ASC
)
SELECT (EXTRACT(ISODOW FROM occurred_at AT TIME ZONE 'UTC')::int - 1),
       EXTRACT(HOUR FROM occurred_at AT TIME ZONE 'UTC')::int,
       count(*)::bigint
FROM txs
GROUP BY 1, 2
ORDER BY 1, 2`

const tribeEconomyTimingSQL = `
WITH wallets AS (
    SELECT DISTINCT c.owner_address
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.tribe_id = $2 AND c.owner_address <> ''
), txs AS (
    SELECT DISTINCT ON (f.tx_digest) f.tx_digest, f.occurred_at
    FROM indexer.eve_coin_flows AS f
    JOIN wallets AS w ON w.owner_address = f.sender
    WHERE f.occurred_at >= now() - INTERVAL '30 days'
    ORDER BY f.tx_digest, f.occurred_at ASC
)
SELECT (EXTRACT(ISODOW FROM occurred_at AT TIME ZONE 'UTC')::int - 1),
       EXTRACT(HOUR FROM occurred_at AT TIME ZONE 'UTC')::int,
       count(*)::bigint
FROM txs
GROUP BY 1, 2
ORDER BY 1, 2`

const overviewEconomyTimingSQL = `
WITH wallets AS (
    SELECT DISTINCT c.owner_address
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND c.owner_address <> ''
), txs AS (
    SELECT DISTINCT ON (f.tx_digest) f.tx_digest, f.occurred_at
    FROM indexer.eve_coin_flows AS f
    JOIN wallets AS w ON w.owner_address = f.sender
    WHERE f.occurred_at >= $2 AND f.occurred_at <= $3
    ORDER BY f.tx_digest, f.occurred_at ASC
)
SELECT (EXTRACT(ISODOW FROM occurred_at AT TIME ZONE 'UTC')::int - 1),
       EXTRACT(HOUR FROM occurred_at AT TIME ZONE 'UTC')::int,
       count(*)::bigint
FROM txs
GROUP BY 1, 2
ORDER BY 1, 2`
