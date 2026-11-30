# Lazu Brand — Canonical Reference (G2)

> 仓库内唯一的品牌与设计母版。所有产品 UI（控制台、公开官网、文档站、邮件）必须遵守本目录规范；未锁定项不得由实现稿反向定义。历史方案由 Git 保留，正文只保留当前生效的 **G2** 标准。

## 1. Directory & reading order

`brand/` 精简为 **4 份正式规范 + 机器 token + 标志资产**：

1. **`brand/BRAND.md`**（本文件）：G2 视觉总纲、色彩与红线、组件契约、Seal 标志系统。
2. **`brand/console.md`**：控制台壳层、总览、用量三视图、弹窗、反馈与状态面、以及各业务页面规范。
3. **`brand/public-web.md`**：公开官网、模型目录、登录分屏、Docs B 工作台与博客。
4. **`brand/emails.md`**：全站邮件三层体系（墨头 / 纸面 / 运维）。
5. **`brand/tokens/`**：机器可读 CSS token（`colors.css`、`ui.css`、`public-web.css`、`data-viz.css`），单向同步至 `apps/web/src/styles/brand.generated.css` 与 `apps/docs/public/brand.generated.css`。
6. **`brand/assets/`**：Seal Logo 母版/栅格/社交图、字体与可复现生成脚本。

---

## 2. Locked visual direction · G2（2026-11-29）

- **Definition:** `宽广通透 × 建筑蓝图 × 黑曜石光学中枢`（纯白通透底 + 轻发丝线建筑方角 + 高反差黑曜石代码/证据核心 + 1:1 纯黑深色模式）
- **核心设计法则：**
  1. **纯白通透地面（浅色）**：主画布纯白 `#FFFFFF`；控制台左侧栏极浅 `#FAFAFA`（右侧 `1px #E5E7EB` 发丝线）；白底白卡依靠轻描边与大留白建立秩序，实色表面不加 `backdrop-filter`。
  2. **1:1 同构纯黑深色模式**：主画布纯黑 `#000000`，侧栏 `#050608`，卡片 `#08090C`，弹层 `#111318`，描边 `rgba(255, 255, 255, 0.10)`（焦点 `0.22–0.28`），正文 `#FFFFFF` / 次要 `#A1A1AA`，主按钮反白（`#FFFFFF` 底 `#000000` 字）。
  3. **两档建筑圆角**：
     - **公开官网 / 模型 / 文档 / 博客 / 登录**：`2px–6px` 建筑方角（焦点大卡、双视图 Tab、代码容器 `0px–2px`；常规按钮/输入框 `4px–6px`），支持轻量 `1px #E4E4E7` 蓝图细网格与 `+` 十字准星锚点。
     - **控制台（Console）**：`6px` 控件与输入框、`8px` 卡片与表格、`10px` 弹窗与浮层。
  4. **高反差黑曜石中枢（公开页）**：代码示例、实时交互工作台、多模态渲染舞台落在 `#090A0D` / `#000000` 黑曜石容器内。
  5. **全站沉稳无衬线展示标题（六语体系）**：公开页与控制台的全部 H1/H2、文档标题、KPI 与金额均使用 `--lazu-font-sans`——英文与欧洲拉丁语锁定本地自托管 **`Geist`（字重 `600`，字距 `-0.04em`，严禁使用 `800/900` 超粗体）**，简中/繁中/日文采用 `Geist`（拉丁与数字）+ `0 KB` 系统原生黑体（`PingFang SC/TC`、`Hiragino Sans`、`Microsoft YaHei/JhengHei`、`Yu Gothic UI`），韩语按需加载 `Pretendard` 动态子集；完整六语字栈见 `brand/tokens/ui.css` 与 `brand/public-web.md` §1。`IBM Plex Mono`（配 `tabular-nums`）专用于代码、价格、模型 ID、眉题与数字列；`Instrument Serif` 仅保留给 **Seal 字标 `Lazu`**、社交分享图与整页状态标记，且不小于 20px。
  6. **控制台大尺度留白与全局顶栏**：主内容居中 `max-width: 1120px`（宽屏左右留白 `48px–64px`）；顶栏 `52px` 超轻全局生态导航；左侧栏 `212px` `#FAFAFA`；表头 11.5px、字距 `.04em`、字重 500、`text-muted`。
  7. **首期不变范围**：`API Keys`（`/console/token`）、`钱包`（`/console/wallet`）、`模型健康`（`/console/health`）在 G2 第一阶段保持既有锁定布局不变，仅随全局 token 同步底色与圆角。

---

## 3. Color system & iron rules

Shared palette for Console, public web, and Docs. Pages never invent private hex values or route-scoped palettes.

