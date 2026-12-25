# Console System — F1 · 清风纸境

**Canonical master:** [BRAND.md](BRAND.md)

Governs every `/console/*` surface, the console interaction contract, feedback states and the domain pages. Colors, radii and components follow [BRAND.md](BRAND.md) §2–§4; this file adds what is specific to the console.

---

## 1. Shell (Shell 2)

- **Topbar (`58px`, `--lazu-sidebar`), one bar across the window above the sidebar.**
  - **Left:** the account button — avatar initial, the name of where the reader stands (the project, or the account itself) and `⌄`; a dot on the avatar marks unread updates. Its menu: name and email, `切换项目` (only with ≥ 2 projects), `钱包` with the balance, `个人设置`, then `语言` (submenu), `主题`, `最新动态`, `帮助与支持`, then `退出`.
  - **Center:** borderless search field on `--lazu-surface-muted` with the `⌘K` / `Ctrl K` hint; it opens the palette (§1.1).
  - **Right:** cross-surface links `首页 · 模型 · 文档 · 对比` (hidden below `1180px`), a hairline divider, the live balance (two decimals) and a secondary `充值` button. No other icons.
  - Signed-out public pages show the full Lazu logo at the top left instead of the account button.
- **Sidebar (`208px ⇄ 56px`, `--lazu-sidebar`).** Single level, no nested `< 返回` menus. The `⇤ / ⇥` toggle sits in the first group's head and `⌘B` / `Ctrl B` folds it; the choice persists per browser. Folded items show a Tooltip on hover and focus. Bottom left carries the Lazu wordmark (the K2 icon when folded), linking to the console home; bottom right carries the sign-out icon. Active item uses `--lazu-surface-selected` + ink text, never a stripe.
- **Navigation** (one list, `components/layout/useConsoleNav.ts`, shared by the sidebar, the phone menu and the palette):
  - **工作台:** 总览 (`/console`), 模型 (`/console/models`), 模型状态 (`/console/health`), API Keys (`/console/token`), 用量与日志 (`/console/usage`), 生成任务 (`/console/tasks`), 文档 (outbound).
  - **Icons** (`helpers/lucide.tsx`): line chart, 2×2 grid, activity, key, three lines, play square, file; card and locate for 钱包 and 个人设置.
  - **Project group** (managers of a shared project; a solo owner sees 成员与预算 only): 成员与预算, 项目设置 (owner).
  - **账户:** 钱包 (a project member sees 我的预算), 个人设置.
  - **平台管理** (by role, never through a scope switch): 用户, 模型与供应, 运营 (extensions may add admin entries), 审计日志 (`/console/audit`), 设置 (canonical 4-locale names in [glossary.md](glossary.md)).
  - Modules a deployment turns off disappear from all three places at once.
- **Widths:** every console page fills the main area (right of the sidebar, below the top bar) with `28–32px` side padding and no `980px` / `1240px` cap; content caps at `1440px`, centred, only when the main area is wider than `1504px`. Single-column form pages (个人设置, payment and onboarding flows) keep a centred `980px` stage.
- **Spatial rhythm** ([BRAND.md](BRAND.md) §2.3): display pages (总览, 钱包) keep `36px` top padding, `22–24px` section gaps and `20–28px` card padding, with at most six blocks (banner excluded), at most three rows per summary card and no wide multi-column tables on primary views except the wallet's payment records, laid out as multi-column cards across the full width; workspace pages keep `32px` top padding, `18px` section gaps, rows of at least `44px`, at most seven default columns and a one-line toolbar.
- **Type & icons:** Page titles `Geist 600` `22–26px` (`-0.025em`), kept on phone; money `Geist 600` + `tabular-nums`, scaling down rather than wrapping; `Geist Mono` only for IDs, endpoints, prices, code, formulas and chart axes; icons `1.5px` monochrome strokes.
- **Help and updates:** `帮助与支持` is one centered dialog (a bottom sheet on phone): community, docs, model status, report a problem, contact support, then the build's changelog and version, source, GitHub star, issue link and upstream notice in quiet rows. A critical announcement opens `最新动态` once a day on its own.
- **Sign-out:** both the menu item and the sidebar icon ask once in a compact confirmation dialog (`退出登录？`, `取消` + danger `退出`).
- **Phone (`< 768px`):** one `56px` top bar — account button left; search, the balance in a `26px` muted pill and `☰` right. The account button opens the account sheet (who, project switch, wallet, settings, updates, help, language and theme segments, sign out). `☰` turns into `✕` and the menu covers the page under the bar: the groups above as single-column `48px` rows with icons (the current one on `--lazu-surface-selected`), then `首页 · 模型 · 对比` and a red `退出登录` at the foot. Escape closes it and returns focus to `☰`. No drawer, no bottom tab bar. See [BRAND.md](BRAND.md) §4.3.

