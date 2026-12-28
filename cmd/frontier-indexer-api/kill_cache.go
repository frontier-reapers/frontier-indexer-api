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

func (c *killCache) get(ctx context.Context, key string, load func(context.Context) (systemKills, error)) (systemKills, error) {
	if c == nil {
		return load(ctx)
	}
	if err := ctx.Err(); err != nil {
		return systemKills{}, err
	}
	pending := c.loads.DoChan(key, func() (any, error) {
		// One tab disconnecting must not cancel the shared load. PostgreSQL
		// independently bounds the query; Valkey operations have short deadlines.
		return c.fetch(context.WithoutCancel(ctx), key, load)
	})
	select {
	case <-ctx.Done():
		return systemKills{}, ctx.Err()
	case result := <-pending:
		return result.Val.(systemKills), result.Err
	}
}

func (c *killCache) fetch(ctx context.Context, key string, load func(context.Context) (systemKills, error)) (systemKills, error) {
	readCtx, cancelRead := context.WithTimeout(ctx, killCacheTimeout)
	payload, err := c.backend.read(readCtx, key)
	cancelRead()
	var cached systemKills
	if err == nil && len(payload) <= killCacheMaxSize && json.Unmarshal(payload, &cached) == nil &&
		cached.From.Before(cached.To) && cached.Items != nil {
		return cached, nil
	}
	fresh, err := load(ctx)
	if err != nil {
		return fresh, err
	}
	if payload, err := json.Marshal(fresh); err == nil && len(payload) <= killCacheMaxSize {
		writeCtx, cancelWrite := context.WithTimeout(ctx, killCacheTimeout)
		defer cancelWrite()
		_ = c.backend.write(writeCtx, key, payload, killCacheTTL)
	}
	return fresh, nil
}
