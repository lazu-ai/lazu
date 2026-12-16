# Gateway Request Lifecycle, Billing & Compatibility Contract

Defines the canonical request-fact schema (`UsageFact`), quota reservation/settlement/recovery rules, and persisted compatibility boundaries for the Lazu gateway.

---

## 1. Request Lifecycle & `UsageFact`

`UsageFact` is the single canonical record of what a request consumed, separate from `PriceQuote` (pricing) and `BillingSettlement` (wallet charge).

### Core rules

1. New requests dual-write `usage_fact` into the consume log alongside legacy `log.Other`.
2. New write paths map `UsageFact` by explicit `provider_family` — never infer cache inclusion semantics from model-name substrings alone.
3. `/api/usage/requests/{request_id}` reads `logs.usage_fact` first, falling back to `log.Other` / routing outcome only for historical rows (do not extend the fallback path for new providers).
4. Control-plane error responses return real HTTP status codes with stable error objects (see [ERRORS.md](ERRORS.md)).

### Schema & normalized dimensions

```json
{
  "version": 1,
  "provider_family": "deepseek",
  "prompt_tokens": 100,
  "completion_tokens": 30,
  "total_tokens": 130,
  "input_tokens": 60,
  "output_tokens": 30,
  "dimensions": [
    { "name": "input", "quantity": 60, "unit": "token" },
    { "name": "cache_read", "quantity": 40, "unit": "token" },
    { "name": "cache_miss", "quantity": 60, "unit": "token" }
  ],
  "provider_raw_usage": {
    "prompt_cache_hit_tokens": 40,
    "prompt_cache_miss_tokens": 60
  }
}
```

Normalized dimension names: `input`, `output`, `cache_read`, `cache_write`, `cache_write_5m`, `cache_write_1h`, `cache_miss`, `audio_input`, `audio_output`, `image_input`, `web_search`, `file_search`, `image_generation_call`.

### Measurement provenance & diagnostics

- `usage_fact.measurement` and request-detail `usage.measurement` record `provider`, `local_estimate`, or `unavailable` independently for `input` and `output` without altering provider wire schemas. Historical rows may omit this field; never infer provenance from counter magnitude. `source` identifies request origin and is unrelated to measurement.
- `protocol_admission_prompt_tokens`, `protocol_local_prompt_tokens`, and `protocol_admission_token_delta` (`protocol_token_comparison: admission_vs_local_v1`) compare admission estimate vs local estimate only. Do not emit fake zeros when counting is disabled or media is skipped.
- Responses stateful fields (`previous_response_id`, `conversation`, `prompt`) participate in request hashing to prevent false duplicate collapse, without entering text token estimation.

### Provider-family mapping rules

- **OpenAI-compatible / Qwen / DeepSeek / xAI:** `prompt_tokens` typically includes cache/audio/image; subtract them to derive standard `input`.
- **Anthropic / Claude:** `input_tokens` and cache read/write buckets are provider-separated; never subtract cache tokens from `input_tokens` again.
- **Gemini:** Map `usage_metadata` into normalized DTO preserving cached content and text/audio/image modality dimensions.
- **Realtime / streaming:** Build `UsageFact` from final streaming usage rather than falling back to `log.Other`.

---

## 2. Billing Contract

### Reservation and usage

Admission, reservation, and settlement are strictly separate values:

