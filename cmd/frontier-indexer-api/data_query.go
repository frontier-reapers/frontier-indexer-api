package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"time"
)

var errQuery = errors.New("invalid query")

const (
	defaultLimit = 50
	maxLimit     = 100
	defaultRange = 7 * 24 * time.Hour
	maxRange     = 31 * 24 * time.Hour
)

type pageQuery struct {
	limit int
	after cursor
}

type cursor struct {
	Tenant string `json:"tenant"`
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	ItemID string `json:"itemId,omitempty"`
	At     int64  `json:"at,omitempty"` // Unix microseconds, matching PostgreSQL timestamptz precision.
}

func (c cursor) encode() string {
	data, _ := json.Marshal(c) // Only primitive fields, which cannot fail to marshal.
	return base64.RawURLEncoding.EncodeToString(data)
}

func parsePage(raw, tenant, kind string) (pageQuery, error) {
	values, err := readQuery(raw, "limit", "cursor")
	if err != nil {
		return pageQuery{}, err
	}
	q := pageQuery{limit: defaultLimit}
	if rawLimit := values.Get("limit"); rawLimit != "" {
		q.limit, err = strconv.Atoi(rawLimit)
		if err != nil || q.limit < 1 || q.limit > maxLimit {
			return pageQuery{}, errQuery
		}
	}
	if value := values.Get("cursor"); value != "" {
		q.after, err = decodeCursor(value, tenant, kind)
		if err != nil {
			return pageQuery{}, err
		}
	}
	return q, nil
}

func decodeCursor(value, tenant, kind string) (cursor, error) {
	var c cursor
	if len(value) > 512 {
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
