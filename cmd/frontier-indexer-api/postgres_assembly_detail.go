package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type activeAssemblyCore struct {
	ID            string
	ObjectID      string
	Name          *string
	Description   *string
	URL           *string
	OwnerID       *string
	OwnerName     *string
	OwnerTribeID  *string
	OwnerAddress  *string
	Online        *bool
	PolicyOpen    *bool
	PolicyStatus  *string
	LastSettledMs *int64
	GridID        *string
	SectionsTbl   *string
	ModToSecTbl   *string
}

func (db *postgresStore) assemblyDetail(ctx context.Context, tenant, id string) (*assemblyDetail, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var detail *assemblyDetail
	err := pgx.BeginTxFunc(ctx, db.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		core, err := loadActiveAssemblyCore(ctx, tx, tenant, id)
		if errors.Is(err, pgx.ErrNoRows) {
			detail, err = loadDestroyedAssemblyDetail(ctx, tx, tenant, id)
			return err
		}
		if err != nil {
			return err
		}
		detail, err = buildActiveAssemblyDetail(ctx, tx, core)
		return err
	})
	if err != nil {
		return nil, err
	}
	detail.Summary = computeAssemblySummary(detail)
	normalizeDetailSlices(detail)
	return detail, nil
}

func loadActiveAssemblyCore(ctx context.Context, tx pgx.Tx, tenant, id string) (activeAssemblyCore, error) {
	var c activeAssemblyCore
	err := tx.QueryRow(ctx, activeAssemblyCoreSQL, tenant, id).Scan(
		&c.ID, &c.ObjectID, &c.Name, &c.Description, &c.URL,
		&c.OwnerID, &c.OwnerName, &c.OwnerTribeID, &c.OwnerAddress,
		&c.Online, &c.PolicyOpen, &c.PolicyStatus, &c.LastSettledMs, &c.GridID, &c.SectionsTbl, &c.ModToSecTbl,
	)
	return c, err
}

func buildActiveAssemblyDetail(ctx context.Context, tx pgx.Tx, c activeAssemblyCore) (*assemblyDetail, error) {
	d := &assemblyDetail{
		ID:            c.ID,
		ObjectID:      c.ObjectID,
		Status:        "active",
		Name:          c.Name,
		Description:   c.Description,
		URL:           c.URL,
		OwnerID:       c.OwnerID,
		OwnerName:     c.OwnerName,
		OwnerTribeID:  c.OwnerTribeID,
		OwnerAddress:  c.OwnerAddress,
		Online:        c.Online,
		PolicyOpen:    c.PolicyOpen,
		PolicyStatus:  c.PolicyStatus,
		LastSettledAt: millisToUTC(c.LastSettledMs),
	}
	d.CreatedAt = queryEntityCreatedAt(ctx, tx, c.ObjectID)
	var err error
	if d.Sections, err = queryActiveSections(ctx, tx, c.SectionsTbl); err != nil {
		return nil, err
	}
	if d.Modules, err = queryActiveModules(ctx, tx, c.ObjectID, c.GridID, c.ModToSecTbl); err != nil {
		return nil, err
	}
	if err = fillActivePowerComponents(ctx, tx, d, c.GridID, c.ModToSecTbl); err != nil {
		return nil, err
	}
	if d.Inventories, err = queryActiveInventories(ctx, tx, c.ObjectID, c.GridID, c.ModToSecTbl); err != nil {
		return nil, err
	}
	d.Dockings, err = queryActiveDockings(ctx, tx, c.ObjectID)
	if err != nil {
		return nil, err
	}
	if d.PolicyRules, err = queryAssemblyPolicyRules(ctx, tx, c.ObjectID); err != nil {
		return nil, err
	}
	if d.RecentEvents, err = queryAssemblyRecentEvents(ctx, tx, c.ObjectID); err != nil {
		return nil, err
	}
	d.Manifest = queryActiveAssemblyManifest(ctx, tx, c.ObjectID)
	return d, nil
}

func queryAssemblyPolicyRules(ctx context.Context, tx pgx.Tx, entityID string) ([]assemblyPolicyRule, error) {
	return queryTxRows[assemblyPolicyRule](ctx, tx, assemblyPolicyRulesSQL, entityID)
}

func queryAssemblyRecentEvents(ctx context.Context, tx pgx.Tx, entityID string) ([]assemblyEvent, error) {
	rows, err := queryTxRows[assemblyEvent](ctx, tx, assemblyRecentEventsSQL, entityID)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].OccurredAt = rows[i].OccurredAt.UTC()
	}
	return rows, nil
}

func fillActivePowerComponents(ctx context.Context, tx pgx.Tx, d *assemblyDetail, gridID, modToSecTbl *string) error {
	if gridID == nil || *gridID == "" {
		return nil
	}
	var err error
	if d.Generators, err = queryActiveGenerators(ctx, tx, *gridID, modToSecTbl); err != nil {
		return err
	}
	d.FuelBays, err = queryActiveFuelBays(ctx, tx, *gridID, modToSecTbl)
	return err
}

func millisToUTC(ms *int64) *time.Time {
	if ms == nil || *ms <= 0 {
		return nil
	}
	t := time.UnixMilli(*ms).UTC()
	return &t
}

func queryEntityCreatedAt(ctx context.Context, tx pgx.Tx, entityID string) *time.Time {
	var created time.Time
	if err := tx.QueryRow(ctx, entityCreatedAtSQL, entityID).Scan(&created); err != nil {
		return nil
	}
	utc := created.UTC()
	return &utc
}

