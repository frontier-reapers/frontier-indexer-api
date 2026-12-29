package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	typeCachePositiveTTL = 6 * time.Hour
	typeCacheNegativeTTL = 15 * time.Minute
	typeCacheMaxEntries  = 4096
	typeHTTPTimeout      = 3 * time.Second
	typeMaxBodyBytes     = 64 << 10
	typeMaxTextLen       = 160
	typeResolveWorkers   = 6
)

type typeInfo struct {
	Name         string `json:"name"`
	GroupName    string `json:"groupName,omitempty"`
	CategoryName string `json:"categoryName,omitempty"`
}

type cachedType struct {
	found   bool
	info    typeInfo
	expires time.Time
}

type cachedTypeJSON struct {
	Found bool     `json:"found"`
	Info  typeInfo `json:"info"`
}

type typeResolver struct {
	baseURL string
	client  *http.Client
	backend killCacheBackend
	now     func() time.Time
	mu      sync.RWMutex
	mem     map[int64]cachedType
	loads   singleflight.Group
}

func newTypeResolver(baseURL string, backend killCacheBackend, client *http.Client) *typeResolver {
	if client == nil {
		client = &http.Client{
			Timeout: typeHTTPTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	return &typeResolver{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  client,
		backend: backend,
		now:     time.Now,
		mem:     make(map[int64]cachedType),
	}
}

func (r *typeResolver) lookup(ctx context.Context, id int64) (typeInfo, bool) {
	if r == nil || id <= 0 {
		return typeInfo{}, false
	}
	if entry, ok := r.readMem(id); ok {
		return entry.info, entry.found && entry.info.Name != ""
	}
	if ctx.Err() != nil {
		return typeInfo{}, false
	}
	key := strconv.FormatInt(id, 10)
	pending := r.loads.DoChan(key, func() (any, error) {
		return r.fetch(context.WithoutCancel(ctx), id), nil
	})
	select {
	case <-ctx.Done():
		return typeInfo{}, false
	case res := <-pending:
		entry := res.Val.(cachedType)
		return entry.info, entry.found && entry.info.Name != ""
	}
}

func (r *typeResolver) resolveMany(ctx context.Context, ids []int64) map[int64]typeInfo {
	out := make(map[int64]typeInfo)
	if r == nil || len(ids) == 0 {
		return out
	}
	unique := uniqueTypeIDs(ids)
	if len(unique) == 0 {
		return out
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, typeResolveWorkers)
	for _, id := range unique {
		wg.Add(1)
		sem <- struct{}{}
		go func(tid int64) {
			defer wg.Done()
			defer func() { <-sem }()
			if info, ok := r.lookup(ctx, tid); ok {
				mu.Lock()
				out[tid] = info
				mu.Unlock()
			}
		}(id)
	}
	wg.Wait()
	return out
}

func uniqueTypeIDs(ids []int64) []int64 {
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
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

func (r *typeResolver) readMem(id int64) (cachedType, bool) {
	r.mu.RLock()
	entry, ok := r.mem[id]
	r.mu.RUnlock()
	if !ok || !entry.expires.After(r.now()) {
		return cachedType{}, false
	}
	return entry, true
}

func (r *typeResolver) writeMem(id int64, entry cachedType) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.mem) >= typeCacheMaxEntries {
		clear(r.mem)
	}
	r.mem[id] = entry
}

func (r *typeResolver) readL2(ctx context.Context, id int64) (cachedType, bool) {
	if r.backend == nil {
		return cachedType{}, false
	}
	readCtx, cancel := context.WithTimeout(ctx, killCacheTimeout)
	defer cancel()
	raw, err := r.backend.read(readCtx, "frontier:type:v1|"+strconv.FormatInt(id, 10))
	var decoded cachedTypeJSON
	if err != nil || json.Unmarshal(raw, &decoded) != nil {
		return cachedType{}, false
	}
	ttl := typeCacheNegativeTTL
	if decoded.Found && decoded.Info.Name != "" {
		ttl = typeCachePositiveTTL
	}
	entry := cachedType{found: decoded.Found, info: decoded.Info, expires: r.now().Add(ttl)}
	r.writeMem(id, entry)
	return entry, true
}

func (r *typeResolver) writeL2(ctx context.Context, id int64, entry cachedType, ttl time.Duration) {
	if r.backend == nil {
		return
	}
	payload, err := json.Marshal(cachedTypeJSON{Found: entry.found, Info: entry.info})
	if err != nil {
		return
	}
	writeCtx, cancel := context.WithTimeout(ctx, killCacheTimeout)
	defer cancel()
	_ = r.backend.write(writeCtx, "frontier:type:v1|"+strconv.FormatInt(id, 10), payload, ttl)
}

func (r *typeResolver) fetch(ctx context.Context, id int64) cachedType {
	if entry, ok := r.readL2(ctx, id); ok {
		return entry
	}
	entry, ttl, ok := r.fetchHTTP(ctx, id)
	if !ok {
		return cachedType{}
	}
	entry.expires = r.now().Add(ttl)
	r.writeMem(id, entry)
	r.writeL2(ctx, id, entry, ttl)
	return entry
}

func (r *typeResolver) fetchHTTP(ctx context.Context, id int64) (cachedType, time.Duration, bool) {
	reqCtx, cancel := context.WithTimeout(ctx, typeHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, r.baseURL+"/types/"+strconv.FormatInt(id, 10), nil)
	if err != nil {
		return cachedType{}, 0, false
	}
	req.Header.Set("Accept", "application/json")
	res, err := r.client.Do(req)
	if err != nil {
		return cachedType{}, 0, false
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return cachedType{found: false}, typeCacheNegativeTTL, true
	}
	if res.StatusCode != http.StatusOK {
		return cachedType{}, 0, false
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, typeMaxBodyBytes+1))
	if err != nil || len(body) > typeMaxBodyBytes {
		return cachedType{}, 0, false
	}
	info, ok := decodeTypeInfo(body)
	if !ok {
		return cachedType{}, 0, false
	}
	return cachedType{found: true, info: info}, typeCachePositiveTTL, true
}

func decodeTypeInfo(body []byte) (typeInfo, bool) {
	var wrapped struct {
		Name         string `json:"name"`
		GroupName    string `json:"groupName"`
		CategoryName string `json:"categoryName"`
		Data         *struct {
			Name         string `json:"name"`
			GroupName    string `json:"groupName"`
			CategoryName string `json:"categoryName"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &wrapped) != nil {
		return typeInfo{}, false
	}
	name, group, category := wrapped.Name, wrapped.GroupName, wrapped.CategoryName
	if wrapped.Data != nil {
		name, group, category = wrapped.Data.Name, wrapped.Data.GroupName, wrapped.Data.CategoryName
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > typeMaxTextLen {
		return typeInfo{}, false
	}
	return typeInfo{
		Name:         name,
		GroupName:    truncateTypeText(group),
		CategoryName: truncateTypeText(category),
	}, true
}

func truncateTypeText(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > typeMaxTextLen {
		return trimmed[:typeMaxTextLen]
	}
	return trimmed
}
