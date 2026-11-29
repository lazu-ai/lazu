# Console System — G2

**Status: LOCKED (G2 · 2026-11-29)**
**Canonical registry:** [BRAND.md](../BRAND.md)

## Locked G2 console architecture (2026-11-29)

G2 console specification (`宽广通透 × 轻发丝线建筑结构 × 清亮青绿证据`).
Applies to `/console/*` and shares `:root` tokens in `brand/tokens/colors.css`
and `brand/tokens/ui.css` with public web and Docs.

### 1. Shell, spacing & radii

- **Pure-white main canvas (`#FFFFFF`) & whisper-light sidebar (`#FAFAFA`).**
  No grey wash behind cards. The left sidebar is fixed at `212px` with a single
  `1px solid #E5E7EB` right hairline; the active item uses a subtle neutral/teal
  tint + bold ink/teal text (zero left accent stripes).
- **Centered breathing room.** The main content column is centered with
  `max-width: 1120px` and generous horizontal padding (`32px 48px–64px` on wide
  desktop), so dense telemetry never stretches edge-to-edge across 1440px+
  displays.
- **52px ultra-light global ecosystem topbar.** Full-width `52px` bar with a
  single `1px solid #E5E7EB` bottom hairline: left holds the Seal lockup +
  project/workspace switcher (`Personal / Workspace ▾`); center/right holds the
  compact `⌘K` search pill, direct cross-surface links (`模型目录 / 文档 / 控制台`),
  quick balance readout, theme/language icon buttons, and account avatar.
- **Crisp radii.** Controls, buttons, inputs and segmented segments use `6px`;
  KPI cards, summary cards and data tables use `8px`; centered dialogs, popovers
  and menus use `10px`.
- **Two-tier border discipline.** 90% of cards and tables use `1px solid #E5E7EB`
  (dark `rgba(255, 255, 255, 0.10)`) with whisper shadow `0 1px 2px rgba(0,0,0,0.03)`;
  only active focus or highlighted selection upgrades to `1px solid #111111`
  (dark `rgba(255, 255, 255, 0.28)`).
- **1:1 isomorphic dark mode (`#000000`).** Main canvas `#000000`, sidebar
  `#050608`, cards `#08090C`, dialogs `#111318`, hairlines `rgba(255,255,255,0.10)`,
  primary buttons inverted `#FFFFFF` fill / `#000000` ink, emerald-teal charts
  brightened to `#2DD4BF` / `#14B8A6`.

### 2. Console overview (`/console`)

Spacious three-tier operational rhythm for the workspace plane (plus platform
KPI/revenue/funnel views for administrators):

1. **Page head & controls:** Single-line Geist 700 heading + one-line caption
   on the left; compact timezone pill, filter button, and time-range selector
   (`24 小时 / 7 天 / 30 天 / 90 天 / 自定义`) on the right. Comparisons are
   against the previous equal range. Counts always compact to `k / M / B`
   (`components/ui/metric-format.ts`). Peer view underline strip (`总览 / 用量趋势 / 按模型`)
   directly beneath the head.
2. **Conditional `NeedsLine` notice (hidden when healthy):** Renders only when
   real data hits an actionable threshold (e.g., estimated runway < 7 days or
   success rate < 99%). White card with `1px #111111` ink border, semantic icon
   + title colour only, and one direct action button (`前往充值` / `查看失败请求`).
   Zero standing "All systems healthy" banners.
3. **Row 1 — Five compact inline-sparkline KPI cards (5-column grid):**
   `总花费` · `可用余额与续航` · `请求数` · `Token 总量` · `缓存命中率`（or
   `成功率` when errors are present）. Each card carries a muted label, bold
   tabular figure (`Geist 600–700`), an inline micro-sparkline on the right, and
   a previous-period delta below.
4. **Row 2 — Two side-by-side summary cards:**
   - **Top API Keys** (ranked keys with masked prefix, token/spend readout,
     and `查看全部 ›` link to `/console/token`).
   - **最近 Agent 会话** (recent coding/agent sessions with
     `subagent / compact / review` mono tags, turn count, cache ratio, and
     `查看全部 ›` link to `/console/usage?tab=sessions`).
