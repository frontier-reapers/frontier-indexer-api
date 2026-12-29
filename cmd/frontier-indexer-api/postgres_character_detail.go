package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type activeCharacterCore struct {
	ID           string
	ObjectID     string
	Name         *string
	TribeID      string
	SuiAddress   string
	EVEBalance   *string
	EVEDecimals  *int16
	EVESymbol    *string
	EVECoinCount int64
}

func (db *postgresStore) characterDetail(ctx context.Context, tenant, id string) (*characterDetail, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var detail *characterDetail
	err := pgx.BeginTxFunc(ctx, db.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		core, err := loadActiveCharacterCore(ctx, tx, tenant, id)
		if errors.Is(err, pgx.ErrNoRows) {
			detail, err = loadDeletedCharacterCore(ctx, tx, tenant, id)
		} else if err == nil {
			detail = activeCharacterToDetail(core)
		}
		if err != nil {
			return err
		}
		return fillCharacterDetailSections(ctx, tx, tenant, detail)
	})
	if err != nil {
		return nil, err
	}
	normalizeCharacterDetailSlices(detail)
	return detail, nil
}

func activeCharacterToDetail(c activeCharacterCore) *characterDetail {
	return &characterDetail{
		ID: c.ID, ObjectID: c.ObjectID, Status: "active", Name: c.Name,
		TribeID: c.TribeID, SuiAddress: c.SuiAddress,
		EVE: buildCharacterEVE(c.EVEBalance, c.EVEDecimals, c.EVESymbol, c.EVECoinCount),
	}
}

func loadActiveCharacterCore(ctx context.Context, tx pgx.Tx, tenant, id string) (activeCharacterCore, error) {
	var c activeCharacterCore
	err := tx.QueryRow(ctx, activeCharacterCoreSQL, tenant, id).Scan(
		&c.ID, &c.ObjectID, &c.Name, &c.TribeID, &c.SuiAddress,
		&c.EVEBalance, &c.EVEDecimals, &c.EVESymbol, &c.EVECoinCount,
	)
	return c, err
}

type deletedCharacterCore struct {
	ID         string
	ObjectID   string
	Name       *string
	TribeID    string
	SuiAddress string
	DeletedAt  time.Time
}

