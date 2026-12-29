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
	maxPage      = 10000
	defaultRange = 7 * 24 * time.Hour
	maxRange     = 31 * 24 * time.Hour
)

type pageQuery struct {
	limit         int
	page          int
	after         cursor
	filter        string
	tribeID       string
	killerID      string
	victimID      string
	killerTribeID string
	victimTribeID string
	killer        string
	victim        string
	lossType      string
	from          *time.Time
	to            *time.Time
	ownerID       string
	owner         string
	memberID      string
	characterID   string
	online        *bool
	sortBy        string
	sortDir       string
}

type cursor struct {
	Tenant        string `json:"tenant"`
	Kind          string `json:"kind"`
	Filter        string `json:"filter,omitempty"`
	TribeID       string `json:"tribeId,omitempty"`
	KillerID      string `json:"killerId,omitempty"`
	VictimID      string `json:"victimId,omitempty"`
	KillerTribeID string `json:"killerTribeId,omitempty"`
	VictimTribeID string `json:"victimTribeId,omitempty"`
	Killer        string `json:"killer,omitempty"`
	Victim        string `json:"victim,omitempty"`
	LossType      string `json:"lossType,omitempty"`
	From          int64  `json:"from,omitempty"`
	To            int64  `json:"to,omitempty"`
	OwnerID       string `json:"ownerId,omitempty"`
	Owner         string `json:"owner,omitempty"`
	MemberID      string `json:"memberId,omitempty"`
	CharacterID   string `json:"characterId,omitempty"`
	Online        *bool  `json:"online,omitempty"`
	Sort          string `json:"sort,omitempty"`
	Dir           string `json:"dir,omitempty"`
	Key           string `json:"key,omitempty"`
	Null          bool   `json:"null,omitempty"`
	ID            string `json:"id"`
	ItemID        string `json:"itemId,omitempty"`
	At            int64  `json:"at,omitempty"` // Unix microseconds, matching PostgreSQL timestamptz precision.
}

func (c cursor) encode() string {
	data, _ := json.Marshal(c) // Only primitive fields, which cannot fail to marshal.
	return base64.RawURLEncoding.EncodeToString(data)
}

func parsePage(raw, tenant, kind string) (pageQuery, error) {
	switch kind {
	case "characters":
		return parseCharacterPage(raw, tenant)
	case "assemblies":
		return parseAssemblyPage(raw, tenant)
	case "manifests":
		return parseManifestPage(raw, tenant)
	case "tribes":
		return parseTribePage(raw, tenant)
	default:
		return parseKillPage(raw, tenant)
	}
}

func parsePaging(values url.Values) (int, int, error) {
	if values.Has("page") && values.Has("cursor") {
		return 0, 0, errQuery
	}
	limit, err := parsePageLimit(values.Get("limit"))
	if err != nil {
		return 0, 0, err
	}
	page, err := parsePageNumber(values.Get("page"))
	if err != nil {
		return 0, 0, err
	}
	return limit, page, nil
}

func applyCursor(values url.Values, tenant, kind string, q pageQuery, match func(cursor, pageQuery) bool) (pageQuery, error) {
	value := values.Get("cursor")
	if value == "" {
		return q, nil
	}
	after, err := decodeCursor(value, tenant, kind)
	if err != nil || !match(after, q) {
		return pageQuery{}, errQuery
	}
	q.after = after
	return q, nil
}

func parseKillPage(raw, tenant string) (pageQuery, error) {
	values, err := readQuery(raw, "limit", "page", "cursor", "solarSystemId", "killerId", "victimId", "killerTribeId", "victimTribeId", "killer", "victim", "lossType", "from", "to", "sort", "dir")
	if err != nil {
		return pageQuery{}, err
	}
	limit, pageNum, err := parsePaging(values)
	if err != nil {
		return pageQuery{}, err
	}
	q, err := parseKillFilters(values, limit, pageNum)
	if err != nil {
		return pageQuery{}, err
	}
	return applyCursor(values, tenant, "kills", q, cursorMatchesKillQuery)
}

