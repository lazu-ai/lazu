# Console System — F1 · 清风纸境 (Pure Neutral & Elevated Charcoal)

**Status: LOCKED (F1 清风纸境 · 2026-12-05，取代旧版 P1 `#F7F7F7` 嵌板壳层)** · **Canonical master:** [BRAND.md](BRAND.md)

Governs all `/console/*` surfaces, shared console interaction contracts, feedback/state primitives, and console domain workflows. Shares `:root` tokens in `brand/tokens/` with public web and Docs.

---

## 1. Shell, spacing & radii (F1 · 清风纸境)

- **Airy paper shell (`Shell 2 + 2T2`: `#FFFFFF` topbar/collapsible rail × `#FAFAFA` open expanse × `#FFFFFF` cards).** Collapsible `208px ⇄ 56px` borderless left sidebar (`⇤/⇥` toggle at top; intact Lazu wordmark bottom-left switching to intact K2 matrix icon when collapsed to `56px`, subtle crimson logout icon bottom-right with confirm) and `58px` full-width topbar sit cleanly on pure white `#FFFFFF` (`#0D0D0E` dark), opening onto a vast `#FAFAFA` (`#111112` dark) open expanse that carries `12px`-rounded `#FFFFFF` (`#171718` dark) cards with `1px solid #E5E5E5` outer borders + `0 1px 2px rgb(0 0 0 / 4%)` whisper lift (`rgb(255 255 255 / 9%)` zero-shadow dark) and `#EFEFEF` (`7.5%` dark) inner dividers. Active nav uses pure neutral `#F1F1F1` (`#202022` dark) fill + `#111111` (`#EDEDED` dark) medium-bold ink (zero left accent stripes, zero teal wash). Single-level workspace navigation never forces nested `< back` sub-menus; platform-admin entries live in the bottom sidebar section (role-adaptive disclosure only, not a tenant-scope switch).
- **Dual centered widths (`980px` Airy Showcase / `1240px` Wide Workspace).**
  - **`980px` 居中留白舞台**：用量总览（`/console`）、钱包余额（`/console/wallet`）、偏好设置（`/console/personal`）等低密度决策页，在宽屏上呈现充足呼吸感与“大气感”。
  - **`1240px` 宽幅高密度工作台**：请求日志（`/console/usage`）、API Keys（`/console/token`）、模型健康矩阵（`/console/health`）、视频与异步任务（`/console/usage?tab=tasks`）、模型目录（`/console/models`）与运营台。与 `980px` 共享完全一致的无框顶栏与侧栏，主区平滑拓宽近 30% 以从容装载高密度表格与探针矩阵。
