package main

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

func (db *postgresStore) search(ctx context.Context, tenant, query string) (*chainSearchResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out := &chainSearchResult{Query: query}
	err := pgx.BeginTxFunc(ctx, db.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		if out.Characters, err = querySearchCharacters(ctx, tx, tenant, query); err != nil {
			return err
		}
		if out.Tribes, err = querySearchTribes(ctx, tx, tenant, query); err != nil {
			return err
		}
		if out.Assemblies, err = querySearchAssemblies(ctx, tx, tenant, query); err != nil {
			return err
		}
		out.Manifests, err = querySearchManifests(ctx, tx, tenant, query)
		return err
	})
	if err != nil {
		return nil, err
	}
	normalizeSearchResult(out)
	return out, nil
}

func querySearchCharacters(ctx context.Context, tx pgx.Tx, tenant, q string) ([]searchCharacterHit, error) {
	type row struct {
		ID      string
		Name    *string
		TribeID string
	}
	rows, err := queryTxRows[row](ctx, tx, searchCharactersSQL, tenant, q)
	if err != nil {
		return nil, err
	}
	out := make([]searchCharacterHit, len(rows))
	for i, r := range rows {
		out[i] = searchCharacterHit{ID: r.ID, Name: r.Name, TribeID: r.TribeID}
	}
	return out, nil
}

func querySearchTribes(ctx context.Context, tx pgx.Tx, tenant, q string) ([]searchTribeHit, error) {
	type row struct {
		ID          string
		MemberCount int64
	}
	rows, err := queryTxRows[row](ctx, tx, searchTribesSQL, tenant, q)
	if err != nil {
		return nil, err
	}
	out := make([]searchTribeHit, len(rows))
	for i, r := range rows {
		out[i] = searchTribeHit{ID: r.ID, MemberCount: r.MemberCount}
	}
	return out, nil
}

func querySearchAssemblies(ctx context.Context, tx pgx.Tx, tenant, q string) ([]searchAssemblyHit, error) {
	type row struct {
		ID           string
		ObjectID     string
		Name         *string
		OwnerTribeID *string
		Online       *bool
		PolicyOpen   *bool
	}
	rows, err := queryTxRows[row](ctx, tx, searchAssembliesSQL, tenant, q)
	if err != nil {
		return nil, err
	}
	out := make([]searchAssemblyHit, len(rows))
	for i, r := range rows {
		out[i] = searchAssemblyHit{
			ID: r.ID, ObjectID: r.ObjectID, Name: r.Name,
			OwnerTribeID: r.OwnerTribeID, Online: r.Online, PolicyOpen: r.PolicyOpen,
		}
	}
	return out, nil
}

func querySearchManifests(ctx context.Context, tx pgx.Tx, tenant, q string) ([]searchManifestHit, error) {
	type row struct {
		ID           string
		Name         *string
		OwnerTribeID *string
		MemberCount  int64
	}
	rows, err := queryTxRows[row](ctx, tx, searchManifestsSQL, tenant, q)
	if err != nil {
		return nil, err
	}
	out := make([]searchManifestHit, len(rows))
	for i, r := range rows {
		out[i] = searchManifestHit{
			ID: r.ID, Name: r.Name, OwnerTribeID: r.OwnerTribeID, MemberCount: r.MemberCount,
		}
	}
	return out, nil
}

const searchCharactersSQL = `
SELECT e.item_id, NULLIF(btrim(m.name), ''), c.tribe_id
FROM indexer.character_identities AS c
JOIN indexer.entities AS e ON e.id = c.entity_id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
WHERE e.tenant = $1
  AND (e.item_id = $2 OR strpos(lower(m.name), lower($2)) > 0 OR strpos(lower(c.owner_address), lower($2)) > 0)
ORDER BY (e.item_id = $2) DESC, e.item_id ASC
LIMIT 5`

const searchTribesSQL = `
SELECT c.tribe_id, count(*)::bigint AS member_count
FROM indexer.character_identities AS c
JOIN indexer.entities AS e ON e.id = c.entity_id
WHERE e.tenant = $1 AND c.tribe_id <> ''
  AND (c.tribe_id = $2 OR strpos(c.tribe_id, $2) > 0)
GROUP BY c.tribe_id
ORDER BY (c.tribe_id = $2) DESC, member_count DESC, c.tribe_id ASC
LIMIT 5`

const searchAssembliesSQL = `
SELECT e.item_id, e.id, NULLIF(btrim(m.name), ''), NULLIF(oci.tribe_id, ''),
       pg.on_at_last_settled, ep.open
FROM indexer.entities AS e
LEFT JOIN indexer.character_identities AS self_char ON self_char.entity_id = e.id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
LEFT JOIN indexer.access_caps AS ac ON ac.id = e.access_cap_id
LEFT JOIN indexer.entities AS oc ON oc.id = ac.owner_address AND oc.tenant = e.tenant
LEFT JOIN indexer.character_identities AS oci ON oci.entity_id = oc.id
LEFT JOIN indexer.power_grids AS pg ON pg.entity_id = e.id
LEFT JOIN indexer.entity_policies AS ep ON ep.entity_id = e.id
WHERE e.tenant = $1
  AND self_char.entity_id IS NULL
  AND (e.item_id = $2 OR strpos(lower(e.id), lower($2)) > 0 OR strpos(lower(m.name), lower($2)) > 0)
ORDER BY (e.item_id = $2) DESC, e.item_id ASC
LIMIT 5`

const searchManifestsSQL = `
WITH tenant_owners AS (
    SELECT DISTINCT ON (oci.owner_address)
           oci.owner_address, oc.id AS entity_id, NULLIF(oci.tribe_id, '') AS tribe_id
    FROM indexer.character_identities AS oci
    JOIN indexer.entities AS oc ON oc.id = oci.entity_id
    WHERE oc.tenant = $1 AND oci.owner_address <> ''
    ORDER BY oci.owner_address, oc.item_id ASC
), member_counts AS (
    SELECT manifest_id, count(*)::bigint AS cnt
    FROM indexer.manifest_characters
    GROUP BY manifest_id
)
SELECT m.id, NULLIF(btrim(m.name), ''), ow.tribe_id, COALESCE(mc.cnt, 0)::bigint
FROM indexer.manifests AS m
LEFT JOIN indexer.manifest_caps AS cap ON cap.id = m.cap_id
LEFT JOIN tenant_owners AS ow ON ow.owner_address = cap.owner_address
LEFT JOIN member_counts AS mc ON mc.manifest_id = m.id
WHERE (ow.entity_id IS NOT NULL OR EXISTS (
          SELECT 1 FROM indexer.manifest_characters AS mch
          JOIN indexer.entities AS me ON me.id = mch.character_id AND me.tenant = $1
          WHERE mch.manifest_id = m.id
      ))
  AND (m.id = $2 OR strpos(lower(m.id), lower($2)) > 0 OR strpos(lower(m.name), lower($2)) > 0)
ORDER BY (m.id = $2) DESC, m.id ASC
LIMIT 5`
