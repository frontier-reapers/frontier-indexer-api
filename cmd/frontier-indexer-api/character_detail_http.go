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
	ID            string                 `json:"id"`
	ObjectID      string                 `json:"objectId"`
	Status        string                 `json:"status"`
	Name          *string                `json:"name"`
	TribeID       string                 `json:"tribeId"`
	TribeName     *string                `json:"tribeName"`
	SuiAddress    string                 `json:"suiAddress"`
	CreatedAt     *time.Time             `json:"createdAt"`
	DeletedAt     *time.Time             `json:"deletedAt"`
	EVE           *characterEVE          `json:"eve"`
	AssemblyCount int64                  `json:"assemblyCount"`
	KillCount     int64                  `json:"killCount"`
	LossCount     int64                  `json:"lossCount"`
	ManifestCount int64                  `json:"manifestCount"`
	TribeHistory  []characterTribeEvent  `json:"tribeHistory"`
	Assemblies    []assembly             `json:"assemblies"`
	Manifests     []characterManifestRef `json:"manifests"`
	Kills         []kill                 `json:"kills"`
	Losses        []kill                 `json:"losses"`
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
	enrichCharacterDetail(r.Context(), a.tribes, detail)
	respondJSON(w, http.StatusOK, detail)
}

func enrichCharacterDetail(ctx context.Context, resolver *tribeResolver, d *characterDetail) {
	if d == nil {
		return
	}
	normalizeCharacterDetailSlices(d)
	if resolver == nil {
		return
	}
	ids := collectCharacterTribeIDs(d)
	names := resolver.resolveMany(ctx, ids)
	if name, ok := names[d.TribeID]; ok && name != "" {
		d.TribeName = optionalString(name)
	}
	for i := range d.TribeHistory {
		if name, ok := names[d.TribeHistory[i].TribeID]; ok && name != "" {
			d.TribeHistory[i].TribeName = optionalString(name)
		}
	}
	enrichAssemblies(ctx, resolver, names, d.Assemblies)
}

func normalizeCharacterDetailSlices(d *characterDetail) {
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
	return ids
}
