package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"github.com/rs/cors"
)

type tokenVerifier interface {
	verify(context.Context, string) error
}

func routes(v tokenVerifier, c config, store indexerStore, cache *killCache) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/indexer/v1/status", status)
	var (
		tribes *tribeResolver
		types  *typeResolver
	)
	if c.worldAPIURL != "" {
		var backend killCacheBackend
		if cache != nil {
			backend = cache.backend
		}
		tribes = newTribeResolver(c.worldAPIURL, backend, nil)
		types = newTypeResolver(c.worldAPIURL, backend, nil)
	}
	registerDataRoutes(mux, c.tenants, store, cache, tribes, types)
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found")
	})
	var h http.Handler = mux
	if c.provider != authNone {
		h = requireBearer(v, h)
	}
	if len(c.origins) != 0 {
		// A browser's preflight carries no bearer token. The actual request still goes through auth.
		h = cors.New(cors.Options{
			AllowOriginFunc: func(origin string) bool { return slices.Contains(c.origins, origin) },
			AllowedMethods:  []string{http.MethodGet, http.MethodHead},
			AllowedHeaders:  []string{"Authorization"},
		}).Handler(h)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if !servePublicReference(w, r) {
			h.ServeHTTP(w, r)
		}
	})
}

func requireBearer(v tokenVerifier, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r.Header)
		if token == "" {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if v == nil {
			writeError(w, http.StatusServiceUnavailable, "auth_unavailable")
			return
		}
		switch v.verify(r.Context(), token) {
		case nil:
			next.ServeHTTP(w, r)
		case errInvalid:
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			writeError(w, http.StatusUnauthorized, "invalid_token")
		case errScope:
			w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", scope="`+requiredScope+`"`)
			writeError(w, http.StatusForbidden, "insufficient_scope")
		default:
			writeError(w, http.StatusServiceUnavailable, "auth_unavailable")
		}
	})
}

func status(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	default:
		w.Header().Set("Allow", "GET, HEAD")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func writeError(w http.ResponseWriter, status int, code string) {
	respondJSON(w, status, map[string]string{"error": code})
}

func respondJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// A write failure means the client disconnected; there is no response left to send.
	_ = json.NewEncoder(w).Encode(value)
}
