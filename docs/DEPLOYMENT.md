# Lazu Deployment

This page covers running Lazu with Docker Compose: the bundled stack in
`platform/docker/docker-compose.yml`, and what a production deployment adds.

## Prerequisites

- PostgreSQL 14+
- Redis 6+
- Docker and Docker Compose

SQLite is used by the test suite only; deployments run PostgreSQL.

## Prebuilt images

The bundled stack builds from source. To run published images instead, use
`ghcr.io/lazu-ai/lazu/api`, `ghcr.io/lazu-ai/lazu/frontend` and
`ghcr.io/lazu-ai/lazu/docs` (linux/amd64, public):

| Tag            | Points at                                                                  |
| -------------- | -------------------------------------------------------------------------- |
| `vX.Y.Z`       | A release. The API reports this version in `/api/status`.                  |
| `latest`       | The newest stable release.                                                 |
| `main`         | The newest build of each image from the main branch.                       |
| `<commit sha>` | That main-branch commit; unchanged images are aliases of their last build. |

`api` also serves the background worker (`/worker`) and the schema tool
(`/migrate`). Pin a release tag in production and move to a new one
deliberately: a release can raise the database schema version.

## Production checklist

A deployment other people use needs these set, in `.env` or your secret
store, with the integrations you enable:

| Purpose              | Required variables                                                     |
| -------------------- | ---------------------------------------------------------------------- |
| Database and Redis   | `DATABASE_URL`, `REDIS_PASSWORD`, `POSTGRES_PASSWORD`                  |
| Runtime secrets      | `SESSION_SECRET`, `CRYPTO_SECRET`                                      |
| Root account         | `ROOT_USERNAME`, `ROOT_PASSWORD`                                       |
| Administrative email | `ADMIN_EMAIL`, `RESEND_API_KEY`                                        |
| Stripe               | `STRIPE_SECRET_KEY`, `STRIPE_WEBHOOK_SECRET`, `STRIPE_PRICE_ID`        |
| Object storage       | `R2_ENDPOINT`, `R2_BUCKET`, `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY` |

Keep runtime secrets strong and stable when restarting or moving the database.
Root credentials bootstrap a new root account and sync configured values at
startup. Review `config/backend/config.yaml` alongside them: `site`,
`email_notifications` and `probe_identities` describe your deployment.

Do not supply placeholder credentials for integrations you do not use; leave
them empty and the feature stays off.

### Balance alerts

Two checks warn an account before its balance runs out, both under
`email_notifications.low_balance` in `config/backend/config.yaml` and
editable in the console under **系统设置 › 计费 › 余额不足时**:

- The fixed threshold (`threshold_usd`, default $20) fires on the request
  that takes the balance under it and repeats on `remind_days`.
- The runway check (`runway_days`, default 3) runs hourly in the jobs process
  (or in the API when it runs all-in-one). It averages each account's spend
  over the trailing 7 days and, when the balance covers fewer days than
  this, sends the account the low-balance mail with the estimated days left
  and posts one line to the operator by mail and `TELEGRAM_OPS_CHAT`:
  account, balance, daily spend, days left. An account already at zero or
  below gets the operator line only; its own mail is the fixed threshold's
  reminder schedule. Each account gets at most one runway alert per 24
  hours, recorded in the mail archive so restarts and several instances do
  not repeat it. Accounts with under a day of spend history are left to the
  fixed threshold. `0` turns the runway check off; the operator line still
  goes out when low-balance mail to users is switched off.

## Optional integration settings