func parseKillFilters(values url.Values, limit, pageNum int) (pageQuery, error) {
	q := pageQuery{
		limit:   limit,
		page:    pageNum,
		sortBy:  defaultIfEmpty(values.Get("sort"), "occurredAt"),
		sortDir: defaultIfEmpty(values.Get("dir"), "desc"),
	}
	if !validKillSortField(q.sortBy) || !validDirection(q.sortDir) {
		return pageQuery{}, errQuery
	}
	return parseKillFilterValues(values, q)
}

func parseKillFilterValues(values url.Values, q pageQuery) (pageQuery, error) {
	var err error
	if q.filter, err = parseOptionalID(values, "solarSystemId"); err != nil {
		return pageQuery{}, err
	}
	if q.killerID, err = parseOptionalID(values, "killerId"); err != nil {
		return pageQuery{}, err
	}
	if q.victimID, err = parseOptionalID(values, "victimId"); err != nil {
		return pageQuery{}, err
	}
	if q.killerTribeID, err = parseOptionalID(values, "killerTribeId"); err != nil {
		return pageQuery{}, err
	}
	if q.victimTribeID, err = parseOptionalID(values, "victimTribeId"); err != nil {
		return pageQuery{}, err
	}
	if q.killer, err = parseOptionalText(values, "killer"); err != nil {
		return pageQuery{}, err
	}
	if q.victim, err = parseOptionalText(values, "victim"); err != nil {
		return pageQuery{}, err
	}
	if q.lossType, err = parseOptionalLossType(values); err != nil {
		return pageQuery{}, err
	}
	return parseKillTimeBounds(values, q)
}

func parseOptionalLossType(values url.Values) (string, error) {
	if !values.Has("lossType") {
		return "", nil
	}
	value := strings.ToUpper(strings.TrimSpace(values.Get("lossType")))
	if value != "SHIP" && value != "STRUCTURE" {
		return "", errQuery
	}
	return value, nil
}

func parseKillTimeBounds(values url.Values, q pageQuery) (pageQuery, error) {
	var err error
	if q.from, err = parseOptionalTime(values, "from"); err != nil {
		return pageQuery{}, err
	}
	if q.to, err = parseOptionalTime(values, "to"); err != nil {
		return pageQuery{}, err
	}
	if q.from != nil && q.to != nil && q.from.After(*q.to) {
		return pageQuery{}, errQuery
	}
	return q, nil
}

func parseCharacterPage(raw, tenant string) (pageQuery, error) {
	values, err := readQuery(raw, "limit", "page", "cursor", "q", "tribeId", "sort", "dir")
	if err != nil {
		return pageQuery{}, err
	}
	limit, pageNum, err := parsePaging(values)
	if err != nil {
		return pageQuery{}, err
	}
	q, err := parseCharacterFilters(values, limit, pageNum)
	if err != nil {
		return pageQuery{}, err
	}
	return applyCursor(values, tenant, "characters", q, cursorMatchesCharacterQuery)
}

func parseCharacterFilters(values url.Values, limit, pageNum int) (pageQuery, error) {
	q := pageQuery{
		limit:   limit,
		page:    pageNum,
		sortBy:  defaultIfEmpty(values.Get("sort"), "id"),
		sortDir: defaultIfEmpty(values.Get("dir"), "asc"),
	}
	var err error
	if q.filter, err = parseOptionalText(values, "q"); err != nil {
		return pageQuery{}, err
	}
	if q.tribeID, err = parseOptionalID(values, "tribeId"); err != nil {
		return pageQuery{}, err
	}
	if !validSortField(q.sortBy) || !validDirection(q.sortDir) {
		return pageQuery{}, errQuery
	}
	return q, nil
}