5. **Row 3 — Vibrant emerald daily usage chart:** Full-width clean card with
   emerald-teal (`#00B686` / `#0D9488`; dark `#2DD4BF`) vertical bars, hover
   tooltip with exact date/spend/tokens/requests, and `按模型明细 ›` link.
   Only failure rates use danger red.
6. **Zero-request empty state:** When a new workspace has 0 requests, replace
   empty KPI/chart noise with a focused obsidian (`#090A0D`) quick-connect
   callout (`base_url` + one-click API Key creation + copyable cURL/SDK snippet).
7. **Platform admin overview:** Retains service quality (success rate, red
   below 99%), revenue/cost/gross margin, user growth & new-user funnel
   (注册 → 首个请求 → 首次充值), worst-first model success list, and top-up
   ledger inside the same G2 pure-white / pure-black surface grammar.

### 3. Usage & Logs (`/console/usage`) — three distinct peer views

Keep Lazu's real operational separation of synchronous API calls, multi-turn
Agent sessions, and asynchronous multimodal generation tasks as three distinct
underline tabs:

1. **`API 调用` (`/console/usage?tab=requests`):**
   - Retains the M3 + L1 + S1 contract below (lane tag beside model, `输入 → 输出`,
     `用时 · 首字`, inline expandable usage record with F2 billing ledger & S1
     official savings, zero raw-data toggle).
   - Pure-white surface, compact traffic histogram above the ledger, and
     high-contrast obsidian (`#090A0D`) inline expanded usage record block
     (expanding inline beneath its row — never a side drawer). Supports a calm
     double-rail filter layout (`56px` slim icon rail + `224px` facet filter
     column) when inspecting deep-filtered logs.
2. **`Agent 会话` (`/console/usage?tab=sessions` → `/console/usage/sessions/:id`):**
   - Dedicated view for multi-turn coding/agent sessions.
   - Summary KPI row (`活跃会话数` / `总轮次与子代理` / `缓存命中率` / `相对官方节省`).
   - Session table preserves real Lazu domain facts: first-prompt title, model +
     mono workflow tags (`main`, `subagent`, `compact`, `review`), retried /
     failed state badges, turns & inline activity sparkbar, cache hit ratio,
     cost & S1 official saving. Clicking a row opens the full-page session
     swimlane & thread detail (`/console/usage/sessions/:id`).
3. **`生成任务` (`/console/usage?tab=tasks` / async media & files):**
   - Dedicated view for asynchronous video, image, and uploaded files.
   - Segmented type filter (`全部 / 视频 / 图片 / 上传的文件`).
   - Four accounting summary cards aligned to real async settlement contracts:
     `进行中任务` / `已完成` / `预扣冻结 (hold)` / `实扣与退款 (charge / refund)`.
   - Conditional `expiring_soon` warning banner when artifacts approach the 48h
     retention deadline (white card + ink border, semantic icon/title only).
   - Media-first table/rows with real aspect-ratio thumbnails, prompt & model
     metadata, exact `hold` / `charge` / `refund` micro-USD accounting,
     expiry countdown, and direct download/retry actions.

### 4. Phase-1 unchanged console pages

Per owner decision (2026-11-29), the following console pages keep their current
locked layouts and interaction contracts unchanged during Phase-1 G2 rollout
(inheriting only shared G2 colour/radius tokens):

- **API Keys (`/console/token`)** — governed by [api-keys.md](api-keys.md).
- **Wallet (`/console/wallet`)** — governed by "Locked wallet" below.
- **Model Health (`/console/health`)** — governed by "Locked model status cards · C′" below.

## Core interaction invariants

1. **Shared primitives only.** Shared UI components in `apps/web/src/components/ui/`
   remain canonical; pages compose them instead of creating private button,
   modal, table or field systems.
2. **Selection.** Uses only subtle background, weight and foreground — never
   left accent stripes, rails, brackets or arrows.
3. **Zero side drawers (no exceptions).** Editing and detail tasks open as
   centered dialogs; one-to-three-field edits may expand inline. On phones
   (`< 768px`) dialogs become bottom full-screen sheets, never a panel sliding
   in from a left or right edge. Read-only detail belonging to exactly one row
   (e.g., a request usage record in Usage & Logs) expands inline beneath that
   row so the reader keeps their scroll position. Irreversible or
   permission-changing actions require explicit confirmation.
