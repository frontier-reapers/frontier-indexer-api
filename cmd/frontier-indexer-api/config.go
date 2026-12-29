package main

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"
)

const (
	authJWT            = "jwt"
	authIntrospection  = "introspection"
	authNone           = "none"
	defaultWorldAPIURL = "https://world-api-stillness.live.pub.evefrontier.com/v2"
)

type config struct {
	addr, provider, audience, issuer, jwksURL string
	endpoint, clientID, clientSecret          string
	origins                                   []string
	databaseURL, killCacheSocket, worldAPIURL string
	tenants                                   map[string]struct{}
}

func loadConfig(getenv func(string) string) (config, error) {
	c := config{
		addr:         getenv("API_ADDR"),
		provider:     getenv("AUTH_PROVIDER"),
		audience:     getenv("API_AUDIENCE"),
		issuer:       getenv("JWT_ISSUER"),
		jwksURL:      getenv("JWT_JWKS_URL"),
		endpoint:     getenv("ARSENAL_INTROSPECTION_URL"),
		clientID:     getenv("ARSENAL_CLIENT_ID"),
		clientSecret: getenv("ARSENAL_CLIENT_SECRET"),
	}
	if c.addr == "" {
		c.addr = "127.0.0.1:8080"
	}
	if c.provider == "" {
		c.provider = authJWT
	}
	origins, err := parseOrigins(getenv("API_CORS_ORIGINS"))
	if err != nil {
		return config{}, err
	}
	c.origins = origins
	if err := c.validateAuth(); err != nil {
		return config{}, err
	}
	c.databaseURL = getenv("INDEXER_DATABASE_URL")
	c.tenants, err = indexerTenants(c.databaseURL, getenv("INDEXER_TENANTS"))
	if err != nil {
		return config{}, err
	}
	c.killCacheSocket = getenv("KILL_CACHE_SOCKET")
	if c.killCacheSocket != "" && (!strings.HasPrefix(c.killCacheSocket, "/") || c.databaseURL == "") {
		return config{}, errors.New("KILL_CACHE_SOCKET requires an absolute Unix socket path and an indexer database")
	}
	c.worldAPIURL, err = resolveWorldAPIURL(getenv("WORLD_API_BASE_URL"))
	if err != nil {
		return config{}, err
	}
	return c, nil
}

func resolveWorldAPIURL(raw string) (string, error) {
	url := strings.TrimRight(raw, "/")
	if url == "" {
		url = defaultWorldAPIURL
	}
	if !httpsURL(url) {
		return "", errors.New("WORLD_API_BASE_URL must be an absolute HTTPS URL without credentials, query, or fragment")
	}
	return url, nil
}

var tenantSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

func indexerTenants(dsn, setting string) (map[string]struct{}, error) {
	if dsn == "" && setting == "" {
		return nil, nil // Status and docs remain available without a database.
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Hostname() == "" || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Fragment != "" {
		return nil, errors.New("INDEXER_DATABASE_URL must be a PostgreSQL connection URL")
	}
	tenants := make(map[string]struct{})
	for _, part := range strings.Split(setting, ",") {
		name := strings.TrimSpace(part)
		if !tenantSlug.MatchString(name) {
			return nil, errors.New("INDEXER_TENANTS must list one or more lowercase tenant slugs")
		}
		tenants[name] = struct{}{}
	}
	return tenants, nil
}

func (c config) validateAuth() error {
	if c.provider == authNone {
		return nil
	}
	if !httpsURL(c.audience) {
		return errors.New("API_AUDIENCE must be an absolute HTTPS URL without credentials, query, or fragment")
	}
	switch c.provider {
	case authJWT:
		if !httpsURL(c.issuer) || !httpsURL(c.jwksURL) {
			return errors.New("JWT_ISSUER and JWT_JWKS_URL must be absolute HTTPS URLs without credentials, query, or fragment")
		}
	case authIntrospection:
		if !httpsURL(c.endpoint) {
			return errors.New("ARSENAL_INTROSPECTION_URL must be an absolute HTTPS URL without credentials, query, or fragment")
		}
		if c.clientID == "" || c.clientSecret == "" {
			return errors.New("ARSENAL_CLIENT_ID and ARSENAL_CLIENT_SECRET are required")
		}
	default:
		return errors.New("AUTH_PROVIDER must be jwt, introspection, or none")
	}
	return nil
}

func cleanURL(value string) (*url.URL, bool) {
	u, err := url.Parse(value)
	return u, err == nil && u.Hostname() != "" && u.User == nil &&
		u.RawQuery == "" && !u.ForceQuery && !strings.Contains(value, "#")
}

func httpsURL(value string) bool {
	u, ok := cleanURL(value)
	return ok && u.Scheme == "https"
}

func parseOrigins(value string) ([]string, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var origins []string
	for _, raw := range strings.Split(value, ",") {
		origin := strings.TrimSpace(raw)
		if !validOrigin(origin) {
			return nil, errors.New("API_CORS_ORIGINS must contain exact HTTPS origins (HTTP allowed on loopback only), without paths or wildcards")
		}
		origins = append(origins, origin)
	}
	return origins, nil
}

func validOrigin(value string) bool {
	u, ok := cleanURL(value)
	if !ok || u.Path != "" || strings.Contains(value, "*") {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	return u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())
}