func parseAssemblyPage(raw, tenant string) (pageQuery, error) {
	values, err := readQuery(raw, "limit", "page", "cursor", "q", "ownerId", "owner", "tribeId", "online", "sort", "dir")
	if err != nil {
		return pageQuery{}, err
	}
	limit, pageNum, err := parsePaging(values)
	if err != nil {
		return pageQuery{}, err
	}
	q, err := parseAssemblyFilters(values, limit, pageNum)
	if err != nil {
		return pageQuery{}, err
	}
	return applyCursor(values, tenant, "assemblies", q, cursorMatchesAssemblyQuery)
}

func parseAssemblyFilters(values url.Values, limit, pageNum int) (pageQuery, error) {
	q := pageQuery{
		limit:   limit,
		page:    pageNum,
		sortBy:  defaultIfEmpty(values.Get("sort"), "id"),
		sortDir: defaultIfEmpty(values.Get("dir"), "asc"),
	}
	if !validAssemblySortField(q.sortBy) || !validDirection(q.sortDir) {
		return pageQuery{}, errQuery
	}
	return parseAssemblyFilterValues(values, q)
}

func parseAssemblyFilterValues(values url.Values, q pageQuery) (pageQuery, error) {
	var err error
	if q.filter, err = parseOptionalText(values, "q"); err != nil {
		return pageQuery{}, err
	}
	if q.ownerID, err = parseOptionalID(values, "ownerId"); err != nil {
		return pageQuery{}, err
	}
	if q.owner, err = parseOptionalText(values, "owner"); err != nil {
		return pageQuery{}, err
	}
	if q.tribeID, err = parseOptionalID(values, "tribeId"); err != nil {
		return pageQuery{}, err
	}
	if q.online, err = parseOptionalBool(values, "online"); err != nil {
		return pageQuery{}, err
	}
	return q, nil
}

func parseManifestPage(raw, tenant string) (pageQuery, error) {
	values, err := readQuery(raw, "limit", "page", "cursor", "q", "ownerId", "owner", "tribeId", "memberId", "characterId", "sort", "dir")
	if err != nil {
		return pageQuery{}, err
	}
	limit, pageNum, err := parsePaging(values)
	if err != nil {
		return pageQuery{}, err
	}
	q, err := parseManifestFilters(values, limit, pageNum)
	if err != nil {
		return pageQuery{}, err
	}
	return applyCursor(values, tenant, "manifests", q, cursorMatchesManifestQuery)
}

func parseManifestFilters(values url.Values, limit, pageNum int) (pageQuery, error) {
	q := pageQuery{
		limit:   limit,
		page:    pageNum,
		sortBy:  defaultIfEmpty(values.Get("sort"), "id"),
		sortDir: defaultIfEmpty(values.Get("dir"), "asc"),
	}
	if !validManifestSortField(q.sortBy) || !validDirection(q.sortDir) {
		return pageQuery{}, errQuery
	}
	return parseManifestFilterValues(values, q)
}

func parseManifestFilterValues(values url.Values, q pageQuery) (pageQuery, error) {
	var err error
	if q.filter, err = parseOptionalText(values, "q"); err != nil {
		return pageQuery{}, err
	}
	if q.ownerID, err = parseOptionalID(values, "ownerId"); err != nil {
		return pageQuery{}, err
	}
	if q.owner, err = parseOptionalText(values, "owner"); err != nil {
		return pageQuery{}, err
	}
	if q.tribeID, err = parseOptionalID(values, "tribeId"); err != nil {
		return pageQuery{}, err
	}
	if q.memberID, err = parseOptionalID(values, "memberId"); err != nil {
		return pageQuery{}, err
	}
	if q.characterID, err = parseOptionalID(values, "characterId"); err != nil {
		return pageQuery{}, err
	}
	return q, nil
}

