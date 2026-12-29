package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

const requiredScope = "indexer:read"

func newVerifier(ctx context.Context, c config) (tokenVerifier, error) {
	switch c.provider {
	case authJWT:
		return newJWTVerifier(ctx, c, newAuthClient())
	case authIntrospection:
		return introspector{client: newAuthClient(), config: c}, nil
	case authNone:
		return nil, nil
	default:
		return nil, errors.New("invalid authentication provider")
	}
}

func newAuthClient() *http.Client {
	return &http.Client{
		Timeout: 2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func newServer(c config, v tokenVerifier, store indexerStore, cache *killCache) *http.Server {
	return &http.Server{
		Addr:              c.addr,
		Handler:           routes(v, c, store, cache),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
		// Send OPTIONS * through authentication too, rather than the server's default handler.
		DisableGeneralOptionsHandler: true,
		// Don't send malformed requests or unsolicited handler diagnostics to logs.
		ErrorLog: log.New(io.Discard, "", 0),
	}
}

func main() {
	c, err := loadConfig(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	v, err := newVerifier(context.Background(), c)
	if err != nil {
		log.Fatal(err)
	}
	if c.provider == authNone {
		log.Print("WARNING: AUTH_PROVIDER=none; API access is unauthenticated")
	}
	if err := serve(c, v); err != nil {
		log.Fatal(err)
	}
}

func startupMessage(addr string, c config) string {
	db := "disabled"
	if c.databaseURL != "" {
		db = "enabled"
	}
	cache := "disabled"
	if c.killCacheSocket != "" {
		cache = "enabled"
	}
	tenants := "none"
	if len(c.tenants) > 0 {
		tenants = strings.Join(slices.Sorted(maps.Keys(c.tenants)), ",")
	}
	return fmt.Sprintf("frontier-indexer-api listening on %s (auth=%s, db=%s, tenants=%s, cache=%s)", addr, c.provider, db, tenants, cache)
}

func serveServer(ctx context.Context, srv *http.Server, c config, logf func(string, ...any)) error {
	ln, err := net.Listen("tcp", c.addr)
	if err != nil {
		return errors.New("API server stopped: check listener configuration and availability")
	}
	defer ln.Close()
	if logf != nil {
		logf("%s", startupMessage(ln.Addr().String(), c))
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = srv.Close()
		case <-done:
		}
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return errors.New("API server stopped: check listener configuration and availability")
	}
	return nil
}

func serve(c config, v tokenVerifier) error {
	var store indexerStore
	if c.databaseURL != "" {
		db, err := openPostgres(context.Background(), c.databaseURL)
		if err != nil {
			return err
		}
		defer db.pool.Close()
		store = db
	}
	var cache *killCache
	if c.killCacheSocket != "" {
		client := newKillCacheClient(c.killCacheSocket)
		defer client.Close()
		cache = &killCache{backend: valkeyKillCache{client: client}}
	}
	return serveServer(context.Background(), newServer(c, v, store, cache), c, log.Printf)
}