- `RelayInfo.PromptTokens` is a quick admission estimate — never evidence of provider usage and never overwritten during settlement.
- Reservation quotes input and output at their effective prices. Explicit output caps cover all requested completions; omitted caps use the pre-consumption baseline. Embedding (including native Gemini single/batch), rerank, and moderation do not reserve output tokens by default.
- Every prepaid account reserves funds transactionally, including high balances and unlimited API keys (unlimited removes only the Key's own cap; account and spend-budget checks still apply).
- Actual provider counters take priority. Missing counters may use locally counted request/output data with separate provenance. Disabled counting, unavailable media dimensions, and unsupported local rules remain `unavailable` — never fall back to the reservation.
- Counters without an explicit measurement source remain `unavailable`, even when positive. Adapters mark `provider` when decoding upstream usage before normalization. Synthetic image counts and fixed image-token estimates are `local_estimate` (internal markers cannot be injected via wire JSON).
- A provider total alone never establishes an input/output split (Gemini diagnostics may retain the total without assigning all of it to output). A failed native Chat stream with only metadata/heartbeats/malformed events and no observed billable usage refunds its reservation, including per-call pricing. Receiving the first upstream event is not evidence of a billable result. Network failures before any stream event or downstream write may fail over on the same model while retaining the reservation.
- Image admission reads at most a bounded inline header (64 KiB decoded + encoded-byte cap), never remote URLs or decoded pixel buffers. Known rules use dimensions/detail; unknown dimensions use model reserve; unknown families keep heuristic bounds (2048 tokens; K2.6: 4096) and therefore are not a hard cost cap. Local image counting only shrinks images and cannot settle unknown remote images as measured.
- Hard spend guarantees require enforced output limits and concurrency control. Insufficient funds at final settlement remain recoverable accounting work — never silently overdraft or fabricate a successful charge.

### Settlement rules

| Evidence at termination | Settlement rule |
| --- | --- |
| Provider usage available | Quote reported dimensions with effective model/lane price and pricing version. |
| Observable text/tool output, usage incomplete | Preserve provider dimensions; estimate missing supported dimensions, retain provenance, mark interrupted request incomplete. |
| No useful output and no billable usage on failure/cancellation | Release reservation; zero invocation fee. |
| Missing usage and no observed output supplied by handler | Never substitute admission or reserved amount, including per-call pricing. |
| Same-model failover | Track provider attempts separately; reconcile one customer reservation against final billable result. Never replay after downstream bytes have been written. |
| Asynchronous media job | Submission is not completion. Settle verified terminal job from its billing snapshot; failure/refund and repeated polls must be idempotent. |

A terminal successful text response may have no generated text while still reporting input usage — do not misclassify it as an unexecuted failure.

### Discounts & operational notes

Whole-order discounts (or surcharges at negative pct) apply to every line item (cache, audio, image, per-request, per-second):

```text
subtotal = sum(all line items)
discount = subtotal * tier_discount_pct
total = subtotal - discount
```

Consumption logs must retain `amount_microusd`, token counts, pricing version, and line items so billing is auditable without reconstructing provider responses.

For direct OpenRouter text requests, the operator log keeps the provider and generation ID when supplied. The upstream debit comes from [usage.cost](https://openrouter.ai/docs/guides/guides/usage-accounting). If it is missing, the asynchronous writer can check the [generation record](https://openrouter.ai/docs/api/api-reference/generations/get-generation) before inserting the log. The lookup uses the original channel and key slot and skips channels requiring a proxy. Unresolved costs use the configured price sheet and are marked as estimates. Missing prices stay unknown.

Set `openrouter_funding_fee_bps` in the channel's other settings to the fee paid when purchasing credits (100 basis points = 1%). Omission assumes 550 for Standard and zero for channels marked Enterprise. Set zero explicitly for credits purchased at par. Only reported debits receive this adjustment. Price sheets should already include funding costs. These settings affect operator margins only.

Optional channel settings can bind an upstream model ID to an `openrouter_quotes` entry. Each entry records a quote `version`, routing `policy` version, Unix `observed_at` and `endpoints` with provider display name, tag, final input/output/cache USD per million and optional fractional discount. The discount is descriptive. Only a unique provider match gets a quoted rate. Without a debit, ambiguous or unsupported usage stays unknown. Configure only simple text rates here.

For text relays, `outage_only` maps exact requested model IDs on a backup channel to positive `input`, `output` and `cache` cost ceilings in USD per million. An opted-in backup requires an actual upstream 429, 500, 502, 503 or 504 on the previous attempt and cached channel-specific prices within all three ceilings. A price refusal, a missing price or first choice of this backup cannot authorize it. Test this policy before enabling it, as it can reduce availability.

### Recovery

- Worker reconciles failed settlements every 30s by default (`SETTLEMENT_FAILURE_RECONCILER_ENABLED=true`); decision refunds run every 15s.
- Replays verify unique wallet events before charging, reopen stale claims, and refund accounts even if the originating API Key was deleted. Insufficient-balance recoveries route to manual review rather than overdrafting.
- No cleanup or counter-rule change recalculates historical bills automatically.

### Account tiers

Account tiers are not in active use: `users.group` is retained as the tier field (no longer a customer-selectable routing group); legacy automatic tier thresholds are inactive unless enabled by a separate product decision.

---

## 3. Persisted Vocabulary & Compatibility Boundaries

Active API and database names are compatibility contracts; never silently rename or reinterpret historical money/units:

| Surface / name | Current meaning | Compatibility boundary |
| --- | --- | --- |
| `quota` | Integer microUSD account balance or key spend allowance | Never change units or historical ledger amounts via rename. |
| User `group` | Account tier / pricing adjustment scope | Distinct from channel selection; keep persisted/API values compatible. |
| Channel `group` / lane | Routing and price lane (`stable` or `agent` for built-ins) | Input aliases resolve to the same lane. The legacy price feed keeps its original wire values. |
| `channel` | Configured upstream endpoint, credentials, and transport settings | Required gateway concept. |
| API key formats | `GenerateKey` writes `sk-lazu-`; lookup accepts legacy `sk-` / bare forms | Remove legacy lookup only with deployed-client evidence and announced migration. |
| `SQL_DSN` / `LOG_SQL_DSN` | `SQL_DSN` is fallback after `DATABASE_URL`/YAML; `LOG_SQL_DSN` is active log DB | Keep `SQL_DSN` fallback until self-host migration is verified; retain `LOG_SQL_DSN`. |
| Old Console URLs | `/console/routes` and `/console/model-market` redirect to `/console/models` | Retain redirects with URL state until usage evidence supports removal. |
| Historical usage / errors | Receipts fall back to `log.Other`; legacy consumers read `success` envelopes | New optional measurement fields never rewrite old rows. |

### Shared pool trials

Edit the lowest enabled pacing owner in a shared group. Turn on a trial to copy
the base concurrency/RPM percentages and idle borrowing flag. Shadow compares
tier decisions during eligibility checks against the same demand and leases.
The counters count checks over the selected period across policy edits, not
unique requests, actual savings or an independent simulation. A trial adds no
second reservation. Choose 1%, 5%, 25% or 100% to apply the trial to a stable
hash bucket of gateway request IDs. Missing IDs stay on base until 100%.
Disabling the trial restores base. Compare and restore the prior pool revision
in the editor and save. Stale revisions require a reload. Channel audit entries
track earlier edits. Allow for routing snapshot and shared cache propagation.

Model membership, base changes and the optional Agent restriction are global
to the matching models, outside sampling. When restricted, only explicitly
opted-in shared groups with a matching active policy may serve the exact Agent
model, including fallback and affinity. Check the group members before enabling
this rule. Removing the last restriction releases it. Upgrade all replicas
before using these settings. No change to selling price, queue timeout, or
the shared hard limits. Do not retry ambiguous sends to compare policies.
