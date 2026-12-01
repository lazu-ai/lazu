# Console System — P1 · Pure Neutral & Elevated Charcoal

**Status: LOCKED (P1 纯净中性白盒 × 深炭暗房 · 2026-12-01)** · **Canonical master:** [BRAND.md](BRAND.md)

Governs all `/console/*` surfaces, shared console interaction contracts, feedback/state primitives, and console domain workflows. Shares `:root` tokens in `brand/tokens/` with public web and Docs.

---

## 1. Shell, spacing & radii (P1 · Inset Shell & Elevated Charcoal)

- **Inset shell (`#F7F7F7` outer / `#FFFFFF` inset workspace).** Fixed `208px–212px` left sidebar and `52px` topbar sit on pure neutral `#F7F7F7` (`R = G = B`, zero yellow cast), framing a single rounded (`12px`) pure-white `#FFFFFF` inset main workspace with `1px solid #EEEEEE` whisper boundary — eliminating an entire layer of nested card frames. Active nav uses pure neutral `#ECECEC` fill + `#111111` bold ink (zero left accent stripes, zero teal wash). Platform-admin navigation lives in the bottom sidebar menu (role-adaptive disclosure only, not a tenant-scope switch).
- **Centered breathing room.** Main content column is centered at `max-width: 1080px–1120px` with `30px 44px–64px` padding on wide desktop.
- **52px borderless-chrome global ecosystem topbar.** Full-width `52px` bar on `#F7F7F7` (`#0A0A0B` dark): Seal lockup + borderless workspace switcher (`Personal / Workspace ▾`) on the left; borderless soft-fill (`#F4F4F4` / `#1F1F21`) `⌘K` search pill, cross-surface ghost links (`模型目录 / 文档`), balance readout, primary ink CTA `充值`, borderless theme/language icon buttons, and account avatar on the right.
- **Crisp radii & de-boxing.** Controls/buttons/inputs/segments `6px`; cards/unified KPI grids/tables `8px–10px`; inset workspace & centered dialogs `12px`. Prefer one unified hairline-divided KPI grid over 5 isolated heavy boxes, and render table metadata (vendor, endpoint path) as clean muted mono text without pill-box spam.
- **Whisper borders.** 90% of dividers use `#EEEEEE` light (`rgb(255 255 255 / 8%)` dark); at most 10% active focus/selection upgrade to `#DFDFDF` / `#141414` (`rgb(255 255 255 / 15%)` dark).
- **Elevated Charcoal dark mode (`#111112`).** Outer shell & sidebar `#0A0A0B`, main inset workspace `#111112`, cards `#171718`, dialogs `#1E1E20`, muted controls `#1F1F21`, selected `#242426`, code `#0B0B0C`, hairlines `rgb(255 255 255 / 8%)`, primary ink & CTA `#EDEDED` (on-action `#111112`), pure neutral monochrome charts (`#3A3A3D` default / `#EDEDED` peak). Avoids `#000000` dead-black halation during prolonged console use while harmonizing seamlessly with the `#000000` Homepage Cinema Darkroom.
- **Console type.** One sans face (`Geist` + system CJK) throughout — `Instrument Serif` never appears in console headings or figures. Page titles `Geist 600` (`--lazu-console-heading-size`, `26px`, `-0.025em`); display money `Geist 600` with `tabular-nums` (scaling down rather than wrapping/clipping); `Geist Mono` for identifiers, prices, code and chart axes.
- **Information architecture.** Five primary user tasks: Overview (`/console`), API Keys (`/console/token`), Usage & Logs (`/console/usage`), Wallet (`/console/wallet`), and Personal Settings (`/console/personal`). Models catalog (`/console/models`) remains a workspace entry; Docs stays reachable regardless of module flags.

---

## 2. Core interaction invariants

