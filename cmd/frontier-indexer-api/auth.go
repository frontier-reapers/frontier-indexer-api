package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

var (
	errUnavailable = errors.New("token verification unavailable")
	errInvalid     = errors.New("invalid token")
	errScope       = errors.New("insufficient scope")
	bearerValue    = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)
)

const maxReplyBytes = 16 << 10

type introspector struct {
	client *http.Client
	config config
}

// Private contract with Arsenal: RFC 7662 plus required aud, exp and scope for active tokens.
type tokenClaims struct {
	Active *bool           `json:"active"`
	Aud    json.RawMessage `json:"aud"`
	Exp    int64           `json:"exp"`
	Scope  string          `json:"scope"`
}

func (v introspector) verify(ctx context.Context, token string) error {
	form := url.Values{"token": {token}, "token_type_hint": {"access_token"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.config.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return errUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(url.QueryEscape(v.config.clientID), url.QueryEscape(v.config.clientSecret))

	res, err := v.client.Do(req)
	if err != nil {
		return errUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errUnavailable
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxReplyBytes+1))
	if err != nil || len(body) > maxReplyBytes {
		return errUnavailable
	}
	var claims tokenClaims
	if err := json.Unmarshal(body, &claims); err != nil || claims.Active == nil {
		return errUnavailable
	}
	return claims.authorize(v.config.audience, time.Now())
}

func (c tokenClaims) authorize(audience string, now time.Time) error {
	if !*c.Active || c.Exp <= now.Unix() || !matchesAudience(c.Aud, audience) {
		return errInvalid
	}
	if !hasRequiredScope(c.Scope) {
		return errScope
	}
	return nil
}

func hasRequiredScope(scope string) bool {
	return slices.Contains(strings.Split(scope, " "), requiredScope)
}

func matchesAudience(raw json.RawMessage, want string) bool {
	var single string
	if json.Unmarshal(raw, &single) == nil {
		return single == want
	}
	var multiple []string
	return json.Unmarshal(raw, &multiple) == nil && slices.Contains(multiple, want)
}

func bearerToken(h http.Header) string {
	values := h.Values("Authorization")
	if len(values) != 1 || len(values[0]) > 8192 {
		return ""
	}
	scheme, rest, _ := strings.Cut(values[0], " ")
	token := strings.TrimLeft(rest, " ")
	if !strings.EqualFold(scheme, "Bearer") || !bearerValue.MatchString(token) {
		return ""
	}
	return token
}
