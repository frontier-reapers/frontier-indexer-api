package main

import (
	"context"
	"errors"
	"net/http"
	"time"
)

type characterTribeEvent struct {
	TribeID    string    `json:"tribeId"`
	TribeName  *string   `json:"tribeName"`
	Event      string    `json:"event"`
	OccurredAt time.Time `json:"occurredAt"`
}

type characterManifestRef struct {
	ID            string     `json:"id"`
	Name          *string    `json:"name"`
	Role          string     `json:"role"`
	RosterVersion int64      `json:"rosterVersion"`
	MemberCount   int64      `json:"memberCount"`
	AssemblyCount int64      `json:"assemblyCount"`
	CreatedAt     *time.Time `json:"createdAt"`
}

type characterDetail struct {
	ID                     string                 `json:"id"`
	ObjectID               string                 `json:"objectId"`
	Status                 string                 `json:"status"`
	Name                   *string                `json:"name"`
	TribeID                string                 `json:"tribeId"`
	TribeName              *string                `json:"tribeName"`
	SuiAddress             string                 `json:"suiAddress"`
	CreatedAt              *time.Time             `json:"createdAt"`
	DeletedAt              *time.Time             `json:"deletedAt"`
	EVE                    *characterEVE          `json:"eve"`
	AssemblyCount          int64                  `json:"assemblyCount"`
	KillCount              int64                  `json:"killCount"`
	LossCount              int64                  `json:"lossCount"`
	ManifestCount          int64                  `json:"manifestCount"`
	Combat                 combatStats            `json:"combat"`
	Infrastructure         infrastructureStats    `json:"infrastructure"`
	ModuleMix              []moduleMixItem        `json:"moduleMix"`
	TopSystems             []systemActivityItem   `json:"topSystems"`
	Rivals                 []characterRivalItem   `json:"rivals"`
	EveFlow                *eveFlowStats          `json:"eveFlow"`
	EveCounterparties      []eveCounterparty      `json:"eveCounterparties"`
	WalletAlts             []characterAltRef      `json:"walletAlts"`
	WalletAliases          []string               `json:"walletAliases"`
	ExternalManifestTribes []manifestRelationItem `json:"externalManifestTribes"`
	CombatHours            []int64                `json:"combatHours"`
	CombatDays             []int64                `json:"combatDays"`
	CombatHeatmap          [][]int64              `json:"combatHeatmap"`
	OpsTiming              timingSeries           `json:"opsTiming"`
	EconomyTiming          timingSeries           `json:"economyTiming"`
	TribeHistory           []characterTribeEvent  `json:"tribeHistory"`
	Assemblies             []assembly             `json:"assemblies"`
	Manifests              []characterManifestRef `json:"manifests"`
	Kills                  []kill                 `json:"kills"`
	Losses                 []kill                 `json:"losses"`
}

func (a dataAPI) characterDetail(w http.ResponseWriter, r *http.Request, tenant string) {
	id := r.PathValue("id")
	if !validAssemblyID(id) {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	if _, err := readQuery(r.URL.RawQuery); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	detail, err := a.store.characterDetail(r.Context(), tenant, id)
	if errors.Is(err, errNotFound) {
		writeError(w, http.StatusNotFound, "character_not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	enrichCharacterDetail(r.Context(), a.tribes, a.types, detail)
	respondJSON(w, http.StatusOK, detail)
}

func enrichCharacterDetail(ctx context.Context, resolver *tribeResolver, types *typeResolver, d *characterDetail) {
	if d == nil {
		return
	}
	normalizeCharacterDetailSlices(d)
	enrichCharacterTribes(ctx, resolver, d)
	if types != nil && len(d.ModuleMix) > 0 {
		applyModuleMixTypes(d.ModuleMix, types.resolveMany(ctx, collectModuleMixTypeIDs(d.ModuleMix)))
	}
}

func enrichCharacterTribes(ctx context.Context, resolver *tribeResolver, d *characterDetail) {
	if resolver == nil {
		return
	}
	names := resolver.resolveMany(ctx, collectCharacterTribeIDs(d))
	applyTribeName(&d.TribeName, d.TribeID, names)
	for i := range d.TribeHistory {
		applyTribeName(&d.TribeHistory[i].TribeName, d.TribeHistory[i].TribeID, names)
	}
	for i := range d.Rivals {
		if d.Rivals[i].TribeID != nil {
			applyTribeName(&d.Rivals[i].TribeName, *d.Rivals[i].TribeID, names)
		}
	}
	for i := range d.ExternalManifestTribes {
		applyTribeName(&d.ExternalManifestTribes[i].TribeName, d.ExternalManifestTribes[i].TribeID, names)
	}
	for i := range d.WalletAlts {
		applyTribeName(&d.WalletAlts[i].TribeName, d.WalletAlts[i].TribeID, names)
	}
	applyCounterpartyTribeNames(d.EveCounterparties, names)
	applyKillTribeNames(d.Kills, names)
	applyKillTribeNames(d.Losses, names)
	enrichAssemblies(ctx, resolver, names, d.Assemblies)
}

func normalizeCharacterDetailSlices(d *characterDetail) {
	d.ModuleMix = nonNil(d.ModuleMix)
	d.TopSystems = nonNil(d.TopSystems)
	d.Rivals = nonNil(d.Rivals)
	d.EveCounterparties = nonNil(d.EveCounterparties)
	d.WalletAlts = nonNil(d.WalletAlts)
	d.WalletAliases = nonNil(d.WalletAliases)
	d.ExternalManifestTribes = nonNil(d.ExternalManifestTribes)
	ensureCombatTimingSlices(&d.CombatHours, &d.CombatDays, &d.CombatHeatmap)
	ensureTimingSeries(&d.OpsTiming)
	ensureTimingSeries(&d.EconomyTiming)
	d.TribeHistory = nonNil(d.TribeHistory)
	d.Assemblies = nonNil(d.Assemblies)
	d.Manifests = nonNil(d.Manifests)
	d.Kills = nonNil(d.Kills)
	d.Losses = nonNil(d.Losses)
}

func collectCharacterTribeIDs(d *characterDetail) []string {
	ids := []string{d.TribeID}
	for _, ev := range d.TribeHistory {
		ids = append(ids, ev.TribeID)
	}
	for _, a := range d.Assemblies {
		if a.OwnerTribeID != nil {
			ids = append(ids, *a.OwnerTribeID)
		}
	}
	for _, r := range d.Rivals {
		if r.TribeID != nil {
			ids = append(ids, *r.TribeID)
		}
	}
	for _, m := range d.ExternalManifestTribes {
		ids = append(ids, m.TribeID)
	}
	for _, alt := range d.WalletAlts {
		ids = append(ids, alt.TribeID)
	}
	ids = append(ids, collectCounterpartyTribeIDs(d.EveCounterparties)...)
	ids = append(ids, collectKillTribeIDs(d.Kills)...)
	ids = append(ids, collectKillTribeIDs(d.Losses)...)
	return ids
}