### 1.1 Global search (`⌘K`)

`components/layout/CommandPalette.tsx`, loaded on first open. `⌘K` / `Ctrl K` toggles it anywhere except sign-in and full-screen surfaces; the topbar field and the phone's search button open it too. Desktop: a `600px` dialog pinned at `12dvh` from the top. Phone: a full-height sheet with a `16px` input and `44px` rows. `↑ ↓` move, `Enter` opens, `Esc` closes; `Backspace` in an empty field steps back from the language list. Results are grouped; every source already exists on the client or behind an existing endpoint:

| Group | Source                                                                                     | Opens                                                       |
| ----- | ------------------------------------------------------------------------------------------ | ----------------------------------------------------------- |
| 页面  | The navigation above, plus 首页, 模型, 对比                                                | The page                                                    |
| 操作  | 创建密钥, 充值, 切换主题, 切换语言 (a nested list), 退出                                   | The dialog or action                                        |
| 模型  | The model catalog (`/api/user/models/catalog`; signed out `/models.json`), up to 6         | `/console/models?model=` detail; signed out the public page |
| Keys  | `/api/token/search?keyword=`, up to 5                                                      | `/console/token?q=` filtered to that Key                    |
| 请求  | A pasted `req_…` ID, previewed with the existing log lookup                                | `/console/usage?tab=logs&request=`, the record opened       |
| 文档  | 快速开始, Claude Code, Codex, API 参考, 错误码, 计费, plus `在文档中搜索 "…"` (docs `?q=`) | The docs page                                               |

No full-text search over logs or docs. Signed out, the palette searches 页面, 模型 and 文档 only.

---

## 2. Interaction invariants

1. **Shared primitives only.** Compose `apps/web/src/components/ui/`; never fork private button, modal, table or field styles.
2. **Selection** uses neutral fill, weight and ink only — no stripes, rails, brackets or arrows.
3. **No side drawers.** Edits and details open as centered dialogs; 1–3 field edits may expand inline. Read-only detail for a table row (such as a request record) expands beneath that row so the reader keeps their scroll position. Irreversible or permission-changing actions require explicit confirmation.
4. **Motion & scroll.** `120–180ms` direct ease, no bounce, respecting `prefers-reduced-motion`; scrollbars hidden globally (`brand/tokens/ui.css`), so scroll areas signal depth with cut-off rows, footer counts or sticky headers.
5. **Control details:**
   - Dialog footers: primary on the right, exit to its left. Destructive confirmation uses solid `danger`; the trigger is red text on a clean surface.
   - Menus: `10px` radius, `1px` hairline, `4px` inset, `6–8px` rows, neutral selected row with a trailing `✓`.
   - Switch: `36×20` track (ink on, `#D4D4D4` off; dark `#EDEDED` on, `rgb(255 255 255 / 18%)` off), `16px` knob.
   - Picking inside a dialog swaps its page instead of stacking a second dialog (irreversible confirmations excepted). Escape and outside click cancel before submission; in-flight irreversible requests keep busy protection.
   - Table rows share one measurement from `apps/web/src/styles/ui.css`: `12–16px` padding, `13px` values, `12px` labels and headers (settings rows keep their own columns).
   - Theme switch is monochrome, `150ms` ease.

---

## 3. Overview (`/console`)

