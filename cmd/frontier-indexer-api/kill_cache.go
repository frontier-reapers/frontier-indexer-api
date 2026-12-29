package main

import (
	"context"
	"encoding/json"
	"net/url"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
)

const (
	killCacheTTL     = 15 * time.Minute
	killCacheTimeout = 100 * time.Millisecond
	killCacheMaxSize = 1 << 20
)

type killCacheBackend interface {
	read(context.Context, string) ([]byte, error)
	write(context.Context, string, []byte, time.Duration) error
}

type killCache struct {
	backend killCacheBackend
	loads   singleflight.Group
}

func newKillCacheClient(socket string) *redis.Client {
	return redis.NewClient(&redis.Options{
		Network: "unix", Addr: socket, Protocol: 2,
		DialTimeout: killCacheTimeout, ReadTimeout: killCacheTimeout, WriteTimeout: killCacheTimeout,
		ContextTimeoutEnabled: true, MaxRetries: -1, DialerRetries: 1,
		DisableIdentity: true, PoolSize: 8, MaxActiveConns: 8,
	})
}

type valkeyKillCache struct{ client *redis.Client }

func (c valkeyKillCache) read(ctx context.Context, key string) ([]byte, error) {
	return c.client.Get(ctx, key).Bytes()
}

func (c valkeyKillCache) write(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return c.client.Set(ctx, key, value, ttl).Err()
}

// Preserve exact explicit bounds. Omitted bounds share the snapshot taken on
// the first miss, including its actual from/to values in the response.
func systemKillsKey(tenant string, values url.Values, window timeWindow) string {
	from, to := "", ""
	if values.Get("from") != "" {
		from = window.from.Format(time.RFC3339Nano)
	}
	if values.Get("to") != "" {
		to = window.to.Format(time.RFC3339Nano)
	}
	return "frontier:system-kills:v1|" + tenant + "|" + from + "|" + to
}

func overviewCacheKey(tenant, window string) string {
	return "frontier:overview:v1|" + tenant + "|" + window
}

func validSystemKills(s systemKills) bool {
	return s.From.Before(s.To) && s.Items != nil
}

func (c *killCache) get(ctx context.Context, key string, load func(context.Context) (systemKills, error)) (systemKills, error) {
	return cachedGet(ctx, c, key, validSystemKills, load)
}

func cachedGet[T any](ctx context.Context, c *killCache, key string, valid func(T) bool, load func(context.Context) (T, error)) (T, error) {
	var zero T
	if c == nil {
		return load(ctx)
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	pending := c.loads.DoChan(key, func() (any, error) {
		// One tab disconnecting must not cancel the shared load. PostgreSQL
		// independently bounds the query; Valkey operations have short deadlines.
		return cachedFetch(context.WithoutCancel(ctx), c, key, valid, load)
	})
	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case result := <-pending:
		return result.Val.(T), result.Err
	}
}

func cachedFetch[T any](ctx context.Context, c *killCache, key string, valid func(T) bool, load func(context.Context) (T, error)) (T, error) {
	if cached, ok := readCachedEntry(ctx, c.backend, key, valid); ok {
		return cached, nil
	}
	fresh, err := load(ctx)
	if err != nil {
		return fresh, err
	}
	writeCachedEntry(ctx, c.backend, key, fresh)
	return fresh, nil
}

func readCachedEntry[T any](ctx context.Context, backend killCacheBackend, key string, valid func(T) bool) (T, bool) {
	var cached T
	readCtx, cancel := context.WithTimeout(ctx, killCacheTimeout)
	defer cancel()
	payload, err := backend.read(readCtx, key)
	if err != nil || len(payload) > killCacheMaxSize || json.Unmarshal(payload, &cached) != nil || !valid(cached) {
		return cached, false
	}
	return cached, true
}

func writeCachedEntry[T any](ctx context.Context, backend killCacheBackend, key string, value T) {
	payload, err := json.Marshal(value)
	if err != nil || len(payload) > killCacheMaxSize {
		return
	}
	writeCtx, cancel := context.WithTimeout(ctx, killCacheTimeout)
	defer cancel()
	_ = backend.write(writeCtx, key, payload, killCacheTTL)
}
