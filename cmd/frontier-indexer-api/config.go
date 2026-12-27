package main

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

const (
	authJWT           = "jwt"
	authIntrospection = "introspection"
	authNone          = "none"
)

type config struct {
	addr, provider, audience, issuer, jwksURL string
	endpoint, clientID, clientSecret          string
	origins                                   []string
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
	return c, nil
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