4. **Motion.** Direct and restrained (`120–180ms` ease, zero bounce), respecting
   `prefers-reduced-motion`.
5. **Silent scroll.** Scroll containers paint no scrollbar — no thumb, no track,
   no reserved gutter. Wheel, trackpad, touch, keyboard and `scrollIntoView`
   work normally. The single implementation is the `*` rule at the end of
   `brand/tokens/ui.css`; components must not redeclare `scrollbar-width` or
   `::-webkit-scrollbar`. Scrollable regions signal depth via cut-off rows,
   footer counts, or sticky headers.

## Locked dialog and control base

Rules enforced in `components/ui`:

1. Buttons have no default look. `Button` requires `variant`; leaving it out
   is a type error. In a dialog footer the right-most button is the ink
   primary and the way out sits to its left. A destructive confirmation is
   solid red (`danger`); the entry that opens it is red text on white.
2. Menus and popovers are one clean surface: `10px` overlay radius, a `1px`
   hairline, `4px` inset, `6px` rows, the picked row tinted evidence teal with
   the check at the right. A popup portalled to body carries its own control
   recipe class. Never a pill.
3. One switch: a 36×20 track, evidence teal when on, 18% ink when off, a
   16px white knob. Radii follow G2 tokens: control `6px`, card `8px`,
   overlay `10px`.
4. A dialog is three bands. Header and footer are pinned and only the body
   scrolls; the dialog is at most 86vh tall. Every `Modal` gets this; no
   page has to opt in.
5. Picking something from inside a dialog swaps the dialog's page and comes
   back with the form as it was. A second dialog is never stacked over the
   first, except an explicit confirmation of an irreversible step.
6. Empty: when the reader can act, a dashed slot with one button; when they
   cannot, one sentence. An empty table shows no header row.
7. Load failure inside a surface: a white card with one ink line, a danger
   icon and a danger title, the retry at the right. The state shows only in
   the icon and the title colour.
8. Phones: one breakpoint, 768px. Below it every dialog is a sheet from the
   bottom edge with a 44px close in the top-right corner and no drag handle;
   two footer actions share the bar a third and two thirds, 44px tall.

## Locked console information architecture

1. The five primary user tasks are Overview, API Keys, Usage & Logs, Wallet,
   and Personal Settings. The Models catalog remains a workspace navigation
   entry, and external Docs remains reachable regardless of module flags.
2. Wallet owns balance, period spend, daily reconciliation from the
   authoritative wallet ledger, Stripe top-up, and top-up history.
3. Usage & Logs owns `API 调用`, `Agent 会话`, and `生成任务` as peer underline
   views.
4. Personal Settings owns profile, sessions, preferences, and the effective
   access summary.
5. Platform-admin navigation lives in the bottom sidebar menu (role-adaptive,
   not collapsed into the five user tasks; navigation disclosure only, not a
   tenant-scope switch).

## Approved production references

- Signature layer: `apps/web/src/styles/yunmu.css`
- Console shell: `apps/web/src/components/layout/PageLayout.tsx`
- Canonical tokens: `brand/tokens/colors.css`, `brand/tokens/ui.css`,
  `brand/tokens/data-viz.css`

Organization and member management must not claim working impersonation,
membership or budget controls until registered backend contracts exist.

## Locked customer account ledger (2026-09-02)

The selected surface is a customer ledger plus one account detail dialog
(centered dialog since 2026-11-19, per rule 7; replaces the earlier drawer),
not a new organization profile route. Platform members are excluded from the
customer cohorts and remain under Settings › Accounts & access. All six facts
are real server-side filters; search deep links resolve an exact username or ID.
The detail dialog preserves the ledger position, supports adjacent-account
navigation and links back to the existing Key Inspector, Wallet and Usage & Logs
surfaces. Price factor and cumulative top-up are shown as evidence from existing
contracts. Tier, balance, access and role changes use the registered endpoints;
destructive or permission-changing actions require confirmation.

**Account detail dialog (2026-11-20).** The drawer is replaced by one
centred dialog, 1160 px wide, laid out in two columns:

