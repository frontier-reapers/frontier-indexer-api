package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type manifestRow struct {
	ID            string
	CapID         string
	Name          *string
	Version       int64
	RosterVersion int64
	OwnerID       *string
	OwnerName     *string
	OwnerTribeID  *string
	OwnerAddress  *string
	MemberCount   int64
	AssemblyCount int64
	CreatedAt     *time.Time
}

func (r manifestRow) toManifest() manifest {
	var createdAt *time.Time
	if r.CreatedAt != nil {
		t := r.CreatedAt.UTC()
		createdAt = &t
	}
	return manifest{
		ID:            r.ID,
		CapID:         r.CapID,
		Name:          r.Name,
		Version:       r.Version,
		RosterVersion: r.RosterVersion,
		OwnerID:       r.OwnerID,
		OwnerName:     r.OwnerName,
		OwnerTribeID:  r.OwnerTribeID,
		OwnerAddress:  r.OwnerAddress,
		MemberCount:   r.MemberCount,
		AssemblyCount: r.AssemblyCount,
		CreatedAt:     createdAt,
	}
}

const manifestBaseCTEs = `
WITH tenant_owners AS (
    SELECT DISTINCT ON (oci.owner_address)
           oci.owner_address, oc.id AS entity_id, oc.item_id,
           NULLIF(btrim(om.name), '') AS name,
           NULLIF(oci.tribe_id, '') AS tribe_id
    FROM indexer.character_identities AS oci
    JOIN indexer.entities AS oc ON oc.id = oci.entity_id
    LEFT JOIN indexer.entity_metadata AS om ON om.entity_id = oc.id
    WHERE oc.tenant = $1 AND oci.owner_address <> ''
    ORDER BY oci.owner_address, oc.item_id ASC, oc.id ASC
), active_attachments AS (
    SELECT e.id AS entity_id, ep.manifest_id
    FROM indexer.entity_policies AS ep
    JOIN indexer.entities AS e ON e.id = ep.entity_id
    WHERE e.tenant = $1 AND ep.manifest_id IS NOT NULL
    UNION
    SELECT e.id AS entity_id, le.manifest_id
    FROM (
        SELECT DISTINCT ON (entity_id) entity_id, manifest_id, is_attach
        FROM (
            SELECT entity_id, manifest_id, true AS is_attach, occurred_at, event_id
            FROM indexer.events_access_manifest_attached
            UNION ALL
            SELECT entity_id, NULL::varchar AS manifest_id, false AS is_attach, occurred_at, event_id
            FROM indexer.events_access_manifest_detached
        ) AS ev
        ORDER BY entity_id, occurred_at DESC, event_id DESC
    ) AS le
    JOIN indexer.entities AS e ON e.id = le.entity_id
    LEFT JOIN indexer.entity_policies AS ep ON ep.entity_id = e.id
    WHERE e.tenant = $1 AND le.is_attach AND le.manifest_id IS NOT NULL AND ep.entity_id IS NULL
), assembly_counts AS (
    SELECT manifest_id, count(*)::bigint AS assembly_count
    FROM active_attachments
    GROUP BY manifest_id
), member_counts AS (
    SELECT mc.manifest_id,
           count(*)::bigint AS member_count,
           bool_or(me.tenant = $1 OR del.entity_id IS NOT NULL) AS has_tenant_member
    FROM indexer.manifest_characters AS mc
    LEFT JOIN indexer.entities AS me ON me.id = mc.character_id
    LEFT JOIN LATERAL (
        SELECT d.entity_id
        FROM indexer.events_entity_deleted AS d
        WHERE d.entity_id = mc.character_id AND d.tenant = $1
        LIMIT 1
    ) AS del ON true
    GROUP BY mc.manifest_id
), created_times AS (
    SELECT manifest_id, min(occurred_at) AS created_at
    FROM indexer.events_manifest_created
    GROUP BY manifest_id
)`

