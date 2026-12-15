package usage

import (
	"math"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

// OpenRouterReceipt is private procurement data, separate from the client usage
// object, which is repriced before it is returned to the caller.
// https://openrouter.ai/docs/guides/guides/usage-accounting
type OpenRouterReceipt struct {
	QuoteVersion  string              `json:"quote_version,omitempty"`
	PolicyVersion string              `json:"policy_version,omitempty"`
	ObservedAt    int64               `json:"observed_at,omitempty"`
	Quote         *dto.EndpointQuote  `json:"quote,omitempty"`
	Candidates    []dto.EndpointQuote `json:"-"`

	GenerationID  string   `json:"generation_id,omitempty"`
	Provider      string   `json:"provider,omitempty"`
	ChargedUSD    *float64 `json:"charged_usd,omitempty"`
	FundingFeeBPS int      `json:"funding_fee_bps"`
	Source        string   `json:"source"`
}

func OpenRouterOrigin(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && strings.EqualFold(u.Hostname(), "openrouter.ai") && (u.Port() == "" || u.Port() == "443") && u.User == nil
}

var generationID = regexp.MustCompile(`^gen-[a-zA-Z0-9_-]{1,160}$`)

func (r *OpenRouterReceipt) NeedsLookup() bool {
	return r != nil && r.ChargedUSD == nil && generationID.MatchString(r.GenerationID)
}

// The price-sheet fallback already includes its own fees. Apply the funding
// rate only to a provider debit, keeping sub-micro amounts until final rounding.
func (r *OpenRouterReceipt) CostUSD() (float64, bool) {
	if r == nil || r.ChargedUSD == nil {
		return 0, false
	}
	return decimal.NewFromFloat(*r.ChargedUSD).Mul(decimal.New(int64(10000+r.FundingFeeBPS), -4)).Round(6).InexactFloat64(), true
}

func (r *OpenRouterReceipt) SetCharge(cost gjson.Result, provider gjson.Result, source string) bool {
	if provider.Type == gjson.String && len(provider.Str) <= 128 && strings.TrimSpace(provider.Str) != "" {
		r.Provider = strings.Clone(strings.TrimSpace(provider.Str))
	}
	// Missing, null and malformed costs are not free requests.
	if cost.Type != gjson.Number || cost.Num < 0 || math.IsInf(cost.Num, 0) || math.IsNaN(cost.Num) || cost.Num >= 10000 {
		return false
	}
	amount := cost.Num
	r.ChargedUSD = &amount
	r.Source = source
	return true
}

// One capture per attempt. A scanner callback may outlive a disconnected
// client, so settlement takes a snapshot rather than sharing mutable state.
type OpenRouterCapture struct {
	mu        sync.Mutex
	ChannelID int
	receipt   OpenRouterReceipt
}

func NewOpenRouterCapture(channelID, feeBPS int) *OpenRouterCapture {
	return &OpenRouterCapture{ChannelID: channelID, receipt: OpenRouterReceipt{FundingFeeBPS: feeBPS, Source: "estimate"}}
}

func (c *OpenRouterCapture) Snapshot() *OpenRouterReceipt {
	c.mu.Lock()
	defer c.mu.Unlock()
	copy := c.receipt
	copy.MatchProvider(copy.Candidates)
	return &copy
}

func (c *OpenRouterCapture) Observe(data string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := &c.receipt
	// No content buffering, and no JSON work on ordinary token deltas.
	if (r.GenerationID != "" || !strings.Contains(data, `"gen-`)) && (r.Provider != "" || !strings.Contains(data, `"provider"`)) && !strings.Contains(data, `"cost"`) {
		return
	}
	obj := gjson.Parse(data)
	outer := obj
	if nested := obj.Get("response"); nested.IsObject() {
		obj = nested
	} else if nested := obj.Get("message"); nested.IsObject() {
		obj = nested
	}
	if r.GenerationID == "" {
		if id := obj.Get("id"); id.Type == gjson.String && generationID.MatchString(id.Str) {
			r.GenerationID = strings.Clone(id.Str)
		}
	}
	provider := obj.Get("provider")
	if !provider.Exists() {
		provider = outer.Get("provider")
	}
	cost := obj.Get("usage.cost")
	if !cost.Exists() {
		cost = outer.Get("usage.cost")
	}
	r.SetCharge(cost, provider, "response")
}

// WithQuotes binds an immutable channel snapshot before publishing the capture.
func (c *OpenRouterCapture) WithQuotes(book dto.EndpointQuoteBook) *OpenRouterCapture {
	if book.Version != "" {
		c.receipt.QuoteVersion = book.Version
		c.receipt.PolicyVersion = book.Policy
		c.receipt.ObservedAt = book.ObservedAt
		if book.ValidUntil == 0 || time.Now().Unix() < book.ValidUntil {
			c.receipt.Candidates = book.Endpoints
		}
	}
	return c
}

// Generation receipts may identify only the provider. Never assign one
// variant's discount when the same provider has several possible endpoints.
func (r *OpenRouterReceipt) MatchProvider(quotes []dto.EndpointQuote) {
	if len(quotes) == 0 {
		return
	}
	r.Quote = nil
	if r.Provider == "" {
		return
	}
	for i := range quotes {
		q := &quotes[i]
		if !strings.EqualFold(q.Provider, r.Provider) {
			continue
		}
		if r.Quote != nil || q.Tag == "" {
			r.Quote = nil
			return
		}
		r.Quote = q
	}
}

// EstimateText uses final rates, applies the funding fee once and rounds
// only the sum. Receipts always take precedence over this estimate.
func (r *OpenRouterReceipt) EstimateText(input, cache, output int64) (float64, bool) {
	if r.Quote == nil || input+cache+output <= 0 {
		return 0, false
	}
	total := decimal.Zero
	for _, d := range []struct {
		n    int64
		rate *float64
	}{{input, r.Quote.Input}, {cache, r.Quote.Cache}, {output, r.Quote.Output}} {
		if d.n == 0 {
			continue
		}
		if d.n < 0 || d.rate == nil || *d.rate < 0 || math.IsNaN(*d.rate) || math.IsInf(*d.rate, 0) {
			return 0, false
		}
		total = total.Add(decimal.NewFromInt(d.n).Mul(decimal.NewFromFloat(*d.rate)))
	}
	return total.Mul(decimal.New(int64(10000+r.FundingFeeBPS), -4)).Round(0).Shift(-6).InexactFloat64(), true
}
