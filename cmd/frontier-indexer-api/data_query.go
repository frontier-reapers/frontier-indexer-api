package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var errQuery = errors.New("invalid query")

const (
	defaultLimit = 50
	maxLimit     = 100
	defaultRange = 7 * 24 * time.Hour
	maxRange     = 31 * 24 * time.Hour
)

type pageQuery struct {
	limit  int
	after  cursor
	filter string
}

type cursor struct {
	Tenant string `json:"tenant"`
	Kind   string `json:"kind"`
	Filter string `json:"filter,omitempty"`
	ID     string `json:"id"`
	ItemID string `json:"itemId,omitempty"`
	At     int64  `json:"at,omitempty"` // Unix microseconds, matching PostgreSQL timestamptz precision.
}

func (c cursor) encode() string {
	data, _ := json.Marshal(c) // Only primitive fields, which cannot fail to marshal.
	return base64.RawURLEncoding.EncodeToString(data)
}

func parsePage(raw, tenant, kind string) (pageQuery, error) {
	key := "solarSystemId"
	if kind == "characters" {
		key = "q"
	}
	values, err := readQuery(raw, "limit", "cursor", key)
	if err != nil {
		return pageQuery{}, err
	}
	limit, err := parsePageLimit(values.Get("limit"))
	if err != nil {
		return pageQuery{}, err
	}
	q := pageQuery{limit: limit, filter: strings.TrimSpace(values.Get(key))}
	if values.Has(key) && !validFilter(key, q.filter) {
		return pageQuery{}, errQuery
	}
	if value := values.Get("cursor"); value != "" {
		q.after, err = decodeCursor(value, tenant, kind)
		if err != nil || q.after.Filter != q.filter {
			return pageQuery{}, errQuery
		}
	}
	return q, nil
}

func parsePageLimit(raw string) (int, error) {
	if raw == "" {
		return defaultLimit, nil
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 || limit > maxLimit {
		return 0, errQuery
	}
	return limit, nil
}

func validFilter(key, value string) bool {
	if value == "" || len(value) > 80 || !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl) {
		return false
	}
	return key == "q" || (len(value) <= 20 && !strings.ContainsFunc(value, func(r rune) bool { return r < '0' || r > '9' }))
}

func decodeCursor(value, tenant, kind string) (cursor, error) {
	var c cursor
	if len(value) > 1024 {
		return c, errQuery
	}
	data, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil || json.Unmarshal(data, &c) != nil || !c.validFor(tenant, kind) {
		return cursor{}, errQuery
	}
	return c, nil
}

func (c cursor) validFor(tenant, kind string) bool {
	if c.Tenant != tenant || c.Kind != kind || c.ID == "" || len(c.ID) > 66 {
		return false
	}
	if kind == "characters" {
		return c.ItemID != "" && len(c.ItemID) <= 20 && c.At == 0
	}
	return c.ItemID == "" && c.At > 0 && c.At < time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro()
}

type timeWindow struct{ from, to time.Time }

func parseWindow(values url.Values, now time.Time) (timeWindow, error) {
	to, err := timeOrDefault(values.Get("to"), now)
	if err != nil {
		return timeWindow{}, err
	}
	from, err := timeOrDefault(values.Get("from"), to.Add(-defaultRange))
	if err != nil || !from.Before(to) || to.Sub(from) > maxRange {
		return timeWindow{}, errQuery
	}
	return timeWindow{from.UTC(), to.UTC()}, nil
}

func timeOrDefault(value string, fallback time.Time) (time.Time, error) {
	if value == "" {
		return fallback.Truncate(time.Microsecond), nil
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || t.Nanosecond()%1000 != 0 || t.UTC().Year() < 1 || t.UTC().Year() > 9999 {
		return time.Time{}, errQuery
	}
	return t, nil
}