1. **Release banner (optional):** the `144–156px` architectural photography banner from [BRAND.md](BRAND.md) §2.8, as wide as the content below, above the heading (real photography + dark scrim + 4-tier off-white type, never a flat solid-black text strip).
2. **Head:** the heading on the left, only the range on the right (`24 小时 / 7 天 / 30 天 / 90 天 / 自定义`, compared with the previous equal range). Counts compact to `k / M / B` (`components/ui/metric-format.ts`).
3. **Stop notice:** a spent balance shows one notice above the cards with `立即充值`; there is no standing "all healthy" banner.
4. **KPI cards:** five cards — `总花费` · `请求数` · `Token` · `缓存命中率` · `成功率` — each with label, tabular figure, period change or hint and a dotted monochrome sparkline. Phones show two a row.
5. **Charts:** four cards — spend, requests and failures (red only for real failures), token mix, cache hits. Phones keep the first.
6. **主力模型 and Agent 会话:** the top models by spend with monochrome bars, and a summary card of Agent sessions linking to 用量与日志.
7. **First run:** a new account sees one card split about `52 / 48`: on the dot grid, `发出你的第一条 API 请求` with three numbered steps (top up, create the first Key, call the address) and `+ 创建第一把 Key` / `前往充值` / `查看接入文档 ↗`; on the right a quick-start code card (`Claude Code / cURL / Python`, the Key placeholder in a pill, the default address in its footer).
8. **Platform overview:** service quality (numeric cells, red below 99%), revenue / cost / gross margin, user growth and funnel (注册 → 首个请求 → 首次充值), worst-first model success list, and the top-up ledger.

---

## 4. Usage & logs (`/console/usage`), 生成任务 (`/console/tasks`)

Two peer views under 用量与日志; generation tasks have their own page and sidebar entry (the old `?tab=tasks` and `?tab=files` links redirect there).

1. **`API 调用` (`?tab=logs`):**
   - **Toolbar:** one row at the top of the data card, never in the page head: search box, `线路`, `状态` (`全部 / 成功 / 失败`; refunds count as 失败), `范围` (operators with a customer account), then at the right the view switch (`请求记录 / 用户消费`, operators), the time button and refresh. A dropdown at its default shows only its name; changed, it shows the name muted and the value, and options carry a trailing ✓. The default list returns API request records only (top-ups live in Wallet, control-plane and system events in 审计日志). Columns and export sit in the table's gear menu.
   - **Search box:** conditions sit inside it as chips (`模型 claude-sonnet-5-5`, `任意 匹配 cs`). Typing opens grouped suggestions (用户 / 模型 / Key / 渠道, top three each; customers get 模型 and Key) under a first row that searches every field; matched letters are bold. `↑ ↓` move, `↵` applies the highlighted row, `esc` closes, `/` focuses the box. × or Backspace twice on an empty box removes a chip. Matching is prefix, word prefix, substring, then initials (`cs` → `claude-sonnet-5-5`), the same on server and client.
   - **Time panel:** opens leftwards from the time button: `最近 1 小时 / 24 小时 / 7 天 / 30 天` apply at once; two months, Monday first, today ringed, future days off. The first click is the start, the second the end; a second click before the start becomes the new start and the note says so. Start and end can be typed (`12-05`, `12-05 9:30`, `12/05`, `现在`); a wrong value turns the field red with the reason and greys out `应用`. A custom range shows as `12-03 → 12-09`.
   - A collapsible traffic strip (requests per hour or day; red only for real failures and 402) tops the table: time, model and lane, Key, cost, input, output, speed. A failure shows its status code after the lane and a retried request its retry count.
   - **Rows:** lane and status as neutral shells ([BRAND.md](BRAND.md) §3.3); failed rows are not painted, and their cost reads `未扣费` or `已退款` with the amount given back struck through. Amounts to 4 decimals (`$0.0418`; 6 below `$0.001`). Clicking a row expands its detail inline (the time cell carries `aria-expanded`).
   - **Open request:** six figures (TTFT, output speed, charge with the list-price saving, tokens with cache reads, retries, duration) and three fact columns: model, request (searchable `X-Request-Id` with copy), and the upstream timing or the media task. Only show measured speed. The full response includes waiting and delivery. Platform admins may expand individual sends. Archive metadata and audited downloads require separate explicit actions and root access.
   - **Official-price comparison:** snapshotted at billing (`quote.official.total_microusd`); list prices apply to input and output only; skipped for long-context tiers, minimum charges, per-call models or missing list prices; hidden when the saving is below 1%; never repeated on list rows.
   - **Phone:** the histogram and summary cards, then one card per request that opens a full-screen sheet with a copy-Request-ID button; the search box takes the whole screen while typing, the other controls scroll sideways and the time panel is a bottom sheet.
