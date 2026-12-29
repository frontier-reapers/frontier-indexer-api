package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	tribeCachePositiveTTL = 30 * time.Minute
	tribeCacheNegativeTTL = 15 * time.Minute
	tribeCacheMaxEntries  = 2048
	tribeHTTPTimeout      = 3 * time.Second
	tribeMaxBodyBytes     = 64 << 10
	tribeMaxNameLen       = 120
	tribeResolveWorkers   = 6
)

var validTribeID = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)

type tribe struct {
	ID                   string        `json:"id"`
	Name                 *string       `json:"name"`
	MemberCount          int64         `json:"memberCount"`
	AssemblyCount        int64         `json:"assemblyCount"`
	OnlineAssemblyCount  int64         `json:"onlineAssemblyCount"`
	TotalMaxOutputMw     int64         `json:"totalMaxOutputMw"`
	OnlineMaxOutputMw    int64         `json:"onlineMaxOutputMw"`
	ActiveCombatantCount int64         `json:"activeCombatantCount"`
	KillCount            int64         `json:"killCount"`
	LossCount            int64         `json:"lossCount"`
	ManifestCount        int64         `json:"manifestCount"`
	EVE                  *characterEVE `json:"eve"`
}

type cachedTribe struct {
	found   bool
	name    string
	expires time.Time
}

type cachedTribeJSON struct {
	Found bool   `json:"found"`
	Name  string `json:"name,omitempty"`
}

type tribeResolver struct {
	baseURL string
	client  *http.Client
	backend killCacheBackend
	now     func() time.Time
	mu      sync.RWMutex
	mem     map[string]cachedTribe
	loads   singleflight.Group
}

func newTribeResolver(baseURL string, backend killCacheBackend, client *http.Client) *tribeResolver {
	if client == nil {
		client = &http.Client{
			Timeout: tribeHTTPTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	return &tribeResolver{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  client,
		backend: backend,
		now:     time.Now,
		mem:     make(map[string]cachedTribe),
	}
}

func (r *tribeResolver) lookup(ctx context.Context, id string) *string {
	if r == nil || !validTribeID.MatchString(id) {
		return nil
	}
	if entry, ok := r.readMem(id); ok {
		return entryName(entry)
	}
	if err := ctx.Err(); err != nil {
		return nil
	}
	pending := r.loads.DoChan(id, func() (any, error) {
		return r.fetch(context.WithoutCancel(ctx), id), nil
	})
	select {
	case <-ctx.Done():
		return nil
	case res := <-pending:
		entry := res.Val.(cachedTribe)
		return entryName(entry)
	}
}

func (r *tribeResolver) resolveMany(ctx context.Context, ids []string) map[string]string {
	out := make(map[string]string)
	if r == nil || len(ids) == 0 {
		return out
	}
	unique := uniqueTribeIDs(ids)
	if len(unique) == 0 {
		return out
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, tribeResolveWorkers)
	for _, id := range unique {
		wg.Add(1)
		sem <- struct{}{}
		go func(tid string) {
			defer wg.Done()
			defer func() { <-sem }()
			if name := r.lookup(ctx, tid); name != nil {
				mu.Lock()
				out[tid] = *name
				mu.Unlock()
			}
		}(id)
	}
	wg.Wait()
	return out
}

func uniqueTribeIDs(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if !validTribeID.MatchString(id) {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func entryName(entry cachedTribe) *string {
	if !entry.found || entry.name == "" {
		return nil
	}
	name := entry.name
	return &name
}

func (r *tribeResolver) readMem(id string) (cachedTribe, bool) {
	r.mu.RLock()
	entry, ok := r.mem[id]
	r.mu.RUnlock()
	if !ok || !entry.expires.After(r.now()) {
		return cachedTribe{}, false
	}
	return entry, true
}

func (r *tribeResolver) writeMem(id string, entry cachedTribe) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.mem) >= tribeCacheMaxEntries {
		clear(r.mem)
	}
	r.mem[id] = entry
}

func (r *tribeResolver) readL2(ctx context.Context, id string) (cachedTribe, bool) {
	if r.backend == nil {
		return cachedTribe{}, false
	}
	readCtx, cancel := context.WithTimeout(ctx, killCacheTimeout)
	defer cancel()
	raw, err := r.backend.read(readCtx, "frontier:tribe:v1|"+id)
	var decoded cachedTribeJSON
	if err != nil || json.Unmarshal(raw, &decoded) != nil {
		return cachedTribe{}, false
	}
	ttl := tribeCacheNegativeTTL
	if decoded.Found && decoded.Name != "" {
		ttl = tribeCachePositiveTTL
	}
	entry := cachedTribe{found: decoded.Found, name: decoded.Name, expires: r.now().Add(ttl)}
	r.writeMem(id, entry)
	return entry, true
}

func (r *tribeResolver) writeL2(ctx context.Context, id string, entry cachedTribe, ttl time.Duration) {
	if r.backend == nil {
		return
	}
	payload, err := json.Marshal(cachedTribeJSON{Found: entry.found, Name: entry.name})
	if err != nil {
		return
	}
	writeCtx, cancel := context.WithTimeout(ctx, killCacheTimeout)
	defer cancel()
	_ = r.backend.write(writeCtx, "frontier:tribe:v1|"+id, payload, ttl)
}

func (r *tribeResolver) fetch(ctx context.Context, id string) cachedTribe {
	if entry, ok := r.readL2(ctx, id); ok {
		return entry
	}
	entry, ttl, ok := r.fetchHTTP(ctx, id)
	if !ok {
		return cachedTribe{}
	}
	entry.expires = r.now().Add(ttl)
	r.writeMem(id, entry)
	r.writeL2(ctx, id, entry, ttl)
	return entry
}

func (r *tribeResolver) fetchHTTP(ctx context.Context, id string) (cachedTribe, time.Duration, bool) {
	reqCtx, cancel := context.WithTimeout(ctx, tribeHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, r.baseURL+"/tribes/"+id, nil)
	if err != nil {
		return cachedTribe{}, 0, false
	}
	req.Header.Set("Accept", "application/json")
	res, err := r.client.Do(req)
	if err != nil {
		return cachedTribe{}, 0, false
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return cachedTribe{found: false}, tribeCacheNegativeTTL, true
	}
	if res.StatusCode != http.StatusOK {
		return cachedTribe{}, 0, false
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, tribeMaxBodyBytes+1))
	if err != nil || len(body) > tribeMaxBodyBytes {
		return cachedTribe{}, 0, false
	}
	name, ok := decodeTribeName(body)
	if !ok {
		return cachedTribe{}, 0, false
	}
	return cachedTribe{found: true, name: name}, tribeCachePositiveTTL, true
}

func decodeTribeName(body []byte) (string, bool) {
	var wrapped struct {
		Name string `json:"name"`
		Data *struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &wrapped) != nil {
		return "", false
	}
	raw := wrapped.Name
	if wrapped.Data != nil {
		raw = wrapped.Data.Name
	}
	name := strings.TrimSpace(raw)
	if name == "" || len(name) > tribeMaxNameLen {
		return "", false
	}
	return name, true
}