func queryTxRows[T any](ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]T, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}

func queryActiveSections(ctx context.Context, tx pgx.Tx, tableID *string) ([]assemblySection, error) {
	if tableID == nil || *tableID == "" {
		return nil, nil
	}
	return queryTxRows[assemblySection](ctx, tx, activeSectionsSQL, *tableID)
}

type activeModuleRow struct {
	ComponentID   string
	TypeID        int64
	Name          *string
	SectionID     *string
	PowerReq      *int64
	DrawKind      *string
	Priority      *int64
	LineLoss      *int64
	DesiredOnline *bool
	ActiveDraw    *int64
}

func queryActiveModules(ctx context.Context, tx pgx.Tx, entityID string, gridID, modToSecTbl *string) ([]assemblyModule, error) {
	rows, err := queryTxRows[activeModuleRow](ctx, tx, activeModulesSQL, entityID, ptrStr(gridID), ptrStr(modToSecTbl))
	if err != nil {
		return nil, err
	}
	return mapActiveModules(rows), nil
}

func mapActiveModules(rows []activeModuleRow) []assemblyModule {
	out := make([]assemblyModule, len(rows))
	for i, r := range rows {
		out[i] = assemblyModule{
			ComponentID: r.ComponentID, TypeID: r.TypeID, Name: r.Name, SectionID: r.SectionID,
			PowerReq: r.PowerReq, DrawKind: r.DrawKind, Priority: r.Priority, LineLoss: r.LineLoss,
			DesiredOnline: r.DesiredOnline, ActiveDraw: r.ActiveDraw,
		}
	}
	return out
}

type activeGeneratorRow struct {
	ComponentID         string
	Name                *string
	SectionID           *string
	FuelType            int64
	SelectableFuelTypes []int64
	MaxOutputMw         int64
	ImpulseLimit        int64
	VolatilityLimit     int64
	Online              bool
}

func queryActiveGenerators(ctx context.Context, tx pgx.Tx, gridID string, modToSecTbl *string) ([]assemblyGenerator, error) {
	rows, err := queryTxRows[activeGeneratorRow](ctx, tx, activeGeneratorsSQL, gridID, ptrStr(modToSecTbl))
	if err != nil {
		return nil, err
	}
	return mapActiveGenerators(rows), nil
}

func mapActiveGenerators(rows []activeGeneratorRow) []assemblyGenerator {
	out := make([]assemblyGenerator, len(rows))
	for i, r := range rows {
		out[i] = assemblyGenerator{
			ComponentID: r.ComponentID, Name: r.Name, SectionID: r.SectionID,
			FuelType: r.FuelType, SelectableFuelTypes: r.SelectableFuelTypes,
			MaxOutputMw: r.MaxOutputMw, ImpulseLimit: r.ImpulseLimit,
			VolatilityLimit: r.VolatilityLimit, Online: r.Online,
		}
	}
	return out
}

type activeFuelBayRow struct {
	ComponentID             string
	Name                    *string
	SectionID               *string
	Online                  bool
	Capacity                int64
	ContainmentRating       int64
	FuelType                *int64
	FuelQuantity            int64
	FuelUnitVolume          int64
	FuelImpulse             int64
	FuelVolatility          int64
	FuelContainmentBurden   int64
	FuelThermalInefficiency int64
}

type stashedFuelRow struct {
	FuelBayID  string
	FuelType   *int64
	Quantity   int64
	UnitVolume int64
}

func queryActiveFuelBays(ctx context.Context, tx pgx.Tx, gridID string, modToSecTbl *string) ([]assemblyFuelBay, error) {
	rows, err := queryTxRows[activeFuelBayRow](ctx, tx, activeFuelBaysSQL, gridID, ptrStr(modToSecTbl))
	if err != nil {
		return nil, err
	}
	stashed, err := queryTxRows[stashedFuelRow](ctx, tx, activeStashedFuelsSQL, gridID)
	if err != nil {
		return nil, err
	}
	return mapActiveFuelBays(rows, stashed), nil
}

func mapActiveFuelBays(rows []activeFuelBayRow, stashed []stashedFuelRow) []assemblyFuelBay {
	byBay := make(map[string][]assemblyStashedFuel)
	for _, s := range stashed {
		byBay[s.FuelBayID] = append(byBay[s.FuelBayID], assemblyStashedFuel{
			FuelType: s.FuelType, Quantity: s.Quantity, UnitVolume: s.UnitVolume,
		})
	}
	out := make([]assemblyFuelBay, len(rows))
	for i, r := range rows {
		out[i] = assemblyFuelBay{
			ComponentID: r.ComponentID, Name: r.Name, SectionID: r.SectionID, Online: r.Online,
			Capacity: r.Capacity, ContainmentRating: r.ContainmentRating, FuelType: r.FuelType,
			FuelQuantity: r.FuelQuantity, FuelUnitVolume: r.FuelUnitVolume, FuelImpulse: r.FuelImpulse,
			FuelVolatility: r.FuelVolatility, FuelContainmentBurden: r.FuelContainmentBurden,
			FuelThermalInefficiency: r.FuelThermalInefficiency, StashedFuels: byBay[r.ComponentID],
		}
	}
	return out
}

