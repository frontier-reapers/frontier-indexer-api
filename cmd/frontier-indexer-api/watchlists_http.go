package main

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	watchlistMaxIDs        = 100
	watchlistMaxQueryBytes = 4096

	shieldStateUp       = "up"
	shieldStateDown     = "down"
	shieldStateStarved  = "starved"
	shieldStateUnfitted = "unfitted"
)

type watchlistKillRef struct {
	ID                    string    `json:"id"`
	KillID                string    `json:"killId"`
	OccurredAt            time.Time `json:"occurredAt"`
	SolarSystemID         string    `json:"solarSystemId"`
	LossType              string    `json:"lossType"`
	CounterpartyID        string    `json:"counterpartyId"`
	CounterpartyName      *string   `json:"counterpartyName"`
	CounterpartyTribeID   *string   `json:"counterpartyTribeId"`
	CounterpartyTribeName *string   `json:"counterpartyTribeName"`
}

type watchlistOnlineAssembly struct {
	ID             string     `json:"id"`
	ObjectID       string     `json:"objectId"`
	Name           *string    `json:"name"`
	IsShip         bool       `json:"isShip"`
	AnchorFitted   bool       `json:"anchorFitted"`
	Anchored       bool       `json:"anchored"`
	ShieldState    string     `json:"shieldState"`
	ShieldCount    int64      `json:"shieldCount"`
	ShieldsUpCount int64      `json:"shieldsUpCount"`
	PolicyOpen     *bool      `json:"policyOpen"`
	LowestFuelPct  *float64   `json:"lowestFuelPct"`
	LastSettledAt  *time.Time `json:"lastSettledAt"`
}

type watchlistCharacterSummary struct {
	ID                        string                    `json:"id"`
	ObjectID                  string                    `json:"objectId"`
	Status                    string                    `json:"status"`
	Name                      *string                   `json:"name"`
	TribeID                   string                    `json:"tribeId"`
	TribeName                 *string                   `json:"tribeName"`
	SuiAddress                string                    `json:"suiAddress"`
	WalletAltCount            int64                     `json:"walletAltCount"`
	KillCount7d               int64                     `json:"killCount7d"`
	LossCount7d               int64                     `json:"lossCount7d"`
	LastKill                  *watchlistKillRef         `json:"lastKill"`
	LastLoss                  *watchlistKillRef         `json:"lastLoss"`
	TopSystemID               *string                   `json:"topSystemId"`
	LastChainActivityAt       *time.Time                `json:"lastChainActivityAt"`
	LastChainActivityKind     *string                   `json:"lastChainActivityKind"`
	PeakUtcHours              []int                     `json:"peakUtcHours"`
	OnlineAssemblyCount       int64                     `json:"onlineAssemblyCount"`
	OnlineShipCount           int64                     `json:"onlineShipCount"`
	OnlineUnshieldedShipCount int64                     `json:"onlineUnshieldedShipCount"`
	AnchoredOnlineCount       int64                     `json:"anchoredOnlineCount"`
	LowFuelAssemblyCount      int64                     `json:"lowFuelAssemblyCount"`
	OnlineAssemblies          []watchlistOnlineAssembly `json:"onlineAssemblies"`
}

type watchlistSummaryResponse struct {
	Items []watchlistCharacterSummary `json:"items"`
}

func parseWatchlistIDs(rawQuery string) ([]string, error) {
	if len(rawQuery) > watchlistMaxQueryBytes {
		return nil, errQuery
	}
	values, err := readQuery(rawQuery, "ids")
	if err != nil {
		return nil, err
	}
	raw := values.Get("ids")
	if raw == "" {
		return nil, errQuery
	}
	parts := strings.Split(raw, ",")
	return dedupeValidWatchlistIDs(parts)
}

func dedupeValidWatchlistIDs(parts []string) ([]string, error) {
	seen := make(map[string]struct{}, len(parts))
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		id := strings.TrimSpace(part)
		if !validAssemblyID(id) {
			return nil, errQuery
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
		if len(out) > watchlistMaxIDs {
			return nil, errQuery
		}
	}
	if len(out) == 0 {
		return nil, errQuery
	}
	return out, nil
}

func deriveShieldState(shieldCount, shieldsUp, shieldsOff int64) string {
	if shieldCount <= 0 {
		return shieldStateUnfitted
	}
	if shieldsUp > 0 {
		return shieldStateUp
	}
	if shieldsOff > 0 {
		return shieldStateDown
	}
	return shieldStateStarved
}

func topPeakUTCHours(counts [24]int64) []int {
	type slot struct {
		hour  int
		count int64
	}
	slots := make([]slot, 0, 24)
	for h, c := range counts {
		if c > 0 {
			slots = append(slots, slot{hour: h, count: c})
		}
	}
	slices.SortFunc(slots, func(a, b slot) int {
		if a.count != b.count {
			if a.count > b.count {
				return -1
			}
			return 1
		}
		return a.hour - b.hour
	})
	limit := min(len(slots), 3)
	out := make([]int, limit)
	for i := range limit {
		out[i] = slots[i].hour
	}
	return out
}

func (a dataAPI) watchlistSummary(w http.ResponseWriter, r *http.Request, tenant string) {
	ids, err := parseWatchlistIDs(r.URL.RawQuery)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	res, err := a.store.watchlistSummary(r.Context(), tenant, ids)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable")
		return
	}
	if res == nil {
		res = &watchlistSummaryResponse{}
	}
	enrichWatchlistSummary(r.Context(), a.tribes, res)
	respondJSON(w, http.StatusOK, res)
}

func enrichWatchlistSummary(ctx context.Context, resolver *tribeResolver, res *watchlistSummaryResponse) {
	res.Items = nonNil(res.Items)
	for i := range res.Items {
		res.Items[i].PeakUtcHours = nonNil(res.Items[i].PeakUtcHours)
		res.Items[i].OnlineAssemblies = nonNil(res.Items[i].OnlineAssemblies)
	}
	if resolver == nil || len(res.Items) == 0 {
		return
	}
	names := resolver.resolveMany(ctx, collectWatchlistTribeIDs(res.Items))
	for i := range res.Items {
		item := &res.Items[i]
		applyTribeName(&item.TribeName, item.TribeID, names)
		applyKillRefTribeName(item.LastKill, names)
		applyKillRefTribeName(item.LastLoss, names)
	}
}

func applyKillRefTribeName(ref *watchlistKillRef, names map[string]string) {
	if ref == nil || ref.CounterpartyTribeID == nil {
		return
	}
	applyTribeName(&ref.CounterpartyTribeName, *ref.CounterpartyTribeID, names)
}

func collectWatchlistTribeIDs(items []watchlistCharacterSummary) []string {
	ids := make([]string, 0, len(items)*3)
	for _, item := range items {
		ids = append(ids, item.TribeID)
		if item.LastKill != nil && item.LastKill.CounterpartyTribeID != nil {
			ids = append(ids, *item.LastKill.CounterpartyTribeID)
		}
		if item.LastLoss != nil && item.LastLoss.CounterpartyTribeID != nil {
			ids = append(ids, *item.LastLoss.CounterpartyTribeID)
		}
	}
	return ids
}
