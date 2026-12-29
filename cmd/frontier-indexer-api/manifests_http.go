package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type manifest struct {
	ID             string     `json:"id"`
	CapID          string     `json:"capId"`
	Name           *string    `json:"name"`
	Version        int64      `json:"version"`
	RosterVersion  int64      `json:"rosterVersion"`
	OwnerID        *string    `json:"ownerId"`
	OwnerName      *string    `json:"ownerName"`
	OwnerTribeID   *string    `json:"ownerTribeId"`
	OwnerTribeName *string    `json:"ownerTribeName"`
	OwnerAddress   *string    `json:"ownerAddress"`
	MemberCount    int64      `json:"memberCount"`
	AssemblyCount  int64      `json:"assemblyCount"`
	CreatedAt      *time.Time `json:"createdAt"`
}

type manifestMember struct {
	ID         *string `json:"id"`
	ObjectID   string  `json:"objectId"`
	Name       *string `json:"name"`
	TribeID    *string `json:"tribeId"`
	TribeName  *string `json:"tribeName"`
	SuiAddress *string `json:"suiAddress"`
	Status     string  `json:"status"`
}

type manifestAssemblyRef struct {
	ID         string     `json:"id"`
	ObjectID   string     `json:"objectId"`
	Name       *string    `json:"name"`
	OwnerID    *string    `json:"ownerId"`
	OwnerName  *string    `json:"ownerName"`
	Online     *bool      `json:"online"`
	AttachedAt *time.Time `json:"attachedAt"`
}

type manifestDetail struct {
	ID                string                 `json:"id"`
	CapID             string                 `json:"capId"`
	CharactersTableID *string                `json:"charactersTableId"`
	Status            string                 `json:"status"`
	Name              *string                `json:"name"`
	Version           int64                  `json:"version"`
	RosterVersion     int64                  `json:"rosterVersion"`
	OwnerID           *string                `json:"ownerId"`
	OwnerName         *string                `json:"ownerName"`
	OwnerTribeID      *string                `json:"ownerTribeId"`
	OwnerTribeName    *string                `json:"ownerTribeName"`
	OwnerAddress      *string                `json:"ownerAddress"`
	CreatedAt         *time.Time             `json:"createdAt"`
	DeletedAt         *time.Time             `json:"deletedAt"`
	MemberCount       int64                  `json:"memberCount"`
	AssemblyCount     int64                  `json:"assemblyCount"`
	Members           []manifestMember       `json:"members"`
	Assemblies        []manifestAssemblyRef  `json:"assemblies"`
	History           []manifestHistoryEvent `json:"history"`
}

func validManifestID(id string) bool {
	return validObjectIDRe.MatchString(id)
}

func (a dataAPI) manifests(w http.ResponseWriter, r *http.Request, tenant string) {
	q, err := parsePage(r.URL.RawQuery, tenant, "manifests")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	items, total, err := a.store.manifests(r.Context(), tenant, q)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	respondJSON(w, http.StatusOK, buildManifestPage(r.Context(), a.tribes, tenant, q, items, total))
}

func buildManifestPage(ctx context.Context, resolver *tribeResolver, tenant string, q pageQuery, items []manifest, total int64) page[manifest] {
	hasNext := len(items) > q.limit
	visible := nonNil(items)
	if hasNext {
		visible = items[:q.limit]
	}
	enrichManifests(ctx, resolver, nil, visible)
	result := page[manifest]{Items: visible, Total: total}
	if hasNext {
		c := manifestAnchor(visible[len(visible)-1], q)
		c.Tenant, c.Kind, c.Filter = tenant, "manifests", q.filter
		c.OwnerID, c.Owner, c.TribeID, c.MemberID, c.CharacterID = q.ownerID, q.owner, q.tribeID, q.memberID, q.characterID
		encoded := c.encode()
		result.NextCursor = &encoded
	}
	return result
}