const manifestFromWhereSQL = `
FROM indexer.manifests AS m
LEFT JOIN indexer.manifest_caps AS cap ON cap.id = m.cap_id
LEFT JOIN tenant_owners AS ow ON ow.owner_address = cap.owner_address
LEFT JOIN member_counts AS mcnt ON mcnt.manifest_id = m.id
LEFT JOIN assembly_counts AS acnt ON acnt.manifest_id = m.id
LEFT JOIN created_times AS ct ON ct.manifest_id = m.id
WHERE (ow.entity_id IS NOT NULL OR COALESCE(mcnt.has_tenant_member, false) OR COALESCE(acnt.assembly_count, 0) > 0)
  AND ($2::text = '' OR strpos(lower(m.id), lower($2)) > 0 OR strpos(lower(m.cap_id), lower($2)) > 0 OR strpos(lower(m.name), lower($2)) > 0)
  AND ($3::varchar = '' OR ow.item_id = $3)
  AND ($4::text = '' OR ow.item_id = $4 OR strpos(lower(ow.name), lower($4)) > 0 OR strpos(lower(cap.owner_address), lower($4)) > 0)
  AND ($5::varchar = '' OR ow.tribe_id = $5 OR EXISTS (
      SELECT 1
      FROM indexer.manifest_characters AS tmc
      JOIN indexer.entities AS tme ON tme.id = tmc.character_id
      JOIN indexer.character_identities AS tmci ON tmci.entity_id = tme.id
      WHERE tmc.manifest_id = m.id AND tme.tenant = $1 AND tmci.tribe_id = $5
  ))
  AND ($6::varchar = '' OR EXISTS (
      SELECT 1
      FROM indexer.manifest_characters AS fmc
      JOIN indexer.entities AS fme ON fme.id = fmc.character_id
      WHERE fmc.manifest_id = m.id AND fme.tenant = $1 AND fme.item_id = $6
  ))
  AND ($7::varchar = '' OR ow.item_id = $7 OR EXISTS (
      SELECT 1
      FROM indexer.manifest_characters AS cmc
      JOIN indexer.entities AS cme ON cme.id = cmc.character_id
      WHERE cmc.manifest_id = m.id AND cme.tenant = $1 AND cme.item_id = $7
  ))`

func (db *postgresStore) manifests(ctx context.Context, tenant string, q pageQuery) ([]manifest, int64, error) {
	countSQL, countArgs := buildManifestsCountQuery(tenant, q)
	listSQL, listArgs := buildManifestsQuery(tenant, q)
	rows, total, err := queryPage[manifestRow](ctx, db, countSQL, countArgs, listSQL, listArgs)
	if err != nil {
		return nil, 0, err
	}
	items := make([]manifest, len(rows))
	for i, row := range rows {
		items[i] = row.toManifest()
	}
	return items, total, nil
}

func buildManifestsCountQuery(tenant string, q pageQuery) (string, []any) {
	statement := manifestBaseCTEs + ` SELECT count(*)::bigint ` + manifestFromWhereSQL
	return statement, []any{tenant, q.filter, q.ownerID, q.owner, q.tribeID, q.memberID, q.characterID}
}

func buildManifestsQuery(tenant string, q pageQuery) (string, []any) {
	sortBy := defaultIfEmpty(q.sortBy, "id")
	sortDir := defaultIfEmpty(q.sortDir, "asc")
	order := manifestOrderSQL(sortBy, sortDir)
	hasCursor := q.after.ID != ""
	statement := manifestBaseCTEs + `
SELECT m.id, m.cap_id, NULLIF(btrim(m.name), ''), m.version, m.roster_version,
       ow.item_id, ow.name, ow.tribe_id, NULLIF(cap.owner_address, ''),
       COALESCE(mcnt.member_count, 0)::bigint,
       COALESCE(acnt.assembly_count, 0)::bigint,
       ct.created_at
` + manifestFromWhereSQL + `
  AND (NOT $10::boolean OR ` + order.after + `)
ORDER BY ` + order.orderBy + `
LIMIT $8 OFFSET $9`
	args := []any{tenant, q.filter, q.ownerID, q.owner, q.tribeID, q.memberID, q.characterID, q.limit + 1, pageOffset(q), hasCursor, q.after.ID}
	return statement, appendManifestCursorArgs(args, sortBy, q.after)
}