- **58px Shell 2 + 2T2 global ecosystem topbar.** Full-width `58px` bar on `#FFFFFF` (`#0D0D0E` dark): top-left pure-neutral `[Avatar] Personal ⌄` master account dropdown (holding Workspace Switcher, Quick Jump, Language, Theme, and crimson Sign Out — eliminating extra top-right moon/globe/avatar icon clutter); centered borderless soft-fill (`#F4F4F4` / `#1A1A1C`) `⌘K` search pill; right side carries clean cross-surface links (`首页 · 模型 · 文档 · 对比`) + hairline divider + `2T2` live balance (`$128.40`) and `充值` button. Unauthenticated public pages display the intact Lazu Logo top-left.
- **Locked F1 radii & de-boxing.** `5C` inputs & `8M1` neutral shells `6px`; `1A` buttons & global topbar controls `8px`; cards, unified KPI grids, tables, DateRange calendar, and overview release banner `12px`; `4C` centered dialogs `14px`; tooltips `7px`. At most one solid ink CTA (`#141414` / `#EDEDED`) per screen. Prefer one unified hairline-divided KPI grid over isolated heavy boxes, and keep `8M1` table micro-chips to ≤3 per row without colored pastel fills.
- **Outer card border vs inner whisper hairlines.** Card outer frames use `#E5E5E5` + `4%` whisper shadow (`rgb(255 255 255 / 9%)` dark) so cards stay legible on low-gamut office displays; internal table/section dividers stay whisper-light `#EFEFEF` (`rgb(255 255 255 / 7.5%)` dark); `5C` inputs use `#CCCCCC` (`18%` white dark) + `3px` soft focus/error outer halo.
- **Elevated Charcoal dark mode (`#111112`).** Topbar & sidebar `#0D0D0E` (active `#202022`), open expanse & recessed inset billing ledger `#111112`, cards `#171718` (zero drop shadow), dialogs `#1E1E20`, muted controls `#1A1A1C`, selected `#202022`/`#242426`, executable code blocks `#0B0B0C`, inner hairlines `rgb(255 255 255 / 7.5%)`, primary ink & CTA `#EDEDED` (on-action `#111112`), WCAG AA+ muted ink `#8E8E93` (light `#6E6E6E`), pure neutral monochrome charts (`#2A2A2E` / `#3A3A3D` default, `#EDEDED` peak). Avoids `#000000` dead-black halation during prolonged console use while harmonizing seamlessly with the `#000000` Homepage Cinema Darkroom.
- **Console type & icons.** 100% zero-serif (`Geist` + `0 KB` native CJK) throughout; unified `1.5px` stroke monochrome icons. Page titles `Geist 600` (`22px–26px`, `-0.025em`); display money `Geist 600` with `tabular-nums` (scaling down rather than wrapping/clipping); `Geist Mono` reserved for real data (IDs, endpoints, prices, code, formulas and chart axes) — never shouty all-caps eyebrow spam.
- **Information architecture.** Primary workspace navigation: 用量总览 (`/console`), API Keys (`/console/token`), 请求日志 (`/console/usage`), 视频任务 (`/console/usage?tab=tasks`), 钱包余额 (`/console/wallet`), 模型健康 (`/console/health`), and 偏好设置 (`/console/personal`). Models catalog (`/models`, `/console/models`) and Docs remain reachable from the global topbar regardless of module flags.

---

## 2. Core interaction invariants

1. **Shared primitives only.** Compose `apps/web/src/components/ui/`; never fork private button, modal, table, or field styles.
2. **Selection.** Pure neutral background (`#F1F1F1` / `#ECECEC` light; `#202022` / `#242426` dark) + weight + foreground (`#111111` / `#EDEDED`) only — zero left accent stripes, rails, brackets, or arrows.
3. **Zero side drawers (no exceptions).** Editing and detail tasks open as centered dialogs; 1–3 field edits may expand inline. Below `768px` every dialog becomes a bottom full-screen sheet (44px close top-right, no drag handle, 1/3 + 2/3 footer actions 44px tall). Read-only detail for a single table row (e.g. a request usage record) expands inline beneath that row so the reader never loses scroll position. Irreversible or permission-changing actions require explicit confirmation.
4. **Motion & silent scroll.** `120–180ms` direct ease (zero bounce), respecting `prefers-reduced-motion`; global silent scroll via `brand/tokens/ui.css` (scrollable regions signal depth with cut-off rows, footer counts or sticky headers).
5. **Dialog & control contract (`components/ui`):**
   - `Button` requires an explicit `variant` prop. In dialog footers, right-most is neutral ink primary (`#141414` light / `#EDEDED` dark) and exit sits to its left. Destructive confirmation uses solid `danger` (`#C81E1E` / `#E5484D`); the trigger entry is red text on clean surface.
   - Menus/popovers: `10px–12px` radius, `1px` whisper hairline, `4px` inset, `6px–8px` rows, selected row tinted pure neutral (`#F1F1F1` / `#202022`) with ink text and trailing check; portalled popups carry their own control recipe class.
   - Switch: `36×20` track (neutral ink `#141414` on, `#D4D4D4` off; dark `#EDEDED` on, `rgb(255 255 255 / 18%)` off), `16px` knob.
   - Modal: pinned header and footer, scrolling body only, `max-height: 86dvh`; picking inside a dialog swaps its page rather than stacking a second dialog (except explicit irreversible confirmations). Escape and outside click cancel before submission; in-flight irreversible requests keep busy protection.
   - List rows: one shared measurement (`12px–16px` padding, `13px` values, `12px` labels/headers) from `apps/web/src/styles/ui.css` across all tables (settings rows keep their own column system).
   - Two switch controls: `2px` ink underline strip for peer views; borderless soft segmented box (`8px–9px` radius, `#EFEFEF` / `#1A1A1C` track, `#FFFFFF` / `#242426` active) for table filters. Theme switch is monochrome (`150ms` ease, no glow/spring).

