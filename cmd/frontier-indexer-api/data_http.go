package main

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	charactersPath       = "/indexer/v1/{tenant}/characters"
	characterDetailPath  = "/indexer/v1/{tenant}/characters/{id}"
	assembliesPath       = "/indexer/v1/{tenant}/assemblies"
	assemblyDetailPath   = "/indexer/v1/{tenant}/assemblies/{id}"
	manifestsPath        = "/indexer/v1/{tenant}/manifests"
	manifestDetailPath   = "/indexer/v1/{tenant}/manifests/{id}"
	tribesPath           = "/indexer/v1/{tenant}/tribes"
	tribeDetailPath      = "/indexer/v1/{tenant}/tribes/{id}"
	overviewPath         = "/indexer/v1/{tenant}/overview"
	searchPath           = "/indexer/v1/{tenant}/search"
	watchlistSummaryPath = "/indexer/v1/{tenant}/watchlists/summary"
	killsPath            = "/indexer/v1/{tenant}/kills"
	bySystemPath         = "/indexer/v1/{tenant}/kills/by-solarsystem"
)

type characterEVE struct {
	Balance   string `json:"balance"`
	Decimals  int16  `json:"decimals"`
	Symbol    string `json:"symbol"`
	CoinCount int64  `json:"coinCount"`
}

type character struct {
	ID                  string        `json:"id"`
	ObjectID            string        `json:"-"`
	Name                *string       `json:"name"`
	TribeID             string        `json:"tribeId"`
	TribeName           *string       `json:"tribeName"`
	SuiAddress          string        `json:"suiAddress"`
	AssemblyCount       int64         `json:"assemblyCount"`
	OnlineAssemblyCount int64         `json:"onlineAssemblyCount"`
	MaxOutputMw         int64         `json:"maxOutputMw"`
	OnlineMaxOutputMw   int64         `json:"onlineMaxOutputMw"`
	KillCount           int64         `json:"killCount"`
	LossCount           int64         `json:"lossCount"`
	ManifestCount       int64         `json:"manifestCount"`
	EVE                 *characterEVE `json:"eve"`
}

type killAssembly struct {
	ID       string  `json:"id"`
	ObjectID string  `json:"objectId"`
	Name     *string `json:"name"`
	Match    string  `json:"match"`
}

type kill struct {
	ID              string        `json:"id"`
	KillID          string        `json:"killId"`
	OccurredAt      time.Time     `json:"occurredAt"`
	SolarSystemID   string        `json:"solarSystemId"`
	LossType        string        `json:"lossType"`
	KillerID        string        `json:"killerId"`
	VictimID        string        `json:"victimId"`
	KillerName      *string       `json:"killerName"`
	VictimName      *string       `json:"victimName"`
	KillerTribeID   *string       `json:"killerTribeId"`
	KillerTribeName *string       `json:"killerTribeName"`
	VictimTribeID   *string       `json:"victimTribeId"`
	VictimTribeName *string       `json:"victimTribeName"`
	Assembly        *killAssembly `json:"assembly"`
}

type systemCount struct {
	SolarSystemID string `json:"solarSystemId"`
	KillCount     int64  `json:"killCount"`
}

type indexerStore interface {
	characters(context.Context, string, pageQuery) ([]character, int64, error)
	characterDetail(context.Context, string, string) (*characterDetail, error)
	assemblies(context.Context, string, pageQuery) ([]assembly, int64, error)
	assemblyDetail(context.Context, string, string) (*assemblyDetail, error)
	manifests(context.Context, string, pageQuery) ([]manifest, int64, error)
	manifestDetail(context.Context, string, string) (*manifestDetail, error)
	tribes(context.Context, string, pageQuery) ([]tribe, int64, error)
	tribeDetail(context.Context, string, string) (*tribeDetail, error)
	overview(context.Context, string, overviewWindow) (*chainOverview, error)
	search(context.Context, string, string) (*chainSearchResult, error)
	watchlistSummary(context.Context, string, []string) (*watchlistSummaryResponse, error)
	kills(context.Context, string, pageQuery) ([]kill, int64, error)
	killsBySystem(context.Context, string, timeWindow) ([]systemCount, error)
}

type dataAPI struct {
	store   indexerStore
	cache   *killCache
	tribes  *tribeResolver
	types   *typeResolver
	tenants map[string]struct{}
}