2. **`Agent 会话` (`?tab=logs&view=sessions` → `/console/usage/sessions/:id`):**
   - **Layout:** the time button, search and filter pills (user on the platform view, Agent, Key, status) sit in one row above the card. Pill options and their counts cover every session in range, not the loaded page. The card holds four figures (sessions, cumulative cost, calls, tokens), day-grouped rows and the pager.
   - **Row name:** the first message; without one, the agent, then the model, then the client library, then the short id. What was not used as the name goes on the second line. A state shows only for failures: `最后失败` / `全部失败` in red, `失败过 n 次` in grey.
   - **Working time:** the time calls were running, with stops over two minutes taken out, drawn as a segmented bar; the span is on the second line.
   - **Open row:** models, activity and the last calls, with a link to the session page. Phones open the page directly.
   - **Session page:** four figures (five with subagents), an activity chart with one lane per thread and stops folded, a model table, then the calls with thread and failure filters. The chart shows only when every call is loaded.
3. **`生成任务` (`/console/tasks`):** status (`全部 / 进行中 / 成功 / 失败`) and type (`全部类型 / 视频 / 图片 / 上传的文件`) switches with a search for Prompt or Task ID. Each row leads with a result frame (the image or video at its own ratio), then prompt, references, model and spec, state and cost (`Hold / 实扣 / 退差`). An open row shows the full prompt, references, actions (download, copy prompt, copy Task ID) and facts. The result and its references open in a dark viewer that steps through them. Phones show cards that open a full-screen sheet. An account that never generated anything gets a first-run card with its own Key in a cURL / Python sample.

---

## 5. Feedback & system states

### 5.1 Notices & Toast

- **Capsule notice:** `InlineNotice` is the only notice component (`Banner` is an internal alias); `FieldMessage` and non-blocking banners follow the same look ([BRAND.md](BRAND.md) §3.3): `13px` text, mono prefix, one text action on the right.
- **Alert D:** only when the whole account is blocked (for example, balance exhausted across all Keys).
- **Toast:** ink/paper inversion, `10px` radius, status color on the dot or icon only (`--lazu-toast-*`), bottom-center on desktop and phone. Dwell: 4s success/info, 8s warning/error, 10s undo with a countdown hairline; errors are always dismissible, deduplicated within 4s and throttled to 2 per 2.2s. Copy follows **事实 → 影响 → 一个动作**, never stack traces or bare HTTP codes.
- **Act + undo instead of confirm dialogs:**
  - _Reversible_ (toggle, freeze, role): run immediately; the toast offers the reverse.
  - _Deferred delete_ (Key, model, source, file, invite): strike the row through with a 10s `undo-toast` (`⌘/Ctrl+Z` cancels; commits via `keepalive` on leave).
  - _Server-reversible_ (remove member): run, with a 10-minute server-side undo.
  - _Irreversible_ (delete account, dissolve project): `GateModal` with the exact name typed.

### 5.2 System states

Rare full-page states get `StatusPage`; frequent in-card states get the empty slot.

- **404 / 500 (`StatusPage`):** keeps the topbar and `⌘K`; full Lazu logo, mono status (`HTTP 404 · NOT FOUND`), `Geist 22/600` heading, one sentence, the suggested route (`lib/route-suggest.ts`, edit distance ≤ 2) plus `返回首页`, and three quick links (`/console`, `/console/token`, `/docs`). The 500 variant adds `role="alert"`, a mono trace ID and one automatic reload on stale chunks (`lib/stale-chunk.ts`). Never shown while loading.
- **Loading:** a `15px` hairline spinner or a skeleton that matches the final layout (`AppLoading` for route switches, 300ms delay, still spins under `prefers-reduced-motion`).
- **Empty (`EmptyState`):** `16px` dot grid + K2 mark + heading + one primary button for a first run (no Keys, no requests, no tasks, no payments). A filter, search or range with nothing in it is a plain state in the table card instead: what was asked (`过去 24 小时没有符合条件的调用`, `没有匹配「…」的视频任务`), one line why, and `清空全部筛选` / `清空搜索与筛选` plus `切到过去 7 天`-style widening. Empty tables hide their header row.
- **Error (`ErrorState`):** card with a soft crimson border (`rgb(200 30 30 / 28%)` / `34%` dark), heading, cause, retry and mono trace ID (`role="alert"`). Every 5xx or timeout renders this, never the empty state.
- **Payment returns:** Stripe returns and payment links land on `/console/wallet?top_up_id=…`, pinning `topup-record.tsx` above the balance (confirming / credited / unpaid in one skeleton; `/payment/document` only redirects).

---