func parseTribePage(raw, tenant string) (pageQuery, error) {
	values, err := readQuery(raw, "limit", "page", "cursor", "tribeId", "sort", "dir")
	if err != nil {
		return pageQuery{}, err
	}
	limit, pageNum, err := parsePaging(values)
	if err != nil {
		return pageQuery{}, err
	}
	q := pageQuery{
		limit:   limit,
		page:    pageNum,
		sortBy:  defaultIfEmpty(values.Get("sort"), "memberCount"),
		sortDir: defaultIfEmpty(values.Get("dir"), "desc"),
	}
	if !validTribeSortField(q.sortBy) || !validDirection(q.sortDir) {
		return pageQuery{}, errQuery
	}
	if q.tribeID, err = parseOptionalID(values, "tribeId"); err != nil {
		return pageQuery{}, err
	}
	return applyCursor(values, tenant, "tribes", q, cursorMatchesTribeQuery)
}

func parseOptionalID(values url.Values, key string) (string, error) {
	if !values.Has(key) {
		return "", nil
	}
	value := strings.TrimSpace(values.Get(key))
	if !validFilter(key, value) {
		return "", errQuery
	}
	return value, nil
}

func parseOptionalText(values url.Values, key string) (string, error) {
	if !values.Has(key) {
		return "", nil
	}
	value := strings.TrimSpace(values.Get(key))
	if !validTextFilter(value) {
		return "", errQuery
	}
	return value, nil
}

func parseOptionalTime(values url.Values, key string) (*time.Time, error) {
	if !values.Has(key) {
		return nil, nil
	}
	t, err := timeOrDefault(values.Get(key), time.Time{})
	if err != nil {
		return nil, err
	}
	utc := t.UTC()
	return &utc, nil
}

func parseOptionalBool(values url.Values, key string) (*bool, error) {
	if !values.Has(key) {
		return nil, nil
	}
	switch values.Get(key) {
	case "true":
		v := true
		return &v, nil
	case "false":
		v := false
		return &v, nil
	default:
		return nil, errQuery
	}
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
	switch value {
	case "id", "name", "tribeId", "suiAddress", "assemblyCount", "onlineMaxOutputMw", "killCount", "lossCount", "manifestCount", "eveBalance":
		return true
	default:
		return false
	}
}

func validKillSortField(value string) bool {
	switch value {
	case "occurredAt", "solarSystemId", "killerId", "victimId", "lossType", "killId":
		return true
	default:
		return false
	}
}

func validAssemblySortField(value string) bool {
	switch value {
	case "id", "name", "ownerId", "tribeId", "online", "lastSettledAt":
		return true
	default:
		return false
	}
}

func validManifestSortField(value string) bool {
	switch value {
	case "id", "name", "ownerId", "tribeId", "memberCount", "assemblyCount", "rosterVersion", "createdAt":
		return true
	default:
		return false
	}
}

func validTribeSortField(value string) bool {
	switch value {
	case "id", "memberCount", "assemblyCount", "onlineMaxOutputMw", "activeCombatantCount", "killCount", "lossCount", "manifestCount", "eveBalance":
		return true
	default:
		return false
	}
}

func timeMicroOrZero(t *time.Time) int64 {
	if t == nil {
		return 0
	}
	return t.UnixMicro()
}

func boolPtrEqual(a, b *bool) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func cursorMatchesCharacterQuery(c cursor, q pageQuery) bool {
	return c.Filter == q.filter && c.TribeID == q.tribeID &&
		defaultIfEmpty(c.Sort, "id") == q.sortBy && defaultIfEmpty(c.Dir, "asc") == q.sortDir
}

func cursorMatchesKillParticipants(c cursor, q pageQuery) bool {
	return c.KillerID == q.killerID && c.VictimID == q.victimID &&
		c.KillerTribeID == q.killerTribeID && c.VictimTribeID == q.victimTribeID &&
		c.Killer == q.killer && c.Victim == q.victim && c.LossType == q.lossType
}

