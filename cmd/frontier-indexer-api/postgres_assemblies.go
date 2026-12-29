package main

import (
	"context"
	"time"
)

type assemblyRow struct {
	ID             string
	ObjectID       string
	Name           *string
	OwnerID        *string
	OwnerName      *string
	OwnerTribeID   *string
	OwnerAddress   *string
	Online         *bool
	PolicyOpen     *bool
	PolicyStatus   *string
	LastSettledMs  *int64
	SectionCount   int64
	ModuleCount    int64
	GeneratorCount int64
	FuelBayCount   int64
	InventoryCount int64
	MaxOutputMw    int64
}

func (r assemblyRow) toAssembly() assembly {
	var settled *time.Time
	if r.LastSettledMs != nil && *r.LastSettledMs > 0 {
		t := time.UnixMilli(*r.LastSettledMs).UTC()
		settled = &t
	}
	return assembly{
		ID:             r.ID,
		ObjectID:       r.ObjectID,
		Name:           r.Name,
		OwnerID:        r.OwnerID,
		OwnerName:      r.OwnerName,
		OwnerTribeID:   r.OwnerTribeID,
		OwnerAddress:   r.OwnerAddress,
		Online:         r.Online,
		PolicyOpen:     r.PolicyOpen,
		PolicyStatus:   r.PolicyStatus,
		LastSettledAt:  settled,
		SectionCount:   r.SectionCount,
		ModuleCount:    r.ModuleCount,
		GeneratorCount: r.GeneratorCount,
		FuelBayCount:   r.FuelBayCount,
		InventoryCount: r.InventoryCount,
		MaxOutputMw:    r.MaxOutputMw,
	}
}

const assemblyFromSQL = `
FROM indexer.entities AS e
LEFT JOIN indexer.character_identities AS self_char ON self_char.entity_id = e.id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
LEFT JOIN indexer.access_caps AS ac ON ac.id = e.access_cap_id
LEFT JOIN indexer.entities AS oc ON oc.id = ac.owner_address AND oc.tenant = e.tenant
LEFT JOIN indexer.character_identities AS oci ON oci.entity_id = oc.id
LEFT JOIN indexer.entity_metadata AS om ON om.entity_id = oc.id
LEFT JOIN indexer.power_grids AS pg ON pg.entity_id = e.id
LEFT JOIN indexer.entity_policies AS ep ON ep.entity_id = e.id
WHERE e.tenant = $1
  AND self_char.entity_id IS NULL
  AND ($2::text = '' OR e.item_id = $2 OR strpos(lower(e.id), lower($2)) > 0 OR strpos(lower(m.name), lower($2)) > 0)
  AND ($3::varchar = '' OR oc.item_id = $3)
  AND ($4::text = '' OR oc.item_id = $4 OR strpos(lower(om.name), lower($4)) > 0 OR strpos(lower(ac.owner_address), lower($4)) > 0)
  AND ($5::varchar = '' OR oci.tribe_id = $5)
  AND ($6::boolean IS NULL OR pg.on_at_last_settled = $6)`

func (db *postgresStore) assemblies(ctx context.Context, tenant string, q pageQuery) ([]assembly, int64, error) {
	countSQL, countArgs := buildAssembliesCountQuery(tenant, q)
	listSQL, listArgs := buildAssembliesQuery(tenant, q)
	rows, total, err := queryPage[assemblyRow](ctx, db, countSQL, countArgs, listSQL, listArgs)
	if err != nil {
		return nil, 0, err
	}
	items := make([]assembly, len(rows))
	for i, row := range rows {
		items[i] = row.toAssembly()
	}
	return items, total, nil
}

func buildAssembliesCountQuery(tenant string, q pageQuery) (string, []any) {
	statement := `SELECT count(*)::bigint ` + assemblyFromSQL
	return statement, []any{tenant, q.filter, q.ownerID, q.owner, q.tribeID, q.online}
}