## 6. Wallet, Health, API Keys

### 6.1 Wallet (`/console/wallet`)

- One page, no tabs: the account wallet and a personal project's wallet share it; a shared project keeps its team wallet, and a member sees 我的预算.
- **Top row:** a balance card (mono figure, how long it lasts at the 7-day average, and a 7-day spend line), an auto top-up summary (`已开启 / 已暂停 / 未开启 / 首次充值后可设置`, `设置 →` opens it in a dialog), and the top-up card: presets `$10 / $20 / $50 / $100 / $500` + `其他金额` as `46px` tiles (ink border on the selected one), the payment method, `充值后余额` and one `去支付 $20.00` button with no extra confirmation. Stripe is the only entry; its checkout offers the other methods. A deployment without payments shows a contact card instead.
- **Spent balance:** a `余额已用完` band stops the page above the cards, the balance reads `已暂停扣费` and the top-up card becomes `立即充值`.
- **余额记录:** the last 365 days of everything that moved the balance except request spend and request refunds (those stay in 用量与日志), as one table: time, type, amount, note, status, documents. Payments read `充值 · <method>` with `付款 $X` as the note and their Invoice and Receipt; platform adjustments, bonuses and payment reversals carry a neutral badge, a signed amount and the note (an adjustment shows only the sentence the operator wrote for the customer, never the internal reason). A segment filters 全部 / 充值 / 平台调整与赠送. An unpaid or expired order never shows a credit; a pending one offers `继续支付` and `取消订单`. `导出对账单` downloads one month's daily ledger as CSV. Phones show cards; the export moves into the page actions.
- **Low-balance mail** is a switch in 个人设置 → 邮件, not on this page.

### 6.2 Model health (`/console/health`)

- One card per model with each lane's status, a 7-day 24-tick probe history and metrics (3 columns, 2 below `1100px`, 1 on phone; families stay expanded in maker order).
- **Probes:** customer outcomes decide each slice; without traffic, any successful probe from a currently serving channel makes the slice available; each tick shows only what was measured in its own `bucket_seconds` slice (normally 2h; 6h for image and video), never carried forward. Status follows the router's live breaker verdict, in the status colors of [BRAND.md](BRAND.md) §3.3. Broken outputs count against availability; `暂无数据` is not healthy. Upstream pools, vendor shares and uncheckable hatched ticks are admin-only.
- **Metrics:** LLM `可用率 · TTFT p50/p95 · 输出速度 P50 tok/s` (`截断` only at ≥ 2%); embedding, rerank, audio `可用率 · 延迟 p50/p95`; image and video `可用率 · 生成耗时 p50/p95 · 失败自动退差`; search `可用率 · 响应 p50/p95` per provider.
- Single-lane models omit lane labels; discount-only models say `仅 Agent 专线` once in the card head; healthy families omit summaries; healthy lanes may use shape + an sr-only label, degraded or down lanes keep visible words (`自动回切稳定`). Each timeline is one Tab stop (`Left/Right`, `Home/End`, `Escape`).

### 6.3 API Keys (`/console/token`)

- **Address strip:** one hairline strip below the page head with the API address (`https://api.lazu.ai`) and a copy button.
- **402 notice:** when a Key hits its monthly cap, a capsule notice sits above the filter bar (`<key> 已达到本月预算上限，后续请求返回 402 且不重试，其余密钥不受影响` + `调整上限 →`).
- **List:** a search box above the table card; the ink `创建密钥` button and a docs link sit in the page head. Plain cells: name, Key, scope, expiry, last used, and spent / limit with its period pill (a monochrome bar, red only at 100%). One `⋯` menu per row: connect, usage (a dialog), edit, regenerate, disable, delete. The Key cell copies the full value on click (fetched on demand; falls back to inline reveal if the clipboard is denied); a revealed Key hides after 60s (30s in team views). Full secrets never appear in lists, caches or logs. Phones show one card per Key. An account with no Keys gets a full-card first-Key state.
- **Create & edit:** create is a `580px` dialog, edit a `780px` one: amount with `总额 / 每月 / 每日`, an effort cap as a segmented control, a lane per maker (resolved by `vendor_id`), a two-pane model scope picker (`全部 / 只允许 / 全部除了`) and one `更多设置` row. Creating a single Key opens the connect dialog right away. On a phone, edit is a full-screen sheet with a grouped card.
- **Connect dialog (`880px`):** a left rail of 12 tools; `默认模型 / 轻量模型 / 线路` selectors from the live pricing catalog and endpoint markers (the light model defaults to the same vendor, free to override); custom-scheme import links only (a Key never travels in an `https://` URL); shell, installer and source snippets never embed the raw Key (prompted or read from `LAZU_API_KEY`; only local config files such as `settings.json` or `.env` include it). The footer saves `product` + `vendor_groups` via `PUT /api/token/?connect_only=true`.