type activeInventoryRow struct {
	ComponentID   string
	Name          *string
	TypeID        int64
	SectionID     *string
	Capacity      int64
	Used          int64
	BalancesTbl   string
	PowerReq      *int64
	DesiredOnline *bool
	ActiveDraw    *int64
}

type inventoryBalanceRow struct {
	TableID    string
	TypeID     int64
	VariantID  string
	Quantity   int64
	UnitVolume int64
	Decimals   int16
}

func queryActiveInventories(ctx context.Context, tx pgx.Tx, entityID string, gridID, modToSecTbl *string) ([]assemblyInventory, error) {
	rows, err := queryTxRows[activeInventoryRow](ctx, tx, activeInventoriesSQL, entityID, ptrStr(gridID), ptrStr(modToSecTbl))
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	tableIDs := make([]string, len(rows))
	for i, r := range rows {
		tableIDs[i] = r.BalancesTbl
	}
	balances, err := queryTxRows[inventoryBalanceRow](ctx, tx, activeInventoryBalancesSQL, tableIDs)
	if err != nil {
		return nil, err
	}
	return mapActiveInventories(rows, balances), nil
}

func mapActiveInventories(rows []activeInventoryRow, balances []inventoryBalanceRow) []assemblyInventory {
	byTable := make(map[string][]assemblyInventoryItem)
	for _, b := range balances {
		byTable[b.TableID] = append(byTable[b.TableID], assemblyInventoryItem{
			TypeID: b.TypeID, VariantID: b.VariantID, Quantity: b.Quantity, UnitVolume: b.UnitVolume, Decimals: b.Decimals,
		})
	}
	out := make([]assemblyInventory, len(rows))
	for i, r := range rows {
		out[i] = assemblyInventory{
			ComponentID: r.ComponentID, Name: r.Name, TypeID: r.TypeID, SectionID: r.SectionID,
			Capacity: r.Capacity, Used: r.Used, PowerReq: r.PowerReq, DesiredOnline: r.DesiredOnline,
			ActiveDraw: r.ActiveDraw, Balances: byTable[r.BalancesTbl],
		}
	}
	return out
}

type dockingRow struct {
	Direction string
	ID        string
	ObjectID  string
	Name      *string
}

func queryActiveDockings(ctx context.Context, tx pgx.Tx, entityID string) (assemblyDockings, error) {
	rows, err := queryTxRows[dockingRow](ctx, tx, activeDockingsSQL, entityID)
	if err != nil {
		return assemblyDockings{}, err
	}
	return mapActiveDockings(rows), nil
}

func mapActiveDockings(rows []dockingRow) assemblyDockings {
	var out assemblyDockings
	for _, r := range rows {
		ref := assemblyRef{ID: r.ID, ObjectID: r.ObjectID, Name: r.Name}
		if r.Direction == "to" {
			out.DockedTo = append(out.DockedTo, ref)
		} else {
			out.DockedEntities = append(out.DockedEntities, ref)
		}
	}
	return out
}

type deletedEntityRow struct {
	EntityID   string
	ItemID     string
	OccurredAt time.Time
}

