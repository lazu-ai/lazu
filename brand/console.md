# Console System — F1 · 清风纸境

**Canonical master:** [BRAND.md](BRAND.md)

Governs every `/console/*` surface, the console interaction contract, feedback states and the domain pages. Colors, radii and components follow [BRAND.md](BRAND.md) §2–§4; this file adds what is specific to the console.

---

## 1. Shell (Shell 2)

- **Topbar (`58px`, `--lazu-sidebar`), one bar across the window above the sidebar.**
  - **Left:** the account button — avatar initial, the name of where the reader stands (the project, or the account itself) and `⌄`; a dot on the avatar marks unread updates. Its menu: name and email, `切换项目` (only with ≥ 2 projects), `钱包` with the balance, `个人设置`, then `语言` (submenu), `主题`, `最新动态`, `帮助与支持`, then `退出`.
  - **Center:** borderless search field on `--lazu-surface-muted` with the `⌘K` / `Ctrl K` hint; it opens the palette (§1.1).
  - **Right:** cross-surface links `首页 · 模型 · 文档 · 对比` (hidden below `1180px`), a hairline divider, the live balance and a secondary `充值` button. No other icons.
  - Signed-out public pages show the full Lazu logo at the top left instead of the account button.
- **Sidebar (`208px ⇄ 56px`, `--lazu-sidebar`).** Single level, no nested `< 返回` menus. The `⇤ / ⇥` toggle sits in the first group's head and `⌘B` / `Ctrl B` folds it; the choice persists per browser. Folded items show a Tooltip on hover and focus. Bottom left carries the Lazu wordmark (the K2 icon when folded), linking to the console home; bottom right carries the sign-out icon. Active item uses `--lazu-surface-selected` + ink text, never a stripe.
- **Navigation** (one list, `components/layout/useConsoleNav.ts`, shared by the sidebar, the phone menu and the palette):
  - **工作台:** 总览 (`/console`), 模型 (`/console/models`), 模型状态 (`/console/health`), API Keys (`/console/token`), 用量与日志 (`/console/usage`), 文档 (outbound).
  - **Project group** (managers of a shared project; a solo owner sees 成员与预算 only): 成员与预算, 项目设置 (owner).
  - **账户:** 钱包 (a project member sees 我的预算), 个人设置.
  - **平台管理** (by role, never through a scope switch): 组织, 模型运营, 运营, 设置.
  - An API-key pass sees only 模型, 模型状态, 用量与日志 and 个人设置. Modules a deployment turns off disappear from all three places at once.