func appendManifestCursorArgs(args []any, sortBy string, after cursor) []any {
	switch sortBy {
	case "id":
		return args
	case "memberCount", "assemblyCount", "rosterVersion":
		return append(args, defaultIfEmpty(after.Key, "0"))
	case "createdAt":
		at := time.Unix(0, 0).UTC()
		if after.At > 0 {
			at = time.UnixMicro(after.At).UTC()
		}
		return append(args, at, after.Null)
	default:
		return append(args, after.Key, after.Null)
	}
}

func manifestOrderSQL(sortBy, sortDir string) orderClause {
	dir, op := orderDirOp(sortDir)
	switch sortBy {
	case "name":
		return manifestNullLast("(NULLIF(btrim(m.name), '') IS NULL)", "lower(COALESCE(NULLIF(btrim(m.name), ''), ''))", "text", dir, op)
	case "ownerId":
		return manifestNullLast("(NULLIF(ow.item_id, '') IS NULL)", "COALESCE(NULLIF(ow.item_id, ''), '')", "text", dir, op)
	case "tribeId":
		return manifestNullLast("(NULLIF(ow.tribe_id, '') IS NULL)", "COALESCE(NULLIF(ow.tribe_id, ''), '')", "text", dir, op)
	case "memberCount":
		return manifestDirectOrder("COALESCE(mcnt.member_count, 0)", "bigint", dir, op)
	case "assemblyCount":
		return manifestDirectOrder("COALESCE(acnt.assembly_count, 0)", "bigint", dir, op)
	case "rosterVersion":
		return manifestDirectOrder("m.roster_version", "bigint", dir, op)
	case "createdAt":
		return manifestNullLast("(ct.created_at IS NULL)", "COALESCE(ct.created_at, 'epoch'::timestamptz)", "timestamptz", dir, op)
	default:
		return orderClause{
			after:   "m.id " + op + " $11::varchar",
			orderBy: "m.id " + dir,
		}
	}
}

func manifestDirectOrder(keyExpr, cast, dir, op string) orderClause {
	return orderClause{
		after:   "(" + keyExpr + ", m.id) " + op + " ($12::" + cast + ", $11::varchar)",
		orderBy: keyExpr + " " + dir + ", m.id " + dir,
	}
}

func manifestNullLast(isNullExpr, keyExpr, cast, dir, op string) orderClause {
	return orderClause{
		after: "(" + isNullExpr + " > $13::boolean OR (" + isNullExpr + " = $13::boolean AND (" +
			keyExpr + ", m.id) " + op + " ($12::" + cast + ", $11::varchar)))",
		orderBy: isNullExpr + " ASC, " + keyExpr + " " + dir + ", m.id " + dir,
	}
}

func (db *postgresStore) manifestDetail(ctx context.Context, tenant, id string) (*manifestDetail, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var detail *manifestDetail
	err := pgx.BeginTxFunc(ctx, db.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		core, err := loadActiveManifestCore(ctx, tx, tenant, id)
		if errors.Is(err, pgx.ErrNoRows) {
			detail, err = loadDeletedManifestDetail(ctx, tx, tenant, id)
			return err
		}
		if err != nil {
			return err
		}
		detail, err = buildActiveManifestDetail(ctx, tx, tenant, core)
		return err
	})
	if err != nil {
		return nil, err
	}
	detail.MemberCount = int64(len(detail.Members))
	detail.AssemblyCount = int64(len(detail.Assemblies))
	normalizeManifestDetailSlices(detail)
	return detail, nil
}

type activeManifestCore struct {
	ID                string
	CapID             string
	Name              *string
	CharactersTableID *string
	Version           int64
	RosterVersion     int64
	OwnerID           *string
	OwnerName         *string
	OwnerTribeID      *string
	OwnerAddress      *string
	CreatedAt         *time.Time
}

