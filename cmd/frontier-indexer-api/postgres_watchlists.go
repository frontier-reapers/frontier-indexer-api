package main

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type watchlistCharRow struct {
	ID         string
	ObjectID   string
	Status     string
	Name       *string
	TribeID    string
	SuiAddress string
}

type watchlistAssemblyRow struct {
	OwnerObjectID string
	ID            string
	ObjectID      string
	Name          *string
	IsShip        bool
	AnchorFitted  bool
	Anchored      bool
	ShieldCount   int64
	ShieldsUp     int64
	ShieldsOff    int64
	PolicyOpen    *bool
	LowestFuelPct *float64
	LastSettledMs *int64
}

type watchlistKillAggRow struct {
	WatchedID           string
	Kind                string
	ID                  string
	KillID              string
	OccurredAt          time.Time
	SolarSystemID       string
	LossType            string
	CounterpartyID      string
	CounterpartyName    *string
	CounterpartyTribeID *string
}

type watchlistKillCountRow struct {
	WatchedID   string
	KillCount7d int64
	LossCount7d int64
	TopSystemID *string
}

type watchlistActivityRow struct {
	WatchedID string
	Kind      string
	LastAt    time.Time
}

type watchlistHourRow struct {
	WatchedID string
	Hour      int
	Count     int64
}

type watchlistAltCountRow struct {
	SuiAddress string
	AltCount   int64
}