---

## 3. Console overview (`/console` · `980px` Airy Showcase)

1. **Top dismissible V3 darkroom release banner (Overview only, optional):** When major new flagship models or pricing updates launch, a `144–156px`, `12px`-rounded darkroom architectural photography banner sits above the overview heading with calm 4-tier warm-neutral copy, `1 / 2 ‹ ›` slide controls, and `×` dismiss (never blocks workflow, never shows ad clutter, stays dismissed once closed).
2. **Head & controls:** Single-line `Geist 600` heading + one-line caption left; compact timezone pill, filter button, and range selector (`24 小时 / 7 天 / 30 天 / 90 天 / 自定义`) right, comparing against the previous equal range. Counts compact to `k / M / B` (`components/ui/metric-format.ts`). Peer view underline strip (`总览 / 用量趋势 / 按模型`) directly beneath the head.
3. **Conditional `NeedsLine` notice (hidden when healthy):** Renders only when real data crosses an actionable threshold (runway < 7 days, single-Key 402 budget exhaustion, or success rate < 99%). Regular notices and single-Key 402 caps use **Alert A** (`#FFFFFF` / `#171718` surface + `1px` whisper hairline `#EFEFEF` + `7px` muted dot `#D97706` / `#C81E1E` / `#E5484D` + clean text action `调整上限 →`); account-wide service stops (e.g. balance zeroed) escalate gently to **Alert D** (pure `#FFFFFF` / `#171718` surface + subtle `24%/30%` crimson hairline). Never show a standing "All systems healthy" banner, pastel pink alert boxes, or jarring solid-black alert bricks on light pages.
4. **Row 1 — Unified 5-column KPI hairline grid:** `总花费` · `可用余额与续航` · `请求数` · `Token 总量` · `缓存命中率`（or `成功率` when errors occur）, composed inside one shared `12px` white hairline-divided panel with muted label, bold tabular figure, and previous-period delta below.
5. **Row 2 — Two side-by-side summary panels:**
   - **Top API Keys** (masked prefix, monthly budget progress bar, inline `已达上限` crimson status when capped, `查看全部 ›` → `/console/token`).
   - **最近 Agent 会话** (recent sessions with clean muted mono metadata `subagent / compact / review`, turn count, cache ratio, `查看全部 ›` → `/console/usage?tab=sessions`).
6. **Row 3 — Pure neutral monochrome daily usage chart + Top Models linkage:** Full-width `#FFFFFF` panel (`#171718` dark) with neutral single-series bars (`#D4D4D4` default, `#141414` peak/selected; dark `#3A3A3D` / `#EDEDED`), paired with a clickable **Top Models** breakdown list that isolates the chart on click; stacked multi-model view uses 5-step pure neutral greys with `2px` gaps and focus isolation; muted crimson (`#C81E1E` / `#E5484D`) appears on error/failure markers only.
7. **Zero-request empty state:** Calm, uncluttered F1 card with one-sentence guidance, one-click Key creation, and a single copyable quick-connect command (`#0B0B0C` code block) — no decorative oversized illustrations.
8. **Platform admin overview:** Service quality (G3 zero-box cells, red < 99%), revenue/cost/gross margin, user growth & new-user funnel (注册 → 首个请求 → 首次充值), worst-first model success list, and top-up ledger in the same F1 Pure Neutral & Elevated Charcoal grammar.

---

## 4. Usage & Logs (`/console/usage` · `1240px` Wide Workspace)

Three distinct peer underline views — never merge Agent sessions and async generation into one mixed table:

