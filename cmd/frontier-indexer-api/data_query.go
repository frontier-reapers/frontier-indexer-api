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
	limit   int
	after   cursor
	filter  string
	tribeID string
	sortBy  string
	sortDir string
}

type cursor struct {
	Tenant  string `json:"tenant"`
	Kind    string `json:"kind"`
	Filter  string `json:"filter,omitempty"`
	TribeID string `json:"tribeId,omitempty"`
	Sort    string `json:"sort,omitempty"`
	Dir     string `json:"dir,omitempty"`
	Key     string `json:"key,omitempty"`
	Null    bool   `json:"null,omitempty"`
	ID      string `json:"id"`
	ItemID  string `json:"itemId,omitempty"`
	At      int64  `json:"at,omitempty"` // Unix microseconds, matching PostgreSQL timestamptz precision.
}

func (c cursor) encode() string {
	data, _ := json.Marshal(c) // Only primitive fields, which cannot fail to marshal.
	return base64.RawURLEncoding.EncodeToString(data)
}

func parsePage(raw, tenant, kind string) (pageQuery, error) {
	if kind == "characters" {
		return parseCharacterPage(raw, tenant)
	}
	return parseKillPage(raw, tenant)
}

func parseKillPage(raw, tenant string) (pageQuery, error) {
	values, err := readQuery(raw, "limit", "cursor", "solarSystemId", "sort", "dir")
	if err != nil {
		return pageQuery{}, err
	}
	limit, err := parsePageLimit(values.Get("limit"))
	if err != nil {
		return pageQuery{}, err
	}
	q, err := parseKillFilters(values, limit)
	if err != nil {
		return pageQuery{}, err
	}
	if value := values.Get("cursor"); value != "" {
		q.after, err = decodeCursor(value, tenant, "kills")
		if err != nil || !cursorMatchesKillQuery(q.after, q) {
			return pageQuery{}, errQuery
		}
	}
	return q, nil
}

func parseKillFilters(values url.Values, limit int) (pageQuery, error) {
	q := pageQuery{
		limit:   limit,
		filter:  strings.TrimSpace(values.Get("solarSystemId")),
		sortBy:  defaultIfEmpty(values.Get("sort"), "occurredAt"),
		sortDir: defaultIfEmpty(values.Get("dir"), "desc"),
	}
	if values.Has("solarSystemId") && !validFilter("solarSystemId", q.filter) {
		return pageQuery{}, errQuery
	}
	if !validKillSortField(q.sortBy) || !validDirection(q.sortDir) {
		return pageQuery{}, errQuery
	}
	return q, nil
}

func parseCharacterPage(raw, tenant string) (pageQuery, error) {
	values, err := readQuery(raw, "limit", "cursor", "q", "tribeId", "sort", "dir")
	if err != nil {
		return pageQuery{}, err
	}
	limit, err := parsePageLimit(values.Get("limit"))
	if err != nil {
		return pageQuery{}, err
	}
	q, err := parseCharacterFilters(values, limit)
	if err != nil {
		return pageQuery{}, err
	}
	if value := values.Get("cursor"); value != "" {
		q.after, err = decodeCursor(value, tenant, "characters")
		if err != nil || !cursorMatchesCharacterQuery(q.after, q) {
			return pageQuery{}, errQuery
		}
	}
	return q, nil
}

func parseCharacterFilters(values url.Values, limit int) (pageQuery, error) {
	q := pageQuery{
		limit:   limit,
		filter:  strings.TrimSpace(values.Get("q")),
		tribeID: strings.TrimSpace(values.Get("tribeId")),
		sortBy:  defaultIfEmpty(values.Get("sort"), "id"),
		sortDir: defaultIfEmpty(values.Get("dir"), "asc"),
	}
	if (values.Has("q") && !validFilter("q", q.filter)) || (values.Has("tribeId") && !validFilter("tribeId", q.tribeID)) {
		return pageQuery{}, errQuery
	}
	if !validSortField(q.sortBy) || !validDirection(q.sortDir) {
		return pageQuery{}, errQuery
	}
	return q, nil
}

func defaultIfEmpty(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func validDirection(value string) bool {
	return value == "asc" || value == "desc"
}

func validSortField(value string) bool {
	return value == "id" || value == "name" || value == "tribeId"
}

func validKillSortField(value string) bool {
	switch value {
	case "occurredAt", "solarSystemId", "killerId", "victimId", "lossType", "killId":
		return true
	default:
		return false
	}
}

func cursorMatchesCharacterQuery(c cursor, q pageQuery) bool {
	return c.Filter == q.filter && c.TribeID == q.tribeID &&
		defaultIfEmpty(c.Sort, "id") == q.sortBy && defaultIfEmpty(c.Dir, "asc") == q.sortDir
}

func cursorMatchesKillQuery(c cursor, q pageQuery) bool {
	return c.Filter == q.filter &&
		defaultIfEmpty(c.Sort, "occurredAt") == q.sortBy && defaultIfEmpty(c.Dir, "desc") == q.sortDir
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
	return c.validKillCursor()
}

func (c cursor) validKillCursor() bool {
	if c.ItemID != "" {
		return false
	}
	sortBy := defaultIfEmpty(c.Sort, "occurredAt")
	if sortBy == "occurredAt" {
		return c.At > 0 && c.At < time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro()
	}
	return validKillSortField(sortBy) && c.At == 0 && len(c.Key) <= 80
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
