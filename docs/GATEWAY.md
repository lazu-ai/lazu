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

### Delivery plans

A request owns one price snapshot and one net settlement. Keep the caller's protocol and streaming preference fixed. A selected channel, a transport dispatch and a confirmed send are three different observations. Count a send only when the transport reports a write or receives a response. Attempts behind the next hop are unknown. A response header, first output, first reasoning, first answer, last answer and a successful client write all describe different events.

Channel **other settings** accept exact rules. This example enables aggregation only for an already verified single-model Chat endpoint. Use the actual mapped upstream model, active dialect and existing protocol family IDs from the plan.

```json
{
  "protocol_dialect": "openai_chat_compatible",
  "stream_aggregation": [
    {
      "model": "fixture-text",
      "client": "openai_chat",
      "upstream": "openai_chat",
      "dialect": "openai_chat_compatible",
      "percent": 1,
      "include_usage": true,
      "max_request_bytes": 65536,
      "idle_seconds": 90
    }
  ]
}
```

- To share a verified protocol rule across models, replace `model` and `client_model` with `"model_pairs":{"alias":"upstream-name","same":"same"}`. Only listed pairs match. A remap, a different dialect or another client protocol requires fresh verification. Put individual overrides first. Give each fallback channel its own rule.
- Set `stateless: true` after checking sampling controls, developer messages, image inputs, function calls and results, reasoning options and structured outputs on that protocol pair. Explicit `features` can extend this set, for example with `sampling.n` and `sampling.logprobs` for a verified native Chat endpoint. State references, hosted tools and unknown fields remain excluded. Use `openai_responses` for a Responses endpoint. The client still receives one JSON document. Roll out larger bodies by raising `max_request_bytes` from 1048576 to 4194304 after checking memory under load.
- Empty rules preserve native transport. `percent: 0` disables a matching rule and `100` covers the entire eligible group. The first matching scope wins. The default `rollout_scope: "cohort"` hashes the caller, credential, channel, model, protocol pair and features. Set `rollout_scope: "request"` for per-request sampling by gateway request ID. This uses the same bucket as compact exchange storage, even when a retry selects a different model. Only eligible requests form the denominator. The optional `canary_project_id` bypasses percentage sampling, including zero. Remove this override to turn a rule off for everyone. `features` is an additional allowlist. Qualify combinations together before placing multiple features in one rule. Unknown or stateful requests stay on the planned native path. Bridge directions need separate evidence.
- Set `shadow: true` on a separate rule to feed existing live events through the assembler. No extra model request is sent. Inspect dispatch diagnostics for the outcome. Change only new requests when promoting or disabling a rule. `include_usage` requests trailing Chat usage where supported.
- Each API process reserves 16 slots for hidden streams, 8 for optional shadow observation and 8 for unexpected JSON replies to streaming callers. When observation is full, the stream retains any configured `request_usage` setting. Inspect the dispatch `aggregation` field and `aggregation.*` counters to separate sample misses, scope and limit exclusions, and capacity pressure. The hidden stream path caps the outbound request and decoded response at 16 MiB each and the response at 65,536 events. Slot pressure before sending leaves a native call intact. Limits after sending fail that delivery. Measure actual heap and CPU with long and short replies before increasing traffic.
- Connection setup, headers, first useful output, idle, total request and client writes have separate budgets. After headers, aggregation waits 600 seconds for first output by default. A positive `first_output_seconds` overrides the source setting `first_event_timeout_seconds`, which otherwise overrides the default. Heartbeats cannot reset the useful-output clock. A JSON caller receives no early header, spaces, events or flushes. Its own proxy timeout must accommodate the whole response. Include a test for a proxy that buffers every upstream chunk.
- By default one extra generation dispatch is possible for safe text only after explicit evidence of rejection without execution. On the stable lane, an intermediate source with `continue_failover: true` can pass a verified capacity rejection (429, 502 or 503) to a fresh independent channel within the original 90-second window. At most four distinct channels may be tried. An account-wide limit does not authorize another endpoint on the same host. Local selection, key changes, compatibility corrections and provider changes share the same dispatch gate. Cancellation, downstream commitment, tool or server state, partial output, usage, an ambiguous timeout or an unverified error forbid replay. HTTP status alone is insufficient. HTTP errors and in-band failures must carry an intact, recognized rejection envelope. Unknown or duplicate fields, partial JSON and mixed error and result bodies leave execution unconfirmed. Keep stricter lane restrictions and cooldowns.
- Inspect `admin_info.dispatches` for transport state, raw status, cost evidence and timing. Separate upstream output spans from wall time. A buffered result or a single output timestamp yields no speed measurement. A failed provider attempt can still cost money. Reconcile by receipt and retain its confidence independently of the customer's single charge.