1. The left column is 380 px on a faintly tinted ground. It holds the avatar
   with previous, next and copy-link, then the name, email and last activity,
   and badges for role, status and low balance. One row follows per setting
   (余额, 专属折扣, 速率, 接入地址, 显示名称, 备注): label, value, a caption,
   and one text action. That action opens the row's fields on a quiet panel
   in place, with 取消 and 保存. The account actions sit at the column's foot.
2. The right column is the last 30 days: three figures, a bar per UTC day
   whose tooltip gives requests and errors, and spend by model. Tabs follow
   for API Keys, the ledger and sessions. An order still waiting for payment
   is a tinted row at the top of the ledger with 补单, which confirms the
   amount, method and order number before crediting.
3. A rate row carries a gauge of the 30-day peak against the effective
   limit. The gauge is warning-coloured from 60 % and danger-coloured from
   90 %.
4. On a phone the dialog is a full-screen sheet and the columns stack.

## Locked settings surfaces (2026-08-27)

The selected production direction is option 1 for both personal and platform
settings, with the `松` key/value spacing preset. Platform settings use option
B. The rules below are
the canonical production constraint.

1. A settings row reads `label | value + actions | explanation`. The action is
   part of the value cluster and stays adjacent to the value; it is never
   pushed to the far edge of the page. Platform settings ship a
   `minmax(240px, 280px)` label column and a 36px gutter at >=1180px — set on
   `.settings-page` in `console-review.css`, over the 240–300px / 40px
   defaults `settings-surface.css` keeps for personal settings — which is
   what the value column needs before a switch plus a template preview starts
   wrapping; below that the explanation stacks under the label in two columns,
   and below 640px everything reads as one column (rule 5).

   Platform settings does not opt into the 868px form cap. It was capped for a
   while, and the three-column row does not fit in 868px — the explanation
   landed about 600px from the label it explained, which is what the 2026-09
   audit filed against the page. The fix that landed then forced two columns at
   every width instead, which pushed every control into a lone column against
   the right margin. Releasing the width is what makes the locked order work.

   Personal settings keeps the stacked pair: it is narrower and its
   explanations are longer.

   2026-10-01 refinement (personal settings only): one 760px column, head
   included, rows `label + explanation | value + action` (`1fr | 288px`) at
   every width above 640px. Three cards — 账号 (username, email, password,
   linked sign-ins), 邮件 (balance alert, weekly report + preview, product
   updates, send time zone, one footnote for the mails that always go out) and
   数据 (request-IP logging, delete account as an outlined row). A missing
   email is said once, as a notice above the cards. Every switch saves when it
   flips. Retired from the page because they repeated the top bar or held no
   choice: language, theme, current session and its logout, the access token,
   role and permission rows, the always-sent rows and the per-user
   unpriced-model opt-in (now an operator decision; the gateway refuses
   unpriced models for everyone).

2026-09-13: the settings groups render as one card each, with the group's
deployment status as a band under its header and a floating unsaved-changes
pill. Retired from the surface: `Notice` (nothing requested `/api/notice`;
announcements own that job). `DataExportDefaultTime` stays — the dashboard reads
it for its first bucket size, offered as hour, day or week only.
Consumption logging is always on. The retired hourly usage export has no
switch. The dashboard reads its own rollups.
`QuotaRemindThreshold` folds into `email_setting.low_balance_threshold_usd`,
which the gateway reads for low-balance mail. A startup migration carries the
old value over. `PasswordLoginEnabled` stays off the surface: its option row is
deleted at startup with the retired GitHub OAuth keys, so a switch would
silently revert.
2. Explanations use the muted text token on a solid surface. Inline changes
   expand inside the row they affect. Destructive or invalidating actions use
   restrained warning/danger treatments and explicit confirmation rather than
   a permanent red slab.
3. Personal settings group profile, authentication, sessions, preferences and
   dangerous account actions on the same row system. A login method may only
   be presented as available when its account prerequisite and deployment
   capability are both true.
4. Platform settings are grouped by administered object into four tabs:
   Accounts & access, Billing, Models & upstreams, and Observability.
   Legacy query values redirect to the canonical tab so bookmarks remain
   valid. A setting has one owner; duplicate forms for the same option are not
   allowed.
