package main

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type assembly struct {
	ID             string     `json:"id"`
	ObjectID       string     `json:"objectId"`
	Name           *string    `json:"name"`
	OwnerID        *string    `json:"ownerId"`
	OwnerName      *string    `json:"ownerName"`
	OwnerTribeID   *string    `json:"ownerTribeId"`
	OwnerTribeName *string    `json:"ownerTribeName"`
	OwnerAddress   *string    `json:"ownerAddress"`
	Online         *bool      `json:"online"`
	PolicyOpen     *bool      `json:"policyOpen"`
	PolicyStatus   *string    `json:"policyStatus"`
	LastSettledAt  *time.Time `json:"lastSettledAt"`
	SectionCount   int64      `json:"sectionCount"`
	ModuleCount    int64      `json:"moduleCount"`
	GeneratorCount int64      `json:"generatorCount"`
	FuelBayCount   int64      `json:"fuelBayCount"`
	InventoryCount int64      `json:"inventoryCount"`
	MaxOutputMw    int64      `json:"maxOutputMw"`
}

func (a dataAPI) assemblies(w http.ResponseWriter, r *http.Request, tenant string) {
	q, err := parsePage(r.URL.RawQuery, tenant, "assemblies")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	items, total, err := a.store.assemblies(r.Context(), tenant, q)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	respondJSON(w, http.StatusOK, buildAssemblyPage(r.Context(), a.tribes, tenant, q, items, total))
}

func buildAssemblyPage(ctx context.Context, resolver *tribeResolver, tenant string, q pageQuery, items []assembly, total int64) page[assembly] {
	hasNext := len(items) > q.limit
	visible := nonNil(items)
	if hasNext {
		visible = items[:q.limit]
	}
	enrichAssemblies(ctx, resolver, nil, visible)
	result := page[assembly]{Items: visible, Total: total}
	if hasNext {
		c := assemblyAnchor(visible[len(visible)-1], q)
		c.Tenant, c.Kind, c.Filter = tenant, "assemblies", q.filter
		c.OwnerID, c.Owner, c.TribeID, c.Online = q.ownerID, q.owner, q.tribeID, q.online
		encoded := c.encode()
		result.NextCursor = &encoded
	}
	return result
}

func enrichAssemblies(ctx context.Context, resolver *tribeResolver, known map[string]string, items []assembly) {
	if len(items) == 0 {
		return
	}
	names := known
	if names == nil {
		ids := make([]string, 0, len(items))
		for _, item := range items {
			if item.OwnerTribeID != nil && *item.OwnerTribeID != "" {
				ids = append(ids, *item.OwnerTribeID)
			}
		}
		names = resolver.resolveMany(ctx, ids)
	}
	for i := range items {
		if items[i].OwnerTribeID == nil {
			continue
		}
		if name, ok := names[*items[i].OwnerTribeID]; ok && name != "" {
			copied := name
			items[i].OwnerTribeName = &copied
		}
	}
}

func assemblyAnchor(a assembly, q pageQuery) cursor {
	out := cursor{ID: a.ObjectID, ItemID: a.ID, Sort: q.sortBy, Dir: q.sortDir}
	setAssemblyTextAnchor(&out, a, q.sortBy)
	setAssemblyStateAnchor(&out, a, q.sortBy)
	return out
}

func setAssemblyTextAnchor(out *cursor, a assembly, sortBy string) {
	switch sortBy {
	case "name":
		out.Null = a.Name == nil || strings.TrimSpace(*a.Name) == ""
		if !out.Null {
			out.Key = strings.ToLower(strings.TrimSpace(*a.Name))
		}
	case "ownerId":
		out.Null = a.OwnerID == nil || *a.OwnerID == ""
		if !out.Null {
			out.Key = *a.OwnerID
		}
	case "tribeId":
		out.Null = a.OwnerTribeID == nil || *a.OwnerTribeID == ""
		if !out.Null {
			out.Key = *a.OwnerTribeID
		}
	}
}

func setAssemblyStateAnchor(out *cursor, a assembly, sortBy string) {
	switch sortBy {
	case "online":
		out.Null = a.Online == nil
		if !out.Null {
			out.Key = strconv.FormatBool(*a.Online)
		}
	case "lastSettledAt":
		out.Null = a.LastSettledAt == nil
		if !out.Null {
			out.At = a.LastSettledAt.UnixMicro()
		}
	}
}