1. **Pure-white light ground, pure-obsidian dark ground & two-tier borders.**
   - Light: `#FFFFFF` canvas, `#FAFAFA` sidebar, `#FFFFFF` cards with `1px #E5E7EB` hairlines, no gradients or glow.
   - Dark (1:1 isomorphic): `#000000` canvas, `#050608` sidebar, `#08090C` cards, `#111318` dialogs, `rgba(255, 255, 255, 0.10)` hairlines.
   - **Two-tier border discipline:** 90% of cards/tables/controls use light hairline (`#E5E7EB` light / `rgba(255,255,255,0.10)` dark); at most 10% (selected card, active focus, primary focal frame) upgrade to strong border (`#111111` light / `rgba(255,255,255,0.28)` dark).
2. **Ink primary buttons & emerald-teal evidence.**
   - Primary buttons are pure ink (`#090A0D` / `#111111` light; `#FFFFFF` fill with `#000000` text dark) in every scope.
   - Evidence, focus, active tabs, cache-hit badges and primary charts use vibrant emerald-teal (`#0D9488` / `#00B686` light; `#2DD4BF` / `#14B8A6` dark); teal is never a primary button fill or full-bleed wash.
   - Budget and quota bars stay monochrome ink, matching the figures beside them.
3. **Selection & zero accent stripes (IRON RULE).**
   - Selection uses background, weight and foreground only — never rails, brackets or arrows.
   - **No accent stripes, anywhere:** a card, row, panel, callout or quote is never marked by a coloured bar down one edge (`border-left: 3px`, `box-shadow: inset 3px 0 0`, a `::before` bar) for either selection or status. Show state with a badge/text, list grouping, a status column, or a neutral tint of the whole row. `apps/web/scripts/check-brand-contract.mjs` (`brand:check`) enforces this in CI.
4. **Charts.** Emerald-teal (`#0D9488` / `#00B686` light; `#2DD4BF` dark) for primary measures (daily usage bars, sparklines), neutral auxiliary series, and danger red (`#DC2626` / `#F87171`) for errors/failures only.
5. **Status semantics.** Success, warning, and danger always pair colour with text or shape — never colour alone.
6. **Elevation.** Shadows express real elevation only (`0 1px 2px rgba(0,0,0,0.03)` card lift; real shadow on dialogs).
7. **Feedback & states.** In-page notices stay on white/obsidian surface with 1px ink border (14% white dark), icon + title colour only; full details in [console.md](console.md).

---

## 4. Shared component contracts

Canonical React primitives live in `apps/web/src/components/ui/`. Pages compose them and never fork private button, field, status, table or overlay systems.

| Primitive               | Visual contract                                                                                                                     | Interaction & accessibility contract                                                                                          |
| ----------------------- | ----------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| Button                  | `6px` control radius (`4px–6px` public web); one ink primary per task region; white secondary with `#E5E7EB` hairline; ghost in dense tools | `focus-visible` evidence ring; distinct disabled/loading; loading exposes `aria-busy`; `variant` prop required                |
| Field                   | `6px` radius; white surface (`#08090C` dark); muted placeholder; strong focus border; error uses danger border + adjacent text      | Programmatic label; `aria-invalid` on errors; errors never colour-only                                                        |
| Badge / status          | `4px–5px` crisp radius; pills only for compact filters and short state labels                                                       | Healthy circle, degraded diamond, down cross; visible text accompanies operational status                                     |
| Table                   | `12px 16px` row padding (`13px` value, `12px` label); 11.5px uppercase muted header; `1px` hairline rows; subtle hover tint         | Native header semantics; keyboard-reachable actions; horizontal scroll on narrow screens                                      |
| Tabs                    | `2px` underline for peer views; neutral segmented box (`6px` radius) for 2–4 filters or display modes                               | Arrow-key navigation from shared primitive; active state never colour-only                                                    |
| Overlay                 | `10px` radius; semantic scrim; centered dialog (bottom full-screen sheet `< 768px`)                                                 | Popover for quick choices; centered dialogs for edits/confirmations; inline read-only details; **zero side drawers**          |
| Empty / error / loading | Follow [console.md § Feedback & system states](console.md); zero decorative framing for frequent states                             | Real progress when measurable; route skeleton; `prefers-reduced-motion` preserves essential feedback                          |

- **Motion:** `120–180ms` direct ease (spatial layout changes capped at `240ms`), zero bounce/spring.
- **Tabular figures:** All KPIs, money amounts, rates, latencies and table numbers use `tabular-nums`.
- **Silent scroll:** Global `*` rule at the end of `brand/tokens/ui.css` hides scrollbars without removing wheel/keyboard scroll; components never redeclare scrollbar rules.
- **Verification:** `apps/web/src/components/ui/lazu-ui.contract.test.tsx`, `apps/web/scripts/check-brand-contract.mjs`, and `sync-brand-tokens.mjs --check`.

### Mobile & touch invariants

Every page (public web, auth, console, docs) follows six phone and touch rules enforced alongside the component contract:

