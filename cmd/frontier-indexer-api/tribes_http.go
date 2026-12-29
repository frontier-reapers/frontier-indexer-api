package main

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

const detailListLimit = 50

type tribeDetail struct {
	ID                string                 `json:"id"`
	Name              *string                `json:"name"`
	MemberCount       int64                  `json:"memberCount"`
	AssemblyCount     int64                  `json:"assemblyCount"`
	KillCount         int64                  `json:"killCount"`
	LossCount         int64                  `json:"lossCount"`
	ManifestCount     int64                  `json:"manifestCount"`
	EVE               *characterEVE          `json:"eve"`
	Combat            combatStats            `json:"combat"`
	Infrastructure    infrastructureStats    `json:"infrastructure"`
	Roster            tribeRosterStats       `json:"roster"`
	ModuleMix         []moduleMixItem        `json:"moduleMix"`
	TopSystems        []systemActivityItem   `json:"topSystems"`
	RivalTribes       []tribeRivalItem       `json:"rivalTribes"`
	ManifestAllies    []manifestRelationItem `json:"manifestAllies"`
	EveFlow           *eveFlowStats          `json:"eveFlow"`
	EveCounterparties []eveCounterparty      `json:"eveCounterparties"`
	LowFuelAssemblies []lowFuelAssembly      `json:"lowFuelAssemblies"`
	RecentFuelSiphons []fuelSiphonEvent      `json:"recentFuelSiphons"`
	CombatHours       []int64                `json:"combatHours"`
	CombatDays        []int64                `json:"combatDays"`
	CombatHeatmap     [][]int64              `json:"combatHeatmap"`
	OpsTiming         timingSeries           `json:"opsTiming"`
	EconomyTiming     timingSeries           `json:"economyTiming"`
	Members           []character            `json:"members"`
	Assemblies        []assembly             `json:"assemblies"`
	Manifests         []manifest             `json:"manifests"`
	Kills             []kill                 `json:"kills"`
	Losses            []kill                 `json:"losses"`
}

func (a dataAPI) listTribes(w http.ResponseWriter, r *http.Request, tenant string) {
	if r.URL.RawQuery == "" {
		a.listAllTribes(w, r, tenant)
		return
	}
	q, err := parsePage(r.URL.RawQuery, tenant, "tribes")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	items, total, err := a.store.tribes(r.Context(), tenant, q)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	respondJSON(w, http.StatusOK, buildTribePage(r.Context(), a.tribes, tenant, q, items, total))
}

func (a dataAPI) listAllTribes(w http.ResponseWriter, r *http.Request, tenant string) {
	items, total, err := a.store.tribes(r.Context(), tenant, pageQuery{limit: 500, sortBy: "id", sortDir: "asc"})
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	visible := nonNil(items)
	enrichTribes(r.Context(), a.tribes, nil, visible)
	slices.SortFunc(visible, compareTribes)
	respondJSON(w, http.StatusOK, page[tribe]{Items: visible, Total: total})
}

func buildTribePage(ctx context.Context, resolver *tribeResolver, tenant string, q pageQuery, items []tribe, total int64) page[tribe] {
	hasNext := len(items) > q.limit
	visible := nonNil(items)
	if hasNext {
		visible = items[:q.limit]
	}
	enrichTribes(ctx, resolver, nil, visible)
	result := page[tribe]{Items: visible, Total: total}
	if hasNext {
		c := tribeAnchor(visible[len(visible)-1], q)
		c.Tenant, c.Kind, c.TribeID = tenant, "tribes", q.tribeID
		encoded := c.encode()
		result.NextCursor = &encoded
	}
	return result
}

func enrichTribes(ctx context.Context, resolver *tribeResolver, known map[string]string, items []tribe) {
	if len(items) == 0 {
		return
	}
	names := known
	if names == nil {
		ids := make([]string, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.ID)
		}
		names = resolver.resolveMany(ctx, ids)
	}
	for i := range items {
		if name, ok := names[items[i].ID]; ok && name != "" {
			items[i].Name = optionalString(name)
		}
	}
}

func tribeAnchor(t tribe, q pageQuery) cursor {
	out := cursor{ID: t.ID, Sort: q.sortBy, Dir: q.sortDir}
	switch q.sortBy {
	case "memberCount":
		out.Key = strconv.FormatInt(t.MemberCount, 10)
	case "assemblyCount":
		out.Key = strconv.FormatInt(t.AssemblyCount, 10)
	case "onlineMaxOutputMw":
		out.Key = strconv.FormatInt(t.OnlineMaxOutputMw, 10)
	case "activeCombatantCount":
		out.Key = strconv.FormatInt(t.ActiveCombatantCount, 10)
	case "killCount":
		out.Key = strconv.FormatInt(t.KillCount, 10)
	case "lossCount":
		out.Key = strconv.FormatInt(t.LossCount, 10)
	case "manifestCount":
		out.Key = strconv.FormatInt(t.ManifestCount, 10)
	case "eveBalance":
		out.Null = t.EVE == nil
		if !out.Null {
			out.Key = t.EVE.Balance
		}
	}
	return out
}