---

## 7. Settings, customer accounts, model ops, team projects

### 7.1 Settings (`/console/personal`, `/console/setting`)

- **Rows:** `label | value + actions | explanation`, action beside the value; a single column below `640px`.
- **Personal:** one `760px` column inside the `980px` stage, `1fr | 288px` rows, three cards (`账号`, `邮件`, `数据`); switches save immediately. Language, theme and sign-out live in the account menu, not here.
- **Platform:** five tabs (`Access`, `Billing`, `Site & email`, `Routing & providers`, `Observability`), one group mounted at a time across the full main area; an unsaved-switch guard; long templates preview in one line and edit in a dialog. Deployment credentials show as one status line only where actionable (mail test-send, probe override; none on Billing). Account tiers live under `Access` as `速率与等级` (never `档位`).

### 7.2 Customer accounts (`/console/organizations`)

- Customer ledger (platform members excluded) across the full main area with 6 server-side filters and a `1160px` two-column detail dialog (`J` / `K` for neighbours; a full-screen sheet on phone). Left (`380px`): avatar, badges, inline edits (`余额 / 专属折扣 / 速率 / 接入地址 / 显示名称 / 备注`), a 30-day peak-rate gauge (warning ≥ 60%, danger ≥ 90%) and account actions. Right: 30-day metrics and bars, spend by model, tabs `API Keys / 账本 / 会话`, pending orders with a `补单` confirmation.

### 7.3 Model operations (`/console/model-ops`)

- Canonical vocabulary across all four locales (`厂商 / Author`, `上游 / Providers`, `渠道 / Channels`, `类型 / Type`, `线路 / Lane`, `主用 / 备用 / 观察中`, `分流 / 占比`) is governed solely by [glossary.md](glossary.md) — never `档位`, `节点`, `通道`, `货源`, `库存`, `Vendor`, or `Maker` in operator copy.
- Two primary areas under `模型与供应`: models (`模型`) and channels (`渠道`, flat by default, optionally grouped by provider, lane or supply type); `待处理` lives with models, and `专属折扣` (`/console/price-plans`) links from customer / pricing navigation rather than remaining an orphan route.
- **Author order** — For one installation, save `模型与供应 → 厂商顺序` (`ModelMakerOrder`). This overrides the shipped order across grouped views and author filters. The “Newest” sort on the model list still compares release dates across authors.
- **Shipped default** — Edit only [internal/makerorder/default.json](../internal/makerorder/default.json). List each ranked key from [knownModelMakers](../internal/model/model_maker.go) once, highest priority first. Omitted authors follow the ranked ones. Rebuild the API and web bundle together. Go embeds the file and the console imports it at build time. The public site and console prefer the API’s `maker_rank` and use this file when it is missing. Changing the file leaves saved orders intact.
- **Model facts** — Within an author, newer releases come first, with flagship models ahead of light variants on the same day. A daily `models.dev` sync fills empty facts and proposes billing-affecting diffs under `待处理`.
- **Pricing & dialogs:** each lane is priced as a percent of the official list price (or a rare pinned override via `改单项`); billing reads stored price versions only. A model opens in a dialog (up to `1080px`, fixed height from the first frame, no explanatory prose): `资料` overview with inline `编辑资料` preview, side-by-side lane cards with 48h source bars and in-place `改价` with before/after confirmation. A source opens in an `880px` dialog (`凭据 / 模型 / 线路`). Long-context pricing is edited per lane under one switch and a shared threshold (a neutral `长上下文` tag in logs).

### 7.4 Team projects (`/console/project/*`)