1. **Viewport & safe area.** `apps/web/index.html` and server-rendered templates include `viewport-fit=cover` so `env(safe-area-inset-*)` resolves on notched and home-indicator screens. Never add bare `100vh` (phone toolbars make it taller than the visible frame); use `100dvh` for full-viewport shells and sheets, and `100svh` for hero bands so toolbar collapse does not trigger a layout jump. Fixed top/bottom bars and phone sheets pad for `env(safe-area-inset-*)`.
2. **Inputs, keyboards & autofill.** Touch devices (`@media (hover: none) and (pointer: coarse)`) render text inputs, textareas, and selects at `>= 16px` to stop iOS Safari focus zoom, with `touch-action: manipulation` and `-webkit-tap-highlight-color: transparent`. Disable `autoCapitalize`, `autoCorrect`, and `spellCheck` on emails, usernames, codes, and keys. Pair numeric fields with `inputMode="numeric" | "decimal"` and appropriate `enterKeyHint`. Override `:-webkit-autofill` so browser autofill matches both light and dark surfaces.
3. **Zero hover-only controls & touch targets.** Every interactive action (copy, edit, delete, open) stays visible under `@media (hover: none)`. Decorative `:hover` treatments belong inside `@media (hover: hover) and (pointer: fine)` to avoid sticky hover on iOS. Primary actions and close buttons stay `>= 44×44px`.
4. **Synchronous user-gesture APIs (iOS Safari).** Never call `window.open(..., '_blank')` or `navigator.clipboard.writeText()` after an `await`: iOS Safari blocks popups and rejects clipboard writes once the click activation expires. Reserve a blank window synchronously (clearing `.opener`) and navigate it on resolution (falling back to same-tab navigation if blocked); for async secrets, pass a Promise-backed `ClipboardItem` to `navigator.clipboard.write()` and reveal the secret if copy still fails.
5. **Theme chrome & inline media.** Sync `<meta name="theme-color">` with the resolved light/dark theme on initial boot and every theme switch. Every `<video>` element includes `playsInline` so iOS does not hijack playback into fullscreen.
6. **Narrow screens (`360px` floor) & OTP.** Long unbroken strings (API keys, model IDs, URLs) sit in `min-width: 0` containers; wide tables sit in horizontal-scroll wrappers without overflowing `360px`. One-time-code inputs use a single `autoComplete="one-time-code"` `<input>` (`type="text"`, `inputMode="numeric"`, `pattern="[0-9]*"`, `maxLength={6}`) overlaid on visual slots so tapping any slot triggers OS autofill and avoids Android virtual-keyboard backspace bugs.

---

## 5. Logo system · Seal

- **Mark (`C · 印章 / Seal`):** 64×64 grid circle `(32, 32, r=32)` containing geometric `L` from `(18, 17)` (stem 10×30, foot 10 high to `x=46`) and dot `(41, 23, r=5)`. Never stretch, rotate, outline, add gradients/shadows, or alter dot position.
- **Wordmark (`W1 · Instrument Serif`):** Title-case `Lazu` in Instrument Serif Regular with `L–a` kerned `-30/1000 em`, sourced solely from path-outlined SVGs in `brand/assets/logo/current/lazu-wordmark-*.svg` (never typeset with Geist or live webfont fallback). Minimum cap height `17px` (use Icon-only below that).
- **Theme pairing:**
  - Light background → **Graphite** (`#20201d` container, `#f8f8f6` mark, `#20201d` wordmark).
  - Dark background → **Paper** (`#f8f8f6` container with 3/1024 subtle edge, `#20201d` mark, `#f8f8f6` wordmark).
  - Status dot override (danger / evidence / success) is allowed ONLY on PWA badges, OS notifications and status pages — never in website, console or docs chrome.
  - Monochrome `lazu-icon-flat-*` is for print/emboss/monochrome third-party placements only.
- **Approved lockups & floors:** Icon (≥ 16px), Primary (≥ 28px; header 32px, sidebar 30px, footer 28px), Stacked (square / OG 1200×630), Wordmark (only when Icon is already visible nearby). Clear space ≥ dot diameter (`10/64` of container). Apple Touch Icon uses full-bleed opaque 180×180 Graphite square.
- **Assets & regeneration:**
  - Font source & license: `brand/assets/fonts/` (OFL 1.1)
  - Outlines: `brand/assets/logo/wordmark-outlines.json` (generated by `extract-wordmark.py`)
  - Masters & exports: `brand/assets/logo/current/`, `raster/`, `social/`, `favicon.svg`
  - Generator (`rsvg-convert` + ImageMagick 7 `magick` required) distributes to `apps/web/src/brand/assets/`, `apps/web/public/`, `apps/docs/public/`, and `apps/lazu-logo-package/`:
    ```bash
    python3 brand/assets/logo/extract-wordmark.py
    node brand/assets/logo/generate-assets.mjs
    ```
  - Never hand-edit derived logo assets in app directories.

---

## 6. Maintenance rules

- Keep only active locked specifications, canonical tokens, and reproducible asset scripts in `brand/`.
- Delete superseded proposals, scratch harnesses, and temporary captures rather than archiving stale copies in-tree (Git preserves history).
- Local review captures go in `.local-results/` and are deleted once the task finishes.
- Before removing or renaming any file in `brand/`, update references across `AGENTS.md`, `CONTRIBUTING.md`, code comments, and verify with `make test-docs`.