func compareTribes(a, b tribe) int {
	aNull, bNull := a.Name == nil, b.Name == nil
	if aNull != bNull {
		if aNull {
			return 1
		}
		return -1
	}
	if !aNull {
		if d := cmp.Compare(strings.ToLower(*a.Name), strings.ToLower(*b.Name)); d != 0 {
			return d
		}
	}
	return cmp.Compare(a.ID, b.ID)
}

func (a dataAPI) tribeDetail(w http.ResponseWriter, r *http.Request, tenant string) {
	id := r.PathValue("id")
	if !validTribeID.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	if _, err := readQuery(r.URL.RawQuery); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	detail, err := a.store.tribeDetail(r.Context(), tenant, id)
	if errors.Is(err, errNotFound) {
		writeError(w, http.StatusNotFound, "tribe_not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	enrichTribeDetail(r.Context(), a.tribes, a.types, detail)
	respondJSON(w, http.StatusOK, detail)
}

func enrichTribeDetail(ctx context.Context, resolver *tribeResolver, types *typeResolver, d *tribeDetail) {
	if d == nil {
		return
	}
	normalizeTribeDetailSlices(d)
	enrichTribeRelations(ctx, resolver, d)
	if types != nil {
		enrichTribeTypes(ctx, types, d)
	}
}

func enrichTribeTypes(ctx context.Context, types *typeResolver, d *tribeDetail) {
	ids := append(collectModuleMixTypeIDs(d.ModuleMix), collectFuelAlertTypeIDs(d.LowFuelAssemblies, d.RecentFuelSiphons)...)
	if len(ids) == 0 {
		return
	}
	info := types.resolveMany(ctx, ids)
	applyModuleMixTypes(d.ModuleMix, info)
	applyFuelAlertTypes(d.LowFuelAssemblies, d.RecentFuelSiphons, info)
}

func enrichTribeRelations(ctx context.Context, resolver *tribeResolver, d *tribeDetail) {
	if resolver == nil {
		return
	}
	names := resolver.resolveMany(ctx, collectTribeDetailIDs(d))
	applyTribeName(&d.Name, d.ID, names)
	for i := range d.RivalTribes {
		applyTribeName(&d.RivalTribes[i].TribeName, d.RivalTribes[i].TribeID, names)
	}
	for i := range d.ManifestAllies {
		applyTribeName(&d.ManifestAllies[i].TribeName, d.ManifestAllies[i].TribeID, names)
	}
	applyCounterpartyTribeNames(d.EveCounterparties, names)
	applyFuelAlertTribeNames(d.LowFuelAssemblies, d.RecentFuelSiphons, names)
	applyKillTribeNames(d.Kills, names)
	applyKillTribeNames(d.Losses, names)
	enrichCharacters(ctx, resolver, names, d.Members)
	enrichAssemblies(ctx, resolver, names, d.Assemblies)
	enrichManifests(ctx, resolver, names, d.Manifests)
}

func normalizeTribeDetailSlices(d *tribeDetail) {
	d.ModuleMix = nonNil(d.ModuleMix)
	d.TopSystems = nonNil(d.TopSystems)
	d.RivalTribes = nonNil(d.RivalTribes)
	d.ManifestAllies = nonNil(d.ManifestAllies)
	d.EveCounterparties = nonNil(d.EveCounterparties)
	d.LowFuelAssemblies = nonNil(d.LowFuelAssemblies)
	d.RecentFuelSiphons = nonNil(d.RecentFuelSiphons)
	ensureCombatTimingSlices(&d.CombatHours, &d.CombatDays, &d.CombatHeatmap)
	ensureTimingSeries(&d.OpsTiming)
	ensureTimingSeries(&d.EconomyTiming)
	d.Members = nonNil(d.Members)
	d.Assemblies = nonNil(d.Assemblies)
	d.Manifests = nonNil(d.Manifests)
	d.Kills = nonNil(d.Kills)
	d.Losses = nonNil(d.Losses)
}

func collectTribeDetailIDs(d *tribeDetail) []string {
	ids := []string{d.ID}
	for _, m := range d.Members {
		ids = append(ids, m.TribeID)
	}
	for _, a := range d.Assemblies {
		if a.OwnerTribeID != nil {
			ids = append(ids, *a.OwnerTribeID)
		}
	}
	for _, mn := range d.Manifests {
		if mn.OwnerTribeID != nil {
			ids = append(ids, *mn.OwnerTribeID)
		}
	}
	for _, r := range d.RivalTribes {
		ids = append(ids, r.TribeID)
	}
	for _, ma := range d.ManifestAllies {
		ids = append(ids, ma.TribeID)
	}
	ids = append(ids, collectCounterpartyTribeIDs(d.EveCounterparties)...)
	ids = append(ids, collectFuelAlertTribeIDs(d.LowFuelAssemblies, d.RecentFuelSiphons)...)
	ids = append(ids, collectKillTribeIDs(d.Kills)...)
	ids = append(ids, collectKillTribeIDs(d.Losses)...)
	return ids
}