1. **`API 调用` (`/console/usage?tab=requests` · M3 + L1 + S1):**
   - `1240px` F1 wide canvas (`#FAFAFA` / `#111112`) carrying a single `12px` `#FFFFFF` (`#171718` dark) log table card topped with a compact monochrome traffic histogram (neutral bars `#E4E4E4`/`#2A2A2E`, peak `#141414`/`#EDEDED`, red bar `#C81E1E`/`#E5484D` strictly for real failures/402); inline summary strip (`实扣 · 请求 · RPM · 缓存命中`) alongside search, lane segmented switch (`全部 / 稳定 / Agent`), and status filter (`用户 / 通道 / 重试` platform-only).
   - **List (L1 + 8M1):** Lane uses pure-neutral `6px` shells (`稳定` solid ink shell `#141414`/`#EDEDED` vs `Agent` soft gray shell `#F2F2F2`/`#222226`) — no `分组` column; `◆ 改走稳定` warning marker when served on stable instead of requested lane. Status follows **`8M1` zero-colored-fill shells** (pure neutral soft shell + `5.5px` muted signal dot: `• 成功` / `• 波动` / `• 402` crimson text; failed rows not painted; max ≤3 micro-chips per row). Merged columns: `输入 → 输出` (`42.0K → 2.4K`) and `用时 · 首字` (`2.4s · 0.8s`). Amounts read to 4 decimals (`$0.0418`; 6 decimals below `$0.001`). Row click expands detail inline (time cell carries `aria-expanded`; no `详情` button column).
   - **Theme-adaptive inline usage ledger (M3 + F2 + S1 — zero black slabs on light pages):** Expands inline beneath its row inside `--lazu-surface-inset` (**light mode: `#F7F7F7` soft paper inset + `1px solid #E5E5E5` border + crisp `#FFFFFF` inner F2 ledger card; dark mode: `#111112` recessed charcoal inset + `#171718` inner F2 ledger card**) without repeating model/lane/time. Left (`220px`) shows 实扣 (`28px–32px` mono) + S1 official comparison (`官方标价 ~~$x~~` / `已省 $y (z%)` `#15803D`/`#52B788`); Middle shows aligned monochrome 耗时分布 & 费用结构 bars; Right (`380px` F2 ledger card) lists `数量 × 单价 = 金额` per billed line (input, image, cache read/write 5m/1h, audio, output, per-call/tool, min charge, whole-order discount/surcharge, 实扣合计). Facts line (`#6E6E6E`/`#8E8E93` WCAG AA+): 接口, 上游节点/IP, 推理强度, searchable `X-Request-Id` with copy. Failed requests lead with 发生了什么, charge status, upstream message. **No raw-data toggle for anyone.** (Executable code blocks remain `#0B0B0C` everywhere.)
   - **S1 official-price rules:** Snapshot at billing only (`quote.official.total_microusd`); list prices apply to input/output only; skip comparison for long-context tiers, min charges, per-call models or missing list prices; hide when saving < 1%; never repeat savings on list rows.
2. **`Agent 会话` (`/console/usage?tab=sessions` → `/console/usage/sessions/:id`):**
   - Summary KPI row (`活跃会话数` / `总轮次与子代理` / `缓存命中率` / `相对官方节省`).
   - Session table shows first-prompt title, model + English mono tags (`main`, `subagent`, `compact`, `review`), retried/failed badges, turns + inline activity sparkbar, cache ratio, cost & S1 saving; row opens full-page swimlane/thread detail.
3. **`视频与异步生成任务` (`/console/usage?tab=tasks` · `1240px` Wide Workspace):**
   - Segmented type filter (`全部 / 视频 / 图像 / 参考图`).
   - Four `12px` accounting summary cards aligned to real settlement contracts: `进行中任务` / `7 日已完成` / `当前预扣冻结 (Hold)` / `7 日实扣 / 失败已退 (Charge / Refund)`.
   - Conditional `expiring_soon` **Alert A** notice when artifacts approach 48h retention (`#FFFFFF`/`#171718` surface + `#EFEFEF` hairline + amber dot + `筛选即将过期 →`).
   - Media-first dense rows with clean un-overlaid `16:9` thumbnails, prompt/model specs (`minimax-h3 · 2K FlashVSR+ · 10s · 9 图 Ref2VA`), live progress bars for running renders, exact `Hold / 实扣 / 退差` accounting, expiry countdown, and download/retry actions.