func buildAssembliesQuery(tenant string, q pageQuery) (string, []any) {
	sortBy := defaultIfEmpty(q.sortBy, "id")
	sortDir := defaultIfEmpty(q.sortDir, "asc")
	order := assemblyOrderSQL(sortBy, sortDir)
	hasCursor := q.after.ID != ""
	statement := `
WITH page AS MATERIALIZED (
    SELECT e.item_id, e.id, NULLIF(btrim(m.name), '') AS name,
           oc.item_id AS owner_id, NULLIF(btrim(om.name), '') AS owner_name,
           NULLIF(oci.tribe_id, '') AS owner_tribe_id,
           NULLIF(ac.owner_address, '') AS owner_address,
           pg.on_at_last_settled AS online,
           ep.open AS policy_open,
           NULLIF(btrim(ep.status), '') AS policy_status,
           pg.last_settled_ms, pg.id AS grid_id
    ` + assemblyFromSQL + `
      AND (NOT $9::boolean OR ` + order.after + `)
    ORDER BY ` + order.orderBy + `
    LIMIT $7 OFFSET $8
), ordered_page AS (
    SELECT *, row_number() OVER () AS ord FROM page
)
SELECT op.item_id, op.id, op.name, op.owner_id, op.owner_name, op.owner_tribe_id,
       op.owner_address, op.online, op.policy_open, op.policy_status, op.last_settled_ms,
       COALESCE(cardinality(cl.section_ids), 0)::bigint,
       COALESCE(pm.cnt, 0)::bigint,
       COALESCE(pgg.cnt, 0)::bigint,
       COALESCE(pfb.cnt, 0)::bigint,
       COALESCE(inv.cnt, 0)::bigint,
       COALESCE(pgg.mw, 0)::bigint
FROM ordered_page AS op
LEFT JOIN indexer.creation_layouts AS cl ON cl.entity_id = op.id
LEFT JOIN LATERAL (SELECT count(*)::bigint AS cnt FROM indexer.power_grid_modules WHERE grid_id = op.grid_id) AS pm ON true
LEFT JOIN LATERAL (SELECT count(*)::bigint AS cnt, COALESCE(sum(max_output_mw), 0)::bigint AS mw FROM indexer.power_grid_generators WHERE grid_id = op.grid_id) AS pgg ON true
LEFT JOIN LATERAL (SELECT count(*)::bigint AS cnt FROM indexer.power_grid_fuel_bays WHERE grid_id = op.grid_id) AS pfb ON true
LEFT JOIN LATERAL (SELECT count(*)::bigint AS cnt FROM indexer.inventories WHERE entity_id = op.id) AS inv ON true
ORDER BY op.ord`
	args := []any{tenant, q.filter, q.ownerID, q.owner, q.tribeID, q.online, q.limit + 1, pageOffset(q), hasCursor, q.after.ItemID, q.after.ID}
	return statement, appendAssemblyCursorArgs(args, sortBy, q.after)
}

func appendAssemblyCursorArgs(args []any, sortBy string, after cursor) []any {
	switch sortBy {
	case "id":
		return args
	case "online":
		return append(args, after.Key == "true", after.Null)
	case "lastSettledAt":
		return append(args, after.At/1000, after.Null)
	default:
		return append(args, after.Key, after.Null)
	}
}

func assemblyOrderSQL(sortBy, sortDir string) orderClause {
	dir, op := orderDirOp(sortDir)
	switch sortBy {
	case "name":
		return assemblyNullLast("(NULLIF(btrim(m.name), '') IS NULL)", "lower(COALESCE(NULLIF(btrim(m.name), ''), ''))", "text", dir, op)
	case "ownerId":
		return assemblyNullLast("(NULLIF(oc.item_id, '') IS NULL)", "COALESCE(NULLIF(oc.item_id, ''), '')", "text", dir, op)
	case "tribeId":
		return assemblyNullLast("(NULLIF(oci.tribe_id, '') IS NULL)", "COALESCE(NULLIF(oci.tribe_id, ''), '')", "text", dir, op)
	case "online":
		return assemblyNullLast("(pg.on_at_last_settled IS NULL)", "COALESCE(pg.on_at_last_settled, false)", "boolean", dir, op)
	case "lastSettledAt":
		return assemblyNullLast("(COALESCE(pg.last_settled_ms, 0) <= 0)", "COALESCE(NULLIF(pg.last_settled_ms, 0), 0)", "bigint", dir, op)
	default:
		return orderClause{
			after:   "(e.item_id, e.id) " + op + " ($10::varchar, $11::varchar)",
			orderBy: "e.item_id " + dir + ", e.id " + dir,
		}
	}
}

func assemblyNullLast(isNullExpr, keyExpr, cast, dir, op string) orderClause {
	return orderClause{
		after: "(" + isNullExpr + " > $13::boolean OR (" + isNullExpr + " = $13::boolean AND (" +
			keyExpr + ", e.item_id, e.id) " + op + " ($12::" + cast + ", $10::varchar, $11::varchar)))",
		orderBy: isNullExpr + " ASC, " + keyExpr + " " + dir + ", e.item_id " + dir + ", e.id " + dir,
	}
}
