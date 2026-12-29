package main

import (
	"context"
	"net/http"
	"time"
)

type overviewWindow struct {
	label string
	days  int
	from  time.Time
	to    time.Time
}

type overviewFreshness struct {
	CheckpointHi    int64      `json:"checkpointHi"`
	LatestTimestamp *time.Time `json:"latestTimestamp"`
	PipelineCount   int64      `json:"pipelineCount"`
}

type overviewKPIs struct {
	TotalCharacters  int64               `json:"totalCharacters"`
	TotalTribes      int64               `json:"totalTribes"`
	TotalKills       int64               `json:"totalKills"`
	ShipKills        int64               `json:"shipKills"`
	StructureKills   int64               `json:"structureKills"`
	ActiveCombatants int64               `json:"activeCombatants"`
	ActiveTribes     int64               `json:"activeTribes"`
	ActiveSystems    int64               `json:"activeSystems"`
	Infrastructure   infrastructureStats `json:"infrastructure"`
	TotalEVE         *characterEVE       `json:"totalEve"`
	EveFlow          *eveFlowStats       `json:"eveFlow"`
}

type overviewKiller struct {
	ID                 string  `json:"id"`
	Name               *string `json:"name"`
	TribeID            *string `json:"tribeId"`
	TribeName          *string `json:"tribeName"`
	KillCount          int64   `json:"killCount"`
	LossCount          int64   `json:"lossCount"`
	ShipKillCount      int64   `json:"shipKillCount"`
	StructureKillCount int64   `json:"structureKillCount"`
}

type overviewTribe struct {
	ID                 string  `json:"id"`
	Name               *string `json:"name"`
	MemberCount        int64   `json:"memberCount"`
	KillCount          int64   `json:"killCount"`
	LossCount          int64   `json:"lossCount"`
	ShipKillCount      int64   `json:"shipKillCount"`
	StructureKillCount int64   `json:"structureKillCount"`
	OnlineMaxOutputMw  int64   `json:"onlineMaxOutputMw"`
}

type overviewPowerTribe struct {
	ID                  string  `json:"id"`
	Name                *string `json:"name"`
	MemberCount         int64   `json:"memberCount"`
	AssemblyCount       int64   `json:"assemblyCount"`
	OnlineAssemblyCount int64   `json:"onlineAssemblyCount"`
	OnlineMaxOutputMw   int64   `json:"onlineMaxOutputMw"`
	TotalMaxOutputMw    int64   `json:"totalMaxOutputMw"`
}

type overviewTribeMomentum struct {
	TribeID     string  `json:"tribeId"`
	TribeName   *string `json:"tribeName"`
	MemberCount int64   `json:"memberCount"`
	Joins       int64   `json:"joins"`
}

type chainOverview struct {
	Window               string                  `json:"window"`
	From                 time.Time               `json:"from"`
	To                   time.Time               `json:"to"`
	Freshness            *overviewFreshness      `json:"freshness"`
	KPIs                 overviewKPIs            `json:"kpis"`
	TopKillers           []overviewKiller        `json:"topKillers"`
	TopVictims           []overviewKiller        `json:"topVictims"`
	TopTribes            []overviewTribe         `json:"topTribes"`
	TopPowerTribes       []overviewPowerTribe    `json:"topPowerTribes"`
	TopSystems           []systemActivityItem    `json:"topSystems"`
	RecentStructureKills []kill                  `json:"recentStructureKills"`
	TribeMomentum        []overviewTribeMomentum `json:"tribeMomentum"`
	LowFuelAssemblies    []lowFuelAssembly       `json:"lowFuelAssemblies"`
	RecentFuelSiphons    []fuelSiphonEvent       `json:"recentFuelSiphons"`
	CombatHours          []int64                 `json:"combatHours"`
	CombatDays           []int64                 `json:"combatDays"`
	CombatHeatmap        [][]int64               `json:"combatHeatmap"`
	OpsTiming            timingSeries            `json:"opsTiming"`
	EconomyTiming        timingSeries            `json:"economyTiming"`
}

func parseOverviewWindow(raw string, now time.Time) (overviewWindow, error) {
	label := defaultIfEmpty(raw, "7d")
	to := now.UTC().Truncate(time.Microsecond)
	switch label {
	case "24h":
		return overviewWindow{label: "24h", days: 1, from: to.Add(-24 * time.Hour), to: to}, nil
	case "7d":
		return overviewWindow{label: "7d", days: 7, from: to.Add(-7 * 24 * time.Hour), to: to}, nil
	case "30d":
		return overviewWindow{label: "30d", days: 30, from: to.Add(-30 * 24 * time.Hour), to: to}, nil
	default:
		return overviewWindow{}, errQuery
	}
}