- **Model:** every user owns one default project; the first invitation upgrades it in place to a shared project. Balance (`User.quota`), tier and discounts belong to the project owner (`payer_user_id`), independent of the request `actor`.
- **Fixed rules:** one kind of Key (belongs to a project and a human owner; never inherits the payer's platform role); removal or leaving stops all of that member's Keys in the project immediately (the 10-minute undo restores the prior state only); invite links last 3 days (24h reminder + expiry notice; the signed-out flow `"用 <email> 继续"` verifies and accepts); at most 200 non-deleted Keys per person per project; monthly budgets reset on the 1st at `00:00 UTC` without rollover; six rejection codes (`member_budget_exceeded`, `key_budget_exceeded`, `project_budget_exceeded`, `model_not_allowed`, `insufficient_quota`, `project_access_suspended`).
- **Permissions:** the owner manages the billing portal, admin invites and promotions, settings and dissolution (typed-name gate); owner and admins invite and manage members, view project Keys and approve budget requests; members manage their own Keys and request budget increases. Revealing another member's Key writes an audit row and notifies that member.
- **Member edit & reasoning-effort cap:** `编辑` opens a `520px` dialog with three fields (monthly budget, allowed models, reasoning-effort cap; no member detail page). Ladder `minimal < low < medium < high < xhigh < max` (`""` = uncapped); layers only narrow (project default → member cap → Key cap). The gateway clamps outbound effort and thinking budgets (`X-Lazu-Effort-Applied`, logged as `被降 N 次`) and rejects before calling upstream when a model has no supported level within the cap and cannot turn thinking off. The control (`components/ui/effort-cap.tsx`) is a clickable, draggable 6-stop slider (`role="slider"`).
- **Invoices & budget notices:** Stripe top-ups issue English invoices from DUBRIO LLC (`billing_address_collection=auto`) and send one credit-added email linking to Stripe's hosted invoice (see [emails.md](emails.md)). Members receive warning and used-up notices; managers receive used-up only (once per budget, month and limit).
- **Members empty state:** the real `.pj-table` with the owner row, an inline invite row and one greyed placeholder row; later invitations open a `440px` single-column dialog.

### 7.5 Audit logs (`/console/audit`)

- Read-only platform-admin ledger backed by CoreDB (`admin_audit_logs` + `token_audit_logs`), separated from TelemetryDB API request logs.
- **Head:** page title left (no underline tabs); refresh icon, `导出 CSV` and the `24 小时 / 7 天 / 30 天 / 90 天` segmented range right.
- **Toolbar:** the category segment with live counts on the left (`全部 / 管理操作 / 密钥与安全 / 系统事件`); search (`280px`) and three inline prefix dropdowns (`目标`, `操作人`, `结果`) on the right.
- **Result vs kind:** `结果` says only whether the act went through (`成功` as muted text, `拦截` as a danger badge). Sensitive and warning are kinds of act, shown as a tag beside the action and found through the category, never as a result.
- **Table:** six flat columns (`时间 | 操作人 | 动作 | 目标对象 | 来源 | 结果`) using neutral `8M1` badges and `5.5px` status dots, grouped under day headings (`今天 · 12月11日`). The actor's second line appears only when it adds something (system job, unauthenticated, admin), never `Root` under root. A change shows its first field under the action (`weight 20 → 30 +2`). System events show `内部` instead of their placeholder address. Three or more of the same act by the same person on the same kind of target, no more than ten minutes apart, fold into one row (`× 3`, time span, `等 N 个`) that opens to its rows.
- **Inline well:** `--lazu-surface-inset`, one column. A change shows its `Before → After` table, then one line of facts (`来源 · 动作代码 · 目标 ID · 审计编号` with copy), then the User-Agent and a link to the record itself (the session, the channel, the account) where it has a page. A read event (a session viewed, a key revealed, a failed login) has no fields and shows the facts alone, never an empty table. Phones render stacked cards with the same day headings, runs and well.

---

## 8. Shared page rules

- **Model directory (`/models`, `/console/models`):** `1240px` on the public page, the full main area in the console; one headline price per card; badges only for exceptions; context rounds to one decimal (`1M`, never `1000k`); un-overlaid `16:9` video previews.
- **Legal pages (`/privacy`, `/terms`):** page head + a chapter rail that follows scroll + mono enumerators; links keep the URL locale prefix.
- **Key inspector (retired):** `/key`, `/keyusage`, and `/console/key` redirect to the Keys table (`/console/token`) with inline per-Key usage.
- **References:** `apps/web/src/components/layout/PageLayout.tsx`, `apps/web/src/styles/ui.css`, `brand/tokens/colors.css`, `brand/tokens/ui.css`, `brand/tokens/data-viz.css`.