---

## 5. Feedback & system states

### 5.1 In-page notices & Toast (7C 胶囊徽章条 / Alert D 柔红细边 + 底部居中倒计时 Toast)

- **Regular notices, single-Key 402 caps & 48h expiry reminders (`7C` — never pastel pink or black bricks):** `InlineNotice` (sole canonical notice; `Banner` is an internal alias), `FieldMessage` and non-blocking banners sit on `--lazu-notice-bg` (`#FFFFFF`/`#FAFAFA` light; `#171718` dark) with `1px` border (`#E5E5E5` / `rgb(255 255 255 / 9%)`), single-line capsule pill radius (auto-switching to `12px` radius on multi-line wrap), left mono semantic prefix (`402` / `48h`), `13px` title/body, and a quiet text link right (`调整上限 →`). Neutral info uses `#F4F4F4` + `#111111` (dark `#1A1A1C` + `#EDEDED`, zero blue). Zero pink fills (`#FEF2F2`/`#FECACA`), zero solid-black bricks on light pages, zero left stripes.
- **Account-wide hard-stop alerts (Alert D):** Only when the entire account is blocked (e.g., balance exhausted across all Keys), keep pure surface (`#FFFFFF` light / `#171718` dark) and upgrade the `1px` border to subtle low-saturation crimson (`rgb(200 30 30 / 24%)` light / `rgb(229 72 77 / 30%)` dark) with `STOP` prefix and compact action button.
- **Toast (`7C` ink/paper inversion):** Neutral ink `#141414` bg + `#EDEDED` text light (`#EDEDED` bg + `#111112` text dark), `10px` radius, semantic colour on the `5.5px–7px` dot/icon only (`--lazu-toast-*`), with bottom countdown progress hairline on undo toasts. Bottom-center desktop & mobile; 4s success/info, 8s warning/error, 10s deferred-delete undo (error always dismissible, deduped 4s, throttled 2 per 2.2s). Copy follows **事实 → 影响 → 一个动作** (no stack traces or bare HTTP codes).
- **Act + Undo (avoid unnecessary confirm dialogs):**
  - _Reversible_ (toggle/freeze/role): execute immediately, toast offers reverse verb.
  - _Deferred delete_ (Key/model/source/file/invite): strike-through row with 10s countdown `undo-toast` (`⌘/Ctrl+Z` cancels; fires via `keepalive` on leave).
  - _Server-reversible_ (remove member): execute + 10-minute server undo.
  - _Irreversible destructive_ (delete account, dissolve project): centered `4C` `GateModal` requiring exact typed name.

### 5.2 System states (`9E3` Empty + `10N3` 404/500)

Volume matches frequency: rare full-page states get `10N3` `StatusPage`; frequent card states get `9E3` architectural dot-grid empty slots.

- **Full-page (`10N3` `StatusPage`):** Retains the global `Shell 2` topbar & `⌘K` search so users are never stranded. Centered **intact normal official Lazu Logo (never distorted, broken, or recolored)** + mono status code (`HTTP 404 · NOT FOUND`) + `Geist 22/600` heading + calm explanation + route-suggestion CTA (`route-suggest.ts`, edit distance ≤ 2) & secondary `返回首页` + 3 high-frequency quick-jump cards (`/console`, `/console/token`, `/docs`). 500 crash variant adds `role="alert"`, mono Trace ID, and single auto-reload on stale chunks (`stale-chunk.ts`). Never render a full-page 404 while still loading.
- **Loading:** Single `15px` hairline spinner or quiet surface skeleton (`AppLoading` for route switches; 300ms delay; keeps spinning under `prefers-reduced-motion`). Never flash `9E3` while loading.
- **Empty (`9E3`):** Subtle `16px` architectural dot grid (`radial-gradient`) + centered intact normal K2 matrix crest + concise heading + one primary button covering 4 real triggers: zero Keys, zero requests, unused video/wallet module, and filtered zero-match (primary action switches to `清空全部筛选`). Empty tables hide their header row. Zero cheesy illustrations.
- **Inline error (`ErrorState`):** Distinct surface card with subtle crimson border (`rgb(200 30 30 / 28%)` / `34%` dark), heading, cause, retry button, mono trace ID (`role="alert"`). Any HTTP 5xx or timeout strictly renders `ErrorState` — never falls back into `9E3` `EmptyState`.
- **Payment records:** Stripe returns & payment links land on `/console/wallet?top_up_id=…`, pinning `topup-record.tsx` above balance (handles confirming / credited / unpaid in one skeleton; `/payment/document` is compatibility redirect only).