1. **Shared primitives only.** Compose `apps/web/src/components/ui/`; never fork private button, modal, table, or field styles.
2. **Selection.** Background (`#ECEBE5` / `#1C1C19`) + weight + foreground (`#20201D` / `#F8F8F6`) only — zero left accent stripes, rails, brackets, or arrows.
3. **Zero side drawers (no exceptions).** Editing and detail tasks open as centered dialogs; 1–3 field edits may expand inline. Below `768px` every dialog becomes a bottom full-screen sheet (44px close top-right, no drag handle, 1/3 + 2/3 footer actions 44px tall). Read-only detail for a single table row (e.g. a request usage record) expands inline beneath that row so the reader never loses scroll position. Irreversible or permission-changing actions require explicit confirmation.
4. **Motion & silent scroll.** `120–180ms` direct ease (zero bounce), respecting `prefers-reduced-motion`; global silent scroll via `brand/tokens/ui.css` (scrollable regions signal depth with cut-off rows, footer counts or sticky headers).
5. **Dialog & control contract (`components/ui`):**
   - `Button` requires an explicit `variant` prop. In dialog footers, right-most is ink primary (`#20201D`) and exit sits to its left. Destructive confirmation uses solid `danger`; the trigger entry is red text on white.
   - Menus/popovers: `10px` radius, `1px` hairline, `4px` inset, `6px` rows, selected row tinted neutral warm stone (`#ECEBE5` / `#1C1C19`) with ink text and trailing check; portalled popups carry their own control recipe class.
   - Switch: `36×20` track (graphite ink `#20201D` on, `#D6D3CB` off; dark `#F8F8F6` on, `rgba(248,248,246,0.18)` off), `16px` knob.
   - Modal: pinned header and footer, scrolling body only, `max-height: 86dvh`; picking inside a dialog swaps its page rather than stacking a second dialog (except explicit irreversible confirmations). Escape and outside click cancel before submission; in-flight irreversible requests keep busy protection.
   - List rows: one shared measurement (`12px 16px` padding, `13px` values, `12px` labels/headers) from `apps/web/src/styles/ui.css` across all tables (settings rows keep their own column system).
   - Two switch controls: `2px` ink underline strip for peer views; segmented box (`6px` radius, `#F3F2EE` track / `#FFFFFF` active) for table filters. Theme switch is monochrome two-segment (`150ms` ease, no glow/spring).

---

## 3. Console overview (`/console`)

1. **Head & controls:** Single-line `Geist 600` heading + one-line caption left; compact timezone pill, filter button, and range selector (`24 小时 / 7 天 / 30 天 / 90 天 / 自定义`) right, comparing against the previous equal range. Counts compact to `k / M / B` (`components/ui/metric-format.ts`). Peer view underline strip (`总览 / 用量趋势 / 按模型`) directly beneath the head.
2. **Conditional `NeedsLine` notice (hidden when healthy):** Renders only when real data crosses an actionable threshold (runway < 7 days, single-Key 402 budget exhaustion, or success rate < 99%). Regular notices and single-Key 402 caps use **Alert A** (`#FAFAFA` / `#171718` surface + `1px` whisper hairline + `7px` muted dot `#D97706` / `#C81E1E` / `#E5484D` + clean text action `调整上限 →`); account-wide service stops (e.g. balance zeroed) escalate gently to **Alert D** (pure `#FFFFFF` / `#171718` surface + subtle `24%/30%` crimson hairline). Never show a standing "All systems healthy" banner, pastel pink alert boxes, or jarring solid-black alert bricks on light pages.
3. **Row 1 — Unified 5-column KPI hairline grid:** `总花费` · `可用余额与续航` · `请求数` · `Token 总量` · `缓存命中率`（or `成功率` when errors occur）, composed inside one shared hairline-divided panel (reducing box clutter) with muted label, bold tabular figure, and previous-period delta below.
4. **Row 2 — Two side-by-side summary panels:**
   - **Top API Keys** (masked prefix, monthly budget progress bar, inline `已达上限` crimson status when capped, `查看全部 ›` → `/console/token`).
   - **最近 Agent 会话** (recent sessions with clean muted mono metadata `subagent / compact / review`, turn count, cache ratio, `查看全部 ›` → `/console/usage?tab=sessions`).
5. **Row 3 — Pure neutral monochrome daily usage chart + Top Models linkage:** Full-width `#FFFFFF` panel (`#171718` dark) with neutral single-series bars (`#D4D4D4` default, `#141414` peak/selected; dark `#3A3A3D` / `#EDEDED`), paired with a clickable **Top Models** breakdown list that isolates the chart on click; stacked multi-model view uses 5-step pure neutral greys with `2px` gaps and focus isolation; muted crimson (`#C81E1E` / `#E5484D`) appears on error/failure markers only.
6. **Zero-request empty state:** Focused obsidian (`#111110` / `#0B0B0A`) quick-connect card (`base_url` + one-click Key creation + copyable cURL/SDK snippet).
7. **Platform admin overview:** Service quality (G3 zero-box cells, red < 99%), revenue/cost/gross margin, user growth & new-user funnel (注册 → 首个请求 → 首次充值), worst-first model success list, and top-up ledger in the same Warm Graphite & Porcelain grammar.