func loadDestroyedAssemblyDetail(ctx context.Context, tx pgx.Tx, tenant, id string) (*assemblyDetail, error) {
	var del deletedEntityRow
	err := tx.QueryRow(ctx, deletedAssemblySQL, tenant, id).Scan(&del.EntityID, &del.ItemID, &del.OccurredAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	destroyedAt := del.OccurredAt.UTC()
	d := &assemblyDetail{ID: del.ItemID, ObjectID: del.EntityID, Status: "destroyed", DestroyedAt: &destroyedAt}
	d.CreatedAt = queryEntityCreatedAt(ctx, tx, del.EntityID)
	fillDestroyedMetadata(ctx, tx, d, del.EntityID, destroyedAt)
	fillDestroyedOwner(ctx, tx, d, tenant, del.EntityID)
	if err := fillDestroyedComposition(ctx, tx, d, del.EntityID, destroyedAt); err != nil {
		return nil, err
	}
	d.Killmail = queryDestroyedKillmail(ctx, tx, tenant, d.OwnerID, destroyedAt)
	d.Manifest = queryDestroyedAssemblyManifest(ctx, tx, del.EntityID, destroyedAt)
	d.RecentEvents, _ = queryAssemblyRecentEvents(ctx, tx, del.EntityID)
	return d, nil
}

func fillDestroyedMetadata(ctx context.Context, tx pgx.Tx, d *assemblyDetail, entityID string, at time.Time) {
	_ = tx.QueryRow(ctx, destroyedMetadataSQL, entityID, at).Scan(&d.Name, &d.Description, &d.URL)
}

func fillDestroyedOwner(ctx context.Context, tx pgx.Tx, d *assemblyDetail, tenant, entityID string) {
	err := tx.QueryRow(ctx, destroyedOwnerSQL, entityID, tenant).Scan(&d.OwnerAddress, &d.OwnerID, &d.OwnerName, &d.OwnerTribeID)
	if err != nil {
		d.OwnerAddress = nil
	}
}

func fillDestroyedComposition(ctx context.Context, tx pgx.Tx, d *assemblyDetail, entityID string, at time.Time) error {
	var err error
	if d.Sections, err = queryTxRows[assemblySection](ctx, tx, destroyedSectionsSQL, entityID, at); err != nil {
		return err
	}
	if d.Generators, err = queryDestroyedGenerators(ctx, tx, entityID, at); err != nil {
		return err
	}
	if d.FuelBays, err = queryDestroyedFuelBays(ctx, tx, entityID, at); err != nil {
		return err
	}
	d.Inventories, err = queryDestroyedInventories(ctx, tx, entityID, at)
	return err
}

type destroyedGenRow struct {
	ComponentID         string
	FuelType            int64
	SelectableFuelTypes []int64
	MaxOutputMw         int64
	ImpulseLimit        int64
	VolatilityLimit     int64
}

func queryDestroyedGenerators(ctx context.Context, tx pgx.Tx, entityID string, at time.Time) ([]assemblyGenerator, error) {
	rows, err := queryTxRows[destroyedGenRow](ctx, tx, destroyedGeneratorsSQL, entityID, at)
	if err != nil {
		return nil, err
	}
	return mapDestroyedGenerators(rows), nil
}

func mapDestroyedGenerators(rows []destroyedGenRow) []assemblyGenerator {
	out := make([]assemblyGenerator, len(rows))
	for i, r := range rows {
		out[i] = assemblyGenerator{
			ComponentID: r.ComponentID, FuelType: r.FuelType, SelectableFuelTypes: r.SelectableFuelTypes,
			MaxOutputMw: r.MaxOutputMw, ImpulseLimit: r.ImpulseLimit, VolatilityLimit: r.VolatilityLimit,
		}
	}
	return out
}

type destroyedFuelBayRow struct {
	ComponentID       string
	Capacity          int64
	ContainmentRating int64
}

type destroyedFuelLoadRow struct {
	FuelBayID           string
	FuelType            *int64
	Quantity            int64
	Impulse             int64
	ContainmentBurden   int64
	Volatility          int64
	ThermalInefficiency int64
	UnitVolume          int64
}

func queryDestroyedFuelBays(ctx context.Context, tx pgx.Tx, entityID string, at time.Time) ([]assemblyFuelBay, error) {
	bays, err := queryTxRows[destroyedFuelBayRow](ctx, tx, destroyedFuelBaysSQL, entityID, at)
	if err != nil {
		return nil, err
	}
	loads, err := queryTxRows[destroyedFuelLoadRow](ctx, tx, destroyedFuelLoadsSQL, entityID, at)
	if err != nil {
		return nil, err
	}
	return mapDestroyedFuelBays(bays, loads), nil
}

func mapDestroyedFuelBays(bays []destroyedFuelBayRow, loads []destroyedFuelLoadRow) []assemblyFuelBay {
	byBay := make(map[string]destroyedFuelLoadRow, len(loads))
	for _, l := range loads {
		byBay[l.FuelBayID] = l
	}
	out := make([]assemblyFuelBay, len(bays))
	for i, b := range bays {
		fb := assemblyFuelBay{ComponentID: b.ComponentID, Capacity: b.Capacity, ContainmentRating: b.ContainmentRating}
		if l, ok := byBay[b.ComponentID]; ok {
			fb.FuelType, fb.FuelQuantity, fb.FuelImpulse = l.FuelType, l.Quantity, l.Impulse
			fb.FuelContainmentBurden, fb.FuelVolatility = l.ContainmentBurden, l.Volatility
			fb.FuelThermalInefficiency, fb.FuelUnitVolume = l.ThermalInefficiency, l.UnitVolume
		}
		out[i] = fb
	}
	return out
}

type destroyedInvRow struct {
	ComponentID string
	Name        *string
	TypeID      int64
	Capacity    int64
}

type destroyedItemRow struct {
	ComponentID string
	TypeID      int64
	VariantID   string
	Quantity    int64
	Volume      int64
}

func queryDestroyedInventories(ctx context.Context, tx pgx.Tx, entityID string, at time.Time) ([]assemblyInventory, error) {
	invs, err := queryTxRows[destroyedInvRow](ctx, tx, destroyedInventoriesSQL, entityID, at)
	if err != nil {
		return nil, err
	}
	items, err := queryTxRows[destroyedItemRow](ctx, tx, destroyedItemsSQL, entityID, at)
	if err != nil {
		return nil, err
	}
	return mapDestroyedInventories(invs, items), nil
}

func mapDestroyedInventories(invs []destroyedInvRow, items []destroyedItemRow) []assemblyInventory {
	byComp := make(map[string][]assemblyInventoryItem)
	for _, it := range items {
		byComp[it.ComponentID] = append(byComp[it.ComponentID], assemblyInventoryItem{
			TypeID: it.TypeID, VariantID: it.VariantID, Quantity: it.Quantity, UnitVolume: it.Volume,
		})
	}
	out := make([]assemblyInventory, len(invs))
	for i, inv := range invs {
		out[i] = assemblyInventory{
			ComponentID: inv.ComponentID, Name: inv.Name, TypeID: inv.TypeID,
			Capacity: inv.Capacity, Balances: byComp[inv.ComponentID],
		}
	}
	return out
}

func queryDestroyedKillmail(ctx context.Context, tx pgx.Tx, tenant string, ownerID *string, at time.Time) *assemblyKillmailRef {
	if ownerID == nil || *ownerID == "" {
		return nil
	}
	var km assemblyKillmailRef
	err := tx.QueryRow(ctx, destroyedKillmailSQL, tenant, *ownerID, at).Scan(
		&km.ID, &km.KillID, &km.OccurredAt, &km.SolarSystemID, &km.LossType,
		&km.KillerID, &km.KillerName, &km.VictimID, &km.VictimName,
	)
	if err != nil {
		return nil
	}
	km.OccurredAt = km.OccurredAt.UTC()
	return &km
}

func queryActiveAssemblyManifest(ctx context.Context, tx pgx.Tx, entityID string) *assemblyManifestRef {
	var ref assemblyManifestRef
	if err := tx.QueryRow(ctx, activeAssemblyManifestSQL, entityID).Scan(&ref.ID, &ref.Name); err != nil {
		return nil
	}
	return &ref
}

func queryDestroyedAssemblyManifest(ctx context.Context, tx pgx.Tx, entityID string, at time.Time) *assemblyManifestRef {
	var ref assemblyManifestRef
	if err := tx.QueryRow(ctx, destroyedAssemblyManifestSQL, entityID, at).Scan(&ref.ID, &ref.Name); err != nil {
		return nil
	}
	return &ref
}

func ptrStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

const activeAssemblyCoreSQL = `
SELECT e.item_id, e.id,
       NULLIF(btrim(m.name), ''), NULLIF(btrim(m.description), ''), NULLIF(btrim(m.url), ''),
       oc.item_id, NULLIF(btrim(om.name), ''), NULLIF(oci.tribe_id, ''), NULLIF(ac.owner_address, ''),
       pg.on_at_last_settled, ep.open, NULLIF(btrim(ep.status), ''), pg.last_settled_ms, pg.id,
       cl.sections_table_id, cl.module_to_section_table_id
FROM indexer.entities AS e
LEFT JOIN indexer.character_identities AS self_char ON self_char.entity_id = e.id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
LEFT JOIN indexer.access_caps AS ac ON ac.id = e.access_cap_id
LEFT JOIN indexer.entities AS oc ON oc.id = ac.owner_address AND oc.tenant = e.tenant
LEFT JOIN indexer.character_identities AS oci ON oci.entity_id = oc.id
LEFT JOIN indexer.entity_metadata AS om ON om.entity_id = oc.id
LEFT JOIN indexer.power_grids AS pg ON pg.entity_id = e.id
LEFT JOIN indexer.entity_policies AS ep ON ep.entity_id = e.id
LEFT JOIN indexer.creation_layouts AS cl ON cl.entity_id = e.id
WHERE e.tenant = $1
  AND self_char.entity_id IS NULL
  AND (e.item_id = $2 OR e.id = $2)
LIMIT 1`

const entityCreatedAtSQL = `
SELECT occurred_at
FROM indexer.events_entity_created
WHERE entity_id = $1
ORDER BY occurred_at ASC
LIMIT 1`

const assemblyPolicyRulesSQL = `
SELECT permission, action, requirement_index, type_name, module_name, struct_name
FROM indexer.entity_policy_rules
WHERE entity_id = $1
ORDER BY permission, action, requirement_index
LIMIT 100`

const assemblyRecentEventsSQL = `
SELECT event_id, kind, summary, occurred_at
FROM (
    SELECT event_id, 'entity_created' AS kind, 'Entity created' AS summary, occurred_at
    FROM indexer.events_entity_created
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'entity_deleted', 'Entity destroyed', occurred_at
    FROM indexer.events_entity_deleted
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'metadata_changed', COALESCE('Renamed to ' || NULLIF(btrim(name), ''), 'Metadata updated'), occurred_at
    FROM indexer.events_metadata_changed
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'power_toggled', CASE WHEN is_on THEN 'Power brought online' ELSE 'Power taken offline' END, occurred_at
    FROM indexer.events_power_toggled
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'fuel_added', 'Fuel added (bay ' || fuel_bay_id::text || ', +' || amount::text || ')', occurred_at
    FROM indexer.events_fuel_added
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'fuel_withdrawn', 'Fuel withdrawn (-' || quantity::text || ')', occurred_at
    FROM indexer.events_fuel_withdrawn
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'fuel_siphoned', 'Fuel siphoned (bay ' || fuel_bay_id::text || ', -' || quantity::text || ')', occurred_at
    FROM indexer.events_fuel_siphoned
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'docked', 'Entity docked', occurred_at
    FROM indexer.events_entity_docked
    WHERE target_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'undocked', 'Entity undocked', occurred_at
    FROM indexer.events_entity_undocked
    WHERE target_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'item_deposited', 'Item deposited (×' || quantity::text || ')', occurred_at
    FROM indexer.events_item_deposited
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'item_withdrawn', 'Item withdrawn (×' || quantity::text || ')', occurred_at
    FROM indexer.events_item_withdrawn
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'items_deposited', 'Batch deposited (×' || quantity::text || ')', occurred_at
    FROM indexer.events_items_deposited
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'items_withdrawn', 'Batch withdrawn (×' || quantity::text || ')', occurred_at
    FROM indexer.events_items_withdrawn
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'manifest_attached', 'Access manifest attached', occurred_at
    FROM indexer.events_access_manifest_attached
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'manifest_detached', 'Access manifest detached', occurred_at
    FROM indexer.events_access_manifest_detached
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'policy_open_changed', CASE WHEN open THEN 'Policy set to open' ELSE 'Policy set to restricted' END, occurred_at
    FROM indexer.events_access_open_changed
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'policy_status_changed', 'Policy status: ' || status, occurred_at
    FROM indexer.events_access_status_changed
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
    UNION ALL
    SELECT event_id, 'policy_rule_changed', 'Policy rule ' || permission || CASE WHEN action IS NOT NULL AND action <> '' THEN ':' || action ELSE '' END || CASE WHEN is_set THEN ' set' ELSE ' cleared' END, occurred_at
    FROM indexer.events_access_rule_changed
    WHERE entity_id = $1 AND occurred_at >= now() - INTERVAL '30 days'
) AS ev
ORDER BY occurred_at DESC, event_id DESC
LIMIT 25`

const activeSectionsSQL = `
SELECT section_id::text, COALESCE(cardinality(module_ids), 0)::bigint
FROM indexer.creation_layout_sections
WHERE table_id = $1
ORDER BY section_id`

const activeModulesSQL = `
SELECT gm.component_id::text, gm.type_id, NULLIF(btrim(gm.name), ''), lm.section_id::text,
       pm.power_req, pm.draw_kind, pm.priority, pm.line_loss, pm.desired_online, pm.active_draw_at_last_settled
FROM indexer.generic_modules AS gm
LEFT JOIN indexer.power_grid_modules AS pm
  ON $2::varchar <> '' AND pm.grid_id = $2 AND pm.module_id = gm.component_id
LEFT JOIN indexer.creation_layout_modules AS lm
  ON $3::varchar <> '' AND lm.table_id = $3 AND lm.module_id = gm.component_id
WHERE gm.entity_id = $1
ORDER BY gm.type_id, gm.component_id`

const activeGeneratorsSQL = `
SELECT pg.generator_id::text, NULLIF(btrim(g.name), ''), lm.section_id::text,
       pg.fuel_type, COALESCE(pg.selectable_fuel_types, '{}'),
       pg.max_output_mw, pg.impulse_limit, pg.volatility_limit, pg.online
FROM indexer.power_grid_generators AS pg
LEFT JOIN indexer.generators AS g
  ON g.entity_id = pg.entity_id AND g.component_id = pg.generator_id
LEFT JOIN indexer.creation_layout_modules AS lm
  ON $2::varchar <> '' AND lm.table_id = $2 AND lm.module_id = pg.generator_id
WHERE pg.grid_id = $1
ORDER BY pg.generator_id`

const activeFuelBaysSQL = `
SELECT fb.fuel_bay_id::text, NULLIF(btrim(f.name), ''), lm.section_id::text,
       fb.online, fb.capacity, fb.containment_rating,
       fb.fuel_type, fb.fuel_quantity, fb.fuel_unit_volume,
       fb.fuel_impulse, fb.fuel_volatility, fb.fuel_containment_burden, fb.fuel_thermal_inefficiency
FROM indexer.power_grid_fuel_bays AS fb
LEFT JOIN indexer.fuel_bays AS f
  ON f.entity_id = fb.entity_id AND f.component_id = fb.fuel_bay_id
LEFT JOIN indexer.creation_layout_modules AS lm
  ON $2::varchar <> '' AND lm.table_id = $2 AND lm.module_id = fb.fuel_bay_id
WHERE fb.grid_id = $1
ORDER BY fb.fuel_bay_id`

const activeStashedFuelsSQL = `
SELECT fuel_bay_id::text, fuel_type, quantity, unit_volume
FROM indexer.power_grid_stashed_fuels
WHERE grid_id = $1
ORDER BY fuel_bay_id, fuel_type`

const activeInventoriesSQL = `
SELECT i.component_id::text, NULLIF(btrim(i.name), ''), i.type_id, lm.section_id::text,
       i.capacity, i.used, i.balances_table_id,
       pm.power_req, pm.desired_online, pm.active_draw_at_last_settled
FROM indexer.inventories AS i
LEFT JOIN indexer.power_grid_modules AS pm
  ON $2::varchar <> '' AND pm.grid_id = $2 AND pm.module_id = i.component_id
LEFT JOIN indexer.creation_layout_modules AS lm
  ON $3::varchar <> '' AND lm.table_id = $3 AND lm.module_id = i.component_id
WHERE i.entity_id = $1
ORDER BY i.component_id`

const activeInventoryBalancesSQL = `
SELECT table_id, type_id, variant_id::text, quantity, unit_volume, decimals
FROM indexer.inventory_balances
WHERE table_id = ANY($1::varchar[]) AND quantity > 0
ORDER BY table_id, type_id, variant_id`

const activeDockingsSQL = `
SELECT 'to', e.item_id, e.id, NULLIF(btrim(m.name), '')
FROM indexer.entity_dockings AS d
JOIN indexer.entities AS e ON e.id = d.entity_id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
WHERE d.docked_entity_id = $1
UNION ALL
SELECT 'from', e.item_id, e.id, NULLIF(btrim(m.name), '')
FROM indexer.entity_dockings AS d
JOIN indexer.entities AS e ON e.id = d.docked_entity_id
LEFT JOIN indexer.entity_metadata AS m ON m.entity_id = e.id
WHERE d.entity_id = $1`

const deletedAssemblySQL = `
SELECT d.entity_id, d.item_id, d.occurred_at
FROM indexer.events_entity_deleted AS d
WHERE d.tenant = $1
  AND (d.item_id = $2 OR d.entity_id = $2)
  AND NOT EXISTS (
      SELECT 1 FROM indexer.events_character_created AS cc
      WHERE cc.tenant = $1 AND cc.item_id = d.item_id
  )
ORDER BY d.occurred_at DESC
LIMIT 1`

const destroyedMetadataSQL = `
SELECT NULLIF(btrim(name), ''), NULLIF(btrim(description), ''), NULLIF(btrim(url), '')
FROM indexer.events_metadata_changed
WHERE entity_id = $1 AND occurred_at <= $2
ORDER BY occurred_at DESC
LIMIT 1`

const destroyedOwnerSQL = `
SELECT NULLIF(ac.owner_address, ''),
       COALESCE(oc.item_id, (SELECT dc.item_id FROM indexer.events_entity_deleted AS dc WHERE dc.entity_id = ac.owner_address AND dc.tenant = $2 ORDER BY dc.occurred_at DESC LIMIT 1)),
       COALESCE(NULLIF(btrim(om.name), ''), (SELECT NULLIF(btrim(dm.name), '') FROM indexer.events_metadata_changed AS dm WHERE dm.entity_id = ac.owner_address ORDER BY dm.occurred_at DESC LIMIT 1)),
       COALESCE(NULLIF(oci.tribe_id, ''), (SELECT NULLIF(cu.tribe_id, '') FROM indexer.events_character_updated AS cu WHERE cu.character_id = ac.owner_address ORDER BY cu.occurred_at DESC LIMIT 1), (SELECT NULLIF(cc.tribe_id, '') FROM indexer.events_character_created AS cc WHERE cc.character_id = ac.owner_address ORDER BY cc.occurred_at DESC LIMIT 1))
FROM indexer.access_caps AS ac
LEFT JOIN indexer.entities AS oc ON oc.id = ac.owner_address AND oc.tenant = $2
LEFT JOIN indexer.character_identities AS oci ON oci.entity_id = oc.id
LEFT JOIN indexer.entity_metadata AS om ON om.entity_id = oc.id
WHERE ac.entity_id = $1
LIMIT 1`

const destroyedSectionsSQL = `
WITH latest_add AS (
    SELECT DISTINCT ON (section_id) section_id, occurred_at, COALESCE(cardinality(module_ids), 0)::bigint AS module_count
    FROM indexer.events_layout_section_added
    WHERE entity_id = $1 AND occurred_at <= $2
    ORDER BY section_id, occurred_at DESC
)
SELECT a.section_id::text, a.module_count
FROM latest_add AS a
WHERE NOT EXISTS (
    SELECT 1 FROM indexer.events_layout_section_removed AS r
    WHERE r.entity_id = $1 AND r.section_id = a.section_id AND r.occurred_at > a.occurred_at AND r.occurred_at <= $2
)
ORDER BY a.section_id`

const destroyedGeneratorsSQL = `
WITH latest_conn AS (
    SELECT DISTINCT ON (generator_id) generator_id, occurred_at, fuel_type, COALESCE(selectable_fuel_types, '{}') AS selectable_fuel_types,
           max_output_mw, impulse_limit, volatility_limit
    FROM indexer.events_generator_connected
    WHERE entity_id = $1 AND occurred_at <= $2
    ORDER BY generator_id, occurred_at DESC
)
SELECT c.generator_id::text, c.fuel_type, c.selectable_fuel_types, c.max_output_mw, c.impulse_limit, c.volatility_limit
FROM latest_conn AS c
WHERE NOT EXISTS (
    SELECT 1 FROM indexer.events_generator_disconnected AS d
    WHERE d.entity_id = $1 AND d.generator_id = c.generator_id AND d.occurred_at > c.occurred_at AND d.occurred_at <= $2
)
ORDER BY c.generator_id`

const destroyedFuelBaysSQL = `
WITH latest_att AS (
    SELECT DISTINCT ON (fuel_bay_id) fuel_bay_id, occurred_at, capacity, containment_rating
    FROM indexer.events_fuel_bay_attached
    WHERE entity_id = $1 AND occurred_at <= $2
    ORDER BY fuel_bay_id, occurred_at DESC
)
SELECT a.fuel_bay_id::text, a.capacity, a.containment_rating
FROM latest_att AS a
WHERE NOT EXISTS (
    SELECT 1 FROM indexer.events_fuel_bay_detached AS d
    WHERE d.entity_id = $1 AND d.fuel_bay_id = a.fuel_bay_id AND d.occurred_at > a.occurred_at AND d.occurred_at <= $2
)
ORDER BY a.fuel_bay_id`

const destroyedFuelLoadsSQL = `
SELECT DISTINCT ON (fuel_bay_id)
       fuel_bay_id::text, fuel_type, quantity, impulse, containment_burden, volatility, thermal_inefficiency, unit_volume
FROM indexer.events_fuel_load_destroyed
WHERE entity_id = $1
  AND occurred_at BETWEEN $2::timestamptz - INTERVAL '60 seconds' AND $2::timestamptz + INTERVAL '60 seconds'
ORDER BY fuel_bay_id, occurred_at DESC`

const destroyedInventoriesSQL = `
WITH latest_inst AS (
    SELECT DISTINCT ON (component_id) component_id, occurred_at, NULLIF(btrim(name), '') AS name, inventory_type_id, capacity
    FROM indexer.events_inventory_installed
    WHERE entity_id = $1 AND occurred_at <= $2
    ORDER BY component_id, occurred_at DESC
)
SELECT i.component_id::text, i.name, i.inventory_type_id, i.capacity
FROM latest_inst AS i
WHERE NOT EXISTS (
    SELECT 1 FROM indexer.events_inventory_uninstalled AS u
    WHERE u.entity_id = $1 AND u.component_id = i.component_id AND u.occurred_at > i.occurred_at AND u.occurred_at <= $2
)
ORDER BY i.component_id`

const destroyedItemsSQL = `
SELECT component_id::text, type_id, variant_id::text, quantity, volume
FROM indexer.events_items_destroyed
WHERE entity_id = $1
  AND occurred_at BETWEEN $2::timestamptz - INTERVAL '60 seconds' AND $2::timestamptz + INTERVAL '60 seconds'
ORDER BY component_id, type_id, variant_id`

const destroyedKillmailSQL = `
SELECT k.id, k.kill_id, k.occurred_at, k.solar_system_id, k.loss_type,
       k.killer_id,
       COALESCE(
           (SELECT NULLIF(btrim(km.name), '') FROM indexer.entities AS ke JOIN indexer.entity_metadata AS km ON km.entity_id = ke.id WHERE ke.tenant = $1 AND ke.item_id = k.killer_id LIMIT 1),
           (SELECT NULLIF(btrim(kdm.name), '') FROM indexer.events_entity_deleted AS kd JOIN indexer.events_metadata_changed AS kdm ON kdm.entity_id = kd.entity_id WHERE kd.tenant = $1 AND kd.item_id = k.killer_id ORDER BY kdm.occurred_at DESC LIMIT 1)
       ),
       k.victim_id,
       COALESCE(
           (SELECT NULLIF(btrim(vm.name), '') FROM indexer.entities AS ve JOIN indexer.entity_metadata AS vm ON vm.entity_id = ve.id WHERE ve.tenant = $1 AND ve.item_id = k.victim_id LIMIT 1),
           (SELECT NULLIF(btrim(vdm.name), '') FROM indexer.events_entity_deleted AS vd JOIN indexer.events_metadata_changed AS vdm ON vdm.entity_id = vd.entity_id WHERE vd.tenant = $1 AND vd.item_id = k.victim_id ORDER BY vdm.occurred_at DESC LIMIT 1)
       )
FROM indexer.killmails AS k
WHERE k.tenant = $1
  AND k.victim_id = $2
  AND k.occurred_at BETWEEN $3::timestamptz - INTERVAL '30 seconds' AND $3::timestamptz + INTERVAL '5 seconds'
ORDER BY abs(EXTRACT(EPOCH FROM (k.occurred_at - $3::timestamptz))), k.id
LIMIT 1`

const activeAssemblyManifestSQL = `
WITH policy_ref AS (
    SELECT manifest_id
    FROM indexer.entity_policies
    WHERE entity_id = $1 AND manifest_id IS NOT NULL
    LIMIT 1
), event_ref AS (
    SELECT manifest_id, is_attach
    FROM (
        SELECT manifest_id, true AS is_attach, occurred_at, event_id
        FROM indexer.events_access_manifest_attached
        WHERE entity_id = $1
        UNION ALL
        SELECT NULL::varchar AS manifest_id, false AS is_attach, occurred_at, event_id
        FROM indexer.events_access_manifest_detached
        WHERE entity_id = $1
    ) AS ev
    ORDER BY occurred_at DESC, event_id DESC
    LIMIT 1
), chosen AS (
    SELECT COALESCE(
        (SELECT manifest_id FROM policy_ref),
        (SELECT manifest_id FROM event_ref WHERE is_attach)
    ) AS manifest_id
)
SELECT c.manifest_id,
       COALESCE(
           (SELECT NULLIF(btrim(m.name), '') FROM indexer.manifests AS m WHERE m.id = c.manifest_id LIMIT 1),
           (SELECT NULLIF(btrim(r.name), '') FROM indexer.events_manifest_renamed AS r WHERE r.manifest_id = c.manifest_id ORDER BY r.occurred_at DESC, r.event_id DESC LIMIT 1),
           (SELECT NULLIF(btrim(cr.name), '') FROM indexer.events_manifest_created AS cr WHERE cr.manifest_id = c.manifest_id ORDER BY cr.occurred_at ASC, cr.event_id ASC LIMIT 1)
       )
FROM chosen AS c
WHERE c.manifest_id IS NOT NULL`

const destroyedAssemblyManifestSQL = `
WITH event_ref AS (
    SELECT manifest_id, is_attach
    FROM (
        SELECT manifest_id, true AS is_attach, occurred_at, event_id
        FROM indexer.events_access_manifest_attached
        WHERE entity_id = $1 AND occurred_at <= $2
        UNION ALL
        SELECT NULL::varchar AS manifest_id, false AS is_attach, occurred_at, event_id
        FROM indexer.events_access_manifest_detached
        WHERE entity_id = $1 AND occurred_at <= $2
    ) AS ev
    ORDER BY occurred_at DESC, event_id DESC
    LIMIT 1
)
SELECT e.manifest_id,
       COALESCE(
           (SELECT NULLIF(btrim(m.name), '') FROM indexer.manifests AS m WHERE m.id = e.manifest_id LIMIT 1),
           (SELECT NULLIF(btrim(r.name), '') FROM indexer.events_manifest_renamed AS r WHERE r.manifest_id = e.manifest_id AND r.occurred_at <= $2 ORDER BY r.occurred_at DESC, r.event_id DESC LIMIT 1),
           (SELECT NULLIF(btrim(cr.name), '') FROM indexer.events_manifest_created AS cr WHERE cr.manifest_id = e.manifest_id AND cr.occurred_at <= $2 ORDER BY cr.occurred_at ASC, cr.event_id ASC LIMIT 1)
       )
FROM event_ref AS e
WHERE e.is_attach AND e.manifest_id IS NOT NULL`