- **Widths:** every console page fills the main area (right of the sidebar, below the top bar) with `28–32px` side padding and no `980px` / `1240px` cap; content caps at `1440px`, centred, only when the main area is wider than `1504px`. Single-column form pages (个人设置, payment and onboarding flows) keep a centred `980px` stage.
- **Spatial rhythm** ([BRAND.md](BRAND.md) §2.3): display pages (总览, 钱包) keep `36px` top padding, `22–24px` section gaps and `20–28px` card padding, with at most six blocks (banner excluded), at most three rows per summary card and no wide multi-column tables on primary views (billing and receipt histories use compact lists), laid out as multi-column cards across the full width; workspace pages keep `32px` top padding, `18px` section gaps, rows of at least `44px`, at most seven default columns and a one-line toolbar.
- **Type & icons:** Page titles `Geist 600` `22–26px` (`-0.025em`), kept on phone; money `Geist 600` + `tabular-nums`, scaling down rather than wrapping; `Geist Mono` only for IDs, endpoints, prices, code, formulas and chart axes; icons `1.5px` monochrome strokes.
- **Help and updates:** `帮助与支持` is one centered dialog (a bottom sheet on phone): community, docs, model status, report a problem, contact support, then the build's changelog and version, source, GitHub star, issue link and upstream notice in quiet rows. A critical announcement opens `最新动态` once a day on its own.
- **Sign-out:** both the menu item and the sidebar icon ask once in a compact confirmation dialog (`退出登录？`, `取消` + danger `退出`).
- **Phone (`< 768px`):** one `56px` top bar — account button left; status light, search, balance and `☰` right. The account button opens the account sheet (who, project switch, wallet, settings, updates, help, language and theme segments, sign out); `☰` opens the full-height navigation sheet (search, the groups above as two-column `44px` tiles, the four site links, Lazu logo and sign out at the foot). No drawer, no bottom tab bar. See [BRAND.md](BRAND.md) §4.3.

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
2. **Head:** one-line `Geist 600` heading + caption on the left; timezone, filter and range (`24 小时 / 7 天 / 30 天 / 90 天 / 自定义`, compared with the previous equal range) on the right. Counts compact to `k / M / B` (`components/ui/metric-format.ts`). Peer views `总览 / 用量趋势 / 按模型` underneath.
3. **Conditional notice (`NeedsLine`):** shown only when data crosses a threshold (runway < 7 days, a Key at its 402 cap, success rate < 99%) as a capsule notice; an account-wide stop (balance zero) uses Alert D. Never a standing "all healthy" banner.
4. **KPI cards:** five independent, spacious white cards (`gap: 14px`, `min-height: 112px`, `18px` padding) — `总花费` · `请求数` · `Token 总量` · `缓存命中率` (`成功率` when errors occur) · `可用余额与续航` — each with label, `22–24px` tabular figure, period change or hint, and a whisper `1.4px` monochrome sparkline on the primary trend cells.
5. **Two tall summary cards (`min-height: 218px`, `22–24px` padding):** **Top API Keys** (key name, `8M1` lane shell, monochrome spend bar, `已达上限` when capped, `管理 ›` → `/console/token`) and **主力模型** (top three models by spend with monochrome bars, `全部模型 ›` opens the `按模型` view; clicking a row filters the usage chart). Agent sessions live in 用量与日志, not on the overview.
6. **Usage chart:** full-width smooth monochrome area curve (`1.5px` ink stroke + `8% → 0%` fade gradient, hairline horizontal guides); bar and stacked views per [BRAND.md](BRAND.md) §3.4.
7. **Zero-request empty state:** the standard empty state with one-click Key creation and one copyable quick-connect command.
8. **Platform overview:** service quality (numeric cells, red below 99%), revenue / cost / gross margin, user growth and funnel (注册 → 首个请求 → 首次充值), worst-first model success list, and the top-up ledger.

---

## 4. Usage & logs (`/console/usage`)

Three peer views; Agent sessions and async generation are never merged into one table.

1. **`API 调用` (`?tab=requests`):**
   - One table card topped by a monochrome traffic histogram (`#E4E4E4` / `#2A2A2E` bars, ink peak, red bars only for real failures and 402), a summary strip (`实扣 · 请求 · RPM · 缓存命中`), search, a lane switch (`全部 / 稳定 / Agent`) and a status filter (`用户 / 通道 / 重试` for platform staff only).
   - **Rows:** lane and status as neutral shells ([BRAND.md](BRAND.md) §3.3) — no `分组` column; `◆ 改走稳定` when a request was served on the stable lane instead of the one requested; failed rows are not painted. Merged columns `输入 → 输出` (`42.0K → 2.4K`) and `用时 · 首字` (`2.4s · 0.8s`). Amounts to 4 decimals (`$0.0418`; 6 below `$0.001`). Clicking a row expands its detail inline (the time cell carries `aria-expanded`; no `详情` column).
   - **Inline ledger:** expands beneath the row on `--lazu-surface-inset` with an inner card, without repeating model, lane or time. Left (`220px`): 实扣 (`28–32px` mono) and the official-price comparison (`官方标价 ~~$x~~` / `已省 $y (z%)` in success text). Middle: monochrome time and cost-structure bars. Right (`380px`): `数量 × 单价 = 金额` per billed line (input, image, cache read/write 5m/1h, audio, output, per-call/tool, minimum charge, whole-order discount/surcharge, 实扣合计). Facts line in muted ink: 接口, 上游节点/IP, 推理强度, searchable `X-Request-Id` with copy. Failed requests lead with what happened, charge status and the upstream message. No raw-data toggle for anyone.
   - **Official-price comparison:** snapshotted at billing (`quote.official.total_microusd`); list prices apply to input and output only; skipped for long-context tiers, minimum charges, per-call models or missing list prices; hidden when the saving is below 1%; never repeated on list rows.
