package main

import "time"

type combatStats struct {
	KillCount          int64      `json:"killCount"`
	LossCount          int64      `json:"lossCount"`
	ShipKillCount      int64      `json:"shipKillCount"`
	StructureKillCount int64      `json:"structureKillCount"`
	ShipLossCount      int64      `json:"shipLossCount"`
	StructureLossCount int64      `json:"structureLossCount"`
	RecentKillCount    int64      `json:"recentKillCount"`
	RecentLossCount    int64      `json:"recentLossCount"`
	LastCombatAt       *time.Time `json:"lastCombatAt"`
}

type infrastructureStats struct {
	AssemblyCount           int64 `json:"assemblyCount"`
	OnlineAssemblyCount     int64 `json:"onlineAssemblyCount"`
	DestroyedAssemblyCount  int64 `json:"destroyedAssemblyCount"`
	OpenAssemblyCount       int64 `json:"openAssemblyCount"`
	RestrictedAssemblyCount int64 `json:"restrictedAssemblyCount"`
	GeneratorCount          int64 `json:"generatorCount"`
	ModuleCount             int64 `json:"moduleCount"`
	FuelBayCount            int64 `json:"fuelBayCount"`
	InventoryCount          int64 `json:"inventoryCount"`
	TotalMaxOutputMw        int64 `json:"totalMaxOutputMw"`
	OnlineMaxOutputMw       int64 `json:"onlineMaxOutputMw"`
	TotalPowerReq           int64 `json:"totalPowerReq"`
	TotalActiveDraw         int64 `json:"totalActiveDraw"`
	TotalFuelCapacity       int64 `json:"totalFuelCapacity"`
	TotalFuelUsed           int64 `json:"totalFuelUsed"`
	TotalInventoryCapacity  int64 `json:"totalInventoryCapacity"`
	TotalInventoryUsed      int64 `json:"totalInventoryUsed"`
}

type characterAltRef struct {
	ID        string  `json:"id"`
	ObjectID  string  `json:"objectId"`
	Name      *string `json:"name"`
	TribeID   string  `json:"tribeId"`
	TribeName *string `json:"tribeName"`
	Status    string  `json:"status"`
}

type eveCounterparty struct {
	Address       string    `json:"address"`
	CharacterID   *string   `json:"characterId"`
	CharacterName *string   `json:"characterName"`
	TribeID       *string   `json:"tribeId"`
	TribeName     *string   `json:"tribeName"`
	Inflow        string    `json:"inflow"`
	Outflow       string    `json:"outflow"`
	NetDelta      string    `json:"netDelta"`
	TxCount       int64     `json:"txCount"`
	Decimals      int16     `json:"decimals"`
	Symbol        string    `json:"symbol"`
	LastAt        time.Time `json:"lastAt"`
}

type assemblyPolicyRule struct {
	Permission       string `json:"permission"`
	Action           string `json:"action"`
	RequirementIndex int32  `json:"requirementIndex"`
	TypeName         string `json:"typeName"`
	ModuleName       string `json:"moduleName"`
	StructName       string `json:"structName"`
}

type assemblyEvent struct {
	EventID    string    `json:"eventId"`
	Kind       string    `json:"kind"`
	Summary    string    `json:"summary"`
	OccurredAt time.Time `json:"occurredAt"`
}

type lowFuelAssembly struct {
	ID             string  `json:"id"`
	ObjectID       string  `json:"objectId"`
	Name           *string `json:"name"`
	OwnerID        *string `json:"ownerId"`
	OwnerName      *string `json:"ownerName"`
	OwnerTribeID   *string `json:"ownerTribeId"`
	OwnerTribeName *string `json:"ownerTribeName"`
	FuelBayID      string  `json:"fuelBayId"`
	FuelType       *int64  `json:"fuelType"`
	FuelTypeName   *string `json:"fuelTypeName"`
	FuelUsed       int64   `json:"fuelUsed"`
	FuelCapacity   int64   `json:"fuelCapacity"`
	FillPct        float64 `json:"fillPct"`
}

type fuelSiphonEvent struct {
	EventID          string    `json:"eventId"`
	OccurredAt       time.Time `json:"occurredAt"`
	AssemblyID       string    `json:"assemblyId"`
	AssemblyObjectID string    `json:"assemblyObjectId"`
	AssemblyName     *string   `json:"assemblyName"`
	OwnerID          *string   `json:"ownerId"`
	OwnerName        *string   `json:"ownerName"`
	OwnerTribeID     *string   `json:"ownerTribeId"`
	OwnerTribeName   *string   `json:"ownerTribeName"`
	FuelBayID        string    `json:"fuelBayId"`
	FuelType         int64     `json:"fuelType"`
	FuelTypeName     *string   `json:"fuelTypeName"`
	Quantity         int64     `json:"quantity"`
	UnitVolume       int64     `json:"unitVolume"`
}

