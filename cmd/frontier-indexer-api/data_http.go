package main

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	charactersPath = "/indexer/v1/{tenant}/characters"
	tribesPath     = "/indexer/v1/{tenant}/tribes"
	killsPath      = "/indexer/v1/{tenant}/kills"
	bySystemPath   = "/indexer/v1/{tenant}/kills/by-solarsystem"
)

type character struct {
	ID        string  `json:"id"`
	ObjectID  string  `json:"-"`
	Name      *string `json:"name"`
	TribeID   string  `json:"tribeId"`
	TribeName *string `json:"tribeName"`
}

type kill struct {
	ID            string    `json:"id"`
	KillID        string    `json:"killId"`
	OccurredAt    time.Time `json:"occurredAt"`
	SolarSystemID string    `json:"solarSystemId"`
	LossType      string    `json:"lossType"`
	KillerID      string    `json:"killerId"`
	VictimID      string    `json:"victimId"`
	KillerName    *string   `json:"killerName"`
	VictimName    *string   `json:"victimName"`
}

type systemCount struct {
	SolarSystemID string `json:"solarSystemId"`
	KillCount     int64  `json:"killCount"`
}

type indexerStore interface {
	characters(context.Context, string, pageQuery) ([]character, error)
	tribeIDs(context.Context, string) ([]string, error)
	kills(context.Context, string, pageQuery) ([]kill, error)
	killsBySystem(context.Context, string, timeWindow) ([]systemCount, error)
}

type dataAPI struct {
	store   indexerStore
	cache   *killCache
	tribes  *tribeResolver
	tenants map[string]struct{}
}

func registerDataRoutes(mux *http.ServeMux, tenants map[string]struct{}, store indexerStore, cache *killCache, tribes *tribeResolver) {
	a := dataAPI{store: store, cache: cache, tribes: tribes, tenants: tenants}
	mux.HandleFunc(charactersPath, a.endpoint(a.characters))
	mux.HandleFunc(tribesPath, a.endpoint(a.listTribes))
	mux.HandleFunc(killsPath, a.endpoint(a.kills))
	mux.HandleFunc(bySystemPath, a.endpoint(a.killsBySystem))
}

func (a dataAPI) endpoint(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
			return
		}
		if a.store == nil {
			writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
			return
		}
		tenant := r.PathValue("tenant")
		if _, ok := a.tenants[tenant]; !ok {
			writeError(w, http.StatusNotFound, "unknown_tenant")
			return
		}
		next(w, r, tenant)
	}
}

func (a dataAPI) characters(w http.ResponseWriter, r *http.Request, tenant string) {
	q, err := parsePage(r.URL.RawQuery, tenant, "characters")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	items, err := a.store.characters(r.Context(), tenant, q)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	result := buildCharacterPage(r.Context(), a.tribes, tenant, q, items)
	respondJSON(w, http.StatusOK, result)
}

func buildCharacterPage(ctx context.Context, resolver *tribeResolver, tenant string, q pageQuery, items []character) page[character] {
	hasNext := len(items) > q.limit
	visible := nonNil(items)
	if hasNext {
		visible = items[:q.limit]
	}
	enrichCharacters(ctx, resolver, nil, visible)
	result := page[character]{Items: visible}
	if hasNext {
		c := characterAnchor(visible[len(visible)-1], q)
		c.Tenant, c.Kind, c.Filter = tenant, "characters", q.filter
		encoded := c.encode()
		result.NextCursor = &encoded
	}
	return result
}

func enrichCharacters(ctx context.Context, resolver *tribeResolver, known map[string]string, items []character) {
	if len(items) == 0 {
		return
	}
	names := known
	if names == nil {
		ids := make([]string, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.TribeID)
		}
		names = resolver.resolveMany(ctx, ids)
	}
	for i := range items {
		if name, ok := names[items[i].TribeID]; ok && name != "" {
			copied := name
			items[i].TribeName = &copied
		}
	}
}

func characterAnchor(c character, q pageQuery) cursor {
	out := cursor{ID: c.ObjectID, ItemID: c.ID, TribeID: q.tribeID, Sort: q.sortBy, Dir: q.sortDir}
	if q.sortBy == "name" {
		out.Null = c.Name == nil || strings.TrimSpace(*c.Name) == ""
		if !out.Null {
			out.Key = strings.ToLower(strings.TrimSpace(*c.Name))
		}
	} else if q.sortBy == "tribeId" {
		out.Null = c.TribeID == ""
		out.Key = c.TribeID
	}
	return out
}

func (a dataAPI) listTribes(w http.ResponseWriter, r *http.Request, tenant string) {
	if _, err := readQuery(r.URL.RawQuery); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	ids, err := a.store.tribeIDs(r.Context(), tenant)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	names := a.tribes.resolveMany(r.Context(), ids)
	respondJSON(w, http.StatusOK, struct {
		Items []tribe `json:"items"`
	}{Items: sortedTribes(ids, names)})
}

func sortedTribes(ids []string, names map[string]string) []tribe {
	items := make([]tribe, 0, len(ids))
	for _, id := range ids {
		var namePtr *string
		if name, ok := names[id]; ok && name != "" {
			copied := name
			namePtr = &copied
		}
		items = append(items, tribe{ID: id, Name: namePtr})
	}
	slices.SortFunc(items, func(a, b tribe) int {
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
	})
	return items
}

func (a dataAPI) kills(w http.ResponseWriter, r *http.Request, tenant string) {
	q, err := parsePage(r.URL.RawQuery, tenant, "kills")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	items, err := a.store.kills(r.Context(), tenant, q)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	respondJSON(w, http.StatusOK, buildKillPage(tenant, q, items))
}

func buildKillPage(tenant string, q pageQuery, items []kill) page[kill] {
	result := page[kill]{Items: nonNil(items)}
	if len(items) > q.limit {
		result.Items = items[:q.limit]
		c := killAnchor(items[q.limit-1], q)
		c.Tenant, c.Kind, c.Filter = tenant, "kills", q.filter
		encoded := c.encode()
		result.NextCursor = &encoded
	}
	return result
}

func killAnchor(k kill, q pageQuery) cursor {
	c := cursor{ID: k.ID, Sort: q.sortBy, Dir: q.sortDir}
	switch q.sortBy {
	case "solarSystemId":
		c.Key = k.SolarSystemID
	case "killerId":
		c.Key = k.KillerID
	case "victimId":
		c.Key = k.VictimID
	case "lossType":
		c.Key = k.LossType
	case "killId":
		c.Key = k.KillID
	default:
		c.At = k.OccurredAt.UnixMicro()
	}
	return c
}

func (a dataAPI) killsBySystem(w http.ResponseWriter, r *http.Request, tenant string) {
	values, err := readQuery(r.URL.RawQuery, "from", "to")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	window, err := parseWindow(values, time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	load := func(ctx context.Context) (systemKills, error) {
		items, err := a.store.killsBySystem(ctx, tenant, window)
		return systemKills{window.from, window.to, nonNil(items)}, err
	}
	result, err := a.cache.get(r.Context(), systemKillsKey(tenant, values, window), load)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	respondJSON(w, http.StatusOK, result)
}

type systemKills struct {
	From  time.Time     `json:"from"`
	To    time.Time     `json:"to"`
	Items []systemCount `json:"items"`
}

type page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

func readQuery(raw string, allowed ...string) (url.Values, error) {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil, err
	}
	for key, entries := range values {
		if !slices.Contains(allowed, key) || len(entries) != 1 || entries[0] == "" {
			return nil, errQuery
		}
	}
	return values, nil
}