2. **`Agent 会话` (`?tab=sessions` → `/console/usage/sessions/:id`):** KPI row (`活跃会话数` / `总轮次与子代理` / `缓存命中率` / `相对官方节省`); table with first-prompt title, model + mono tags (`main`, `subagent`, `compact`, `review`), retried/failed marks, turns with an activity sparkbar, cache ratio, cost and saving; a row opens the full-page thread view.
3. **`视频与异步生成任务` (`?tab=tasks`):**
   - Type filter `全部 / 视频 / 图像 / 参考图`.
   - Four accounting cards matching settlement: `进行中任务` / `7 日已完成` / `当前预扣冻结 (Hold)` / `7 日实扣 / 失败已退 (Charge / Refund)`.
   - An `expiring_soon` capsule notice (`48h`) when artifacts near expiry (`筛选即将过期 →`).
   - Media-first rows: un-overlaid `16:9` thumbnails, prompt and specs (`minimax-h3 · 2K FlashVSR+ · 10s · 9 图 Ref2VA`), live progress, exact `Hold / 实扣 / 退差`, expiry countdown, download and retry.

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
- **Empty (`EmptyState`):** `16px` dot grid + K2 mark + heading + one primary button. Four triggers: no Keys, no requests, an unused module (video, wallet), and a filter with zero matches (primary action becomes `清空全部筛选`). Empty tables hide their header row.
- **Error (`ErrorState`):** card with a soft crimson border (`rgb(200 30 30 / 28%)` / `34%` dark), heading, cause, retry and mono trace ID (`role="alert"`). Every 5xx or timeout renders this, never the empty state.
- **Payment returns:** Stripe returns and payment links land on `/console/wallet?top_up_id=…`, pinning `topup-record.tsx` above the balance (confirming / credited / unpaid in one skeleton; `/payment/document` only redirects).

---

## 6. Wallet, Health, API Keys

### 6.1 Wallet (`/console/wallet`)

- Peer views `充值` and `账单`, read from the wallet ledger and top-up orders; opens on the user's last checkout amount.
- **`充值`:** two cards side by side (stacked on phone): a `360px` balance card (large tabular figure, `余额偏低` below the threshold, low-balance mail switch) and an amount card (`3×2` presets + `自定义`, ink outline on the selected tile, a direct `前往支付 $20.00` button with no extra confirmation; a contact slot when no payment method is configured).
- **`账单`:** balance + CSV export → 6-month `每月消耗` bars → month table (`入账 · 消耗 · 月末结余`, `本月` badge) → 6-month `充值记录` (rows expand in place; `历史记录` opens a `780px` dialog). A month shows `期初 · 入账 · 消耗 · 结余`, daily bars and a 10-row day table + `显示全部`. A day opens a `560px` dialog (per-model rows, log link, 前一天 / 后一天; a failed read shows `—`, never `0`). The URL keeps `?tab=bill&month=&day=&top_up_id=`.

### 6.2 Model health (`/console/health`)

- One card per model with each lane's status, a 7-day 24-tick probe history and metrics (3 columns, 2 below `1100px`, 1 on phone; families stay expanded in maker order).
- **Probes:** probes count together with customer traffic; each tick shows only what was measured in its own `bucket_seconds` slice (normally 2h; 6h for image and video), never carried forward. Status follows the router's live breaker verdict, in the status colors of [BRAND.md](BRAND.md) §3.3. Broken outputs count against availability; `暂无数据` is not healthy. Upstream pools, vendor shares and uncheckable hatched ticks are admin-only.
- **Metrics:** LLM `可用率 · 首字 p50/p95 · 输出 tok/s` (`截断` only at ≥ 2%); embedding, rerank, audio `可用率 · 延迟 p50/p95`; image and video `可用率 · 生成耗时 p50/p95 · 失败自动退差`; search `可用率 · 响应 p50/p95` per provider.
- Single-lane models omit lane labels; discount-only models say `仅 Agent 专线` once in the card head; healthy families omit summaries; healthy lanes may use shape + an sr-only label, degraded or down lanes keep visible words (`自动回切稳定`). Each timeline is one Tab stop (`Left/Right`, `Home/End`, `Escape`).