func validOverview(o *chainOverview) bool {
	return o != nil && o.From.Before(o.To) && o.TopKillers != nil && o.TopSystems != nil
}

func (a dataAPI) overview(w http.ResponseWriter, r *http.Request, tenant string) {
	values, err := readQuery(r.URL.RawQuery, "window")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	win, err := parseOverviewWindow(values.Get("window"), time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	load := func(ctx context.Context) (*chainOverview, error) {
		return a.store.overview(ctx, tenant, win)
	}
	result, err := cachedGet(r.Context(), a.cache, overviewCacheKey(tenant, win.label), validOverview, load)
	if err != nil || result == nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	enrichOverview(r.Context(), a.tribes, a.types, result)
	respondJSON(w, http.StatusOK, result)
}

func normalizeOverviewSlices(o *chainOverview) {
	o.TopKillers = nonNil(o.TopKillers)
	o.TopVictims = nonNil(o.TopVictims)
	o.TopTribes = nonNil(o.TopTribes)
	o.TopPowerTribes = nonNil(o.TopPowerTribes)
	o.TopSystems = nonNil(o.TopSystems)
	o.RecentStructureKills = nonNil(o.RecentStructureKills)
	o.TribeMomentum = nonNil(o.TribeMomentum)
	o.LowFuelAssemblies = nonNil(o.LowFuelAssemblies)
	o.RecentFuelSiphons = nonNil(o.RecentFuelSiphons)
	ensureCombatTimingSlices(&o.CombatHours, &o.CombatDays, &o.CombatHeatmap)
	ensureTimingSeries(&o.OpsTiming)
	ensureTimingSeries(&o.EconomyTiming)
}

func enrichOverview(ctx context.Context, resolver *tribeResolver, types *typeResolver, o *chainOverview) {
	if o == nil {
		return
	}
	normalizeOverviewSlices(o)
	if resolver != nil {
		names := resolver.resolveMany(ctx, collectOverviewTribeIDs(o))
		applyOverviewTribeNames(o, names)
	}
	if types != nil {
		ids := collectFuelAlertTypeIDs(o.LowFuelAssemblies, o.RecentFuelSiphons)
		if len(ids) > 0 {
			applyFuelAlertTypes(o.LowFuelAssemblies, o.RecentFuelSiphons, types.resolveMany(ctx, ids))
		}
	}
}

func collectOverviewTribeIDs(o *chainOverview) []string {
	var ids []string
	for _, k := range o.TopKillers {
		if k.TribeID != nil {
			ids = append(ids, *k.TribeID)
		}
	}
	for _, v := range o.TopVictims {
		if v.TribeID != nil {
			ids = append(ids, *v.TribeID)
		}
	}
	for _, t := range o.TopTribes {
		ids = append(ids, t.ID)
	}
	for _, pt := range o.TopPowerTribes {
		ids = append(ids, pt.ID)
	}
	for _, m := range o.TribeMomentum {
		ids = append(ids, m.TribeID)
	}
	ids = append(ids, collectKillTribeIDs(o.RecentStructureKills)...)
	ids = append(ids, collectFuelAlertTribeIDs(o.LowFuelAssemblies, o.RecentFuelSiphons)...)
	return ids
}

func applyOverviewTribeNames(o *chainOverview, names map[string]string) {
	for i := range o.TopKillers {
		if o.TopKillers[i].TribeID != nil {
			applyTribeName(&o.TopKillers[i].TribeName, *o.TopKillers[i].TribeID, names)
		}
	}
	for i := range o.TopVictims {
		if o.TopVictims[i].TribeID != nil {
			applyTribeName(&o.TopVictims[i].TribeName, *o.TopVictims[i].TribeID, names)
		}
	}
	for i := range o.TopTribes {
		applyTribeName(&o.TopTribes[i].Name, o.TopTribes[i].ID, names)
	}
	for i := range o.TopPowerTribes {
		applyTribeName(&o.TopPowerTribes[i].Name, o.TopPowerTribes[i].ID, names)
	}
	for i := range o.TribeMomentum {
		applyTribeName(&o.TribeMomentum[i].TribeName, o.TribeMomentum[i].TribeID, names)
	}
	applyKillTribeNames(o.RecentStructureKills, names)
	applyFuelAlertTribeNames(o.LowFuelAssemblies, o.RecentFuelSiphons, names)
}