func registerDataRoutes(mux *http.ServeMux, tenants map[string]struct{}, store indexerStore, cache *killCache, tribes *tribeResolver, types *typeResolver) {
	a := dataAPI{store: store, cache: cache, tribes: tribes, types: types, tenants: tenants}
	mux.HandleFunc(charactersPath, a.endpoint(a.characters))
	mux.HandleFunc(characterDetailPath, a.endpoint(a.characterDetail))
	mux.HandleFunc(assembliesPath, a.endpoint(a.assemblies))
	mux.HandleFunc(assemblyDetailPath, a.endpoint(a.assemblyDetail))
	mux.HandleFunc(manifestsPath, a.endpoint(a.manifests))
	mux.HandleFunc(manifestDetailPath, a.endpoint(a.manifestDetail))
	mux.HandleFunc(tribesPath, a.endpoint(a.listTribes))
	mux.HandleFunc(tribeDetailPath, a.endpoint(a.tribeDetail))
	mux.HandleFunc(overviewPath, a.endpoint(a.overview))
	mux.HandleFunc(searchPath, a.endpoint(a.search))
	mux.HandleFunc(watchlistSummaryPath, a.endpoint(a.watchlistSummary))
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
	items, total, err := a.store.characters(r.Context(), tenant, q)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	result := buildCharacterPage(r.Context(), a.tribes, tenant, q, items, total)
	respondJSON(w, http.StatusOK, result)
}

func buildCharacterPage(ctx context.Context, resolver *tribeResolver, tenant string, q pageQuery, items []character, total int64) page[character] {
	hasNext := len(items) > q.limit
	visible := nonNil(items)
	if hasNext {
		visible = items[:q.limit]
	}
	enrichCharacters(ctx, resolver, nil, visible)
	result := page[character]{Items: visible, Total: total}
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
	setCharacterTextAnchor(&out, c, q.sortBy)
	setCharacterNumericAnchor(&out, c, q.sortBy)
	return out
}

func setCharacterTextAnchor(out *cursor, c character, sortBy string) {
	switch sortBy {
	case "name":
		out.Null = c.Name == nil || strings.TrimSpace(*c.Name) == ""
		if !out.Null {
			out.Key = strings.ToLower(strings.TrimSpace(*c.Name))
		}
	case "tribeId":
		out.Null = c.TribeID == ""
		out.Key = c.TribeID
	case "suiAddress":
		out.Null = c.SuiAddress == ""
		out.Key = strings.ToLower(c.SuiAddress)
	}
}

func setCharacterNumericAnchor(out *cursor, c character, sortBy string) {
	switch sortBy {
	case "assemblyCount":
		out.Key = strconv.FormatInt(c.AssemblyCount, 10)
	case "onlineMaxOutputMw":
		out.Key = strconv.FormatInt(c.OnlineMaxOutputMw, 10)
	case "killCount":
		out.Key = strconv.FormatInt(c.KillCount, 10)
	case "lossCount":
		out.Key = strconv.FormatInt(c.LossCount, 10)
	case "manifestCount":
		out.Key = strconv.FormatInt(c.ManifestCount, 10)
	case "eveBalance":
		out.Null = c.EVE == nil
		if !out.Null {
			out.Key = c.EVE.Balance
		}
	}
}

func (a dataAPI) kills(w http.ResponseWriter, r *http.Request, tenant string) {
	q, err := parsePage(r.URL.RawQuery, tenant, "kills")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	items, total, err := a.store.kills(r.Context(), tenant, q)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	respondJSON(w, http.StatusOK, buildKillPage(r.Context(), a.tribes, tenant, q, items, total))
}

func buildKillPage(ctx context.Context, resolver *tribeResolver, tenant string, q pageQuery, items []kill, total int64) page[kill] {
	visible := nonNil(items)
	hasNext := len(items) > q.limit
	if hasNext {
		visible = items[:q.limit]
	}
	if resolver != nil && len(visible) > 0 {
		applyKillTribeNames(visible, resolver.resolveMany(ctx, collectKillTribeIDs(visible)))
	}
	result := page[kill]{Items: visible, Total: total}
	if hasNext {
		c := killAnchor(visible[len(visible)-1], q)
		c.Tenant, c.Kind, c.Filter = tenant, "kills", q.filter
		c.KillerID, c.VictimID = q.killerID, q.victimID
		c.KillerTribeID, c.VictimTribeID = q.killerTribeID, q.victimTribeID
		c.Killer, c.Victim, c.LossType = q.killer, q.victim, q.lossType
		c.From, c.To = timeMicroOrZero(q.from), timeMicroOrZero(q.to)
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
	Total      int64   `json:"total"`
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
