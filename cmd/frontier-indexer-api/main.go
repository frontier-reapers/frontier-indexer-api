package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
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
	if err := newServer(c, v, store, cache).ListenAndServe(); err != nil {
		return errors.New("API server stopped: check listener configuration and availability")
	}
	return nil
}