func loadActiveManifestCore(ctx context.Context, tx pgx.Tx, tenant, id string) (activeManifestCore, error) {
	var c activeManifestCore
	err := tx.QueryRow(ctx, activeManifestCoreSQL, tenant, id).Scan(
		&c.ID, &c.CapID, &c.Name, &c.CharactersTableID, &c.Version, &c.RosterVersion,
		&c.OwnerID, &c.OwnerName, &c.OwnerTribeID, &c.OwnerAddress, &c.CreatedAt,
	)
	return c, err
}

func buildActiveManifestDetail(ctx context.Context, tx pgx.Tx, tenant string, c activeManifestCore) (*manifestDetail, error) {
	var createdAt *time.Time
	if c.CreatedAt != nil {
		t := c.CreatedAt.UTC()
		createdAt = &t
	}
	d := &manifestDetail{
		ID: c.ID, CapID: c.CapID, CharactersTableID: c.CharactersTableID, Status: "active",
		Name: c.Name, Version: c.Version, RosterVersion: c.RosterVersion,
		OwnerID: c.OwnerID, OwnerName: c.OwnerName, OwnerTribeID: c.OwnerTribeID,
		OwnerAddress: c.OwnerAddress, CreatedAt: createdAt,
	}
	var err error
	if d.Members, err = queryManifestMembers(ctx, tx, tenant, c.ID); err != nil {
		return nil, err
	}
	if d.Assemblies, err = queryManifestAssemblies(ctx, tx, tenant, c.ID); err != nil {
		return nil, err
	}
	d.History, err = queryManifestHistory(ctx, tx, c.ID)
	return d, err
}

func queryManifestHistory(ctx context.Context, tx pgx.Tx, manifestID string) ([]manifestHistoryEvent, error) {
	type row struct {
		EventID        string
		Kind           string
		OccurredAt     time.Time
		Name           *string
		RosterVersion  *int64
		CharacterCount *int64
		Characters     []string
	}
	rows, err := queryTxRows[row](ctx, tx, manifestHistorySQL, manifestID)
	if err != nil {
		return nil, err
	}
	out := make([]manifestHistoryEvent, len(rows))
	for i, r := range rows {
		out[i] = manifestHistoryEvent{
			EventID: r.EventID, Kind: r.Kind, OccurredAt: r.OccurredAt.UTC(),
			Name: r.Name, RosterVersion: r.RosterVersion,
			CharacterCount: r.CharacterCount, Characters: nonNil(r.Characters),
		}
	}
	return out, nil
}

type manifestMemberRow struct {
	ID         *string
	ObjectID   string
	Name       *string
	TribeID    *string
	SuiAddress *string
	Status     string
}

func queryManifestMembers(ctx context.Context, tx pgx.Tx, tenant, manifestID string) ([]manifestMember, error) {
	rows, err := queryTxRows[manifestMemberRow](ctx, tx, manifestMembersSQL, tenant, manifestID)
	if err != nil {
		return nil, err
	}
	return mapManifestMembers(rows), nil
}

func mapManifestMembers(rows []manifestMemberRow) []manifestMember {
	out := make([]manifestMember, len(rows))
	for i, r := range rows {
		out[i] = manifestMember{
			ID: r.ID, ObjectID: r.ObjectID, Name: r.Name,
			TribeID: r.TribeID, SuiAddress: r.SuiAddress, Status: r.Status,
		}
	}
	return out
}

type manifestAssemblyRow struct {
	ID         string
	ObjectID   string
	Name       *string
	OwnerID    *string
	OwnerName  *string
	Online     *bool
	AttachedAt *time.Time
}

func queryManifestAssemblies(ctx context.Context, tx pgx.Tx, tenant, manifestID string) ([]manifestAssemblyRef, error) {
	rows, err := queryTxRows[manifestAssemblyRow](ctx, tx, manifestAssembliesSQL, tenant, manifestID)
	if err != nil {
		return nil, err
	}
	return mapManifestAssemblies(rows), nil
}

