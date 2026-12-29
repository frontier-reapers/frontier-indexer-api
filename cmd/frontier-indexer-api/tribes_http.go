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
	ID            string        `json:"id"`
	Name          *string       `json:"name"`
	MemberCount   int64         `json:"memberCount"`
	AssemblyCount int64         `json:"assemblyCount"`
	KillCount     int64         `json:"killCount"`
	LossCount     int64         `json:"lossCount"`
	ManifestCount int64         `json:"manifestCount"`
	EVE           *characterEVE `json:"eve"`
	Members       []character   `json:"members"`
	Assemblies    []assembly    `json:"assemblies"`
	Manifests     []manifest    `json:"manifests"`
	Kills         []kill        `json:"kills"`
	Losses        []kill        `json:"losses"`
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
	enrichTribeDetail(r.Context(), a.tribes, detail)
	respondJSON(w, http.StatusOK, detail)
}

func enrichTribeDetail(ctx context.Context, resolver *tribeResolver, d *tribeDetail) {
	if d == nil {
		return
	}
	normalizeTribeDetailSlices(d)
	if resolver == nil {
		return
	}
	ids := collectTribeDetailIDs(d)
	names := resolver.resolveMany(ctx, ids)
	if name, ok := names[d.ID]; ok && name != "" {
		d.Name = optionalString(name)
	}
	enrichCharacters(ctx, resolver, names, d.Members)
	enrichAssemblies(ctx, resolver, names, d.Assemblies)
	enrichManifests(ctx, resolver, names, d.Manifests)
}

func normalizeTribeDetailSlices(d *tribeDetail) {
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
	return ids
}