func loadDeletedCharacterCore(ctx context.Context, tx pgx.Tx, tenant, id string) (*characterDetail, error) {
	var c deletedCharacterCore
	err := tx.QueryRow(ctx, deletedCharacterCoreSQL, tenant, id).Scan(
		&c.ID, &c.ObjectID, &c.Name, &c.TribeID, &c.SuiAddress, &c.DeletedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	deletedAt := c.DeletedAt.UTC()
	return &characterDetail{
		ID: c.ID, ObjectID: c.ObjectID, Status: "deleted", Name: c.Name,
		TribeID: c.TribeID, SuiAddress: c.SuiAddress, DeletedAt: &deletedAt,
	}, nil
}

func fillCharacterDetailSections(ctx context.Context, tx pgx.Tx, tenant string, d *characterDetail) error {
	d.CreatedAt = queryCharacterCreatedAt(ctx, tx, tenant, d.ObjectID)
	var err error
	if d.TribeHistory, err = queryCharacterTribeHistory(ctx, tx, tenant, d.ObjectID); err != nil {
		return err
	}
	if err = fillCharacterManifests(ctx, tx, tenant, d); err != nil {
		return err
	}
	if err = fillCharacterActivity(ctx, tx, tenant, d); err != nil {
		return err
	}
	return fillCharacterInsights(ctx, tx, tenant, d)
}

func queryCharacterCreatedAt(ctx context.Context, tx pgx.Tx, tenant, entityID string) *time.Time {
	var created time.Time
	if err := tx.QueryRow(ctx, characterCreatedAtSQL, tenant, entityID).Scan(&created); err != nil {
		return queryEntityCreatedAt(ctx, tx, entityID)
	}
	utc := created.UTC()
	return &utc
}

type characterTribeEventRow struct {
	TribeID    string
	Event      string
	OccurredAt time.Time
}

func queryCharacterTribeHistory(ctx context.Context, tx pgx.Tx, tenant, entityID string) ([]characterTribeEvent, error) {
	rows, err := queryTxRows[characterTribeEventRow](ctx, tx, characterTribeHistorySQL, tenant, entityID)
	if err != nil {
		return nil, err
	}
	out := make([]characterTribeEvent, len(rows))
	for i, r := range rows {
		out[i] = characterTribeEvent{TribeID: r.TribeID, Event: r.Event, OccurredAt: r.OccurredAt.UTC()}
	}
	return out, nil
}

type characterManifestRefRow struct {
	ID            string
	Name          *string
	IsOwner       bool
	IsMember      bool
	RosterVersion int64
	MemberCount   int64
	AssemblyCount int64
	CreatedAt     *time.Time
}

func manifestRole(isOwner, isMember bool) string {
	if isOwner && isMember {
		return "owner_and_member"
	}
	if isOwner {
		return "owner"
	}
	return "member"
}

func fillCharacterManifests(ctx context.Context, tx pgx.Tx, tenant string, d *characterDetail) error {
	if err := tx.QueryRow(ctx, characterManifestCountSQL, d.ObjectID, d.SuiAddress).Scan(&d.ManifestCount); err != nil {
		return err
	}
	rows, err := queryTxRows[characterManifestRefRow](ctx, tx, characterManifestsSQL, tenant, d.ObjectID, d.SuiAddress, detailListLimit)
	if err != nil {
		return err
	}
	d.Manifests = mapCharacterManifests(rows)
	return nil
}

func mapCharacterManifests(rows []characterManifestRefRow) []characterManifestRef {
	out := make([]characterManifestRef, len(rows))
	for i, r := range rows {
		var createdAt *time.Time
		if r.CreatedAt != nil {
			t := r.CreatedAt.UTC()
			createdAt = &t
		}
		out[i] = characterManifestRef{
			ID: r.ID, Name: r.Name, Role: manifestRole(r.IsOwner, r.IsMember),
			RosterVersion: r.RosterVersion, MemberCount: r.MemberCount,
			AssemblyCount: r.AssemblyCount, CreatedAt: createdAt,
		}
	}
	return out
}

func fillCharacterActivity(ctx context.Context, tx pgx.Tx, tenant string, d *characterDetail) error {
	asmQ := pageQuery{limit: detailListLimit, ownerID: d.ID, sortBy: "lastSettledAt", sortDir: "desc"}
	killQ := pageQuery{limit: detailListLimit, killerID: d.ID, sortBy: "occurredAt", sortDir: "desc"}
	lossQ := pageQuery{limit: detailListLimit, victimID: d.ID, sortBy: "occurredAt", sortDir: "desc"}
	if err := queryCountPair(ctx, tx, buildAssembliesCountQuery, tenant, asmQ, &d.AssemblyCount); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, characterKillCountSQL, tenant, d.ID).Scan(&d.KillCount); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, characterLossCountSQL, tenant, d.ID).Scan(&d.LossCount); err != nil {
		return err
	}
	var err error
	if d.Assemblies, err = loadAssemblyList(ctx, tx, tenant, asmQ); err != nil {
		return err
	}
	if d.Kills, err = loadKillList(ctx, tx, tenant, killQ); err != nil {
		return err
	}
	d.Losses, err = loadKillList(ctx, tx, tenant, lossQ)
	return err
}

func queryCountPair(ctx context.Context, tx pgx.Tx, build func(string, pageQuery) (string, []any), tenant string, q pageQuery, dest *int64) error {
	sql, args := build(tenant, q)
	return tx.QueryRow(ctx, sql, args...).Scan(dest)
}

const characterKillCountSQL = `
SELECT count(DISTINCT kill_id)::bigint
FROM indexer.killmails
WHERE tenant = $1 AND killer_id = $2`

const characterLossCountSQL = `
SELECT count(DISTINCT kill_id)::bigint
FROM indexer.killmails
WHERE tenant = $1 AND victim_id = $2`

const activeCharacterCoreSQL = `
WITH eve_meta AS (
    SELECT decimals, symbol FROM indexer.eve_currency ORDER BY checkpoint_updated DESC LIMIT 1
), eve_bal AS (
    SELECT owner_address, sum(balance)::text AS balance_text, count(*)::bigint AS coin_count
    FROM indexer.eve_coins GROUP BY owner_address
)
SELECT e.item_id, e.id, NULLIF(btrim(m.name), ''), c.tribe_id, c.owner_address,
       eb.balance_text, em.decimals, em.symbol, COALESCE(eb.coin_count, 0)
FROM indexer.character_identities AS c
JOIN indexer.entities AS e ON e.id = c.entity_id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
LEFT JOIN eve_bal AS eb ON eb.owner_address = c.owner_address
LEFT JOIN eve_meta AS em ON true
WHERE e.tenant = $1 AND (e.item_id = $2 OR e.id = $2)
LIMIT 1`