---

## 4. Usage & Logs (`/console/usage`)

Three distinct peer underline views — never merge Agent sessions and async generation into one mixed table:

1. **`API 调用` (`/console/usage?tab=requests` · M3 + L1 + S1):**
   - Warm porcelain canvas (`#FAFAF8`) with compact monochrome warm-graphite traffic histogram above the table (red bar only for failures/402); optional double-rail filter layout (`56px` slim rail + `224px` facet column) for deep log filtering; summary strip (`花费 · 请求 · RPM · TPM`) before filters (`线路` switch + model search; operator columns `用户 / 通道 / 重试` platform-only).
   - **List (L1):** Lane rides beside model name as `稳定` (solid ink dot) or `Agent` (outlined ink ring dot) — no `分组` column; `改走稳定` G3 warning marker when served on stable instead of requested lane. Status follows **G3 zero-box typography** (`● 成功` `#15803D` / `× 失败` `#DC2626`; failed rows not painted). Merged columns: `输入 → 输出` (`18.4K → 1.2K`) and `用时 · 首字` (`6.8s · 0.9s`). Amounts read to 4 decimals (`$0.0213`; 6 decimals below `$0.001`). Row click expands detail inline (time cell carries `aria-expanded`; no `详情` button column).
   - **Inline usage record (M3 + F2 + S1):** Expands inline beneath its row in a high-contrast obsidian (`#111110` / `#0B0B0A`) block without repeating model/lane/time: Left (`220px`) shows 实扣 (`32px` mono) + S1 official comparison (`官方价 ~~$x~~` / `省 $y (z%)` green); Middle shows aligned 时间 & 费用 bars; Right (`380px` F2 ledger) lists `数量 × 单价 = 金额` per billed line (input, image, cache read/write 5m/1h, audio, output, per-call/tool, min charge, whole-order discount/surcharge, 实扣). Facts line: 推理强度, 接口, IP, searchable `X-Request-Id` with copy. Failed requests lead with 发生了什么, charge status, upstream message. **No raw-data toggle for anyone.**
   - **S1 official-price rules:** Snapshot at billing only (`quote.official.total_microusd`); list prices apply to input/output only; skip comparison for long-context tiers, min charges, per-call models or missing list prices; hide when saving < 1%; never repeat savings on list rows.
2. **`Agent 会话` (`/console/usage?tab=sessions` → `/console/usage/sessions/:id`):**
   - Summary KPI row (`活跃会话数` / `总轮次与子代理` / `缓存命中率` / `相对官方节省`).
   - Session table shows first-prompt title, model + English mono tags (`main`, `subagent`, `compact`, `review`), retried/failed badges, turns + inline activity sparkbar, cache ratio, cost & S1 saving; row opens full-page swimlane/thread detail.
3. **`生成任务` (`/console/usage?tab=tasks`):**
   - Segmented type filter (`全部 / 视频 / 图片 / 上传的文件`).
   - Four accounting summary cards aligned to real settlement contracts: `进行中任务` / `已完成` / `预扣冻结 (hold)` / `实扣与退款 (charge / refund)`.
   - Conditional `expiring_soon` warning banner when artifacts approach 48h retention (white card + ink border, semantic icon/title only).
   - Media-first rows with real aspect-ratio thumbnails, prompt/model metadata, exact `hold / charge / refund` accounting, expiry countdown, and download/retry actions.

---

## 5. Feedback & system states

### 5.1 In-page notices & Toast (Alert A 极轻红点 / Alert D 柔红细边 + 墨条 Toast)