type manifestHistoryEvent struct {
	EventID        string    `json:"eventId"`
	Kind           string    `json:"kind"`
	OccurredAt     time.Time `json:"occurredAt"`
	Name           *string   `json:"name"`
	RosterVersion  *int64    `json:"rosterVersion"`
	CharacterCount *int64    `json:"characterCount"`
	Characters     []string  `json:"characters"`
}

type moduleMixItem struct {
	TypeID          int64   `json:"typeId"`
	TypeName        *string `json:"typeName"`
	GroupName       *string `json:"groupName"`
	Count           int64   `json:"count"`
	TotalPowerReq   int64   `json:"totalPowerReq"`
	TotalActiveDraw int64   `json:"totalActiveDraw"`
}

type systemActivityItem struct {
	SolarSystemID      string `json:"solarSystemId"`
	KillCount          int64  `json:"killCount"`
	LossCount          int64  `json:"lossCount"`
	ShipKillCount      int64  `json:"shipKillCount"`
	StructureKillCount int64  `json:"structureKillCount"`
}

type characterRivalItem struct {
	ID        string  `json:"id"`
	Name      *string `json:"name"`
	TribeID   *string `json:"tribeId"`
	TribeName *string `json:"tribeName"`
	KillCount int64   `json:"killCount"`
	LossCount int64   `json:"lossCount"`
}

type tribeRivalItem struct {
	TribeID   string  `json:"tribeId"`
	TribeName *string `json:"tribeName"`
	KillCount int64   `json:"killCount"`
	LossCount int64   `json:"lossCount"`
}

type manifestRelationItem struct {
	TribeID             string  `json:"tribeId"`
	TribeName           *string `json:"tribeName"`
	SharedManifestCount int64   `json:"sharedManifestCount"`
	MemberCount         int64   `json:"memberCount"`
}

type eveFlowStats struct {
	WindowDays int    `json:"windowDays"`
	Inflow     string `json:"inflow"`
	Outflow    string `json:"outflow"`
	NetDelta   string `json:"netDelta"`
	TxCount    int64  `json:"txCount"`
	Decimals   int16  `json:"decimals"`
	Symbol     string `json:"symbol"`
}

type tribeRosterStats struct {
	ActiveCombatantCount       int64    `json:"activeCombatantCount"`
	RecentActiveCombatantCount int64    `json:"recentActiveCombatantCount"`
	Joins30d                   int64    `json:"joins30d"`
	TopWalletSharePct          *float64 `json:"topWalletSharePct"`
}

type hourCountRow struct {
	Hour  int
	Count int64
}

type combatSlotRow struct {
	Day   int
	Hour  int
	Count int64
}

type combatTiming struct {
	Hours   []int64
	Days    []int64
	Heatmap [][]int64
}

type timingSeries struct {
	Hours   []int64   `json:"hours"`
	Days    []int64   `json:"days"`
	Heatmap [][]int64 `json:"heatmap"`
}

func (c combatTiming) toSeries() timingSeries {
	return timingSeries{Hours: c.Hours, Days: c.Days, Heatmap: c.Heatmap}
}

func ensureTimingSeries(s *timingSeries) {
	ensureCombatTimingSlices(&s.Hours, &s.Days, &s.Heatmap)
}

func emptyHeatmap() [][]int64 {
	grid := make([][]int64, 7)
	for d := range grid {
		grid[d] = make([]int64, 24)
	}
	return grid
}

func normalizeHours(rows []hourCountRow) []int64 {
	hours := make([]int64, 24)
	for _, r := range rows {
		if r.Hour >= 0 && r.Hour < 24 {
			hours[r.Hour] = r.Count
		}
	}
	return hours
}

func normalizeCombatTiming(rows []combatSlotRow) combatTiming {
	out := combatTiming{
		Hours:   make([]int64, 24),
		Days:    make([]int64, 7),
		Heatmap: emptyHeatmap(),
	}
	for _, r := range rows {
		if r.Day < 0 || r.Day >= 7 || r.Hour < 0 || r.Hour >= 24 {
			continue
		}
		out.Heatmap[r.Day][r.Hour] += r.Count
		out.Days[r.Day] += r.Count
		out.Hours[r.Hour] += r.Count
	}
	return out
}

func validHeatmap(grid [][]int64) bool {
	if len(grid) != 7 {
		return false
	}
	for _, row := range grid {
		if len(row) != 24 {
			return false
		}
	}
	return true
}