### 6.3 API Keys (`/console/token`)

- **Address strip:** when extra API addresses are enabled (`全球加速 https://api.lazu.ai` / `国内直连 https://cn.lazu.ai`), a hairline strip below the page head copies each in one click; addresses not enabled are refused with `address_not_enabled` (`LZ-2307`).
- **402 notice:** when a Key hits its monthly cap, a capsule notice sits above the filter bar (`<key> 已达到本月预算上限，后续请求返回 402 且不重试，其余密钥不受影响` + `调整上限 →`).
- **List:** toolbar `14px` above the table card — status tabs with counts on the left (`启用中`, plus `已达上限` / `已停用` / `7 天内到期` when non-zero), search and sort on the right; the ink `创建密钥` button sits in the page head. Selecting rows swaps the toolbar for a selection bar (`停用 / 删除 / 取消`). The Key cell copies the full value on click (fetched on demand; falls back to inline reveal if the clipboard is denied); a revealed Key hides after 60s (30s in team views). Full secrets never appear in lists, caches or logs. Budget is a monochrome bar (red only at 100%); lane uses a neutral shell, model scope is mono text.
- **Create & edit:** create is one compact dialog (`名称`, `额度` default `$50`, `有效期`, `线路` for OpenAI / Claude / Gemini resolved by `vendor_id`, and a collapsed `更多设置` with a two-pane `模型范围` and plain key/value `标签`). Creating a single Key opens the connect dialog right away. Edit opens an `880px` dialog.
- **Connect dialog (`880px`):** a left rail of 12 tools; `默认模型 / 轻量模型 / 线路` selectors from the live pricing catalog and endpoint markers (the light model defaults to the same vendor, free to override); custom-scheme import links only (a Key never travels in an `https://` URL); shell, installer and source snippets never embed the raw Key (prompted or read from `LAZU_API_KEY`; only local config files such as `settings.json` or `.env` include it). The footer saves `product` + `vendor_groups` via `PUT /api/token/?connect_only=true`.

---

## 7. Settings, customer accounts, model ops, team projects

### 7.1 Settings (`/console/personal`, `/console/setting`)

- **Rows:** `label | value + actions | explanation`, action beside the value; a single column below `640px`.
- **Personal:** one `760px` column inside the `980px` stage, `1fr | 288px` rows, three cards (`账号`, `邮件`, `数据`); switches save immediately. Language, theme and sign-out live in the account menu, not here.
- **Platform:** four tabs (`Accounts & access`, `Billing`, `Models & upstreams`, `Observability`), one group mounted at a time across the full main area; an unsaved-switch guard; long templates preview in one line and edit in a dialog. Deployment credentials show as one status line only where actionable (mail test-send, probe override; none on Billing). Account tiers live under `Accounts & access` as `速率与等级` (never `档位`).

### 7.2 Customer accounts (`/console/organizations`)

- Customer ledger (platform members excluded) across the full main area with 6 server-side filters and a `1160px` two-column detail dialog (`J` / `K` for neighbours; a full-screen sheet on phone). Left (`380px`): avatar, badges, inline edits (`余额 / 专属折扣 / 速率 / 接入地址 / 显示名称 / 备注`), a 30-day peak-rate gauge (warning ≥ 60%, danger ≥ 90%) and account actions. Right: 30-day metrics and bars, spend by model, tabs `API Keys / 账本 / 会话`, pending orders with a `补单` confirmation.

### 7.3 Model operations (`/console/model-ops`)

