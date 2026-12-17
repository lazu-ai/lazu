<!-- Lazu · Lazu — Open-Source AI Gateway for Coding Agents & Video APIs · https://lazu.ai/ -->

# One account. Every frontier model.

Open-source AI gateway with a built-in ledger and single-GPU video inference acceleration. Call Claude, GPT, Gemini, MiniMax-H3, Veo, and Seedance over native APIs — with session cache pinning, per-key budget caps, and reproducible single-GPU video benchmarks.

## Two problems solved for multi-turn coding agents

- **One session never switches accounts midway** — Prompt caches and reasoning signatures belong to an upstream account. Each session goes back to the upstream that served its last successful turn, so cache is not paid for twice and reasoning does not break.
- **A hundred calls in one row, stopped at the cap** — Requests and sub-agents from one Claude Code or Codex task are grouped automatically. Calls without a session ID roll up by key and day, and are stopped before they pass the budget.

## Unchanged requests, checkable charges

- **Four native protocols, nothing dropped silently** — Prompt caching, thinking blocks and tool calls pass through as sent. A parameter the upstream cannot take returns a 400 that names it, before any upstream call.
- **Every request has a Request-Id you can look up** — Input, cache-read and output tokens line by line. The key that made the request can read its own details, and an offline script checks a session without printing prompts.
- **Stable lane and agent lane, kept apart** — Production apps use the official stable lane. Coding agents can use the cheaper subscription-pool agent lane, which does not quietly fall back to stable-lane billing when it wobbles.

## Images and video share the same balance

A hold is placed on submit. Success is charged at the actual cost; a failure with no output is refunded in full.

- 01 · Hold: Returns 202 and holds the maximum cost
- 02 · Track: ?wait=60 or a live SSE stream
- 03 · Settle or refund: ● Success settles, failure costs $0

## Change one URL and keep the tools you use

- [Claude Code](https://lazu.ai/docs/integrations/claude-code) (/v1/messages)
- [Codex CLI](https://lazu.ai/docs/integrations/codex) (/v1/responses)
- [OpenCode](https://lazu.ai/docs/integrations/opencode) (multi-protocol)
- [Goose](https://lazu.ai/docs/integrations/goose) (OpenAI-compatible)
- [cc-connect](https://lazu.ai/docs/integrations/cc-connect) (built-in preset)
- Python SDK (official SDK)
- TypeScript SDK (official SDK)
- Cursor / Cline / cURL (/v1/models)

## How Lazu differs from other LLM gateways

| Project          | Form                                            | Built for                          | Budgets and stops                                   | Usage and sessions                                         | Licence                                         |
| ---------------- | ----------------------------------------------- | ---------------------------------- | --------------------------------------------------- | ---------------------------------------------------------- | ----------------------------------------------- |
| Lazu · this site | Go gateway + ledger + console, one Docker stack | Teams and multi-turn agents        | Hold before the call; failed video refunded in full | Session pinning; agent sessions; upstream-measured records | AGPL-3.0                                        |
| LiteLLM          | Python gateway + SDK                            | Platform teams                     | Blocks past max_budget                              | Spend logs; some reports Enterprise                        | MIT; enterprise/ separate                       |
| New API          | Go gateway + console                            | Operators serving many users       | 403 when quota runs out                             | Audit logs and cost accounting                             | AGPL-3.0 with attribution                       |
| One API          | Go gateway + console                            | Self-hosters wanting OpenAI format | 403 when quota runs out                             | Quota logs                                                 | MIT with attribution; no updates since Feb 2025 |
| Bifrost          | Go gateway + UI                                 | Platform teams                     | 402 budget_exceeded                                 | Logs and Prometheus                                        | Apache-2.0                                      |
| Portkey          | TypeScript gateway                              | App developers                     | Key expiry on Enterprise                            | Local logs; retention by plan                              | MIT; no commits since May 2026                  |
| Helicone         | Observability platform + gateway                | AI engineers                       | Rate limits per time window                         | Cost, latency and tokens                                   | Apache-2.0                                      |
| Kong AI          | Kong plugins                                    | Enterprises on Kong                | Blocks the request after the limit                  | Kong metering                                              | Apache-2.0 core; Enterprise plugins proprietary |
| OpenRouter       | Hosted only                                     | Developers who want no server      | Credit limits on sub-keys                           | Activity page and cost endpoint                            | Not open source                                 |

**How to choose:**pick Lazu when you need accounts for people and agents, session caches kept intact, and records measured by the upstream. Pick LiteLLM if you only need a Python SDK, Kong AI if you already run Kong, and Helicone if you only need logging and tracing.

## No card to sign up. Prepaid, no monthly fee.

Ready to use and charged for actual usage as it happens. Top up online with Alipay or Visa/Mastercard, and see every charge in the console.

## Fully open source. Self-host with Docker.

The gateway, ledger, console and docs site are all open source on GitHub. Deploy on your own servers and keep requests and logs inside your network. https://github.com/lazu-ai/lazu

## Native Protocols & Per-Key Budget Contract

- Anthropic Messages: `https://api.lazu.ai/v1/messages`
- OpenAI Responses: `https://api.lazu.ai/v1/responses`
- OpenAI Chat Completions: `https://api.lazu.ai/v1/chat/completions`
- Google Gemini Native: `https://api.lazu.ai/v1beta/*`
- Async Video & Image: `https://api.lazu.ai/v1/videos` (MiniMax-H3, Veo, Seedance) · `https://api.lazu.ai/v1/images`
- Per-key budget cap stop returns HTTP 402 (Messages) / HTTP 429 (OpenAI), both with `x-should-retry: false`

## Questions

### Why pin a session to one upstream?

Caches and reasoning signatures belong to the upstream account. Staying on the upstream that served the last successful turn keeps cache hits; Lazu switches only when it is unhealthy.

### How do I see what one agent task cost?

The console's Agent sessions view puts a task's requests in one row, with sub-agents and compactions. The totals stay after the logs expire.

### Stable lane or agent lane?

Production apps use the official stable lane. Tools such as Claude Code and Codex can use the cheaper subscription-pool agent lane, which does not fall back to the stable lane on failure.

### Am I charged when a video or image fails?

No. The maximum cost is held on submit. Success is charged at the actual cost, and a failure with no output is refunded in full.

### How is my data protected, and why are request logs kept?

Lazu never trains models on your data or sells it. We can use a request ID to investigate an issue. We keep request and response content for up to 30 days for requests made from December 18, 2026 (UTC), and up to 180 days for earlier requests. We keep usage metadata for 90 days. You can also self-host Lazu under AGPL-3.0.

### Can I self-host Lazu?

Yes. The gateway, ledger, console and docs site are open source on GitHub under AGPL-3.0 and run with Docker Compose. If your data must never leave your network, self-host.

Live model catalog: https://lazu.ai/models · Machine-readable prices: https://lazu.ai/models.json · Docs: https://lazu.ai/docs · Open-source core: https://github.com/lazu-ai/lazu