func ensureCombatTimingSlices(hours *[]int64, days *[]int64, heatmap *[][]int64) {
	if len(*hours) != 24 {
		*hours = make([]int64, 24)
	}
	if len(*days) != 7 {
		*days = make([]int64, 7)
	}
	if !validHeatmap(*heatmap) {
		*heatmap = emptyHeatmap()
	}
}

func buildEVEFlow(windowDays int, inflow, outflow, netDelta *string, txCount int64, decimals *int16, symbol *string) *eveFlowStats {
	if txCount <= 0 || inflow == nil || outflow == nil || netDelta == nil {
		return nil
	}
	dec := defaultEVEDecimals
	if decimals != nil {
		dec = *decimals
	}
	sym := "EVE"
	if symbol != nil && *symbol != "" {
		sym = *symbol
	}
	return &eveFlowStats{
		WindowDays: windowDays,
		Inflow:     *inflow,
		Outflow:    *outflow,
		NetDelta:   *netDelta,
		TxCount:    txCount,
		Decimals:   dec,
		Symbol:     sym,
	}
}

func collectModuleMixTypeIDs(items []moduleMixItem) []int64 {
	if len(items) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.TypeID)
	}
	return ids
}

func applyModuleMixTypes(items []moduleMixItem, info map[int64]typeInfo) {
	if len(info) == 0 {
		return
	}
	for i := range items {
		if t, ok := info[items[i].TypeID]; ok {
			items[i].TypeName = optionalString(t.Name)
			items[i].GroupName = optionalString(t.GroupName)
		}
	}
}

func applyTribeName(dst **string, tribeID string, names map[string]string) {
	if name, ok := names[tribeID]; ok && name != "" {
		*dst = optionalString(name)
	}
}

func appendOptionalTribeID(ids []string, id *string) []string {
	if id != nil && *id != "" {
		return append(ids, *id)
	}
	return ids
}

func collectKillTribeIDs(items []kill) []string {
	var ids []string
	for _, k := range items {
		ids = appendOptionalTribeID(ids, k.KillerTribeID)
		ids = appendOptionalTribeID(ids, k.VictimTribeID)
	}
	return ids
}

func applyKillTribeNames(items []kill, names map[string]string) {
	for i := range items {
		if items[i].KillerTribeID != nil {
			applyTribeName(&items[i].KillerTribeName, *items[i].KillerTribeID, names)
		}
		if items[i].VictimTribeID != nil {
			applyTribeName(&items[i].VictimTribeName, *items[i].VictimTribeID, names)
		}
	}
}

func collectFuelAlertTribeIDs(low []lowFuelAssembly, siphons []fuelSiphonEvent) []string {
	var ids []string
	for _, item := range low {
		ids = appendOptionalTribeID(ids, item.OwnerTribeID)
	}
	for _, ev := range siphons {
		ids = appendOptionalTribeID(ids, ev.OwnerTribeID)
	}
	return ids
}

func applyFuelAlertTribeNames(low []lowFuelAssembly, siphons []fuelSiphonEvent, names map[string]string) {
	for i := range low {
		if low[i].OwnerTribeID != nil {
			applyTribeName(&low[i].OwnerTribeName, *low[i].OwnerTribeID, names)
		}
	}
	for i := range siphons {
		if siphons[i].OwnerTribeID != nil {
			applyTribeName(&siphons[i].OwnerTribeName, *siphons[i].OwnerTribeID, names)
		}
	}
}

func collectFuelAlertTypeIDs(low []lowFuelAssembly, siphons []fuelSiphonEvent) []int64 {
	var ids []int64
	for _, item := range low {
		if item.FuelType != nil {
			ids = append(ids, *item.FuelType)
		}
	}
	for _, ev := range siphons {
		if ev.FuelType > 0 {
			ids = append(ids, ev.FuelType)
		}
	}
	return ids
}

func applyFuelAlertTypes(low []lowFuelAssembly, siphons []fuelSiphonEvent, info map[int64]typeInfo) {
	if len(info) == 0 {
		return
	}
	for i := range low {
		if low[i].FuelType != nil {
			if t, ok := info[*low[i].FuelType]; ok {
				low[i].FuelTypeName = optionalString(t.Name)
			}
		}
	}
	for i := range siphons {
		if t, ok := info[siphons[i].FuelType]; ok {
			siphons[i].FuelTypeName = optionalString(t.Name)
		}
	}
}

func collectCounterpartyTribeIDs(items []eveCounterparty) []string {
	var ids []string
	for _, item := range items {
		ids = appendOptionalTribeID(ids, item.TribeID)
	}
	return ids
}

func applyCounterpartyTribeNames(items []eveCounterparty, names map[string]string) {
	for i := range items {
		if items[i].TribeID != nil {
			applyTribeName(&items[i].TribeName, *items[i].TribeID, names)
		}
	}
}
