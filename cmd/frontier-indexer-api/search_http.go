package main

import (
	"context"
	"net/http"
	"strings"
)

type searchCharacterHit struct {
	ID        string  `json:"id"`
	Name      *string `json:"name"`
	TribeID   string  `json:"tribeId"`
	TribeName *string `json:"tribeName"`
}

type searchTribeHit struct {
	ID          string  `json:"id"`
	Name        *string `json:"name"`
	MemberCount int64   `json:"memberCount"`
}

type searchAssemblyHit struct {
	ID             string  `json:"id"`
	ObjectID       string  `json:"objectId"`
	Name           *string `json:"name"`
	OwnerTribeID   *string `json:"ownerTribeId"`
	OwnerTribeName *string `json:"ownerTribeName"`
	Online         *bool   `json:"online"`
	PolicyOpen     *bool   `json:"policyOpen"`
}

type searchManifestHit struct {
	ID             string  `json:"id"`
	Name           *string `json:"name"`
	OwnerTribeID   *string `json:"ownerTribeId"`
	OwnerTribeName *string `json:"ownerTribeName"`
	MemberCount    int64   `json:"memberCount"`
}

type chainSearchResult struct {
	Query      string               `json:"query"`
	Characters []searchCharacterHit `json:"characters"`
	Tribes     []searchTribeHit     `json:"tribes"`
	Assemblies []searchAssemblyHit  `json:"assemblies"`
	Manifests  []searchManifestHit  `json:"manifests"`
}

func (a dataAPI) search(w http.ResponseWriter, r *http.Request, tenant string) {
	values, err := readQuery(r.URL.RawQuery, "q")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	q := strings.TrimSpace(values.Get("q"))
	if !validTextFilter(q) {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	result, err := a.store.search(r.Context(), tenant, q)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	enrichSearchResult(r.Context(), a.tribes, result)
	respondJSON(w, http.StatusOK, result)
}

func normalizeSearchResult(r *chainSearchResult) {
	r.Characters = nonNil(r.Characters)
	r.Tribes = nonNil(r.Tribes)
	r.Assemblies = nonNil(r.Assemblies)
	r.Manifests = nonNil(r.Manifests)
}

func enrichSearchResult(ctx context.Context, resolver *tribeResolver, r *chainSearchResult) {
	if r == nil {
		return
	}
	normalizeSearchResult(r)
	if resolver == nil {
		return
	}
	names := resolver.resolveMany(ctx, collectSearchTribeIDs(r))
	for i := range r.Characters {
		applyTribeName(&r.Characters[i].TribeName, r.Characters[i].TribeID, names)
	}
	for i := range r.Tribes {
		applyTribeName(&r.Tribes[i].Name, r.Tribes[i].ID, names)
	}
	for i := range r.Assemblies {
		if r.Assemblies[i].OwnerTribeID != nil {
			applyTribeName(&r.Assemblies[i].OwnerTribeName, *r.Assemblies[i].OwnerTribeID, names)
		}
	}
	for i := range r.Manifests {
		if r.Manifests[i].OwnerTribeID != nil {
			applyTribeName(&r.Manifests[i].OwnerTribeName, *r.Manifests[i].OwnerTribeID, names)
		}
	}
}

func collectSearchTribeIDs(r *chainSearchResult) []string {
	var ids []string
	for _, c := range r.Characters {
		if c.TribeID != "" {
			ids = append(ids, c.TribeID)
		}
	}
	for _, t := range r.Tribes {
		if t.ID != "" {
			ids = append(ids, t.ID)
		}
	}
	for _, a := range r.Assemblies {
		ids = appendOptionalTribeID(ids, a.OwnerTribeID)
	}
	for _, m := range r.Manifests {
		ids = appendOptionalTribeID(ids, m.OwnerTribeID)
	}
	return ids
}
