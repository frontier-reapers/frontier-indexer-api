package main

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"
)

var (
	errNotFound      = errors.New("not_found")
	validNumericIDRe = regexp.MustCompile(`^[0-9]{1,20}$`)
	validObjectIDRe  = regexp.MustCompile(`^0x[0-9a-fA-F]{1,64}$`)
)

func validAssemblyID(id string) bool {
	return validNumericIDRe.MatchString(id) || validObjectIDRe.MatchString(id)
}

type assemblySummary struct {
	SectionCount      int64 `json:"sectionCount"`
	ModuleCount       int64 `json:"moduleCount"`
	GeneratorCount    int64 `json:"generatorCount"`
	FuelBayCount      int64 `json:"fuelBayCount"`
	InventoryCount    int64 `json:"inventoryCount"`
	TotalMaxOutputMw  int64 `json:"totalMaxOutputMw"`
	OnlineMaxOutputMw int64 `json:"onlineMaxOutputMw"`
	TotalPowerReq     int64 `json:"totalPowerReq"`
	TotalActiveDraw   int64 `json:"totalActiveDraw"`
}

type assemblySection struct {
	SectionID   string `json:"sectionId"`
	ModuleCount int64  `json:"moduleCount"`
}

type assemblyModule struct {
	ComponentID   string  `json:"componentId"`
	TypeID        int64   `json:"typeId"`
	TypeName      *string `json:"typeName"`
	GroupName     *string `json:"groupName"`
	Name          *string `json:"name"`
	SectionID     *string `json:"sectionId"`
	PowerReq      *int64  `json:"powerReq"`
	DrawKind      *string `json:"drawKind"`
	Priority      *int64  `json:"priority"`
	LineLoss      *int64  `json:"lineLoss"`
	DesiredOnline *bool   `json:"desiredOnline"`
	ActiveDraw    *int64  `json:"activeDraw"`
}

type assemblyGenerator struct {
	ComponentID         string  `json:"componentId"`
	Name                *string `json:"name"`
	SectionID           *string `json:"sectionId"`
	FuelType            int64   `json:"fuelType"`
	FuelTypeName        *string `json:"fuelTypeName"`
	SelectableFuelTypes []int64 `json:"selectableFuelTypes"`
	MaxOutputMw         int64   `json:"maxOutputMw"`
	ImpulseLimit        int64   `json:"impulseLimit"`
	VolatilityLimit     int64   `json:"volatilityLimit"`
	Online              bool    `json:"online"`
}

type assemblyStashedFuel struct {
	FuelType     *int64  `json:"fuelType"`
	FuelTypeName *string `json:"fuelTypeName"`
	Quantity     int64   `json:"quantity"`
	UnitVolume   int64   `json:"unitVolume"`
}

type assemblyFuelBay struct {
	ComponentID             string                `json:"componentId"`
	Name                    *string               `json:"name"`
	SectionID               *string               `json:"sectionId"`
	Online                  bool                  `json:"online"`
	Capacity                int64                 `json:"capacity"`
	ContainmentRating       int64                 `json:"containmentRating"`
	FuelType                *int64                `json:"fuelType"`
	FuelTypeName            *string               `json:"fuelTypeName"`
	FuelQuantity            int64                 `json:"fuelQuantity"`
	FuelUnitVolume          int64                 `json:"fuelUnitVolume"`
	FuelImpulse             int64                 `json:"fuelImpulse"`
	FuelVolatility          int64                 `json:"fuelVolatility"`
	FuelContainmentBurden   int64                 `json:"fuelContainmentBurden"`
	FuelThermalInefficiency int64                 `json:"fuelThermalInefficiency"`
	StashedFuels            []assemblyStashedFuel `json:"stashedFuels"`
}

type assemblyInventoryItem struct {
	TypeID     int64   `json:"typeId"`
	TypeName   *string `json:"typeName"`
	VariantID  string  `json:"variantId"`
	Quantity   int64   `json:"quantity"`
	UnitVolume int64   `json:"unitVolume"`
	Decimals   int16   `json:"decimals"`
}

type assemblyInventory struct {
	ComponentID   string                  `json:"componentId"`
	Name          *string                 `json:"name"`
	TypeID        int64                   `json:"typeId"`
	TypeName      *string                 `json:"typeName"`
	SectionID     *string                 `json:"sectionId"`
	Capacity      int64                   `json:"capacity"`
	Used          int64                   `json:"used"`
	PowerReq      *int64                  `json:"powerReq"`
	DesiredOnline *bool                   `json:"desiredOnline"`
	ActiveDraw    *int64                  `json:"activeDraw"`
	Balances      []assemblyInventoryItem `json:"balances"`
}