| Capability                                               | Configuration                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| -------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| SMTP transport                                           | `SMTP_ACCOUNT`, `SMTP_TOKEN` and host settings for the selected mail transport                                                                                                                                                                                                                                                                                                                                                                             |
| Telegram alerts, business events and answer bot          | `TELEGRAM_BOT_TOKEN`, `TELEGRAM_OPS_CHAT`, `TELEGRAM_EVENTS_CHAT`, `TELEGRAM_EVENTS_TIMEZONE`, `TELEGRAM_UPDATES`, `TELEGRAM_WEBHOOK_SECRET`, `TELEGRAM_ANSWER_MODEL`, `TELEGRAM_ANSWER_API_KEY`, `TELEGRAM_ANSWER_CHATS`; see [Telegram](#telegram)                                                                                                                                                                                                       |
| Separate browser origins                                 | `FRONTEND_BASE_URL`, and exact `CORS_ALLOW_ORIGINS` where needed; see the sign-in guidance below                                                                                                                                                                                                                                                                                                                                                           |
| Cloudflare edge purge on deploy                          | `CF_API_TOKEN` (a token scoped to Zone → Cache Purge for the site's zone) and `CF_ZONE_ID`; see below                                                                                                                                                                                                                                                                                                                                                      |
| Support address and community link on the web pages      | `VITE_BRAND_SUPPORT_EMAIL`, `VITE_BRAND_COMMUNITY_URL`: build arguments of the frontend image (`apps/web/Dockerfile`), because the public pages are prerendered. The community link appears in the public footer, the console's Help and support dialog (opened from the account menu) and the Organization schema. The docs image (`apps/docs/Dockerfile`) takes `VITE_BRAND_COMMUNITY_URL` as well and shows it beside GitHub in its top bar. Empty shows none |
| Popular models in the public footer                      | `VITE_BRAND_FOOTER_MODELS`: a build argument of the frontend image, comma-separated `<model page>=<label>` pairs where the page is the path under `/models` (`anthropic/claude-opus-5-5=Claude Opus 5.5`). The footer lists them with a link to the whole catalog. Name only models your catalog publishes, or the links answer 404. Empty shows no such column                                                                                            |
| Community link in mail footers and the low-balance error | `site.community_url` in the backend config (an https link). User mail footers link it before the support address; the `insufficient_quota` error says where to top up (once `site.web_origin` or `FRONTEND_BASE_URL` is set) and where to ask. Separate from the web build argument on purpose, so each entry can carry its own invite link and the operator can tell which one brought a member                                                           |

Starting containers does not verify payment, email or object storage workflows.
Validate each enabled integration with its actual provider configuration.

### Telegram

Create one bot with @BotFather and set `TELEGRAM_BOT_TOKEN` on the API and
jobs containers. Every operational alert mail (disk, error rate, payment
documents, backups, worker failures, a channel whose upstream keeps refusing
its billing or key, an account whose balance will not last the configured
number of days) is then also posted to
`TELEGRAM_OPS_CHAT`:

- The value is a chat id (`-1001234567890` for a group) or
  `<chat id>:<topic id>` for one topic of a forum group. Add the bot to the
  chat first; a private group of operators is the usual choice.
- The same subject is posted at most once an hour, so a flapping check cannot
  exhaust Telegram's limit of about 20 messages a minute per group. A failed
  post is retried with the next occurrence.
- An alert reaches the chat even when no admin address is configured.
- **系统设置 › 站点与邮件 › Telegram 告警** sends a test message and mutes the
  chat for two hours during maintenance. Muting never stops the mail.
- Use a separate bot for development and production: one token can only
  deliver its updates to one place.
- `TELEGRAM_EVENTS_CHAT` (same format, may be the ops chat) receives business
  events: each new account (username, sign-in method, masked email) and each
  completed top-up (amount paid and credited, method, first top-up), and at
  09:00 in `TELEGRAM_EVENTS_TIMEZONE` (default UTC) a summary of the previous
  day. A top-up is reported only after its transaction has committed as
  successful. Past five events of a kind in a minute, the rest are reported
  as one line. The summary counts events from the time it was turned on.

#### Answer bot

The same bot can answer questions from your published documentation, in
private chats and in the groups you list:

1. Choose how it receives messages. `TELEGRAM_UPDATES=webhook` registers
   `<site.api_origin or web origin>/api/telegram/webhook` with Telegram at
   startup; it needs a public HTTPS origin and `TELEGRAM_WEBHOOK_SECRET`
   (letters, digits, `_` and `-`). `TELEGRAM_UPDATES=polling` needs neither;
   only one process polls at a time.
2. Create an API key on an account you own and set `TELEGRAM_ANSWER_API_KEY`
   and `TELEGRAM_ANSWER_MODEL` (a fast, inexpensive chat model). The bot calls
   this gateway's own `/v1` over loopback, so every answer is billed to that
   account and appears in its usage like any request.
3. List the group chat ids where it may answer in `TELEGRAM_ANSWER_CHATS`
   (comma-separated). In other groups it stays silent, so nobody can spend the
   key by adding the bot elsewhere. In a group it answers when mentioned,
   when someone replies to it, or on `/ask <question>`; BotFather's default
   privacy mode is enough for that.

Answers come from `/llms.txt`, `/docs/llms.txt` and `/docs/llms-full.txt` on
the web origin (`telegram.answer.knowledge_urls` changes them). Small files go
with every question; the large one is split into pages and the pages that
best match the question are sent. Error numbers named in a question are looked
up in the error catalog. The bot cannot see accounts. It refuses to forward a
message that contains an API key and asks the sender to revoke it.

Built-in rules keep answers on the product: the bot does not say which
model it runs on or reveal its instructions, declines unrelated questions,
makes no refunds, discounts or other commitments for you, does not name
suppliers behind routes, and does not speculate about outages. Links in an
answer are checked in code as well: only links to the web or API origin,
their subdomains, the knowledge sources and the published source URL reach
the chat. Add rules of your own (where partnership questions go, topics to
leave alone) in `telegram.answer.instructions`; they are added to the
built-in rules and cannot loosen them. Per UTC day it answers
each person at most `telegram.answer.per_user_daily` (20) times, groups and
private chats together; someone who has not linked an account at most
`telegram.answer.unlinked_private_daily` (5) times in a private chat; and the
whole deployment at most `telegram.answer.daily_limit` (1000) times. Each
person hears once a day which limit they reached. Within ten minutes a
person gets at most six answers.

#### Linked accounts

When the bot receives updates, people can link their Telegram account from
**个人设置 › 余额提醒** by choosing Telegram: the console opens a one-time
`t.me` link (valid ten minutes), they tap Start, and the bot completes the
link in that private chat. A linked account then gets its low-balance
reminders in Telegram, and in that private chat the bot may use the
account's username, balance and latest failed requests (with request ids)
when answering. Group answers never use account data. A link is stored as a
`user_identities` row with provider `telegram`; it is not a sign-in method
and does not appear among sign-in identities. Unlinking moves reminders back
to mail.

`telegram.api_base` points the bot at a local
[telegram-bot-api](https://github.com/tdlib/telegram-bot-api) server instead
of `https://api.telegram.org`.

### Fetching client-supplied media URLs

When a request carries an image or file by URL and the selected provider
only accepts bytes, the gateway downloads the file itself. That download is
governed by the `fetch_setting.*` options (stored in the `option` table and
applied without a restart):

| Option                                                                  | Default                      | Meaning                                                                                                                                  |
| ----------------------------------------------------------------------- | ---------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
| `fetch_setting.enable_ssrf_protection`                                  | `true`                       | Apply the policy below. Switching it off is a deliberate choice to dial anything.                                                        |
| `fetch_setting.allowed_ports`                                           | `["80","443","8080","8443"]` | Ports the gateway fetches from.                                                                                                          |
| `fetch_setting.allow_private_ip`                                        | `false`                      | Allow every private address. Prefer `private_allow_list`.                                                                                |
| `fetch_setting.private_allow_list`                                      | `[]`                         | Private sources fetched on purpose: hostnames (`minio.internal`, `*.lan.example`), single IPs or CIDRs (`10.0.5.0/24`), as a JSON array. |
| `fetch_setting.domain_list`, `domain_filter_mode`                       | `[]`, deny-list              | Optional host allow/deny list.                                                                                                           |
| `fetch_setting.ip_list`, `ip_filter_mode`, `apply_ip_filter_for_domain` | `[]`, deny-list, `false`     | Optional address allow/deny list.                                                                                                        |

With the policy on, a URL is refused before any connection when its scheme
is not http or https, its port is not allowed, or its host is, or resolves
to, a loopback, RFC 1918, link-local (169.254/16 and the cloud metadata
service, fe80::/10), CGNAT (100.64/10), unique-local (fc00::/7), multicast,
unspecified or reserved address, including the IPv4-mapped IPv6 forms. The
connection is pinned to the address that was checked (the original host is
kept for the Host header and TLS), the dialer refuses any other address, and
every redirect is checked the same way, at most 5 hops. A refusal is a 400
`invalid_request` that names the policy to the client without disclosing
what an internal name resolved to; it is never retried on another channel
and never counts against the channel's health.

`private_allow_list` is the way to let the gateway read from an internal
object store or a LAN image host: list that host or its subnet and leave
`allow_private_ip` off. Ports and the domain lists still apply to listed
sources.

With `HTTP_PROXY` or `HTTPS_PROXY` set, the proxy resolves the name and
opens the connection. The gateway checks the URL and each redirect against
policy. Address pinning requires a direct connection.

### Outbound connections

The gateway makes two kinds of outbound request, with different rules:

- **URLs that arrive in a request** (images and files by URL, generated media)
  and **addresses a user sets** (their notification webhook and Bark URL) go
  through the media fetch policy above.
- **Addresses an operator configures** may be private and are not checked
  against that policy. These are channel base URLs, the OpenID Connect
  provider, the Uptime Kuma address, the Telegram
  `api_base` and knowledge URLs, the answerer and release-note model
  endpoints, object storage, the operator alert webhook and the model
  metadata sources. Each has its own timeout.

The clients for these addresses honour `HTTP_PROXY`, `HTTPS_PROXY` and
`NO_PROXY`. New
code builds a client with an explicit timeout rather than using net/http's
default client, which has none; a test enforces this.

### Cloudflare edge caching of public pages

The public pages (home, FAQ, about, legal, model pages, blog, docs and their
`.md` siblings) are identical for every visitor, so Cloudflare can serve them
from the edge instead of the origin. The origin already says how long:
`CDN-Cache-Control: max-age=300` on prerendered and docs pages, `s-maxage` or
`max-age` on the API-rendered `/models` and `/blog`. Browsers still revalidate
every time. Console, sign-in, payment and API routes are never cached.

1. Purge the zone after every deploy or rollback (a token scoped to Zone →
   Cache Purge, `CF_API_TOKEN`, and the zone's `CF_ZONE_ID`), so an edge copy
   never outlives the bundles it points at.
2. In Cloudflare, add a Cache Rule. It matches these paths on the site host
   (`/`, `/faq`, `/about`, `/privacy`, `/terms`, `/llms.txt`, anything under
   `/zh/`, `/zh-TW/`, `/ja/`, `/models`, `/blog` or `/docs`, and `.md`
   files). Set it to **Eligible for cache**, with **Edge TTL** set to
   _Use cache-control header if present, bypass cache if not_.

Enable the rule only after step 1, or a deploy can leave old pages at the
edge for up to five minutes.

## Problem reports

The console's **报告问题** (in Help and support, and on any error notice that
shows an error number and request ID) mails a report to `site.support_email`,
or to the admin alert address when that is empty. The report carries the
reader's words, their account, the error number with its catalog code, the
page, and, when the request ID belongs to their account and is less than 30
days old, the request's model, time and failure reason. Replying to the mail
reaches the reader (Reply-To). Each account may send five reports an hour.
Without a support address or a mail transport, the console opens the reader's
mail app instead. Subjects start with `[Lazu support]` and the error family
(钱包, 上游, 模型与线路 …), so a mailbox rule can sort them.

## Environment marker

Use `APP_ENV=production` for the API and worker. For fail-closed compatibility,
any environment variable ending in `_ENV` with value `production` still enables
production secret requirements and secure-cookie defaults, including retired
or deployment-specific names. Migrate these markers to `APP_ENV`; do not rely
on removing a recognized name to disable production protections.

## Planned stablecoin payments

Stablecoin or other onchain payments are **not currently enabled** by this
deployment configuration. Do not add a wallet payment button or production
secrets until a payment provider has approved the merchant account.

## Google, GitHub, and enterprise sign-in

Password sign-in works without an external identity provider. Google, GitHub,
and one generic enterprise OIDC provider can be enabled independently and can
appear together on the login and registration pages. A provider is hidden
unless its required client id and secret are both configured.

For Google, create a Web application OAuth client and register this authorized
redirect URI on the **console origin**. The production console proxies `/api`
to the backend, so starting and completing OAuth on one browser origin keeps
the signed transaction and session cookies on the same host:

```text
https://<console-domain>/api/auth/oauth/google/callback
```

Then set:

```bash
GOOGLE_OAUTH_CLIENT_ID=<client-id>
GOOGLE_OAUTH_CLIENT_SECRET=<client-secret>
GOOGLE_OAUTH_REDIRECT_URL=https://<console-domain>/api/auth/oauth/google/callback
```

### Google One Tap

With the Google client above in place, the home page and the sign-in and
registration pages can also offer Google One Tap: a visitor already signed in
to Google picks an account in a prompt and is signed in without leaving the
page. It reuses the same client ID and secret and follows the same account
rules (a new verified address signs up, an existing one signs in, closed
registration still refuses). It is off by default.

1. On the same OAuth client, add every origin that serves those pages under
   **Authorized JavaScript origins**, for example `https://<console-domain>`.
   For local development add both `http://localhost` and
   `http://localhost:<port>`.
2. On the OAuth consent screen, set the privacy policy and terms of service
   links and publish the app. The One Tap prompt shows them; it is the notice
   a person sees before an account is created.
3. Set:

```bash
GOOGLE_ONE_TAP_ENABLED=true
```

`GET /api/auth/oidc/status` then reports `google_one_tap_client_id`, which the
pages read to load Google's script. The browser first takes a nonce from
`GET /api/auth/google/one-tap`, which also sets a short-lived, signed, HttpOnly
cookie, and then posts the ID token Google returns to
`POST /api/auth/google/one-tap`. A token is accepted only with the nonce from
that same browser's cookie. If you serve a Content-Security-Policy, allow
`https://accounts.google.com` for scripts, frames and connections. Visitors who
cannot reach Google, or who are not signed in to it, simply see no prompt.

For GitHub, create an OAuth App and set its Authorization callback URL to:

```text
https://<console-domain>/api/auth/oauth/github/callback
```

Then set:

```bash
GITHUB_OAUTH_CLIENT_ID=<client-id>
GITHUB_OAUTH_CLIENT_SECRET=<client-secret>
GITHUB_OAUTH_REDIRECT_URL=https://<console-domain>/api/auth/oauth/github/callback
```

GitHub sign-in requests only `user:email`, uses the immutable numeric GitHub
user id as the external subject, and links an existing Lazu account only when
GitHub returns a verified email address. Google sign-in verifies the signed
OIDC ID token and nonce before using its subject and verified email.

### Starring the published source from the site

With `site.source_url` pointing at a GitHub repository, the star button in
the public header and on the landing page, and the console's Help and
support dialog, can
star it for a visitor without leaving the site.
A web page cannot star on its own: the visitor authorizes a GitHub App once,
in a popup, and the backend stars the repository with the token it is handed.
The token is used for that one request and never stored. This is a separate
App from GitHub sign-in on purpose, so sign-in keeps asking for `user:email`
and nothing else.

Register a GitHub App (Settings → Developer settings → GitHub Apps) with:

- **Account permissions → Starring: Read and write**, and no other permission;
- **Request user authorization (OAuth) during installation** checked;
- Callback URL `https://<console-domain>/api/source/star/callback`;
- Webhook unchecked (the App receives no events).

Then set:

```bash
GITHUB_STAR_CLIENT_ID=<client-id>
GITHUB_STAR_CLIENT_SECRET=<client-secret>
GITHUB_STAR_REDIRECT_URL=https://<console-domain>/api/source/star/callback
```

The button stars from the site once both the id and the secret are set and
`site.source_url` is a `https://github.com/<owner>/<repository>` link;
without them it links to the repository. The authorization page GitHub shows
names only the App's Starring permission.

The star count beside the button is the repository's public
`stargazers_count`, read from the GitHub API without credentials and cached
for ten minutes; a star made through the site is counted at once. Under
ten stars the button shows the action alone. The
backend needs outbound access to `api.github.com` for it.
Without it the button simply shows no count.

Also set `FRONTEND_BASE_URL=https://<console-domain>` so browser-facing links
and completed callbacks return to the console. If a redirect URL is omitted,
Lazu derives it only for localhost or requests received through a trusted
proxy; production deployments should set the redirect URLs explicitly.

If a custom deployment intentionally sends browser API requests to a different
registrable site instead of using the console's `/api` proxy, build the web app
with `VITE_REACT_APP_SERVER_URL` set to that API origin and configure
`SESSION_COOKIE_SAME_SITE=none` together with `SESSION_COOKIE_SECURE=true`.
Set `CORS_ALLOW_ORIGINS=https://<console-domain>` so the API allows that exact
console origin with credentials. In that mode the star callback moves with
the API too: register `https://<api-origin>/api/source/star/callback` on the
GitHub App and in `GITHUB_STAR_REDIRECT_URL`, because the start route sets
its state cookie on the API origin and the callback must read it back there;
the popup still returns to `FRONTEND_BASE_URL` afterwards. Do not use this
mode merely for subdomains; the console-origin callback above is simpler and
keeps the default `SameSite=Strict` protection.

The hosted production Compose file defaults this allowlist to
`https://lazu.ai`, which covers the console and the docs workbench (served at
`https://lazu.ai/docs`) calling `api.lazu.ai` directly. Self-hosted deployments and custom split-origin
deployments must override it with their own exact origins; do not use `*` with
credentialed requests. A same-origin console that proxies `/api` does not need
this variable for its normal browser calls.

Generic enterprise OIDC remains available through `OIDC_ENABLED=true`,
`OIDC_ISSUER_URL`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, and
`OIDC_REDIRECT_URL=https://<console-domain>/api/auth/oidc/callback`. Optional claim,
role-mapping, auto-create, and break-glass controls use the existing `OIDC_*`
variables exposed by the production Compose file.

## Config Schema

`config/backend/config.yaml` is the canonical schema reference. Production env
values should be injected through `.env` or deployment secrets, with
yaml placeholders such as `${DATABASE_URL}` kept in source-controlled templates.

Keep `CRYPTO_SECRET` stable for the lifetime of a database. Rotating or losing
it makes previously encrypted upstream credentials unreadable. If `/readyz`
fails after moving an environment, compare the database target, migration
state, `CRYPTO_SECRET` and `SESSION_SECRET` with the source deployment before
changing any stored credentials. `/api/status` proves that the process can
answer; only `/readyz` proves that migrations and required dependencies are
ready for traffic.

## Object Storage For Files API

`/v1/files` stores uploaded bytes in `artifact_storage`. The default config template maps Cloudflare R2 or any S3-compatible storage to:

```bash
R2_ENDPOINT=https://<account_id>.r2.cloudflarestorage.com
R2_BUCKET=lazu-user-files
R2_ACCESS_KEY_ID=<r2-access-key-id>
R2_SECRET_ACCESS_KEY=<r2-secret-access-key>
```

Create a private bucket in R2, create an R2 API token with object read/write/delete permissions for that bucket, then set those values in `.env` or deployment secrets and restart the backend. The backend uses `region: auto` for R2 through `config/backend/config.yaml`.

If S3-compatible storage is not configured, file upload, download, and delete return `503 storage_not_configured`; metadata listing still depends on the database but new uploads cannot succeed.

## First-Time Setup

1. Copy `.env.example` to `.env` and set `ROOT_PASSWORD`, `POSTGRES_PASSWORD`
   and `REDIS_PASSWORD`. For a deployment others will use, also set
   `SESSION_SECRET`, `CRYPTO_SECRET` and `FRONTEND_BASE_URL`, and fill `site`
   in `config/backend/config.yaml`.
2. Start the stack:

   ```bash
   docker compose --env-file .env -f platform/docker/docker-compose.yml up --build -d
   ```

3. On first start the gateway runs `/migrate` to create the Core and
   Telemetry schema, then `/migrate -command ledger-bootstrap` to open
   financial continuity (`LAZU_RUN_MIGRATIONS_ON_START` and
   `LAZU_BOOTSTRAP_LEDGER_ON_START`, both on in this compose file). On a
   running deployment both are no-ops. If the bootstrap refuses because Redis
   lost its ledger state, recover with `ledger-report` and `ledger-recover`
   before starting writers; it never guesses.
4. Open the console and sign in with `ROOT_USERNAME` / `ROOT_PASSWORD`.
5. Use `管理 / 设置` for operational values such as pricing, notices, ratios,
   toggles and the legal documents.

Deployments that run migrations as a separate release step leave both
variables off and run `/migrate`, then `/migrate -command ledger-bootstrap`
once, before the first writer starts.

When the hosted API and web console use separate domains, set, for example,
`FRONTEND_BASE_URL=https://lazu.ai`. GET/HEAD requests for the password-reset
callback `/user/reset` and the canonical wallet callbacks `/console/wallet`
and `/console/usage` redirect to the matching SPA routes while API paths and
unknown paths continue to return their normal responses.

## Upgrade path

Schema 40 requires unique model names among rows with `deleted_at IS NULL`,
including disabled entries. Spelling and case are preserved. Before upgrading,
check for conflicting names and resolve their intended catalog and routing
assignments. The migration stops on a conflict and leaves both rows intact.

```sql
SELECT lower(trim(model_name)) AS name, array_agg(id ORDER BY id) AS model_ids
FROM models WHERE deleted_at IS NULL GROUP BY 1 HAVING count(*) > 1;
```


Fresh databases initialize directly. Schema 16 and newer upgrade in one step.
For schema 15 and older, including a populated installation without a version
marker, run the **v0.7.297** migrator against both configured stores first.
Confirm both schema scopes have reached 39 before starting the newer release.
Back up the databases before upgrading. For schema 16 onward, the direct-upgrade
support window remains six months from each schema release.

### Settlement waiver integrity (schema 45)

Run the normal migration for both stores before starting the new binaries.
Core preserves waived settlement snapshots during the schema 42 lane rename.
For stores already upgraded, it restores the original group spelling only
when the original metadata hash and full waiver verification agree. A failed
repair rolls back the batch. Investigate the reported failure ID against
the pre-upgrade backup and preserve the original audit hashes. The migration
does not replay settlements or change balances.

### Route health summaries (schema 44)

Run the normal migration for both stores before upgrading the API and worker.
PostgreSQL adds `route_health_diagnostics` in Telemetry. No manual backfill or
new scheduler is needed. The minute worker fills missing diagnostic hours
gradually. Read paths use raw data for gaps, partial hours and stale workers.

The worker reuses a prefix of the open hour for up to five minutes and
rebuilds the hour at close. It rechecks the previous hour every five minutes and the one before
it every fifteen. The other 45 closed hours get daily reconciliation,
at most two per tick, prioritizing delayed submission corrections and
missing coverage. Unmarked historical changes may take a day plus queue time. Late
corrections can take a repair pass to appear. A worker restart discards the
in-memory prefix. Every half hour the worker expires health and diagnostic
summaries older than 30 days. This does not change log or financial retention.
Check `route_health_rollup_state.refreshed_at_ms` for freshness and worker
errors for failed repairs. The log statistics strip uses covered usage slices
when `DASHBOARD_ROLLUP_ENABLED` is on. Disable it to compare with raw reads.

## Changing Credentials

1. Edit `.env` or `config/backend/config.yaml`.
2. Recreate the backend and jobs containers with the updated environment:

   ```bash
   docker compose --env-file .env -f platform/docker/docker-compose.yml \
     up -d --force-recreate lazu-backend lazu-jobs
   ```

3. Verify that the recreated service is healthy at `/readyz`; test retained
   payment and email integrations from their normal operational workflows.

## Email verification across API replicas

Set `REDIS_VERIFICATION_CODE_ENABLED=true` on every API replica and give them
the same `REDIS_CONN_STRING` and stable `CRYPTO_SECRET`. If the deployment
uses `SESSION_SECRET` as its crypto secret, share that value across replicas.
With the bundled Compose file, set these on the backend service in a Compose
override. Single-process deployments default to in-memory verification.

Sign-in and sign-up codes, both proofs for email changes, and password reset
links expire after ten minutes. Redis keeps them valid across API restarts.
During a Redis outage, issuing and checking credentials pause. When enabling
Redis or upgrading from the older verification key format, users with an
outstanding code or reset link must request a fresh one after the cutover.

## Environment variables kept from earlier releases

These variables keep the names they had before Lazu. They stay as they are,
because renaming them would break existing deployments. Each takes effect at
startup.

| Variable                             | Default                       | Effect                                                                                                                    |
| ------------------------------------ | ----------------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| `LAZU_PROXY_SAFE_ERRORS` | `false` | For proxies that discard 502 or 504 bodies, send structured gateway JSON errors as 503 with the original status in `X-Lazu-Original-Status`. Preserve the request ID, error code and retry hints. Already-open streams keep their event format. |
| `REDIS_CONN_STRING`                  | unset                         | Redis URL. Unset, Redis is off.                                                                                           |
| `SYNC_FREQUENCY`                     | `60`                          | Seconds between reloads of options, channels, route health and the catalog from the database into memory.                 |
| `MEMORY_CACHE_ENABLED`               | `false`                       | Keeps channels in memory. Redis or PostgreSQL turns it on regardless.                                                     |
| `CHANNEL_TEST_FREQUENCY`             | unset                         | Minutes between automatic channel tests. A positive value overrides the console's monitor setting and turns the tests on. |
| `RELAY_TIMEOUT`                      | `600`                         | Seconds an outbound relay or webhook request may take. `0` or less means the default.                                     |
| `STREAMING_TIMEOUT`                  | `900`                         | Native stream idle seconds between generated outputs after the first output.                                              |
| `FORCE_STREAM_OPTION`                | `true`                        | Adds `stream_options.include_usage` to streamed Chat requests on channels that support it, so the upstream reports usage. |
| `GET_MEDIA_TOKEN`                    | `true`                        | Estimates prompt tokens locally when a streamed response carries no usage. Off, such a response bills no prompt tokens.   |
| `GET_MEDIA_TOKEN_NOT_STREAM`         | `true`                        | The same estimate for non-streamed responses. It applies only while `GET_MEDIA_TOKEN` is on.                              |
| `GENERATE_DEFAULT_TOKEN`             | `false`                       | Creates an API key for each new user.                                                                                     |
| `NOTIFY_LIMIT_COUNT`                 | `2`                           | Notifications of one kind a user can receive per window.                                                                  |
| `NOTIFICATION_LIMIT_DURATION_MINUTE` | `10`                          | Length of that window, in minutes.                                                                                        |
| `ERROR_LOG_ENABLED`                  | `false`                       | Writes relay errors to `ERROR_LOG_PATH`, or to `errors.jsonl` in the export directory.                                    |
| `MAX_FILE_DOWNLOAD_MB`               | `20`                          | Largest file or image the gateway fetches from a URL in a request.                                                        |
| `MAX_VIDEO_DOWNLOAD_MB`              | `200`                         | Largest generated video fetched from a provider.                                                                          |
| `SQLITE_PATH`                        | `lazu.db?_busy_timeout=30000` | SQLite file for local runs and tests. Deployments use `DATABASE_URL`.                                                     |
| `ENABLE_PPROF`                       | `false`                       | Serves Go pprof on `127.0.0.1:8005`, reachable from inside the container only.                                            |

## Model Benchmarks

Once a day, shortly after startup and then at 00:00 UTC, one API replica reads
OpenRouter's public model list (`https://openrouter.ai/api/v1/models`, no key)
and keeps the Artificial Analysis indices and Design Arena ranks of the
catalog's models in the `benchmark_snapshots` table. Model pages show them
with their sources. A failed read keeps the last good data and is retried the
next day. Set `OPENROUTER_BENCHMARK_SYNC_ENABLED=false` to turn the read off,
for example on a host without outbound internet access.

## Changing Operational Params

Change operational values directly in the console UI. These values are stored in the database `option` table and do not require a backend restart.

## Retired routes and settings

Consumption logs are always recorded. Bound their retention with
`LOG_RETENTION_DAYS`. Money in log messages uses USD. Media fetches and
notifications connect directly under the configured fetch policy. Relay
requests always apply channel model mapping and field policy.

The old community, ranking, playground and dashboard billing APIs have been
removed. Use the wallet for balance, `/api/usage/summary` for key usage,
`/api/log/self/tasks` for console tasks and `/api/data/dashboard/self` for
dashboard data. Use `/api/announcements` as the canonical announcement URL.

Before upgrading, export any historical `usage_data` tables you need in Core
and Telemetry with `pg_dump -Fc --table=public.usage_data`. Verify each dump
with `pg_restore` into an empty database. This release stops hourly exports
and leaves existing tables in place. The current dashboard rollups and CSV
export continue independently.

Deployments that enabled `SETTLEMENT_OUTBOX_ENABLED` must finish reconciling
outbox entries on v0.7.297. Check `settlement_outboxes` for rows whose status
differs from `resolved` before upgrading. Settlement failures and decision
refunds retain their own reconciliation jobs.

## Request content logging

`MODEL_LOG_ENABLED` defaults to false. Agree retention, access, deletion and incident ownership with your users before enabling content storage. Payloads can contain credentials or personal data even when transport headers are excluded. Use a private bucket, least-privilege credentials, encrypted volumes, audited backups and matching expiry of old versions and replicas. Keep raw exports out of ordinary logs and support tickets.

With `LAZU_CAPTURE_MODE` unset, the existing option still enables daily JSONL files and the agent session preview. Local JSONL cleanup uses the existing file-retention policy. An explicit mode suppresses both legacy writes. Previously written files remain on their original retention schedule.

| Mode | Behavior |
| --- | --- |
| `available` | Queue bounded encrypted frames locally. Continue service if the journal cannot keep up, count missing data and pause rollout until reconciled. |
| `packed` | Select complete request IDs for compact storage. Use the same availability policy as `available`. Unselected requests continue using that mode. |
| `durable` | Reserve a whole part before dispatch. Reject new eligible requests when admission or initial persistence fails. Sync observed chunks to local disk. This adds latency and write load. |
| `read_only` | Stop new captures, keep recovery, expiry, authorized reads and erasure working. Keep the same key, storage and upload settings. |

All writing modes require `MODEL_LOG_ENABLED=true`. Provide `LAZU_CAPTURE_KEY` as 32 random bytes encoded with standard base64 through a secret store. Keep the key stable across restarts and back it up separately. A new key cannot read old shards. Every process must see the same private export volume with file locking and atomic hard links. Set identical limits on API and jobs. The [Compose integrations example](../platform/docker/docker-compose.integrations.example.yml) passes through these options.

- `LAZU_CAPTURE_PROJECTS` accepts comma-separated internal project IDs. A writing mode requires an explicit list. Use `*` only to include every eligible project. Keep the same scope when switching to `read_only`. Denies in `LAZU_CAPTURE_EXCLUDE_PROJECTS` and `LAZU_CAPTURE_EXCLUDE_USERS` take precedence. Validate exclusions on both request and recovery paths. Use a single consenting test project first.
- Defaults are `LAZU_CAPTURE_MAX_MIB=512` per part, `LAZU_CAPTURE_DISK_MIB=8192` per shared volume, `LAZU_CAPTURE_QUEUE_MIB=64` and `LAZU_CAPTURE_SLOTS=64` per process. Budget separate worker and API memory, active buffers, compression, media verification and response assembly. Durable admission consumes the full part reservation until sealing. At the defaults, sixteen simultaneous durable reservations exhaust an otherwise empty volume budget. New capture pauses at 85% disk usage.
- Version 1 (`available` and `durable`) stores HTTP entity bytes after transport decoding, including ordered event data. Each encrypted part includes a manifest of observed lengths, completion and SHA-256 digests. Part zero covers the incoming request and written response plus each upstream exchange. Recovery workers may add parts. Acknowledged writes cannot prove client receipt. Process death can leave an incomplete prefix. Bytes in flight, failed writes, over-limit bodies and total volume loss are outside the durability guarantee. Never resend generation to fill a gap.
- `LAZU_CAPTURE_UPLOAD=true` uses the existing private S3 settings. Version 1 uses `archive/exchanges/v1/`. Leave it off for local-only retention. A successful upload requires conditional creation, metadata verification and a matching ciphertext readback before local release. Include readback bandwidth, requests, private storage and read/export verification in cost estimates. Maintain one scheduled retention owner. In split deployments without an external scheduler use `LAZU_JOBS_SCHEDULED_MAINTENANCE=true` on one long-running jobs process only. This also starts the other scheduled maintenance tasks. Review their configuration first.
- `R2_ARCHIVE_RETENTION_DAYS` defaults to 180 days for legacy content, independently of log retention. Optionally set `LAZU_CAPTURE_30D_FROM=YYYY-MM-DD` to cap **new** version 1 partitions at 30 UTC calendar days from that day inclusive. Keep the cutover date fixed on all readers and retention workers even after rollback. Earlier partitions keep their existing deadline. Version 2 always uses the shorter of 30 days and the configured window. A UTC partition is inaccessible at the start of its expiry day. Physical removal follows the scheduled sweep. Inspect and export require a retained ownership log. Root access is audited before `GET /api/log/capture/{request_id}?parts=1`, `POST /api/log/capture/{request_id}/export/{index}?part=0` and `DELETE /api/log/capture/{request_id}`. GET returns metadata only. Verify downloads against their SHA-256. DELETE covers all parts, with tombstones preventing recovery from restoring deleted content. A canonical request ID still allows audited erasure after its log expires. Keep owner metadata as long as content for legacy aliases. Retry an unavailable delete after the volume or object store recovers. Separately enforce expiry on backups and the user-file service.
- Monitor lost or rejected captures, upload failures, oldest ready age, queue bytes and remaining disk daily. Estimate hours of outage tolerance from free budget divided by measured net growth per hour. An upload stopped for 15 minutes triggers a backlog warning on the next monitoring interval. Inspect storage, restore connectivity, then verify remote digests and falling backlog before increasing traffic.

### Compact exchange storage

Upgrade API and jobs together with their current settings before selecting `packed`. Use one shared local volume supporting SQLite WAL, file locks and directory sync. A network filesystem or separate container filesystems cannot coordinate these writers. Run exactly one maintenance owner. A split API hands uploading to jobs. Keep both services on the same key and policy.

- Set `LAZU_CAPTURE_PACK_PERCENT` explicitly from 1 through 100. A stable hash of the gateway request ID covers all parts. The same percentage on a request-scoped delivery rule selects the same bucket within its eligible population. Project overrides remain separate. Use `available` to stop selecting new packs while draining existing ones, or `read_only` to stop all new captures. Leave the catalog and key in place. Do not revert to a binary that cannot read packs.
- The request path only queues bounded copies for selected requests. Background workers combine observed events into a final JSON result per side or an explicitly incomplete prefix, including tool calls and reasoning where available. They retain up to 16 KiB of raw data around a protocol failure. Normal SSE envelopes and timing between events are discarded. `folded_json` digests cover that representation. `observed_bytes` measures the wire entity. Treat a fault fragment as sensitive content.
- One manifest describes the request part. Ordered, project-scoped references preserve repeated message, tool and image positions within a UTC day. The original request can be exported with its exact spelling, whitespace and inline media. A URL stays a URL. No extra fetch is performed. Referenced files require an independently observed artifact to recover their bytes. Compare the export with the reported digest. An index lookup alone cannot prove every remote page is still readable.
- The background writer syncs a group after at most one second of collection or sooner on size or count. A process crash before the final commit may lose the request. Distinct content blocks can be written earlier. Never replay a request to reconstruct an incomplete record. The local SQLite catalog indexes encrypted, independently compressed pages, with no plaintext bodies in the catalog.
- Seal at roughly 128 MiB, 15 minutes from creation or 65,536 entries, whichever comes first. Allow space for the final group and encrypted footer. Jobs publish sealed packs in dependency order to `archive/exchanges/v2/`. Each pack uses one conditional PUT with a content checksum and a signed metadata check. The first and every hundredth thereafter also get a complete ciphertext readback. Failed verification retains local bytes and blocks publication of later packs. A fresh read-only volume with the original key can rebuild the published index from remote footers. Preserve the original volume for unpublished data.
- `LAZU_CAPTURE_RESERVE_MIB` withholds part of the disk budget for active work. `LAZU_CAPTURE_FREE_MIB` protects free space for other services. Both default to zero. Include the index, open packs, legacy files, memory for assembling active streams, and any in-flight work when sizing the volume. The queue and the background working buffers each have a byte budget. For 100% packed storage the slot limit can be raised to 1024 after load testing. Other modes allow up to 512. Reduce it before rollback.
- Compare `capture.pack.observed_bytes` and `capture.pack.logical_bytes` over the same process lifetime. Both count client and upstream bodies including aliases once per observation. The first counts received bytes, the second counts bytes after folding and before deduplication or compression. Neither counts a fault fragment again. Missing captures are excluded. Track `capture.pack.partial_bodies` and `capture.pack.fault` separately. Use the actual sealed object sizes to measure storage after deduplication, including encryption and index overhead. Allow pending writes to drain and account for process restarts.
- A deletion blocks lookup and export across all parts with a persistent tombstone. Bytes shared with other requests remain encrypted until their partition expires. If individual immediate physical erasure is required, choose an appropriate storage policy before enabling shared packs. Set the same or shorter retention on replicas and backups. Recheck restored data for tombstones before enabling access.

### Upgrading to schema 50

1. From schema 49, stop API, callback and job writers and run `/migrate -command schema` against Core and Telemetry. PostgreSQL adds nullable text columns `logs.ro_reasoning_kind` and `channel_probe_result.reasoning_kind` without defaults and appends `reasoning_kind` to the `routing_outcome` view. Allow for a brief metadata lock on the partitioned tables.
2. Run `/migrate -command schema-check -expected-version 50`, then start the matching API and jobs with `LAZU_MIGRATION_MODE=validate`. Old writers can omit the columns, but version 49 binaries cannot restart after the version advances.

No schema 50 prefill or speed rebuild is needed. Historical and unclassified rows retain NULL and use the previous speed calculation. For new streams, full reasoning counts toward speed over the whole output span. Summarized, hidden or unrecognized reasoning requires a token split and answer timing to measure the answer alone.

If starting from schema 48, first run the new image's `/migrate -command schema49-prefill` online while version 48 is serving. This prepares the columns used by the speed queries and rebuilds retained stream metrics for schema 49. Rerun if interrupted. The stopped schema step above finishes recent and changed hours.

### Upgrading to schema 48

1. While version 47 is still serving, run the new image's `/migrate -command schema48-prefill` against the same PostgreSQL Telemetry database. It builds three log indexes concurrently on each partition, attaches them to the parent, builds the client index concurrently on the unpartitioned hourly slices table and fills refund totals from retained logs. Allow time and disk space for the index builds and history scan. If interrupted, rerun the command before stopping writers.
2. Stop all API, callback and job writers. Run `/migrate -command schema` against Core and Telemetry. It adds export jobs and schedules to Core, finishes any missing indexes and recomputes refunds from one day before the prefill started, rounded down to the hour. Without a completed prefill, the stopped step builds the indexes directly and reads all retained refund history.
3. Run `/migrate -command schema-check -expected-version 48` before starting the matching API and jobs with `LAZU_MIGRATION_MODE=validate`. Version 47 binaries cannot restart against schema 48. Keep a compatible rollback build.

Set log retention to at least 32 days for monthly row exports and allow additional days for downtime. Configure the same artifact store on both processes, provide temporary disk space for exports, and run the jobs process or the all-in-one API. When artifact storage is disabled or S3 settings are incomplete, the API and workers must share the private `usage-exports/` directory under `data.dir` with read and write access. Keep it outside any public static file serving path.

### Staging delivery changes

Apply the additive schema migration (version 47) before starting new writers. Upgrade both API and job readers with rules off, verify existing task recovery and only then enable [delivery rules](GATEWAY.md#delivery-plans). Keep proxy buffering off for SSE. Set proxy and client timeouts for the longest supported synchronous wait, and test cancellation propagation. Compose allows 120 seconds for API termination and 90 for jobs. Leave time for readiness withdrawal, HTTP drain and writer shutdown within those windows.

First replay recorded fixtures offline. Use a shadow group, then a small explicitly approved sample. Increase through 1%, 5%, 25% and 100% for each qualified combination. Compare success on the first send, final delivery, interruption, cancellation, output timestamps, total latency percentiles, cost per success, unknown costs, usage gaps, SQL/Redis load, memory, disk and archive backlog. Stop a group on duplicate submission or charge, incomplete success, missing fields, leakage, lost content or crossed resource limits.

For rollback, disable new rules, let active requests finish and keep compatible recovery and financial consumers running. Wait for all affected tasks to reach terminal state before reverting readers. A version 46 binary fails its schema check on version 47. Keep a compatible build for rollback and never reset the version marker. Rehearse a version 46 restore only against an isolated pre-upgrade test snapshot with matching queues. Use `read_only` to stop capture. Do not downgrade an active volume, clear a ledger, drop columns or remove an encryption key as part of rollback.

## Retention And Disk Maintenance

Database request logs are retained for 30 days by default. Override this with `LOG_RETENTION_DAYS` and restart `lazu-backend` and `lazu-jobs` if your deployment needs a different window. Keep the value large enough for support and billing investigation, but small enough to prevent the `logs` table from growing without bound.

Set `LOG_RETENTION_INTERVAL_HOURS=24` so the cleanup runs daily from the application process. Do not install a separate SQL cron/timer for the same tables unless you intentionally disable application-managed retention.

Prune Docker images and build cache separately from application data, on a
schedule, and never prune volumes: PostgreSQL and Redis keep their data there.
For example, a daily `docker image prune -a --force --filter "until=168h"`
and `docker builder prune --force --filter "until=168h"` remove only what is
unused and older than seven days.

### Statement cost observations

The API and jobs slow-query task also emits `sql_cost` log records every
ten minutes. These rank GORM callback wall time, including waits and nested
work. They are not database CPU measurements. Compare calls, total_us and
peak_us for the same role and template ID. The ID hashes statement text
before parameter binding. Text changes, including list lengths, can split
a shape. No SQL text or parameter values enter these cost records.

The process keeps at most 2048 shapes per window. Overflow counts discarded
calls. Logs include the top 20 by total, peaks of at least one second, and
new or doubled costs totaling at least one second. Redis retains the last
window per role for one hour across releases. A missing baseline yields
unseen. Multiple replicas sharing a role can replace each other's baseline.
Mean comparisons require five calls on each side. Verify traffic and window
length before attributing a change to a release. Migrations explicitly marked
expected, direct driver calls and queries outside these processes are excluded.
The separate slow-query email threshold and lease are unchanged.