5. Below 640px the fixed desktop columns collapse to one reading column in the
   order label, value/actions, explanation. Fields and confirmation controls
   wrap within the card; the desktop measurements must never cause horizontal
   clipping on a 320px viewport.
6. Billing owns money policy and nothing else, in the order a payment moves
   through the system: how money arrives (signup grants), how a
   request is charged (pre-consumed quota, USD-only amounts), when the gateway
   refuses (low-balance reminder threshold), and how the user is told (receipt
   and pending-payment mail). Per-model prices are Model Operations, not
   Billing — a price is an attribute of the model it belongs to. Anything with
   its own lifecycle (a record that is created, prioritised and expires, such
   as a pricing adjustment) is an operations object with its own workbench,
   never a settings form. Credentials supplied by env or yaml are deployment
   state, not settings: when a page reports them it is as one status line,
   never as read-only form rows. A status line is added only where the reader
   can act on it — Billing carries none (2026-09-13, owner decision): "Stripe
   connected" changed nothing the page lets anyone do, while the mail group
   keeps its line because it carries the test-send action and the probe group
   keeps its line because an env override silently owns the controls below.
7. Account tiers are rate policy, not billing. They live under Accounts &
   access as "速率与等级". The word 档位 belongs to Model Operations' outward
   price lanes (直连 / 便宜) and must not be reused for account levels.

## Locked list rows (2026-08-28)

One record in a list is one measurement, and it is the same measurement in
every console list. Before this rule six specs coexisted — the shared table at
`9px 12px`, model operations at `10px 15px`, announcements at `11px 14px`,
wallet at three of its own (`10px 16px`, `14px 18px`, `16px 20px`),
organizations at `13px 17px` — and not one of them landed on the spacing
scale, so the same kind of row looked slightly different on every page.

1. A list row is `var(--lazu-row-padding-y) var(--lazu-row-padding-x)`, which
   is `space-3 space-4` (12px / 16px). Values are `--lazu-row-text` (13px);
   column headers and secondary text are `--lazu-row-label` (12px). This
   applies to organizations, wallet, usage & logs, API keys, model operations
   and announcements alike.
2. Pages do not restate these numbers. They come from the shared table styles
   in `apps/web/src/styles/ui.css`; a page that needs a list renders the
   shared table rather than hand-rolling padding.
3. Settings rows are not list rows. They keep the label column and gutter
   locked in the settings surface rules above (rule 1), and are unaffected.

## Locked model status cards · C′ (Phase-1 unchanged)

Every model runs on its actual lanes (`stable` / `eco`), backed by different
upstream pools; stability is presented per lane everywhere it appears (inline on
the Models catalog and as cards on `/console/health`).

- **One card per model** with each actual lane's status, seven-day availability,
  history and figures in its own block. Three columns on desktop, two below
  1100px, one on phones; cards keep their intrinsic height. Model families stay
  expanded in fixed order.
- **Probe & cell semantics:** A probe is a small request of the lane's own kind,
  counted with customer traffic. Each cell holds only what was measured inside
  its own slice (never carried forward); slice duration comes from the response
  (`bucket_seconds`, normally 2h; 6h for images). A lane's status colour is the
  router's live breaker verdict, never a window-percentage threshold. Broken
  outputs count against availability. `暂无数据` means no evidence, not healthy.
  Upstream pool / vendor shares and uncheckable hatched cells are admin-only.
- **Per-kind metrics:** LLM (`可用率 · 首字 p50/p95 · 输出 tok/s`, plus `截断`
  only at `>= 2%` with warning emphasis); Embedding/rerank/audio (`可用率 · 延迟
  p50/p95`); Image/video (`可用率 · 生成耗时 p50/p95`); Search (`可用率 · 响应
  p50/p95`, per provider, no lane).
- **Single-lane & status display:** Single-lane models omit redundant lane
  labels; discount-only models say `仅 Agent 专线` once in the card head.
  Healthy families omit their summary; healthy lanes may use the shared healthy
  shape with screen-reader-only text while degraded/down keep visible words +
  distinct shapes.
- **Data marks & keyboard:** Heat cells, lane dots and legend swatches use
  `--lazu-radius-datamark`. Each timeline is one Tab stop (`Left/Right` and
  `Home/End` inspect slices, `Escape` closes detail).

