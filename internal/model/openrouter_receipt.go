package model

import (
	"context"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/usage"
	"github.com/lazu-ai/lazu/pkg/billing"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

var generationClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var generationCooldown atomic.Int64

// The relay writer already has the final attempt and all counter inputs.
// Resolve only missing debits here, before opening the insert transaction.
// Bound fan-out and back off on failure; no polling or scans of historical logs.
func resolveOpenRouterReceipts(ctx context.Context, events []relayResultEvent, lookup func(context.Context, int, int, *usage.OpenRouterReceipt) bool) {
	var wg sync.WaitGroup
	var bounded context.Context
	var slots chan struct{}
next:
	for i := range events {
		event := &events[i]
		row := event.ConsumeLog
		if row == nil || row.OpenRouterKeyIndex == nil || row.Type != LogTypeConsume {
			continue
		}
		fact, ok := usage.ParseFact(row.UsageFact)
		if !ok || !fact.ProviderReceipt.NeedsLookup() {
			continue
		}
		if slots == nil {
			var cancel context.CancelFunc
			bounded, cancel = context.WithTimeout(ctx, 900*time.Millisecond)
			defer cancel()
			slots = make(chan struct{}, 4)
		}
		select {
		case slots <- struct{}{}:
		case <-bounded.Done():
			break next
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			if bounded.Err() != nil {
				return
			}
			if !lookup(bounded, row.ChannelID, *row.OpenRouterKeyIndex, fact.ProviderReceipt) {
				return
			}
			fact.ProviderReceipt.MatchProvider(row.OpenRouterCandidates)
			cost, ok := fact.ProviderReceipt.CostUSD()
			if !ok {
				return
			}
			micro := int64(math.Round(cost * float64(billing.MicroUSDPerUSD)))
			margin := row.AmountMicrousd.Int64() - micro
			gross := float64(margin) / float64(billing.MicroUSDPerUSD)
			fact.ProviderCostUSD = &cost
			fact.GrossMarginUSD = &gross
			fact.MissingCostDimensions = nil
			row.UsageFact = fact.JSONString()
			row.UpstreamCost = &micro
			row.GrossMargin = &margin
			row.recordDispatchReceipt(*row.OpenRouterKeyIndex, cost)
			row.OpenRouterKeyIndex = nil
			if out := event.RoutingOutcome; out != nil {
				out.UpstreamCostUSD = &cost
				out.GrossMarginUSD = &gross
			}
		}()
	}
	wg.Wait()
}

// The writer can replace the final estimate after the relay has left.
// Patch just that dispatch so legacy rows, earlier attempts and unknown
// fields (including integer IDs beyond float precision) retain their values.
func (row *relayConsumeLogEvent) recordDispatchReceipt(slot int, cost float64) {
	const path = "admin_info.dispatches"
	sends := gjson.Get(row.Other, path).Array()
	if len(sends) == 0 {
		return
	}
	last := sends[len(sends)-1]
	if last.Get("sequence").Int() != int64(len(sends)) ||
		last.Get("channel_id").Int() != int64(row.ChannelID) ||
		last.Get("key_index").Int() != int64(slot) {
		return
	}
	switch last.Get("cost_state").String() {
	case "unknown", "pending", "estimated":
	default:
		return
	}
	prefix := path + "." + strconv.Itoa(len(sends)-1)
	raw, err := sjson.Set(row.Other, prefix+".cost_usd", cost)
	if err != nil {
		return
	}
	if updated, err := sjson.Set(raw, prefix+".cost_state", "reported"); err == nil {
		row.Other = updated
	}
}

func lookupOpenRouterGeneration(ctx context.Context, channelID, index int, receipt *usage.OpenRouterReceipt) bool {
	if time.Now().Unix() < generationCooldown.Load() {
		return false
	}
	key := generationKey(ctx, channelID, index)
	if key == "" {
		return false
	}
	if fetchGeneration(ctx, generationClient, key, receipt) {
		return true
	}
	generationCooldown.Store(time.Now().Add(10 * time.Second).Unix())
	common.SysLog("OpenRouter generation lookup unavailable; retaining estimated procurement cost")
	return false
}

func generationKey(ctx context.Context, channelID, index int) string {
	if channelID <= 0 || index < 0 {
		return ""
	}
	var ch *Channel
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		ch = channelsIDM[channelID]
		enabled := ch != nil && ch.Status == common.ChannelStatusEnabled
		// Key rotation can acquire the polling lock before the cache lock.
		// Release the cache lock before calling EnabledKeyAt.
		channelSyncLock.RUnlock()
		if !enabled {
			return ""
		}
	} else {
		// Standalone jobs without a routing cache reuse the bounded primary-key read.
		var err error
		ch, err = getChannelByID(CoreDB().WithContext(ctx), channelID, true)
		if err != nil || ch == nil || ch.Status != common.ChannelStatusEnabled {
			return ""
		}
	}
	base, err := url.Parse(ch.GetBaseURL())
	if err != nil || !usage.OpenRouterOrigin(base) {
		return ""
	}
	// A channel configured for proxy-only egress must never make a direct call.
	if ch.Setting != nil && gjson.Get(*ch.Setting, "proxy").String() != "" {
		return ""
	}
	key, ok := ch.EnabledKeyAt(index)
	if !ok {
		return ""
	}
	return key
}

// https://openrouter.ai/docs/api/api-reference/generations/get-generation
func fetchGeneration(ctx context.Context, client *http.Client, key string, r *usage.OpenRouterReceipt) bool {
	if !r.NeedsLookup() {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://openrouter.ai/api/v1/generation?id="+url.QueryEscape(r.GenerationID), nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil || !gjson.ValidBytes(body) {
		return false
	}
	d := gjson.GetBytes(body, "data")
	if d.Get("id").String() != r.GenerationID {
		return false
	}
	return r.SetCharge(d.Get("total_cost"), d.Get("provider_name"), "generation")
}