- **Regular notices & single-Key 402 caps (Alert A — never pastel pink or black bricks):** `InlineNotice` (sole canonical notice; `Banner` is an internal alias), `FieldMessage` and non-blocking banners sit on `--lazu-notice-bg` (`#FAFAFA` light / `#171718` dark) with `1px` whisper border (`--lazu-notice-edge`), `8px` radius, `7px` muted semantic dot (`#16A34A` / `#D97706` / `#C81E1E`, dark `#4ADE80` / `#FBBF24` / `#E5484D`), `13px` title/body, and a quiet text link right (`调整上限 →`). Neutral info uses `#F4F4F4` + `#111111` (dark `#1F1F21` + `#EDEDED`, zero blue). Zero pink fills (`#FEF2F2`/`#FECACA`), zero solid-black bricks on light pages, zero left stripes.
- **Account-wide hard-stop alerts (Alert D):** Only when the entire account is blocked (e.g., balance exhausted across all Keys), keep pure surface (`#FFFFFF` light / `#171718` dark) and upgrade the `1px` border to subtle low-saturation crimson (`rgb(200 30 30 / 24%)` light / `rgb(229 72 77 / 30%)` dark) with muted dot and compact secondary action button.
- **Toast (ink/paper inversion):** Neutral ink `#141414` bg + `#EDEDED` text light (`#EDEDED` bg + `#111112` text dark), `8px` radius, semantic colour on the `16px` icon only (`--lazu-toast-*`). Bottom-right desktop (bottom-center mobile); 4s success/info, 8s warning/error (error always dismissible, deduped 4s, throttled 2 per 2.2s). Copy follows **事实 → 影响 → 一个动作** (no stack traces or bare HTTP codes).
- **Act + Undo (avoid unnecessary confirm dialogs):**
  - _Reversible_ (toggle/freeze/role): execute immediately, toast offers reverse verb.
  - _Deferred delete_ (Key/model/source/file/invite): strike-through row with 10s countdown `undo-toast` (`⌘/Ctrl+Z` cancels; fires via `keepalive` on leave).
  - _Server-reversible_ (remove member): execute + 10-minute server undo.
  - _Irreversible destructive_ (delete account, dissolve project): centered `GateModal` requiring exact typed name.

### 5.2 System states (`paper-states`)

Volume matches frequency: rare full-page states get `StatusPage`; frequent card states get zero decoration.

- **Full-page (`StatusPage`):** Centered — one `Instrument Serif` (`80–120px`, only serif on the page) status mark (`404`, `403`, `Error`, `Off`, `Expired`, `Revoked`, `Joined`, `Paid`, `Unpaid`, `Removed`) + `Geist 22/600` heading + one sentence + optional mono context pill + at most 2 buttons + optional "did you mean" link (`route-suggest.ts`, edit distance ≤ 2). Crash page requires `role="alert"` and auto-reloads once on stale chunks (`stale-chunk.ts`). Never render a full-page status while still loading.
- **Loading:** Single `15px` hairline spinner (`AppLoading` skeleton for route switches; 300ms delay; keeps spinning under `prefers-reduced-motion`).
- **Empty:** Actionable empty = `1.5px` dashed slot (`max-width: 340px`, no hover state, no icon) with heading ("还没有 X"), one line, one button. Non-actionable empty = plain text only. Empty tables hide their header row.
- **Inline error (`ErrorState`):** Broken hairline with a single `5px --lazu-danger` dot, heading, cause, ghost retry button, mono trace ID (`role="alert"`). Never reuse `EmptyState` for load errors.
- **Payment records:** Stripe returns & payment links land on `/console/wallet?top_up_id=…`, pinning `topup-record.tsx` above balance (handles confirming / credited / unpaid in one skeleton; `/payment/document` is compatibility redirect only).

---

## 6. Phase-1 unchanged pages (Wallet, Health, API Keys)

During G2 Phase-1 rollout these three pages keep their locked structures unchanged (inheriting only shared G2 colours/radii):

### 6.1 Wallet (`/console/wallet`)