---

## 6. Core domain pages (Wallet, Health, API Keys)

All three pages adopt **F1 · 清风纸境** surfaces (`#FAFAFA`/`#111112` expanse, `12px` `#FFFFFF`/`#171718` whisper cards, `8px–9px` controls, Alert A/D & G3 text) with their domain layouts:

### 6.1 Wallet (`/console/wallet` · `980px` Airy Showcase)

- Two peer underline views: `充值` and `账单` (reading authoritative wallet ledger & top-up orders; opens on user's last checkout amount).
- **`充值`**: Two side-by-side cards (stacked on phone): `360px` balance card (large sans tabular figure, `余额偏低` badge below threshold, low-balance mail switch) + amount card (`3×2` presets + `自定义`, ink outline on selected tile, direct pay button `"前往支付 $20.00"` with no extra confirmation; contact slot if no payment method configured).
- **`账单`**: Balance + CSV export → 6-month `每月消耗` bar card → month table (`入账 · 消耗 · 月末结余`, `本月` badge) → 6-month `充值记录` (rows expand in place; `历史记录` opens `780px` dialog). Month view shows `期初 · 入账 · 消耗 · 结余`, daily bars, 10-row day table + `显示全部`. Day opens as centered `560px` dialog (per-model rows, log link, 前一天/后一天; failed read shows `—`, never `0`). URL persists `?tab=bill&month=&day=&top_up_id=`.

### 6.2 Model Health (`/console/health` · Cards C′ · `1240px` Wide Workspace)

- One `12px` card per model with each actual lane's status, 7-day 24-tick probe history and metrics (3 cols desktop in `1240px` grid, 2 below `1100px`, 1 on phone; families stay expanded in maker order).
- **Probes & cells:** Probes count with customer traffic; each cell shows only what was measured inside its own `bucket_seconds` slice (normally 2h; 6h for images/video) — never carried forward. Status colour reflects the router's live breaker verdict (`#16A34A`/`#4ADE80` ok, `#D97706`/`#FBBF24` degraded, `#C81E1E`/`#E5484D` down). Broken outputs count against availability; `暂无数据` ≠ healthy. Upstream pools, vendor shares and uncheckable hatched cells are admin-only.
- **Metrics by modality:** LLM (`可用率 · 首字 p50/p95 · 输出 tok/s`, `截断` shown only at `>= 2%` warning); Embedding/rerank/audio (`可用率 · 延迟 p50/p95`); Image/video (`可用率 · 生成耗时 p50/p95 · 失败自动退差`); Search (`可用率 · 响应 p50/p95`, per provider).
- Single-lane models omit redundant lane labels; discount-only models show `仅 Agent 专线` once in card head; healthy families omit summaries; healthy lanes may use shape + sr-only label while degraded/down keep visible words (e.g. `自动回切稳定`). Each timeline is one Tab stop (`Left/Right`, `Home/End`, `Escape`).

### 6.3 API Keys (`/console/token` · B + E · `1240px` Wide Workspace)

- **Multi-address copy strip:** When extra API addresses (`全球加速 https://api.lazu.ai` / `国内直连 https://cn.lazu.ai`) are enabled, a clean `12px` white hairline strip sits directly below the page head for one-click endpoint copying; unenabled addresses are refused with `address_not_enabled` (`LZ-2307`).
- **Alert A single-Key 402 notice:** When any Key hits its monthly cap, an Alert A strip surfaces directly above the filter bar (`<key> 已达到本月预算上限，后续请求返回 402 且不重试，其余密钥不受影响` + `调整上限 →`).
- **Copy-first dense list:** Toolbar stands `14px` above the `12px` table card (status tabs with counts on left — `启用中`, plus `已达上限` / `已停用` / `7 天内到期` when non-zero; search, sort on right; primary ink `创建密钥` button in page header). Row selection replaces toolbar with quiet selection bar (`停用 / 删除 / 取消`). Key cell copies full value on click (fetching on demand; falls back to inline reveal if clipboard denied); reveal hides after 60s (30s for team reveal). Full secrets are never returned in lists, persisted caches, or logs. Budget column shows neutral progress bar (crimson only when capped at 100%); lane & model scopes render as clean de-boxed mono text.
- **Create & Edit:** Create is one compact centered dialog (`名称`, `额度` default `$50`, `有效期`, `线路` for OpenAI/Claude/Gemini resolved by `vendor_id`, collapsed `更多设置` with two-pane `模型范围` & plain key/value `标签`). Creating a single Key immediately opens Connect dialog E. Edit opens at `880px` centered dialog.
- **Connect dialog (E, `880px` centered modal):** Left rail of 12 tools; `默认模型 / 轻量模型 / 线路` selectors (derived from live pricing catalog & endpoint markers; same-vendor default for light model, free to override); custom-scheme import links only (a Key never travels in an `https://` URL); shell/installer/source snippets **never embed the raw Key** (prompted silently or read from `LAZU_API_KEY`; only local config files like `settings.json`/`.env` include the secret). Footer actions save `product` + `vendor_groups` via `PUT /api/token/?connect_only=true`.

---

## 7. Settings, Customer Accounts, Model Ops & Team Projects

### 7.1 Settings (`/console/personal`, `/console/setting`)

- **Row system (`松`):** `label | value + actions | explanation` (action stays beside value; collapses to single column `< 640px`).
- **Personal settings:** Single `760px` column within the `980px` showcase shell, `1fr | 288px` rows, three `12px` cards (`账号`, `邮件`, `数据`); switches save immediately. Language/theme/logout live in top bar only.
- **Platform settings:** Four tabs (`Accounts & access`, `Billing`, `Models & upstreams`, `Observability`); one group mounted at a time inside `1240px` workspace; unsaved-switch guard modal; long templates preview in 1 line and edit in modal. Deployment env credentials show as one status line only where actionable (mail test-send, probe override; none on Billing). Account tiers live under `Accounts & access` as `速率与等级` (never reuse `档位`).

### 7.2 Customer Accounts (`/console/organizations`)

- Customer ledger (excluding platform members) in `1240px` workspace with 6 server-side filters and `1160px` two-column centered detail dialog (`J`/`K` adjacent navigation; full-screen sheet on phone): Left (`380px`) holds avatar, badges, inline row edits (`余额 / 专属折扣 / 速率 / 接入地址 / 显示名称 / 备注`), 30-day peak rate gauge (warning ≥ 60%, danger ≥ 90%), and account actions; Right shows 30-day metrics/bars, spend by model, and tabs (`API Keys / 账本 / 会话`, pending orders with `补单` confirmation).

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

- **Model directory (`/models`, `/console/models`):** `1240px` wide catalog; one hero price per card; exception-only badges; context rounds to one decimal (`1M`, never `1000k`); clean un-overlaid `16:9` frames for video previews.
- **Legal pages (`/privacy`, `/terms`):** Page head + scroll-following chapter rail + mono enumerators; links preserve URL locale prefix.
- **Key inspector:** `/console/key` redirects to Keys table with inline per-Key usage; public `/key` stays for Key Pass users.
- **Logout confirmation:** Shared `CompactConfirmation` (`210px` wide, `10px` radius, danger-soft confirm).
- **Production references:** `apps/web/src/styles/yunmu.css`, `apps/web/src/components/layout/PageLayout.tsx`, `brand/tokens/colors.css`, `brand/tokens/ui.css`, `brand/tokens/data-viz.css`.