func cursorMatchesKillQuery(c cursor, q pageQuery) bool {
	return c.Filter == q.filter && cursorMatchesKillParticipants(c, q) &&
		c.From == timeMicroOrZero(q.from) && c.To == timeMicroOrZero(q.to) &&
		defaultIfEmpty(c.Sort, "occurredAt") == q.sortBy && defaultIfEmpty(c.Dir, "desc") == q.sortDir
}

func cursorMatchesAssemblyQuery(c cursor, q pageQuery) bool {
	return c.Filter == q.filter &&
		c.OwnerID == q.ownerID && c.Owner == q.owner &&
		c.TribeID == q.tribeID && boolPtrEqual(c.Online, q.online) &&
		defaultIfEmpty(c.Sort, "id") == q.sortBy && defaultIfEmpty(c.Dir, "asc") == q.sortDir
}

func cursorMatchesManifestQuery(c cursor, q pageQuery) bool {
	return c.Filter == q.filter &&
		c.OwnerID == q.ownerID && c.Owner == q.owner &&
		c.TribeID == q.tribeID && c.MemberID == q.memberID && c.CharacterID == q.characterID &&
		defaultIfEmpty(c.Sort, "id") == q.sortBy && defaultIfEmpty(c.Dir, "asc") == q.sortDir
}

func cursorMatchesTribeQuery(c cursor, q pageQuery) bool {
	return c.TribeID == q.tribeID &&
		defaultIfEmpty(c.Sort, "memberCount") == q.sortBy &&
		defaultIfEmpty(c.Dir, "desc") == q.sortDir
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

func parsePageNumber(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	pageNum, err := strconv.Atoi(raw)
	if err != nil || pageNum < 1 || pageNum > maxPage {
		return 0, errQuery
	}
	return pageNum, nil
}

func validTextFilter(value string) bool {
	return value != "" && len(value) <= 80 && utf8.ValidString(value) && !strings.ContainsFunc(value, unicode.IsControl)
}

func validFilter(key, value string) bool {
	if !validTextFilter(value) {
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
	switch kind {
	case "characters":
		return c.validCharacterCursor()
	case "assemblies":
		return c.validAssemblyCursor()
	case "manifests":
		return c.validManifestCursor()
	case "tribes":
		return c.validTribeCursor()
	default:
		return c.validKillCursor()
	}
}

func (c cursor) validCharacterCursor() bool {
	sortBy := defaultIfEmpty(c.Sort, "id")
	return c.ItemID != "" && len(c.ItemID) <= 20 && c.At == 0 && validSortField(sortBy) && len(c.Key) <= 80
}

func (c cursor) validAssemblyCursor() bool {
	sortBy := defaultIfEmpty(c.Sort, "id")
	if !validAssemblySortField(sortBy) || c.ItemID == "" || len(c.ItemID) > 20 || len(c.Key) > 80 {
		return false
	}
	if sortBy == "lastSettledAt" {
		return c.At == 0 || (c.At > 0 && c.At < maxTimestampMicro())
	}
	return c.At == 0
}

func (c cursor) validManifestCursor() bool {
	sortBy := defaultIfEmpty(c.Sort, "id")
	if !validManifestSortField(sortBy) || c.ItemID != "" || len(c.Key) > 80 {
		return false
	}
	if sortBy == "createdAt" {
		return c.At == 0 || (c.At > 0 && c.At < maxTimestampMicro())
	}
	return c.At == 0
}

func (c cursor) validTribeCursor() bool {
	sortBy := defaultIfEmpty(c.Sort, "memberCount")
	return c.ItemID == "" && c.At == 0 && validTribeSortField(sortBy) && len(c.Key) <= 80
}

func (c cursor) validKillCursor() bool {
	if c.ItemID != "" {
		return false
	}
	sortBy := defaultIfEmpty(c.Sort, "occurredAt")
	if sortBy == "occurredAt" {
		return c.At > 0 && c.At < maxTimestampMicro()
	}
	return validKillSortField(sortBy) && c.At == 0 && len(c.Key) <= 80
}

func maxTimestampMicro() int64 {
	return time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro()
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