- Two pages, `模型` and `来源` (`待处理` lives inside `模型`; `专属折扣` lives at `/console/price-plans`). Vocabulary: `厂商` (maker), `来源` (upstream credential), `线路` (`稳定 / Agent 专线`) — never `档位` or `渠道` in operator copy.
- **Order & facts:** every catalog surface reads the server's single order (maker order → newest release → flagship before light). A daily `models.dev` sync fills empty facts and proposes billing-affecting diffs under `待处理`.
- **Pricing & dialogs:** each lane is priced as a percent of the official list price (or a rare pinned override via `改单项`); billing reads stored price versions only. A model opens in a dialog (up to `1080px`, fixed height from the first frame, no explanatory prose): `资料` overview with inline `编辑资料` preview, side-by-side lane cards with 48h source bars and in-place `改价` with before/after confirmation. A source opens in an `880px` dialog (`凭据 / 模型 / 线路`). Long-context pricing is edited per lane under one switch and a shared threshold (a neutral `长上下文` tag in logs).

### 7.4 Team projects (`/console/project/*`)

- **Model:** every user owns one default project; the first invitation upgrades it in place to a shared project. Balance (`User.quota`), tier and discounts belong to the project owner (`payer_user_id`), independent of the request `actor`.
- **Fixed rules:** one kind of Key (belongs to a project and a human owner; never inherits the payer's platform role); removal or leaving stops all of that member's Keys in the project immediately (the 10-minute undo restores the prior state only); invite links last 3 days (24h reminder + expiry notice; the signed-out flow `"用 <email> 继续"` verifies and accepts); at most 200 non-deleted Keys per person per project; monthly budgets reset on the 1st at `00:00 UTC` without rollover; six rejection codes (`member_budget_exceeded`, `key_budget_exceeded`, `project_budget_exceeded`, `model_not_allowed`, `insufficient_quota`, `project_access_suspended`).
- **Permissions:** the owner manages the billing portal, admin invites and promotions, settings and dissolution (typed-name gate); owner and admins invite and manage members, view project Keys and approve budget requests; members manage their own Keys and request budget increases. Revealing another member's Key writes an audit row and notifies that member.
- **Member edit & reasoning-effort cap:** `编辑` opens a `520px` dialog with three fields (monthly budget, allowed models, reasoning-effort cap; no member detail page). Ladder `minimal < low < medium < high < xhigh < max` (`""` = uncapped); layers only narrow (project default → member cap → Key cap). The gateway clamps outbound effort and thinking budgets (`X-Lazu-Effort-Applied`, logged as `被降 N 次`) and rejects before calling upstream when a model has no supported level within the cap and cannot turn thinking off. The control (`components/ui/effort-cap.tsx`) is a clickable, draggable 6-stop slider (`role="slider"`).
- **Invoices & budget notices:** Stripe top-ups issue English invoices from DUBRIO LLC (`billing_address_collection=auto`) and send one credit-added email linking to Stripe's hosted invoice (see [emails.md](emails.md)). Members receive warning and used-up notices; managers receive used-up only (once per budget, month and limit).
- **Members empty state:** the real `.pj-table` with the owner row, an inline invite row and one greyed placeholder row; later invitations open a `440px` single-column dialog.

---

## 8. Shared page rules

- **Model directory (`/models`, `/console/models`):** `1240px` on the public page, the full main area in the console; one headline price per card; badges only for exceptions; context rounds to one decimal (`1M`, never `1000k`); un-overlaid `16:9` video previews.
- **Legal pages (`/privacy`, `/terms`):** page head + a chapter rail that follows scroll + mono enumerators; links keep the URL locale prefix.
- **Key inspector:** `/console/key` redirects to the Keys table with inline per-Key usage; the public `/key` stays for Key Pass users.
- **References:** `apps/web/src/components/layout/PageLayout.tsx`, `apps/web/src/styles/ui.css`, `brand/tokens/colors.css`, `brand/tokens/ui.css`, `brand/tokens/data-viz.css`.