## Console type (G2)

The entire console uses one sans face (`Geist` + system CJK); `Instrument Serif`
is never used in console headings or figures.

- Page titles: Geist 600–700 at `--lazu-console-heading-size` (26px),
  letter-spacing −0.025em, consistent across desktop and phones.
- Display money (overview cards, usage spend, payment record, wallet balance):
  Geist 600–700 with tabular figures and letter-spacing −0.025em (−0.035em at
  44px+). Amounts too long for their column scale down rather than wrapping or
  clipping.
- Mono (`IBM Plex Mono`) stays for identifiers, prices, code and chart axes.


## Locked model detail (2026-11-19)

A model opens from 模型运营 as one centered dialog, up to 1080px wide (a
full-screen sheet on a phone), with no tabs.

1. **The head names the model**: a 40px ink tile with the maker's initial,
   the model name with its 在售 / 未上架 badge, and maker · family · release
   date under it. Previous, next, copy name and close sit on the right.
2. **资料 reads as an overview**: four figures in 20px (上下文, 最大输出,
   知识截止, 官方价), each badged when it did not come from models.dev
   (本站改过, 推断, 待确认) and captioned with the upstream value when the sync
   disagrees; then rows of pills for 输入 → 输出 and 能力, unsupported
   parameters as struck, dashed pills, and the official cache price.
   编辑资料 replaces the body with the form (board Model C): sections
   规格, 输入与输出, 能力, 接口 (read-only; endpoint paths folded), 上架,
   名称与厂商 and 介绍 on the left; on the right the model as the 模型 page
   shows it (the same facts component) and 本次修改, one line per changed
   field. One footer: 删除模型 on the left, 取消 and 保存 N 处修改 on the
   right. Everything saves in one request.
3. **线路 are cards side by side**, two to a row (one on a narrow screen):
   the lane name with 跟随官方价 or 固定价, input, output and margin in 28px,
   a caption with cache prices, the pool's cost and the ratio, then the
   sources: name and state on one line, 48 hours of thin bars with role,
   weight and latency under it. 改价 opens the card's price and weights in
   place, with 取消 / 保存 at its foot; saving still shows the before/after
   confirmation.
4. **The dialog has one height** from the first frame. It opens from the
   ledger row at once; the lane cards are grey blocks until prices load.
5. The dialog never explains itself in sentences: figures, badges and labels
   only.

## Locked page-UX revision (2026-10-14)

Five shared rules, then the pages built on them.

1. **One page head.** Every console page's title sits at the same place —
   12px / 16px insets inside the content column (290px from the window edge
   at 1440), 10px under the top bar (86px), set as in
   [Console type](#console-type-2026-11-21) at `--lazu-console-heading-size`. Actions align to the title's bottom and
   never push it down. The overview's own head and the Models page use the
   same geometry.
2. **Two switch controls.** Peer views (a different block of content) use the
   underline strip in the page head — ink label, 2px `--lazu-evidence`
   underline. Filters on one table use the segmented box — a 4% ink track,
   the picked segment a white sheet with a hairline, 10px / 7px radii. Solid
   ink pills and bare text pills are retired.
3. **Notices on the paper.** In-page notices — including the health page's
   banner — are white with one `--lazu-notice-edge`; the state is carried by
   the dot / icon and the lead's colour only.
4. **Empty answers.** An actionable empty state is a dashed slot with its one
   action in the place the content will take; a non-actionable one is a single
   plain sentence. No header row over nothing, no skeleton that never resolves,
   no row of empty health cells. Tables reserve a page of rows only while the
   page is in flight.
5. **Theme switch.** Two monochrome icon segments in the segmented box; 150ms
   direct ease, no amber, no glow, no spring.

Pages: the overview's chart reads the latest bucket out beside its legend and
shows the tip only on hover; Models and model status lay out one grid per kind
with the maker on each card; the wallet without a payment method shows a
contact slot in the top-up's place; usage keeps one filter row (time · lane ·
search · 筛选) with removable chips and its four views on the head strip;
platform settings rows share one control column so every explanation starts at
the same x; the phone shell shows only the page name, service status and
updates in its top bar, and its tab bar uses the sidebar's names.

## Locked wallet (2026-11-19)