func mapManifestAssemblies(rows []manifestAssemblyRow) []manifestAssemblyRef {
	out := make([]manifestAssemblyRef, len(rows))
	for i, r := range rows {
		var attachedAt *time.Time
		if r.AttachedAt != nil {
			t := r.AttachedAt.UTC()
			attachedAt = &t
		}
		out[i] = manifestAssemblyRef{
			ID: r.ID, ObjectID: r.ObjectID, Name: r.Name,
			OwnerID: r.OwnerID, OwnerName: r.OwnerName, Online: r.Online, AttachedAt: attachedAt,
		}
	}
	return out
}

type deletedManifestRow struct {
	ID           string
	CapID        string
	Name         *string
	OwnerID      *string
	OwnerName    *string
	OwnerTribeID *string
	OwnerAddress *string
	CreatedAt    *time.Time
	DeletedAt    time.Time
}

func loadDeletedManifestDetail(ctx context.Context, tx pgx.Tx, tenant, id string) (*manifestDetail, error) {
	var r deletedManifestRow
	err := tx.QueryRow(ctx, deletedManifestCoreSQL, tenant, id).Scan(
		&r.ID, &r.CapID, &r.Name, &r.OwnerID, &r.OwnerName, &r.OwnerTribeID,
		&r.OwnerAddress, &r.CreatedAt, &r.DeletedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	deletedAt := r.DeletedAt.UTC()
	var createdAt *time.Time
	if r.CreatedAt != nil {
		t := r.CreatedAt.UTC()
		createdAt = &t
	}
	detail := &manifestDetail{
		ID: r.ID, CapID: r.CapID, Status: "deleted", Name: r.Name,
		OwnerID: r.OwnerID, OwnerName: r.OwnerName, OwnerTribeID: r.OwnerTribeID,
		OwnerAddress: r.OwnerAddress, CreatedAt: createdAt, DeletedAt: &deletedAt,
	}
	detail.History, _ = queryManifestHistory(ctx, tx, r.ID)
	return detail, nil
}

const activeManifestCoreSQL = manifestBaseCTEs + `
SELECT m.id, m.cap_id, NULLIF(btrim(m.name), ''), NULLIF(m.characters_table_id, ''),
       m.version, m.roster_version,
       ow.item_id, ow.name, ow.tribe_id, NULLIF(cap.owner_address, ''), ct.created_at
FROM indexer.manifests AS m
LEFT JOIN indexer.manifest_caps AS cap ON cap.id = m.cap_id
LEFT JOIN tenant_owners AS ow ON ow.owner_address = cap.owner_address
LEFT JOIN member_counts AS mcnt ON mcnt.manifest_id = m.id
LEFT JOIN assembly_counts AS acnt ON acnt.manifest_id = m.id
LEFT JOIN created_times AS ct ON ct.manifest_id = m.id
WHERE m.id = $2
  AND (ow.entity_id IS NOT NULL OR COALESCE(mcnt.has_tenant_member, false) OR COALESCE(acnt.assembly_count, 0) > 0)
LIMIT 1`

const manifestMembersSQL = `
SELECT COALESCE(e.item_id, del.item_id),
       mc.character_id,
       COALESCE(
           NULLIF(btrim(em.name), ''),
           (SELECT NULLIF(btrim(dm.name), '') FROM indexer.events_metadata_changed AS dm WHERE dm.entity_id = mc.character_id ORDER BY dm.occurred_at DESC, dm.event_id DESC LIMIT 1)
       ),
       COALESCE(
           NULLIF(ci.tribe_id, ''),
           (SELECT NULLIF(cu.tribe_id, '') FROM indexer.events_character_updated AS cu WHERE cu.character_id = mc.character_id ORDER BY cu.occurred_at DESC, cu.event_id DESC LIMIT 1),
           (SELECT NULLIF(cc.tribe_id, '') FROM indexer.events_character_created AS cc WHERE cc.character_id = mc.character_id ORDER BY cc.occurred_at DESC, cc.event_id DESC LIMIT 1)
       ),
       COALESCE(
           NULLIF(ci.owner_address, ''),
           (SELECT NULLIF(cc.owner_address, '') FROM indexer.events_character_created AS cc WHERE cc.character_id = mc.character_id ORDER BY cc.occurred_at DESC, cc.event_id DESC LIMIT 1)
       ),
       CASE WHEN e.id IS NOT NULL THEN 'active' ELSE 'deleted' END AS status
FROM indexer.manifest_characters AS mc
LEFT JOIN indexer.entities AS e ON e.id = mc.character_id AND e.tenant = $1
LEFT JOIN indexer.character_identities AS ci ON ci.entity_id = e.id
LEFT JOIN indexer.entity_metadata AS em ON em.entity_id = e.id
LEFT JOIN LATERAL (
    SELECT d.entity_id, d.item_id
    FROM indexer.events_entity_deleted AS d
    WHERE d.entity_id = mc.character_id AND d.tenant = $1
    ORDER BY d.occurred_at DESC, d.event_id DESC
    LIMIT 1
) AS del ON true
WHERE mc.manifest_id = $2
  AND (e.id IS NOT NULL OR del.entity_id IS NOT NULL)
ORDER BY status ASC, COALESCE(e.item_id, del.item_id, '') ASC, mc.character_id ASC`

const manifestAssembliesSQL = `
WITH event_latest AS (
    SELECT DISTINCT ON (entity_id) entity_id, manifest_id, is_attach, occurred_at
    FROM (
        SELECT entity_id, manifest_id, true AS is_attach, occurred_at, event_id
        FROM indexer.events_access_manifest_attached
        UNION ALL
        SELECT entity_id, NULL::varchar AS manifest_id, false AS is_attach, occurred_at, event_id
        FROM indexer.events_access_manifest_detached
    ) AS ev
    ORDER BY entity_id, occurred_at DESC, event_id DESC
), attached AS (
    SELECT e.id AS entity_id, ev.occurred_at AS attached_at
    FROM indexer.entity_policies AS ep
    JOIN indexer.entities AS e ON e.id = ep.entity_id
    LEFT JOIN event_latest AS ev ON ev.entity_id = e.id AND ev.is_attach AND ev.manifest_id = $2
    WHERE e.tenant = $1 AND ep.manifest_id = $2
    UNION
    SELECT e.id AS entity_id, ev.occurred_at AS attached_at
    FROM event_latest AS ev
    JOIN indexer.entities AS e ON e.id = ev.entity_id
    LEFT JOIN indexer.entity_policies AS ep ON ep.entity_id = e.id
    WHERE e.tenant = $1 AND ev.is_attach AND ev.manifest_id = $2 AND ep.entity_id IS NULL
)
SELECT e.item_id, e.id, NULLIF(btrim(m.name), ''),
       oc.item_id, NULLIF(btrim(om.name), ''),
       pg.on_at_last_settled, a.attached_at
FROM attached AS a
JOIN indexer.entities AS e ON e.id = a.entity_id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
LEFT JOIN indexer.access_caps AS ac ON ac.id = e.access_cap_id
LEFT JOIN indexer.entities AS oc ON oc.id = ac.owner_address AND oc.tenant = e.tenant
LEFT JOIN indexer.entity_metadata AS om ON om.entity_id = oc.id
LEFT JOIN indexer.power_grids AS pg ON pg.entity_id = e.id
ORDER BY a.attached_at DESC NULLS LAST, e.item_id ASC, e.id ASC`

const deletedManifestCoreSQL = `
WITH tenant_owners AS (
    SELECT DISTINCT ON (oci.owner_address)
           oci.owner_address, oc.id AS entity_id, oc.item_id,
           NULLIF(btrim(om.name), '') AS name,
           NULLIF(oci.tribe_id, '') AS tribe_id
    FROM indexer.character_identities AS oci
    JOIN indexer.entities AS oc ON oc.id = oci.entity_id
    LEFT JOIN indexer.entity_metadata AS om ON om.entity_id = oc.id
    WHERE oc.tenant = $1 AND oci.owner_address <> ''
    ORDER BY oci.owner_address, oc.item_id ASC, oc.id ASC
)
SELECT d.manifest_id,
       COALESCE(c.cap_id, ''),
       COALESCE(
           (SELECT NULLIF(btrim(r.name), '') FROM indexer.events_manifest_renamed AS r WHERE r.manifest_id = d.manifest_id ORDER BY r.occurred_at DESC, r.event_id DESC LIMIT 1),
           NULLIF(btrim(c.name), '')
       ),
       ow.item_id, ow.name, ow.tribe_id, NULLIF(cap.owner_address, ''),
       c.occurred_at, d.occurred_at
FROM indexer.events_manifest_deleted AS d
LEFT JOIN LATERAL (
    SELECT cap_id, name, occurred_at
    FROM indexer.events_manifest_created AS cr
    WHERE cr.manifest_id = d.manifest_id
    ORDER BY cr.occurred_at ASC, cr.event_id ASC
    LIMIT 1
) AS c ON true
LEFT JOIN indexer.manifest_caps AS cap ON cap.id = c.cap_id
LEFT JOIN tenant_owners AS ow ON ow.owner_address = cap.owner_address
WHERE d.manifest_id = $2
  AND (
      ow.entity_id IS NOT NULL
      OR EXISTS (
          SELECT 1 FROM indexer.events_access_manifest_attached AS a
          LEFT JOIN indexer.entities AS ae ON ae.id = a.entity_id AND ae.tenant = $1
          LEFT JOIN indexer.events_entity_deleted AS ad ON ad.entity_id = a.entity_id AND ad.tenant = $1
          WHERE a.manifest_id = d.manifest_id AND (ae.id IS NOT NULL OR ad.entity_id IS NOT NULL)
      )
      OR EXISTS (
          SELECT 1 FROM indexer.events_manifest_characters_added AS ma
          WHERE ma.manifest_id = d.manifest_id AND (
              EXISTS (SELECT 1 FROM indexer.entities AS me WHERE me.id = ANY(ma.characters) AND me.tenant = $1)
              OR EXISTS (SELECT 1 FROM indexer.events_entity_deleted AS md WHERE md.entity_id = ANY(ma.characters) AND md.tenant = $1)
          )
      )
  )
ORDER BY d.occurred_at DESC, d.event_id DESC
LIMIT 1`

const manifestHistorySQL = `
SELECT event_id, kind, occurred_at, name, roster_version, character_count, characters
FROM (
    SELECT event_id, 'created' AS kind, occurred_at,
           NULLIF(btrim(name), '') AS name,
           NULL::bigint AS roster_version,
           NULL::bigint AS character_count,
           '{}'::text[] AS characters
    FROM indexer.events_manifest_created
    WHERE manifest_id = $1
    UNION ALL
    SELECT event_id, 'renamed' AS kind, occurred_at,
           NULLIF(btrim(name), '') AS name,
           NULL::bigint AS roster_version,
           NULL::bigint AS character_count,
           '{}'::text[] AS characters
    FROM indexer.events_manifest_renamed
    WHERE manifest_id = $1
    UNION ALL
    SELECT event_id, 'characters_added' AS kind, occurred_at,
           NULL::text AS name,
           NULL::bigint AS roster_version,
           COALESCE(cardinality(characters), 0)::bigint AS character_count,
           COALESCE(characters, '{}'::text[]) AS characters
    FROM indexer.events_manifest_characters_added
    WHERE manifest_id = $1
    UNION ALL
    SELECT event_id, 'characters_removed' AS kind, occurred_at,
           NULL::text AS name,
           roster_version,
           COALESCE(cardinality(characters), 0)::bigint AS character_count,
           COALESCE(characters, '{}'::text[]) AS characters
    FROM indexer.events_manifest_characters_removed
    WHERE manifest_id = $1
    UNION ALL
    SELECT event_id, 'deleted' AS kind, occurred_at,
           NULL::text AS name,
           NULL::bigint AS roster_version,
           NULL::bigint AS character_count,
           '{}'::text[] AS characters
    FROM indexer.events_manifest_deleted
    WHERE manifest_id = $1
) AS ev
ORDER BY occurred_at DESC, event_id DESC
LIMIT 50`