- Two peer underline views: `充值` and `账单` (reading authoritative wallet ledger & top-up orders; opens on user's last checkout amount).
- **`充值`**: Two side-by-side cards (stacked on phone): `360px` balance card (large sans tabular figure, `余额偏低` badge below threshold, low-balance mail switch) + amount card (`3×2` presets + `自定义`, ink outline on selected tile, direct pay button `"前往支付 $20.00"` with no extra confirmation; contact slot if no payment method configured).
- **`账单`**: Balance + CSV export → 6-month `每月消耗` bar card → month table (`入账 · 消耗 · 月末结余`, `本月` badge) → 6-month `充值记录` (rows expand in place; `历史记录` opens `780px` dialog). Month view shows `期初 · 入账 · 消耗 · 结余`, daily bars, 10-row day table + `显示全部`. Day opens as centered `560px` dialog (per-model rows, log link, 前一天/后一天; failed read shows `—`, never `0`). URL persists `?tab=bill&month=&day=&top_up_id=`.

### 6.2 Model Health (`/console/health` · Cards C′)

- One card per model with each actual lane's status, 7-day history and metrics (3 cols desktop, 2 below `1100px`, 1 on phone; families stay expanded in maker order).
- **Probes & cells:** Probes count with customer traffic; each cell shows only what was measured inside its own `bucket_seconds` slice (normally 2h; 6h for images) — never carried forward. Status colour reflects the router's live breaker verdict. Broken outputs count against availability; `暂无数据` ≠ healthy. Upstream pools, vendor shares and uncheckable hatched cells are admin-only.
- **Metrics by modality:** LLM (`可用率 · 首字 p50/p95 · 输出 tok/s`, `截断` shown only at `>= 2%` warning); Embedding/rerank/audio (`可用率 · 延迟 p50/p95`); Image/video (`可用率 · 生成耗时 p50/p95`); Search (`可用率 · 响应 p50/p95`, per provider).
- Single-lane models omit redundant lane labels; discount-only models show `仅 Agent 专线` once in card head; healthy families omit summaries; healthy lanes may use shape + sr-only label while degraded/down keep visible words. Each timeline is one Tab stop (`Left/Right`, `Home/End`, `Escape`).

### 6.3 API Keys (`/console/token` · B + E)

- **Copy-first list:** Toolbar stands `14px` above the table card (status tabs with counts on left — `启用中`, plus `快用完` / `7 天内到期` only when non-zero; search, sort, `创建密钥` on right; column picker in table header). Row selection replaces toolbar with quiet selection bar (`停用 / 删除 / 取消`). Key cell copies full value on click (fetching on demand; falls back to inline reveal if clipboard denied); reveal hides after 60s (30s for team reveal). Full secrets are never returned in lists, persisted caches, or logs. Tool `product` renders as a badge.
- **Multi-address strip:** When an administrator enables extra API addresses (`全球加速` / `国内直连`), customers see a compact copy strip below the page head; unenabled addresses are refused with `address_not_enabled` (`LZ-2307`).
- **Create & Edit:** Create is one compact screen (`名称`, `额度` default `$50`, `有效期`, `线路` for OpenAI/Claude/Gemini resolved by `vendor_id`, collapsed `更多设置` with two-pane `模型范围` & plain key/value `标签`). Creating a single Key immediately opens Connect dialog E. Edit opens at `880px` centered dialog.
- **Connect dialog (E, `880px` centered modal):** Left rail of 12 tools; `默认模型 / 轻量模型 / 线路` selectors (derived from live pricing catalog & endpoint markers; same-vendor default for light model, free to override); custom-scheme import links only (a Key never travels in an `https://` URL); shell/installer/source snippets **never embed the raw Key** (prompted silently or read from `LAZU_API_KEY`; only local config files like `settings.json`/`.env` include the secret). Footer actions save `product` + `vendor_groups` via `PUT /api/token/?connect_only=true`.

---

## 7. Settings, Customer Accounts, Model Ops & Team Projects

### 7.1 Settings (`/console/personal`, `/console/setting`)

- **Row system (`松`):** `label | value + actions | explanation` (action stays beside value; collapses to single column `< 640px`).
- **Personal settings:** Single `760px` column, `1fr | 288px` rows, three cards (`账号`, `邮件`, `数据`); switches save immediately. Language/theme/logout live in top bar only.
- **Platform settings:** Four tabs (`Accounts & access`, `Billing`, `Models & upstreams`, `Observability`); one group mounted at a time (no `868px` cap so 3 columns fit); unsaved-switch guard modal; long templates preview in 1 line and edit in modal. Deployment env credentials show as one status line only where actionable (mail test-send, probe override; none on Billing). Account tiers live under `Accounts & access` as `速率与等级` (never reuse `档位`).

### 7.2 Customer Accounts (`/console/organizations`)

- Customer ledger (excluding platform members) with 6 server-side filters and `1160px` two-column centered detail dialog (`J`/`K` adjacent navigation; full-screen sheet on phone): Left (`380px`) holds avatar, badges, inline row edits (`余额 / 专属折扣 / 速率 / 接入地址 / 显示名称 / 备注`), 30-day peak rate gauge (warning ≥ 60%, danger ≥ 90%), and account actions; Right shows 30-day metrics/bars, spend by model, and tabs (`API Keys / 账本 / 会话`, pending orders with `补单` confirmation).

### 7.3 Model Operations (`/console/model-ops`)

- Two pages (`模型` and `来源`; `待处理` lives inside `模型`; `专属折扣` lives at `/console/price-plans`). Vocabulary: `厂商` (maker), `来源` (upstream credential), `线路` (`稳定 / Agent 专线`) — never `档位` or `渠道` in operator copy.
- **Order & facts:** Every catalog surface reads the server's single order (maker order → newest release → flagship before light). Daily `models.dev` sync fills empty facts and proposes billing-affecting diffs under `待处理`.
- **Ratio pricing & dialogs:** Each lane prices as a percent of official list price (or rare pinned override via `改单项`); billing reads stored price versions only. Model opens in a centered dialog (up to `1080px`, single height from frame 1, zero prose explanations): `资料` overview + inline `编辑资料` preview, side-by-side lane cards with 48h source bars and in-place `改价` with before/after confirmation. Source opens in a centered `880px` dialog (`凭据 / 模型 / 线路`). Long-context pricing edits per lane under one switch & shared threshold (neutral `长上下文` tag in logs).

### 7.4 Team Projects (`/console/project/*`)

- **Project model:** Every user owns one default project; the first invitation upgrades it in place to a shared project (project switcher appears only when belonging to ≥ 2 projects). Balance (`User.quota`), tier and discounts belong to the project owner (`payer_user_id`), independent of request `actor`.
- **Fixed v1 rules (never configurable):** One kind of Key (belongs to project + human owner; never inherits payer's platform role); removal or self-leave stops all of that member's Keys in that project immediately (10-minute undo window restores prior state only); invite links valid 3 days (24h reminder + expiry notice; signed-out flow `"用 <email> 继续"` auto-verifies & accepts); max 200 non-deleted Keys per person per project; monthly budgets reset 1st `00:00 UTC` (no rollover); 6 distinct rejection codes (`member_budget_exceeded`, `key_budget_exceeded`, `project_budget_exceeded`, `model_not_allowed`, `insufficient_quota`, `project_access_suspended`).
- **Permissions:** Owner manages billing portal, admin invites/promotions, settings and dissolution (typed-name gate); Owner & Admin invite/manage ordinary members, view project Keys and approve member budget requests; Members manage own Keys and request budget increases. Revealing another member's Key writes an audit row and notifies that member.
- **Member edit & reasoning-effort cap (`A2 填线`):** Row `编辑` opens a `520px` centered dialog (3 fields only: monthly budget, allowed models, reasoning-effort cap; no member detail page). Ladder `minimal < low < medium < high < xhigh < max` (`""` = uncapped); layers only narrow (project default → member cap → Key cap). Gateway clamps outbound effort/thinking budgets (`X-Lazu-Effort-Applied`, logged as `被降 N 次`) and strictly rejects before calling upstream if a model has no supported level ≤ cap and cannot turn thinking off. Control (`components/ui/effort-cap.tsx`) is a full-clickable/draggable 6-stop slider (`role="slider"`).
- **Invoices & budget notices:** Stripe top-ups issue overseas English Invoices by DUBRIO LLC (`billing_address_collection=auto`), sending one credit-added email pointing to Stripe's hosted Invoice page (see [emails.md](emails.md)). Members receive warning + used-up notices; managers receive used-up only (once per budget/month/limit).
- **Members empty state (E2):** Real `.pj-table` with owner row, inline invite row, and one greyed placeholder row; later invitations open a `440px` single-column dialog.

---

## 8. Shared page invariants & production references

- **Model directory (`/models`, `/console/models`):** One hero price per card; exception-only badges; context rounds to one decimal (`1M`, never `1000k`).
- **Legal pages (`/privacy`, `/terms`):** Page head + scroll-following chapter rail + mono enumerators; links preserve URL locale prefix.
- **Key inspector:** `/console/key` redirects to Keys table with inline per-Key usage; public `/key` stays for Key Pass users.
- **Logout confirmation:** Shared `CompactConfirmation` (`210px` wide, `10px` radius, danger-soft confirm).
- **Production references:** `apps/web/src/styles/yunmu.css`, `apps/web/src/components/layout/PageLayout.tsx`, `brand/tokens/colors.css`, `brand/tokens/ui.css`, `brand/tokens/data-viz.css`.