func (db *postgresStore) watchlistSummary(ctx context.Context, tenant string, ids []string) (*watchlistSummaryResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out := &watchlistSummaryResponse{Items: []watchlistCharacterSummary{}}
	err := pgx.BeginTxFunc(ctx, db.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		chars, err := loadWatchlistCharacters(ctx, tx, tenant, ids)
		if err != nil || len(chars) == 0 {
			return err
		}
		ordered := orderWatchlistCharacters(ids, chars)
		if len(ordered) == 0 {
			return nil
		}
		out.Items = initWatchlistItems(ordered)
		return fillWatchlistSections(ctx, tx, tenant, out.Items)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func loadWatchlistCharacters(ctx context.Context, tx pgx.Tx, tenant string, ids []string) ([]watchlistCharRow, error) {
	active, err := queryTxRows[watchlistCharRow](ctx, tx, watchlistActiveCharsSQL, tenant, ids)
	if err != nil {
		return nil, err
	}
	missing := missingWatchlistIDs(ids, active)
	if len(missing) == 0 {
		return active, nil
	}
	deleted, err := queryTxRows[watchlistCharRow](ctx, tx, watchlistDeletedCharsSQL, tenant, missing)
	if err != nil {
		return nil, err
	}
	return append(active, deleted...), nil
}

func missingWatchlistIDs(requested []string, found []watchlistCharRow) []string {
	matched := make(map[string]struct{}, len(found)*2)
	for _, row := range found {
		matched[strings.ToLower(row.ID)] = struct{}{}
		matched[strings.ToLower(row.ObjectID)] = struct{}{}
	}
	missing := make([]string, 0)
	for _, id := range requested {
		if _, ok := matched[strings.ToLower(id)]; !ok {
			missing = append(missing, id)
		}
	}
	return missing
}

func orderWatchlistCharacters(requested []string, rows []watchlistCharRow) []watchlistCharRow {
	byKey := make(map[string]watchlistCharRow, len(rows)*2)
	for _, row := range rows {
		byKey[strings.ToLower(row.ID)] = row
		byKey[strings.ToLower(row.ObjectID)] = row
	}
	seenObj := make(map[string]struct{}, len(rows))
	ordered := make([]watchlistCharRow, 0, len(rows))
	for _, id := range requested {
		row, ok := byKey[strings.ToLower(id)]
		if !ok {
			continue
		}
		if _, dup := seenObj[row.ObjectID]; dup {
			continue
		}
		seenObj[row.ObjectID] = struct{}{}
		ordered = append(ordered, row)
	}
	return ordered
}

func initWatchlistItems(rows []watchlistCharRow) []watchlistCharacterSummary {
	items := make([]watchlistCharacterSummary, len(rows))
	for i, r := range rows {
		items[i] = watchlistCharacterSummary{
			ID:               r.ID,
			ObjectID:         r.ObjectID,
			Status:           r.Status,
			Name:             r.Name,
			TribeID:          r.TribeID,
			SuiAddress:       r.SuiAddress,
			PeakUtcHours:     []int{},
			OnlineAssemblies: []watchlistOnlineAssembly{},
		}
	}
	return items
}

type watchlistLookup struct {
	byItemID   map[string]*watchlistCharacterSummary
	byObjectID map[string]*watchlistCharacterSummary
	itemIDs    []string
	objectIDs  []string
	wallets    []string
}

func buildWatchlistLookup(items []watchlistCharacterSummary) watchlistLookup {
	lk := watchlistLookup{
		byItemID:   make(map[string]*watchlistCharacterSummary, len(items)),
		byObjectID: make(map[string]*watchlistCharacterSummary, len(items)),
		itemIDs:    make([]string, 0, len(items)),
		objectIDs:  make([]string, 0, len(items)),
		wallets:    make([]string, 0, len(items)),
	}
	walletSeen := make(map[string]struct{}, len(items))
	for i := range items {
		item := &items[i]
		lk.byItemID[item.ID] = item
		lk.byObjectID[item.ObjectID] = item
		lk.itemIDs = append(lk.itemIDs, item.ID)
		lk.objectIDs = append(lk.objectIDs, item.ObjectID)
		if item.SuiAddress != "" {
			if _, ok := walletSeen[item.SuiAddress]; !ok {
				walletSeen[item.SuiAddress] = struct{}{}
				lk.wallets = append(lk.wallets, item.SuiAddress)
			}
		}
	}
	return lk
}

func fillWatchlistSections(ctx context.Context, tx pgx.Tx, tenant string, items []watchlistCharacterSummary) error {
	lk := buildWatchlistLookup(items)
	if err := fillWatchlistAltCounts(ctx, tx, tenant, lk); err != nil {
		return err
	}
	if err := fillWatchlistAssemblies(ctx, tx, tenant, lk); err != nil {
		return err
	}
	if err := fillWatchlistKills(ctx, tx, tenant, lk); err != nil {
		return err
	}
	return fillWatchlistActivity(ctx, tx, tenant, lk)
}

func fillWatchlistAltCounts(ctx context.Context, tx pgx.Tx, tenant string, lk watchlistLookup) error {
	if len(lk.wallets) == 0 {
		return nil
	}
	rows, err := queryTxRows[watchlistAltCountRow](ctx, tx, watchlistAltCountsSQL, tenant, lk.wallets)
	if err != nil {
		return err
	}
	counts := make(map[string]int64, len(rows))
	for _, r := range rows {
		counts[r.SuiAddress] = r.AltCount
	}
	for _, item := range lk.byObjectID {
		if total, ok := counts[item.SuiAddress]; ok && total > 1 {
			item.WalletAltCount = total - 1
		}
	}
	return nil
}

func fillWatchlistAssemblies(ctx context.Context, tx pgx.Tx, tenant string, lk watchlistLookup) error {
	rows, err := queryTxRows[watchlistAssemblyRow](ctx, tx, watchlistOnlineAssembliesSQL, tenant, lk.objectIDs)
	if err != nil {
		return err
	}
	for _, r := range rows {
		item, ok := lk.byObjectID[r.OwnerObjectID]
		if !ok {
			continue
		}
		appendWatchlistAssembly(item, r)
	}
	return nil
}

func appendWatchlistAssembly(item *watchlistCharacterSummary, r watchlistAssemblyRow) {
	state := deriveShieldState(r.ShieldCount, r.ShieldsUp, r.ShieldsOff)
	asm := watchlistOnlineAssembly{
		ID:             r.ID,
		ObjectID:       r.ObjectID,
		Name:           r.Name,
		IsShip:         r.IsShip,
		AnchorFitted:   r.AnchorFitted,
		Anchored:       r.Anchored,
		ShieldState:    state,
		ShieldCount:    r.ShieldCount,
		ShieldsUpCount: r.ShieldsUp,
		PolicyOpen:     r.PolicyOpen,
		LowestFuelPct:  r.LowestFuelPct,
		LastSettledAt:  millisToUTC(r.LastSettledMs),
	}
	item.OnlineAssemblies = append(item.OnlineAssemblies, asm)
	item.OnlineAssemblyCount++
	if r.IsShip {
		item.OnlineShipCount++
		if state != shieldStateUp {
			item.OnlineUnshieldedShipCount++
		}
	}
	if r.Anchored {
		item.AnchoredOnlineCount++
	}
	if r.LowestFuelPct != nil && *r.LowestFuelPct < 25 {
		item.LowFuelAssemblyCount++
	}
}

func fillWatchlistKills(ctx context.Context, tx pgx.Tx, tenant string, lk watchlistLookup) error {
	counts, err := queryTxRows[watchlistKillCountRow](ctx, tx, watchlistKillCountsSQL, tenant, lk.itemIDs)
	if err != nil {
		return err
	}
	for _, r := range counts {
		if item, ok := lk.byItemID[r.WatchedID]; ok {
			item.KillCount7d = r.KillCount7d
			item.LossCount7d = r.LossCount7d
			item.TopSystemID = r.TopSystemID
		}
	}
	latest, err := queryTxRows[watchlistKillAggRow](ctx, tx, watchlistLatestKillsSQL, tenant, lk.itemIDs)
	if err != nil {
		return err
	}
	applyWatchlistLatestKills(lk.byItemID, latest)
	return nil
}

func applyWatchlistLatestKills(byItem map[string]*watchlistCharacterSummary, rows []watchlistKillAggRow) {
	for _, r := range rows {
		item, ok := byItem[r.WatchedID]
		if !ok {
			continue
		}
		ref := &watchlistKillRef{
			ID:                  r.ID,
			KillID:              r.KillID,
			OccurredAt:          r.OccurredAt.UTC(),
			SolarSystemID:       r.SolarSystemID,
			LossType:            r.LossType,
			CounterpartyID:      r.CounterpartyID,
			CounterpartyName:    r.CounterpartyName,
			CounterpartyTribeID: r.CounterpartyTribeID,
		}
		if r.Kind == "kill" {
			item.LastKill = ref
		} else {
			item.LastLoss = ref
		}
	}
}

func fillWatchlistActivity(ctx context.Context, tx pgx.Tx, tenant string, lk watchlistLookup) error {
	wallets := lk.wallets
	if wallets == nil {
		wallets = []string{}
	}
	lastRows, err := queryTxRows[watchlistActivityRow](ctx, tx, watchlistLastActivitySQL, tenant, lk.itemIDs, lk.objectIDs, wallets)
	if err != nil {
		return err
	}
	applyWatchlistLastActivity(lk.byItemID, lastRows)
	hourRows, err := queryTxRows[watchlistHourRow](ctx, tx, watchlistActivityHoursSQL, tenant, lk.itemIDs, lk.objectIDs, wallets)
	if err != nil {
		return err
	}
	applyWatchlistHours(lk.byItemID, hourRows)
	return nil
}

func applyWatchlistLastActivity(byItem map[string]*watchlistCharacterSummary, rows []watchlistActivityRow) {
	for _, r := range rows {
		item, ok := byItem[r.WatchedID]
		if !ok {
			continue
		}
		utc := r.LastAt.UTC()
		if item.LastChainActivityAt == nil || utc.After(*item.LastChainActivityAt) {
			kind := r.Kind
			item.LastChainActivityAt = &utc
			item.LastChainActivityKind = &kind
		}
	}
}

func applyWatchlistHours(byItem map[string]*watchlistCharacterSummary, rows []watchlistHourRow) {
	buckets := make(map[string]*[24]int64, len(byItem))
	for _, r := range rows {
		if r.Hour < 0 || r.Hour > 23 {
			continue
		}
		b, ok := buckets[r.WatchedID]
		if !ok {
			b = &[24]int64{}
			buckets[r.WatchedID] = b
		}
		b[r.Hour] += r.Count
	}
	for id, b := range buckets {
		if item, ok := byItem[id]; ok {
			item.PeakUtcHours = topPeakUTCHours(*b)
		}
	}
}

const watchlistActiveCharsSQL = `
SELECT e.item_id, e.id, 'active'::text, NULLIF(btrim(m.name), ''), c.tribe_id, c.owner_address
FROM indexer.character_identities AS c
JOIN indexer.entities AS e ON e.id = c.entity_id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
WHERE e.tenant = $1 AND (e.item_id = ANY($2::varchar[]) OR e.id = ANY($2::varchar[]))`

const watchlistDeletedCharsSQL = `
SELECT DISTINCT ON (d.entity_id)
       d.item_id, d.entity_id, 'deleted'::text,
       (SELECT NULLIF(btrim(dm.name), '') FROM indexer.events_metadata_changed AS dm WHERE dm.entity_id = d.entity_id ORDER BY dm.occurred_at DESC, dm.event_id DESC LIMIT 1),
       COALESCE(
           (SELECT NULLIF(cu.tribe_id, '') FROM indexer.events_character_updated AS cu WHERE cu.character_id = d.entity_id ORDER BY cu.occurred_at DESC, cu.event_id DESC LIMIT 1),
           cc.tribe_id
       ),
       cc.owner_address
FROM indexer.events_entity_deleted AS d
JOIN indexer.events_character_created AS cc ON cc.tenant = $1 AND cc.character_id = d.entity_id
WHERE d.tenant = $1 AND (d.item_id = ANY($2::varchar[]) OR d.entity_id = ANY($2::varchar[]))
ORDER BY d.entity_id, d.occurred_at DESC, d.event_id DESC`

const watchlistAltCountsSQL = `
SELECT c.owner_address, count(*)::bigint
FROM indexer.character_identities AS c
JOIN indexer.entities AS e ON e.id = c.entity_id
WHERE e.tenant = $1 AND c.owner_address = ANY($2::varchar[])
GROUP BY c.owner_address`

const watchlistOnlineAssembliesSQL = `
WITH owned AS (
    SELECT ac.owner_address AS owner_object_id,
           ae.id AS entity_id,
           ae.item_id,
           NULLIF(btrim(m.name), '') AS name,
           pg.id AS grid_id,
           pg.last_settled_ms,
           ep.open AS policy_open
    FROM indexer.entities AS ae
    LEFT JOIN indexer.character_identities AS aci ON aci.entity_id = ae.id
    JOIN indexer.access_caps AS ac ON ac.id = ae.access_cap_id
    JOIN indexer.power_grids AS pg ON pg.entity_id = ae.id AND pg.on_at_last_settled = true
    LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = ae.id
    LEFT JOIN indexer.entity_policies AS ep ON ep.entity_id = ae.id
    WHERE ae.tenant = $1 AND aci.entity_id IS NULL AND ac.owner_address = ANY($2::varchar[])
), mods AS (
    SELECT gm.entity_id,
           bool_or(gm.type_id IN (95323,95319,95320,95326,95663,95810,97359,97360,97931,98342,98872,98873,98876)) AS is_ship,
           bool_or(gm.type_id IN (99000,99419)) AS anchor_fitted,
           bool_or(gm.type_id IN (99000,99419) AND pm.desired_online IS TRUE AND COALESCE(pm.active_draw_at_last_settled, 0) > 0) AS anchored,
           count(*) FILTER (WHERE gm.type_id = 99034)::bigint AS shield_cnt,
           count(*) FILTER (WHERE gm.type_id = 99034 AND pm.desired_online IS TRUE AND COALESCE(pm.active_draw_at_last_settled, 0) > 0)::bigint AS shields_up,
           count(*) FILTER (WHERE gm.type_id = 99034 AND pm.desired_online IS FALSE)::bigint AS shields_off
    FROM owned AS o
    JOIN indexer.generic_modules AS gm ON gm.entity_id = o.entity_id
    LEFT JOIN indexer.power_grid_modules AS pm ON pm.grid_id = o.grid_id AND pm.module_id = gm.component_id
    GROUP BY gm.entity_id
), fuel AS (
    SELECT fb.grid_id,
           min(round((GREATEST(0, (fb.fuel_quantity::numeric / 1000000000.0) * fb.fuel_unit_volume::numeric) * 100.0 / fb.capacity::numeric), 2))::double precision AS lowest_fuel_pct
    FROM owned AS o
    JOIN indexer.power_grid_fuel_bays AS fb ON fb.grid_id = o.grid_id AND fb.capacity > 0
    GROUP BY fb.grid_id
)
SELECT o.owner_object_id,
       o.item_id,
       o.entity_id,
       o.name,
       COALESCE(md.is_ship, false),
       COALESCE(md.anchor_fitted, false),
       COALESCE(md.anchored, false),
       COALESCE(md.shield_cnt, 0)::bigint,
       COALESCE(md.shields_up, 0)::bigint,
       COALESCE(md.shields_off, 0)::bigint,
       o.policy_open,
       f.lowest_fuel_pct,
       o.last_settled_ms
FROM owned AS o
LEFT JOIN mods AS md ON md.entity_id = o.entity_id
LEFT JOIN fuel AS f ON f.grid_id = o.grid_id
ORDER BY o.owner_object_id ASC, (COALESCE(o.last_settled_ms, 0) <= 0) ASC, COALESCE(o.last_settled_ms, 0) DESC, o.item_id ASC`

const watchlistKillCountsSQL = `
WITH dedup AS (
    SELECT DISTINCT ON (kill_id)
           kill_id, occurred_at, solar_system_id, killer_id, victim_id
    FROM indexer.killmails
    WHERE tenant = $1 AND (killer_id = ANY($2::varchar[]) OR victim_id = ANY($2::varchar[]))
    ORDER BY kill_id, occurred_at DESC, id DESC
), participant AS (
    SELECT killer_id AS watched_id, solar_system_id, occurred_at, 1 AS is_kill, 0 AS is_loss
    FROM dedup WHERE killer_id = ANY($2::varchar[])
    UNION ALL
    SELECT victim_id AS watched_id, solar_system_id, occurred_at, 0 AS is_kill, 1 AS is_loss
    FROM dedup WHERE victim_id = ANY($2::varchar[])
), top_sys AS (
    SELECT DISTINCT ON (watched_id) watched_id, solar_system_id
    FROM participant
    GROUP BY watched_id, solar_system_id
    ORDER BY watched_id, count(*) DESC, solar_system_id ASC
), agg AS (
    SELECT watched_id,
           count(*) FILTER (WHERE is_kill = 1 AND occurred_at >= now() - INTERVAL '7 days')::bigint AS kill_7d,
           count(*) FILTER (WHERE is_loss = 1 AND occurred_at >= now() - INTERVAL '7 days')::bigint AS loss_7d
    FROM participant
    GROUP BY watched_id
)
SELECT a.watched_id, a.kill_7d, a.loss_7d, ts.solar_system_id
FROM agg AS a
LEFT JOIN top_sys AS ts ON ts.watched_id = a.watched_id`

const watchlistLatestKillsSQL = `
WITH dedup AS (
    SELECT DISTINCT ON (kill_id)
           id, kill_id, occurred_at, solar_system_id, upper(loss_type) AS loss_type, killer_id, victim_id
    FROM indexer.killmails
    WHERE tenant = $1 AND (killer_id = ANY($2::varchar[]) OR victim_id = ANY($2::varchar[]))
    ORDER BY kill_id, occurred_at DESC, id DESC
), ranked AS (
    (SELECT DISTINCT ON (killer_id)
           killer_id AS watched_id, 'kill'::text AS kind, id, kill_id, occurred_at, solar_system_id, loss_type, victim_id AS opp_id
    FROM dedup WHERE killer_id = ANY($2::varchar[])
    ORDER BY killer_id, occurred_at DESC, id DESC)
    UNION ALL
    (SELECT DISTINCT ON (victim_id)
           victim_id AS watched_id, 'loss'::text AS kind, id, kill_id, occurred_at, solar_system_id, loss_type, killer_id AS opp_id
    FROM dedup WHERE victim_id = ANY($2::varchar[])
    ORDER BY victim_id, occurred_at DESC, id DESC)
)
SELECT r.watched_id, r.kind, r.id, r.kill_id, r.occurred_at, r.solar_system_id, r.loss_type, r.opp_id,
       NULLIF(btrim(em.name), ''), NULLIF(ci.tribe_id, '')
FROM ranked AS r
LEFT JOIN indexer.entities AS e ON e.tenant = $1 AND e.item_id = r.opp_id
LEFT JOIN indexer.character_identities AS ci ON ci.entity_id = e.id
LEFT JOIN indexer.entity_metadata AS em ON em.entity_id = e.id`

const watchlistActivityEventsCTE = `
WITH watched AS (
    SELECT e.item_id AS watched_id, e.id AS object_id, c.owner_address AS wallet
    FROM indexer.character_identities AS c
    JOIN indexer.entities AS e ON e.id = c.entity_id
    WHERE e.tenant = $1 AND e.id = ANY($3::varchar[])
), owned AS (
    SELECT w.watched_id, ae.id AS entity_id
    FROM watched AS w
    JOIN indexer.access_caps AS ac ON ac.owner_address = w.object_id
    JOIN indexer.entities AS ae ON ae.access_cap_id = ac.id AND ae.tenant = $1
    LEFT JOIN indexer.character_identities AS aci ON aci.entity_id = ae.id
    WHERE aci.entity_id IS NULL
), ops AS (
    SELECT o.watched_id, ev.occurred_at
    FROM (
        SELECT entity_id, occurred_at FROM indexer.events_power_toggled WHERE occurred_at >= now() - INTERVAL '30 days'
        UNION ALL SELECT entity_id, occurred_at FROM indexer.events_fuel_added WHERE occurred_at >= now() - INTERVAL '30 days'
        UNION ALL SELECT entity_id, occurred_at FROM indexer.events_fuel_withdrawn WHERE occurred_at >= now() - INTERVAL '30 days'
        UNION ALL SELECT entity_id, occurred_at FROM indexer.events_fuel_siphoned WHERE occurred_at >= now() - INTERVAL '30 days'
        UNION ALL SELECT entity_id, occurred_at FROM indexer.events_item_deposited WHERE occurred_at >= now() - INTERVAL '30 days'
        UNION ALL SELECT entity_id, occurred_at FROM indexer.events_item_withdrawn WHERE occurred_at >= now() - INTERVAL '30 days'
        UNION ALL SELECT entity_id, occurred_at FROM indexer.events_items_deposited WHERE occurred_at >= now() - INTERVAL '30 days'
        UNION ALL SELECT entity_id, occurred_at FROM indexer.events_items_withdrawn WHERE occurred_at >= now() - INTERVAL '30 days'
        UNION ALL SELECT target_id AS entity_id, occurred_at FROM indexer.events_entity_docked WHERE occurred_at >= now() - INTERVAL '30 days'
        UNION ALL SELECT target_id AS entity_id, occurred_at FROM indexer.events_entity_undocked WHERE occurred_at >= now() - INTERVAL '30 days'
        UNION ALL SELECT entity_id, occurred_at FROM indexer.events_module_desired_state_changed WHERE occurred_at >= now() - INTERVAL '30 days'
        UNION ALL SELECT entity_id, occurred_at FROM indexer.events_access_manifest_attached WHERE occurred_at >= now() - INTERVAL '30 days'
        UNION ALL SELECT entity_id, occurred_at FROM indexer.events_access_manifest_detached WHERE occurred_at >= now() - INTERVAL '30 days'
    ) AS ev
    JOIN owned AS o ON o.entity_id = ev.entity_id
), econ AS (
    SELECT w.watched_id, f.occurred_at
    FROM indexer.eve_coin_flows AS f
    JOIN watched AS w ON w.wallet = f.sender
    WHERE w.wallet <> '' AND f.sender = ANY($4::varchar[]) AND f.occurred_at >= now() - INTERVAL '30 days'
), combat AS (
    SELECT k.watched_id, k.occurred_at
    FROM (
        SELECT killer_id AS watched_id, occurred_at FROM indexer.killmails
        WHERE tenant = $1 AND killer_id = ANY($2::varchar[]) AND occurred_at >= now() - INTERVAL '30 days'
        UNION ALL
        SELECT victim_id AS watched_id, occurred_at FROM indexer.killmails
        WHERE tenant = $1 AND victim_id = ANY($2::varchar[]) AND occurred_at >= now() - INTERVAL '30 days'
    ) AS k
)`

const watchlistLastActivitySQL = watchlistActivityEventsCTE + `
SELECT watched_id, 'ops'::text AS kind, max(occurred_at) AS last_at FROM ops GROUP BY watched_id
UNION ALL
SELECT watched_id, 'economy'::text AS kind, max(occurred_at) AS last_at FROM econ GROUP BY watched_id
UNION ALL
SELECT watched_id, 'combat'::text AS kind, max(occurred_at) AS last_at FROM combat GROUP BY watched_id`

const watchlistActivityHoursSQL = watchlistActivityEventsCTE + `, all_ev AS (
    SELECT watched_id, occurred_at FROM ops
    UNION ALL SELECT watched_id, occurred_at FROM econ
    UNION ALL SELECT watched_id, occurred_at FROM combat
)
SELECT watched_id, EXTRACT(HOUR FROM occurred_at AT TIME ZONE 'UTC')::int AS hr, count(*)::bigint
FROM all_ev
GROUP BY 1, 2`