The wallet has two peer views on the page head's underline strip: 充值 and
账单. Both read from the authoritative wallet ledger and the account's own
top-up orders.

1. **充值 is two cards side by side** (stacked on a phone): a 360px balance
   card (the balance as the one large figure, a 余额偏低 warning badge when it
   is under the account's low-balance threshold, and the account's own
   low-balance mail switch at its foot) and the amount card: a 3 × 2 grid of
   preset tiles with 自定义 last, the selected tile outlined in ink, the
   custom amount field, the methods, and a pay button that names the amount
   ("前往支付 $20.00") and opens checkout directly; there is no confirmation
   step. A deployment without a payment method shows the contact slot in the
   amount card's place.
2. **账单 lists months, not days.** The balance and 导出 CSV head the view,
   then a 每月消耗 bar card for the last six months, a month table (入账 ·
   消耗 · 月末结余, the current month badged 本月) and the 充值记录 for the
   same six months. Rows open their month. 充值记录 rows open in place onto
   their numbers and documents; 历史记录 opens all of them in a 780px dialog.
3. **A month** shows 期初 · 入账 · 消耗 · 结余, one bar per day (days still
   to come are a faint stub), and a day table that starts with ten rows and
   a 显示全部 link. Today's row is muted. Its 充值记录 covers only that month.
4. **A day opens as a centered 560px dialog** (a full-height sheet on a
   phone): the date, its request count and spend in the header, one row per
   model, and a footer with the link to that day's request log and
   前一天 / 后一天. A failed usage read shows "—", never zero.
5. The month, the day and an opened receipt live in the URL
   (`?tab=bill&month=YYYY-MM&day=YYYY-MM-DD`, `top_up_id`), so the back button
   and a shared link return to the same view.
6. **Type.** The wallet is set in the sans face throughout, the page title
   and the one large balance figure included; money uses tabular figures.
   Mono is kept for identifiers (充值编号, 发票编号) and the daily chart's axis.

## Locked Console and Docs refinement (2026-09-06 / 09-09 / 09-20)

Consolidates the September 2026 review (`console-review`), UI audit fixes, and
top-bar decisions into one console contract.

### Controls, dialogs, and credentials (2026-09-06)

- **Logout confirmation popover**: shared by the desktop account menu and mobile
  sidebar (`CompactConfirmation`): 210px wide, 14px radius, 28px text actions
  with 8px corners and a danger-soft confirmation action.
- **Dialogs and controls**: control geometry travels into portalled dialogs;
  page layout, heading, and table styles stay scoped to their page. Native
  button resets must not erase shared Select or date-picker chrome. All dialogs
  support outside click and Escape (cancelling rather than submitting);
  in-flight irreversible requests retain busy protection.
- **Inline Key reveal and copy**: Keys use a dedicated fixed-width inline field
  with prefix/suffix masking, reveal, and copy (no separate reveal modal). Fetch
  secrets on explicit interaction only, restricted to the owner for unshared
  customer Keys and administrators for upstream Keys; never include full secrets
  in list responses, persisted client caches, or logs. Unrecoverable legacy
  digest-only Keys state that limitation without inventing a value. Shared
  project Key permissions follow [team-projects.md](team-projects.md).
- **Operational surfaces**: Usage exposes requests and user consumption as
  primary views (monthly reports and files secondary); Users replaces account
  metric filters with one concern filter alongside search, tier, identity,
  status and sorting; Model operations separates base lane prices/sources from
  targeted discounts with change previews; Search services shows masked
  upstream credentials and real last business use (provider tests do not count;
  unknown dates stay unknown).

### Members empty state & invite

- **Members empty state & invite (E2)**: `.pj-table` with owner row, inline
  invite row (address, role, cap `$50 / $100 / $500` plus project default if
  custom), and one greyed seat row. Later invitations open a 440px single-column
  dialog (address, role, cap, full-width send button, one consequence line; no
  eyebrow, no second column, no cancel button beside send).

### Page-level operational invariants

1. **Model directory (`/models`, `/console/models`) — one hero price per card:**
   one price leads the card at display size; its lane row drops the duplicate;
   output-only lanes lead with output; badges are exception-only (unavailable,
   every open lane down, or newly listed); context length rounds to one decimal
   (`1M`, never `1000k`).
