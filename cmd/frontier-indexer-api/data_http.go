package main

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"time"
)

const (
	charactersPath = "/indexer/v1/{tenant}/characters"
	killsPath      = "/indexer/v1/{tenant}/kills"
	bySystemPath   = "/indexer/v1/{tenant}/kills/by-solarsystem"
)

type character struct {
	ID       string  `json:"id"`
	ObjectID string  `json:"-"`
	Name     *string `json:"name"`
	TribeID  string  `json:"tribeId"`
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
	kills(context.Context, string, pageQuery) ([]kill, error)
	killsBySystem(context.Context, string, timeWindow) ([]systemCount, error)
}

type dataAPI struct {
	store   indexerStore
	cache   *killCache
	tenants map[string]struct{}
}

func registerDataRoutes(mux *http.ServeMux, tenants map[string]struct{}, store indexerStore, cache *killCache) {
	a := dataAPI{store: store, cache: cache, tenants: tenants}
	mux.HandleFunc(charactersPath, a.endpoint(a.characters))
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
	servePage(w, r, tenant, "characters", a.store.characters, func(c character) cursor {
		return cursor{ID: c.ObjectID, ItemID: c.ID}
	})
}

func (a dataAPI) kills(w http.ResponseWriter, r *http.Request, tenant string) {
	servePage(w, r, tenant, "kills", a.store.kills, func(k kill) cursor {
		return cursor{ID: k.ID, At: k.OccurredAt.UnixMicro()}
	})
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

func servePage[T any](w http.ResponseWriter, r *http.Request, tenant, kind string, fetch func(context.Context, string, pageQuery) ([]T, error), anchor func(T) cursor) {
	q, err := parsePage(r.URL.RawQuery, tenant, kind)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	items, err := fetch(r.Context(), tenant, q)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	result := page[T]{Items: nonNil(items)}
	if len(items) > q.limit {
		result.Items = items[:q.limit]
		c := anchor(items[q.limit-1])
		c.Tenant, c.Kind, c.Filter = tenant, kind, q.filter
		encoded := c.encode()
		result.NextCursor = &encoded
	}
	respondJSON(w, http.StatusOK, result)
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