func enrichManifests(ctx context.Context, resolver *tribeResolver, known map[string]string, items []manifest) {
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
			items[i].OwnerTribeName = optionalString(name)
		}
	}
}

func manifestAnchor(m manifest, q pageQuery) cursor {
	out := cursor{ID: m.ID, Sort: q.sortBy, Dir: q.sortDir}
	setManifestTextAnchor(&out, m, q.sortBy)
	setManifestMetricAnchor(&out, m, q.sortBy)
	return out
}

func setManifestTextAnchor(out *cursor, m manifest, sortBy string) {
	switch sortBy {
	case "name":
		out.Null = m.Name == nil || strings.TrimSpace(*m.Name) == ""
		if !out.Null {
			out.Key = strings.ToLower(strings.TrimSpace(*m.Name))
		}
	case "ownerId":
		out.Null = m.OwnerID == nil || *m.OwnerID == ""
		if !out.Null {
			out.Key = *m.OwnerID
		}
	case "tribeId":
		out.Null = m.OwnerTribeID == nil || *m.OwnerTribeID == ""
		if !out.Null {
			out.Key = *m.OwnerTribeID
		}
	}
}

func setManifestMetricAnchor(out *cursor, m manifest, sortBy string) {
	switch sortBy {
	case "memberCount":
		out.Key = strconv.FormatInt(m.MemberCount, 10)
	case "assemblyCount":
		out.Key = strconv.FormatInt(m.AssemblyCount, 10)
	case "rosterVersion":
		out.Key = strconv.FormatInt(m.RosterVersion, 10)
	case "createdAt":
		out.Null = m.CreatedAt == nil
		if !out.Null {
			out.At = m.CreatedAt.UnixMicro()
		}
	}
}

func (a dataAPI) manifestDetail(w http.ResponseWriter, r *http.Request, tenant string) {
	id := r.PathValue("id")
	if !validManifestID(id) {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	if _, err := readQuery(r.URL.RawQuery); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	detail, err := a.store.manifestDetail(r.Context(), tenant, id)
	if errors.Is(err, errNotFound) {
		writeError(w, http.StatusNotFound, "manifest_not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	enrichManifestDetail(r.Context(), a.tribes, detail)
	respondJSON(w, http.StatusOK, detail)
}

func enrichManifestDetail(ctx context.Context, resolver *tribeResolver, d *manifestDetail) {
	if d == nil {
		return
	}
	normalizeManifestDetailSlices(d)
	if resolver == nil {
		return
	}
	ids := collectManifestTribeIDs(d)
	if len(ids) == 0 {
		return
	}
	applyManifestTribeNames(d, resolver.resolveMany(ctx, ids))
}

func normalizeManifestDetailSlices(d *manifestDetail) {
	d.Members = nonNil(d.Members)
	d.Assemblies = nonNil(d.Assemblies)
	d.History = nonNil(d.History)
	for i := range d.History {
		d.History[i].Characters = nonNil(d.History[i].Characters)
	}
}

func collectManifestTribeIDs(d *manifestDetail) []string {
	var ids []string
	if d.OwnerTribeID != nil && *d.OwnerTribeID != "" {
		ids = append(ids, *d.OwnerTribeID)
	}
	for _, member := range d.Members {
		if member.TribeID != nil && *member.TribeID != "" {
			ids = append(ids, *member.TribeID)
		}
	}
	return ids
}

func applyManifestTribeNames(d *manifestDetail, names map[string]string) {
	if d.OwnerTribeID != nil {
		if name, ok := names[*d.OwnerTribeID]; ok && name != "" {
			d.OwnerTribeName = optionalString(name)
		}
	}
	for i := range d.Members {
		if d.Members[i].TribeID == nil {
			continue
		}
		if name, ok := names[*d.Members[i].TribeID]; ok && name != "" {
			d.Members[i].TribeName = optionalString(name)
		}
	}
}
