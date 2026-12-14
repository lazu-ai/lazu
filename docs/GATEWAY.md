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
- A provider total alone never establishes an input/output split (Gemini diagnostics may retain the total without assigning all of it to output). A failed native Chat stream with only metadata/heartbeats/malformed events and no observed billable usage refunds its reservation, including per-call pricing. Receiving the first upstream event is not evidence of a billable result. Under the default router, network failures before any stream event or downstream write may fail over on the same model while retaining the reservation.
- Image admission reads at most a bounded inline header (64 KiB decoded + encoded-byte cap), never remote URLs or decoded pixel buffers. Known rules use dimensions/detail; unknown dimensions use model reserve; unknown families keep heuristic bounds (2048 tokens; K2.6: 4096) and therefore are not a hard cost cap. Local image counting only shrinks images and cannot settle unknown remote images as measured.
- Hard spend guarantees require enforced output limits and concurrency control. Insufficient funds at final settlement remain recoverable accounting work — never silently overdraft or fabricate a successful charge.

### Optional capacity dispatch

A sell lane fixes authorization and pricing. A dispatch policy chooses among compatible channels already available to that model and lane. The default installation has no bindings. An exact binding takes precedence over a lane wildcard, including an explicit `off` override. Pinned requests, internal preflights and requests tied to upstream state keep their existing routing.

1. Upgrade all replicas and the control plane together. In Model Ops, use the shared limit group of each physical pool and an explicit set of channel IDs. Confirm that any alternate has independent credentials, quota and failure domain. Origin checks alone cannot establish independence.
2. Preview the complete next revision with `POST /api/model_ops/dispatch/preview`. Inspect excluded channels and bindings with no alternate. The root-only `GET /api/model_ops/dispatch` returns the current configuration, the previous version and current metrics. Publish with `PUT /api/model_ops/dispatch`. Reload and preview again on a version conflict.
3. Start in `shadow`. This samples live capacity without sending a second request, reserving a slot or simulating a separate queue. In `active`, the percentage samples projects or, with `session_rollout`, sessions within a project. Stateless traffic in that mode uses a gateway request ID. The first active binding enforces the group's hard limits on **all** channels sharing it, even outside the sample.
4. The gateway tries eligible pools in order. On a soft limit it tries other pools and then allowed independent channels. It can borrow unused hard capacity when those routes are busy. The `agent` lane accepts only approved account pools. It cannot use independent backup channels or replay after sending.
5. Waiting has one cumulative deadline. The client connection and body stay on the handling replica. A waiter has neither a wallet hold nor an upstream slot. Admission reserves capacity before the wallet check, then commits once at the send boundary. A canceled unsent hold consumes no RPM. Interrupted streams settle under the rules below.
6. A post-send retry is opt-in and requires a complete typed capacity refusal, a native independent alternative and available retry budget. At most one extra attempt shares the original customer reservation. Ambiguous timeouts and partial output end the attempt without replay.

Fixed-minute limits and burst pacing apply independently. With `rolling_rpm`, the group also checks the last 60 seconds within the same Redis operation. Only real sends contribute timestamps, including when warming this option in shadow. Unobserved timestamps count through the following minute. The short-lived index can retain two minutes of send IDs, so size Redis for peak traffic. If coordination is unavailable, a shared group stops new admissions. An eligible independent channel without shared limits can still serve.

To stop new pool requests while preserving the allowed supply, drain the pool. Disabling a binding restores the original router. To roll back, preview the previous snapshot against today's channels and publish it as a new revision. Let existing streams finish and check leases, waiting tickets and settlements before removing a pool.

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