### Media operations

The image and speech endpoints keep synchronous defaults. Video keeps its task default. Short native audio, transcription, translation and realtime retain their original body protocols. A configured media rule, an explicit `Prefer` delivery option, an operation key or `/v1/audio/music` selects managed execution for supported generation endpoints. Configure private user-file storage and `ffprobe` first. A managed operation cannot safely proceed without recoverable output storage.

```json
{
  "media_tasks": [
    {"model":"fixture-image","endpoint":"image","status_path":"/tasks/{id}","lookup_path":"/receipts/{id}","cancel_path":"/tasks/{id}"},
    {"model":"fixture-audio","endpoint":"audio","max_seconds":120}
  ]
}
```

Use the requested model and an endpoint of `image`, `edit`, `audio` or `music`. With no status path the background submission consumes the one synchronous upstream result. A status path opts into a compatible asynchronous provider with a stable operation key. Templates are same-origin relative paths containing one `{id}`. Use a GET status path for the returned task ID and an optional GET lookup path for the original operation key. A cancellation path opts into a single DELETE attempt. Only a confirmed terminal state decides settlement. Compatible video gateways have separate `video_gateway_idempotency`, `video_gateway_lookup_path` and `video_gateway_cancel_path` settings.

Only map a provider receipt after verifying its currency and meaning. For example, add `"debit_usd_path":"billing.debit","refund_usd_path":"billing.refund"` to an image or audio rule when the terminal JSON reports a cumulative gross debit and a cumulative refund in USD. Configure the debit alone if the provider only reports a final charge. Both paths are relative to the response root, with up to six named segments each. The gateway freezes them at submission. A matched receipt can confirm an execution lost across a restart. It cannot reconstruct missing HTTP headers. Unknown status or conflicting job IDs require reconciliation.

A reported zero debit, a refund and missing evidence have different meanings. Only finite nonnegative numbers qualify. A configured refund must be present and cannot exceed the debit. An older credit cannot undo a refund. The net purchase updates provider cost and margin independently of the customer quote. The operator log shows gross debit, refund and net cost. Missing evidence leaves the estimate or pending state in place. Count invalid or conflicting receipts via `media.receipt.invalid_cost` and `media.receipt.conflicting_cost`. Confirm missing evidence against the original receipt. Never generate again to resolve a cost. Check each field on an isolated sample before enabling a rule.

Use a fresh `Idempotency-Key` per intended generation, retaining it across delivery failures and page reloads. Reuse within the same authorized scope returns the original operation. Changing the payload under that key fails with a conflict. An identical prompt with a new key is a new operation. `Prefer: respond-async` returns 202. `Prefer: wait=1` through `wait=60` wait synchronously. A wait timeout returns 504 with a task location. Never submit a replacement just because the client timed out. Query the same location, consume the events stream or retrieve the result and indexed content under the same authorization. See the [HTTP contract](../packages/contracts/openapi/lazu-api-reference.v1.yaml) for the public routes.

Durable intent precedes a generation send. After sending, redirects, 429, 503 and lost responses cannot authorize another POST. Recover a receipt, poll, download, store and settle under the current lease only. Unknown submissions have bounded reconciliation windows of up to 24 hours with attempt caps. Check the original receipt separately after hold release. A download retry uses the same job. Bill validated outputs under the frozen price. A partial delivery error on direct speech is recorded separately from the existing input or invocation charge. Retain the existing notification and ledger consumers.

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