type assemblyRef struct {
	ID       string  `json:"id"`
	ObjectID string  `json:"objectId"`
	Name     *string `json:"name"`
}

type assemblyManifestRef struct {
	ID   string  `json:"id"`
	Name *string `json:"name"`
}

type assemblyDockings struct {
	DockedTo       []assemblyRef `json:"dockedTo"`
	DockedEntities []assemblyRef `json:"dockedEntities"`
}

type assemblyKillmailRef struct {
	ID            string    `json:"id"`
	KillID        string    `json:"killId"`
	OccurredAt    time.Time `json:"occurredAt"`
	SolarSystemID string    `json:"solarSystemId"`
	LossType      string    `json:"lossType"`
	KillerID      string    `json:"killerId"`
	KillerName    *string   `json:"killerName"`
	VictimID      string    `json:"victimId"`
	VictimName    *string   `json:"victimName"`
}

type assemblyDetail struct {
	ID             string               `json:"id"`
	ObjectID       string               `json:"objectId"`
	Status         string               `json:"status"`
	Name           *string              `json:"name"`
	Description    *string              `json:"description"`
	URL            *string              `json:"url"`
	OwnerID        *string              `json:"ownerId"`
	OwnerName      *string              `json:"ownerName"`
	OwnerTribeID   *string              `json:"ownerTribeId"`
	OwnerTribeName *string              `json:"ownerTribeName"`
	OwnerAddress   *string              `json:"ownerAddress"`
	Online         *bool                `json:"online"`
	PolicyOpen     *bool                `json:"policyOpen"`
	PolicyStatus   *string              `json:"policyStatus"`
	LastSettledAt  *time.Time           `json:"lastSettledAt"`
	CreatedAt      *time.Time           `json:"createdAt"`
	DestroyedAt    *time.Time           `json:"destroyedAt"`
	Summary        assemblySummary      `json:"summary"`
	Sections       []assemblySection    `json:"sections"`
	Modules        []assemblyModule     `json:"modules"`
	Generators     []assemblyGenerator  `json:"generators"`
	FuelBays       []assemblyFuelBay    `json:"fuelBays"`
	Inventories    []assemblyInventory  `json:"inventories"`
	Dockings       assemblyDockings     `json:"dockings"`
	PolicyRules    []assemblyPolicyRule `json:"policyRules"`
	RecentEvents   []assemblyEvent      `json:"recentEvents"`
	Killmail       *assemblyKillmailRef `json:"killmail"`
	Manifest       *assemblyManifestRef `json:"manifest"`
}