const deletedCharacterCoreSQL = `
SELECT d.item_id, d.entity_id,
       (SELECT NULLIF(btrim(dm.name), '') FROM indexer.events_metadata_changed AS dm WHERE dm.entity_id = d.entity_id ORDER BY dm.occurred_at DESC, dm.event_id DESC LIMIT 1),
       COALESCE(
           (SELECT NULLIF(cu.tribe_id, '') FROM indexer.events_character_updated AS cu WHERE cu.character_id = d.entity_id ORDER BY cu.occurred_at DESC, cu.event_id DESC LIMIT 1),
           cc.tribe_id
       ),
       cc.owner_address,
       d.occurred_at
FROM indexer.events_entity_deleted AS d
JOIN indexer.events_character_created AS cc ON cc.tenant = $1 AND cc.character_id = d.entity_id
WHERE d.tenant = $1 AND (d.item_id = $2 OR d.entity_id = $2)
ORDER BY d.occurred_at DESC, d.event_id DESC
LIMIT 1`

const characterCreatedAtSQL = `
SELECT occurred_at
FROM indexer.events_character_created
WHERE tenant = $1 AND character_id = $2
ORDER BY occurred_at ASC, event_id ASC
LIMIT 1`

const characterTribeHistorySQL = `
SELECT tribe_id, event_kind, occurred_at
FROM (
    SELECT tribe_id, 'created' AS event_kind, occurred_at, event_id
    FROM indexer.events_character_created
    WHERE tenant = $1 AND character_id = $2 AND tribe_id <> ''
    UNION ALL
    SELECT tribe_id, 'updated' AS event_kind, occurred_at, event_id
    FROM indexer.events_character_updated
    WHERE tenant = $1 AND character_id = $2 AND tribe_id <> ''
) AS h
ORDER BY occurred_at DESC, event_id DESC
LIMIT 50`

const characterManifestCountSQL = `
SELECT count(DISTINCT m.id)::bigint
FROM indexer.manifests AS m
LEFT JOIN indexer.manifest_caps AS cap ON cap.id = m.cap_id AND $2::varchar <> '' AND cap.owner_address = $2
LEFT JOIN indexer.manifest_characters AS mc ON mc.manifest_id = m.id AND mc.character_id = $1
WHERE cap.id IS NOT NULL OR mc.manifest_id IS NOT NULL`

const characterManifestsSQL = `
WITH active_attachments AS (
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
    SELECT manifest_id, count(*)::bigint AS member_count
    FROM indexer.manifest_characters
    GROUP BY manifest_id
), created_times AS (
    SELECT manifest_id, min(occurred_at) AS created_at
    FROM indexer.events_manifest_created
    GROUP BY manifest_id
)
SELECT m.id, NULLIF(btrim(m.name), ''),
       (cap.id IS NOT NULL),
       (mc.manifest_id IS NOT NULL),
       m.roster_version,
       COALESCE(mcnt.member_count, 0)::bigint,
       COALESCE(acnt.assembly_count, 0)::bigint,
       ct.created_at
FROM indexer.manifests AS m
LEFT JOIN indexer.manifest_caps AS cap ON cap.id = m.cap_id AND $3::varchar <> '' AND cap.owner_address = $3
LEFT JOIN indexer.manifest_characters AS mc ON mc.manifest_id = m.id AND mc.character_id = $2
LEFT JOIN member_counts AS mcnt ON mcnt.manifest_id = m.id
LEFT JOIN assembly_counts AS acnt ON acnt.manifest_id = m.id
LEFT JOIN created_times AS ct ON ct.manifest_id = m.id
WHERE cap.id IS NOT NULL OR mc.manifest_id IS NOT NULL
ORDER BY (cap.id IS NOT NULL) DESC, ct.created_at DESC NULLS LAST, m.id ASC
LIMIT $4`