2. **Legal documents (`/privacy`, `/terms`) — chapter rail:** title,
   breadcrumb, and published date move into a page head; chapters get a
   scroll-following right rail and mono enumerators; in-page links preserve the
   URL locale prefix.
3. **Wallet (`/console/wallet`):** opens on the user's last checkout amount
   (never deployment minimum); a created checkout is not a completed payment.
4. **Key inspector — answer in the row:** `/console/key` redirects to the
   Keys table where per-Key usage expands in place (queried by immutable public
   token ID and authenticated owner); public `/key` stays for Key Pass users.
5. **Platform settings (`/console/setting`) — one group at a time:** one
   panel mounts at a time; save bar scopes to the visible group; switching away
   from unsaved drafts guards with a save/discard/stay modal (locked while save
   is in flight); long template fields preview in one line and edit in a modal.

## Locked usage and logs · M3 + L1 + S1

Route: `/console/usage`. Inherits [component-contracts.md](component-contracts.md) and this console
contract.

### List (L1)

1. **The lane is part of the model.** Lane rides in the model cell as `稳定`
   (ink dot) or `Agent` (ring dot, evidence colour); no 分组 column (`group` is
   `direct` / `cheap`).
2. **Only tag what is known.** Non-lane rows and pre-routing refusals get no
   tag. `改走稳定` (warning tint, hover hint) marks requests served on stable
   instead of the Key's requested lane (`other.lane_requested`).
3. **Status is a dot and a word.** 成功 / 失败; failed rows are not painted.
   Other record kinds keep their type chip.
4. **Two merged columns:** `输入 → 输出` (18.4K → 1.2K, Latin K/M) and
   `用时 · 首字` (6.8s · 0.9s). No 详情 button column; row click opens detail
   and the time cell is the keyboard handle with `aria-expanded`.
5. **Summary strip before filters:** 花费 · 请求 · RPM · TPM (pending until
   query answers).
6. **Filters:** `线路` switch (全部线路 / 稳定 / Agent) + model search;
   operator columns (用户, 通道, 重试) appear in platform view only.
7. **Amounts read to four decimals** (`$0.0213`); under a tenth of a cent keeps
   six decimals so it never rounds up.

### Detail (M3) & F2 ledger

Expands inline under its row on the selected tint without repeating model, lane,
or time (deep links off the page are the exception):

- **Left (220px):** 实扣 (32px mono), then S1 (`官方价 ~~$x~~` and
  `省 $y（z%）` in success green).
- **Middle:** two aligned bars — 时间 (首字 neutral ≥ 64px, then 生成 with
  tok/s and total) and 费用 (one unlabelled segment per billed line in ledger
  swatch colours).
- **Right (380px, F2 ledger):** one header `数量 × 单价 = 金额`, then one row
  per billed line (swatch, name, right-aligned mono 62 / 72 / 70px) in order:
  输入, 图片输入, 缓存读取, 缓存写入 · 5 分钟, 缓存写入 · 1 小时, 音频输入, 输出,
  图片输出, 音频输出, per-call and tool lines, 最低计费. Whole-order discount or
  surcharge (`折扣 6 折 · −40% · −$x` green / `加价 20%` amber) sits between
  小计 and ink rule + 实扣 (14px/600). Tags (`长上下文`, `×2` peak) ride on
  their lines with one-line foot reason.
- **Facts line:** 推理强度, 接口, IP, and request ID (`X-Request-Id`,
  searchable) with 复制.
- **Failed requests** lead with 发生了什么, whether anything was charged, then
  upstream message.
- **Platform view only:** 通道, retry chain, upstream model.
- **No raw-data toggle, for anyone.**

### Official price (S1) rules

1. **Snapshot at billing, never computed on display** (`quote.official.total_microusd`
   in `line_items`; pre-2026-09-29 rows show no comparison).
2. **Only input and output have list prices** (`models.official_*_price`);
   other lines count at charged price so saving is never overstated.
3. **No comparison** for long-context tiers, minimum charges, per-call models,
   or lines missing a list price.
4. **Say nothing when there is no saving:** under 1% shows no line (never
   `省 0%`, never negative).
5. **Never repeat saving on list rows.**