func (a dataAPI) assemblyDetail(w http.ResponseWriter, r *http.Request, tenant string) {
	id := r.PathValue("id")
	if !validAssemblyID(id) {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	if _, err := readQuery(r.URL.RawQuery); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	detail, err := a.store.assemblyDetail(r.Context(), tenant, id)
	if errors.Is(err, errNotFound) {
		writeError(w, http.StatusNotFound, "assembly_not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	enrichAssemblyDetail(r.Context(), a.tribes, a.types, detail)
	respondJSON(w, http.StatusOK, detail)
}

func enrichAssemblyDetail(ctx context.Context, tribes *tribeResolver, types *typeResolver, d *assemblyDetail) {
	if d == nil {
		return
	}
	normalizeDetailSlices(d)
	if d.OwnerTribeID != nil && *d.OwnerTribeID != "" && tribes != nil {
		d.OwnerTribeName = tribes.lookup(ctx, *d.OwnerTribeID)
	}
	if types == nil {
		return
	}
	info := types.resolveMany(ctx, collectDetailTypeIDs(d))
	applyDetailTypes(d, info)
}

func normalizeDetailSlices(d *assemblyDetail) {
	d.Sections = nonNil(d.Sections)
	d.Modules = nonNil(d.Modules)
	d.Generators = nonNil(d.Generators)
	d.FuelBays = nonNil(d.FuelBays)
	d.Inventories = nonNil(d.Inventories)
	d.Dockings.DockedTo = nonNil(d.Dockings.DockedTo)
	d.Dockings.DockedEntities = nonNil(d.Dockings.DockedEntities)
	d.PolicyRules = nonNil(d.PolicyRules)
	d.RecentEvents = nonNil(d.RecentEvents)
	for i := range d.Generators {
		d.Generators[i].SelectableFuelTypes = nonNil(d.Generators[i].SelectableFuelTypes)
	}
	for i := range d.FuelBays {
		d.FuelBays[i].StashedFuels = nonNil(d.FuelBays[i].StashedFuels)
	}
	for i := range d.Inventories {
		d.Inventories[i].Balances = nonNil(d.Inventories[i].Balances)
	}
}

func collectDetailTypeIDs(d *assemblyDetail) []int64 {
	var ids []int64
	for _, m := range d.Modules {
		ids = append(ids, m.TypeID)
	}
	for _, g := range d.Generators {
		ids = append(ids, g.FuelType)
	}
	ids = appendFuelTypeIDs(ids, d.FuelBays)
	ids = appendInventoryTypeIDs(ids, d.Inventories)
	return ids
}

func appendFuelTypeIDs(ids []int64, bays []assemblyFuelBay) []int64 {
	for _, fb := range bays {
		if fb.FuelType != nil {
			ids = append(ids, *fb.FuelType)
		}
		for _, sf := range fb.StashedFuels {
			if sf.FuelType != nil {
				ids = append(ids, *sf.FuelType)
			}
		}
	}
	return ids
}

func appendInventoryTypeIDs(ids []int64, invs []assemblyInventory) []int64 {
	for _, inv := range invs {
		ids = append(ids, inv.TypeID)
		for _, bal := range inv.Balances {
			ids = append(ids, bal.TypeID)
		}
	}
	return ids
}

func applyDetailTypes(d *assemblyDetail, info map[int64]typeInfo) {
	if len(info) == 0 {
		return
	}
	for i := range d.Modules {
		if t, ok := info[d.Modules[i].TypeID]; ok {
			d.Modules[i].TypeName = optionalString(t.Name)
			d.Modules[i].GroupName = optionalString(t.GroupName)
		}
	}
	for i := range d.Generators {
		if t, ok := info[d.Generators[i].FuelType]; ok {
			d.Generators[i].FuelTypeName = optionalString(t.Name)
		}
	}
	applyFuelTypes(d.FuelBays, info)
	applyInventoryTypes(d.Inventories, info)
}

func applyFuelTypes(bays []assemblyFuelBay, info map[int64]typeInfo) {
	for i := range bays {
		if bays[i].FuelType != nil {
			if t, ok := info[*bays[i].FuelType]; ok {
				bays[i].FuelTypeName = optionalString(t.Name)
			}
		}
		for j := range bays[i].StashedFuels {
			if bays[i].StashedFuels[j].FuelType != nil {
				if t, ok := info[*bays[i].StashedFuels[j].FuelType]; ok {
					bays[i].StashedFuels[j].FuelTypeName = optionalString(t.Name)
				}
			}
		}
	}
}

func applyInventoryTypes(invs []assemblyInventory, info map[int64]typeInfo) {
	for i := range invs {
		if t, ok := info[invs[i].TypeID]; ok {
			invs[i].TypeName = optionalString(t.Name)
		}
		for j := range invs[i].Balances {
			if t, ok := info[invs[i].Balances[j].TypeID]; ok {
				invs[i].Balances[j].TypeName = optionalString(t.Name)
			}
		}
	}
}

func optionalString(v string) *string {
	if v == "" {
		return nil
	}
	copied := v
	return &copied
}

func computeAssemblySummary(d *assemblyDetail) assemblySummary {
	s := assemblySummary{
		SectionCount:   int64(len(d.Sections)),
		ModuleCount:    int64(len(d.Modules)),
		GeneratorCount: int64(len(d.Generators)),
		FuelBayCount:   int64(len(d.FuelBays)),
		InventoryCount: int64(len(d.Inventories)),
	}
	for _, g := range d.Generators {
		s.TotalMaxOutputMw += g.MaxOutputMw
		if g.Online {
			s.OnlineMaxOutputMw += g.MaxOutputMw
		}
	}
	addModulePower(&s, d.Modules)
	addInventoryPower(&s, d.Inventories)
	if d.Status == "destroyed" && len(d.Modules) == 0 {
		s.ModuleCount = inferredDestroyedModuleCount(d)
	}
	return s
}

func addModulePower(s *assemblySummary, mods []assemblyModule) {
	for _, m := range mods {
		if m.PowerReq != nil {
			s.TotalPowerReq += *m.PowerReq
		}
		if m.ActiveDraw != nil {
			s.TotalActiveDraw += *m.ActiveDraw
		}
	}
}

func addInventoryPower(s *assemblySummary, invs []assemblyInventory) {
	for _, inv := range invs {
		if inv.PowerReq != nil {
			s.TotalPowerReq += *inv.PowerReq
		}
		if inv.ActiveDraw != nil {
			s.TotalActiveDraw += *inv.ActiveDraw
		}
	}
}

func inferredDestroyedModuleCount(d *assemblyDetail) int64 {
	var total int64
	for _, sec := range d.Sections {
		total += sec.ModuleCount
	}
	rem := total - int64(len(d.Generators)+len(d.FuelBays)+len(d.Inventories))
	if rem < 0 {
		return 0
	}
	return rem
}
