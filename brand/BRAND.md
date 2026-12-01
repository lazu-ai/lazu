# Lazu Brand — Canonical Reference (G2 · Warm Graphite & Porcelain)

> 仓库内唯一的品牌与设计母版。所有产品 UI（控制台、公开官网、文档站、邮件）必须遵守本目录规范；未锁定项不得由实现稿反向定义。历史方案由 Git 保留，正文只保留当前生效的 **G2 · 暖石墨白瓷（Warm Graphite & Porcelain，2026-11-30 锁定）** 标准。

## 1. Directory & reading order

`brand/` 精简为 **4 份正式规范 + 机器 token + 标志资产**：

1. **`brand/BRAND.md`**（本文件）：G2 · 暖石墨白瓷视觉总纲、色板与模块映射、状态/图表体系、红线约束、组件契约与 Seal 标志系统。
2. **`brand/console.md`**：控制台壳层、总览、用量三视图、弹窗、反馈与状态面、以及各业务页面规范。
3. **`brand/public-web.md`**：公开官网、模型目录、登录分屏、Docs B 工作台与博客。
4. **`brand/emails.md`**：全站邮件三层体系（墨头 / 纸面 / 运维；邮件视觉暂保持既有锁定版，后续单独升级）。
5. **`brand/tokens/`**：机器可读 CSS token（`colors.css`、`ui.css`、`public-web.css`、`data-viz.css`），单向同步至 `apps/web/src/styles/brand.generated.css` 与 `apps/docs/public/brand.generated.css`。
6. **`brand/assets/`**：Seal Logo 母版/栅格/社交图、字体与可复现生成脚本。

---

## 2. Locked visual direction · G2 暖石墨白瓷（2026-11-30）

- **Definition:** `暖石墨白瓷（Warm Graphite & Porcelain）× 建筑秩序 × 纯黑暗曜石中枢`（极暖白瓷画布 + 纯白内容卡 + 暖石膏灰辅面 + 零品牌色相克制表达 + 1:1 纯黑深色暗房）
- **核心设计法则：**
  1. **暖石墨白瓷地面（浅色）**：主画布极暖白瓷 `#FAFAF8`；内容卡 / 文档阅读面纯白 `#FFFFFF`；侧栏 / 表头 / 中性标签暖石膏灰 `#F3F2EE`；选中态 `#ECEBE5`；轻发丝线 `#E7E5E0`，强边框 `#D6D3CB`，焦点框 `#20201D`。实色表面不加 `backdrop-filter`。
  2. **1:1 同构纯黑深色暗房**：主画布纯黑 `#000000`，侧栏 `#090908`，代码块 `#0B0B0A`，卡片 `#0D0D0C`，弹层 `#161614`，选中态 `#1C1C19`，描边 `rgba(248, 248, 246, 0.10)`（强边 `0.22`），主字与反白主按钮 `#F8F8F6`（字 `#0B0B0A`）。
  3. **零品牌色相纪律**：全站不设装饰性品牌主彩——不使用翡翠青绿（emerald-teal）作链接/焦点/柱图/强调底染，不在品牌铬件或导航中加朱红点，不使用蓝色/靛蓝 info 标签，不使用淡粉红警报框（`#FEF2F2`/`#FECACA`）。全站以暖石墨明度差、字重、排印留白与真实建筑摄影建立高级感，色彩严格只保留给状态信号（OK/WARN/STOP）。
  4. **两档建筑圆角**：
     - **公开官网 / 模型 / 文档 / 博客 / 登录**：`2px–6px` 建筑方角（焦点大卡、双视图 Tab、代码容器 `0px–2px`；常规按钮/输入框 `4px–6px`），支持轻量 `1px` 蓝图细网格与 `+` 十字准星锚点。
     - **控制台（Console）**：`6px` 控件与输入框、`8px` 卡片与表格、`10px` 弹窗与浮层。
  5. **高反差黑曜石中枢（公开页与账本证据）**：代码示例、实时交互工作台、行内账本证据与多模态渲染舞台落在 `#111110` / `#0B0B0A` 暖黑曜石容器内。
  6. **全站沉稳无衬线与同源等宽（A2 · `Geist` + `Geist Mono` + 0 KB 原生 CJK，2026-12-01 锁定）**：
     - **无衬线主力 (`--lazu-font-sans`)**：全站标题、正文、KPI 与金额统一使用本地自托管可变字体 **`Geist`**（`@fontsource-variable/geist` 注册为 `"Geist Variable"`；展示标题字重 `600`、拉丁字距 `-0.04em`，严禁 `800/900` 超粗体），东亚文字回退至 `0 KB` 系统原生黑体（`PingFang SC/TC`、`Hiragino Sans`、`Microsoft YaHei/JhengHei`、`Yu Gothic UI`；韩语 `Pretendard` 仅在启用 `/ko/` 路由时按需引入）。完整 `:lang()` 字栈定义于 `brand/tokens/ui.css`。
     - **同源等宽 (`--lazu-font-mono`)**：代码、接口路径、模型 ID、价格、眉题与数字列统一使用本地自托管可变字体 **`Geist Mono`**（`@fontsource-variable/geist-mono` 注册为 `"Geist Mono Variable"`，与 `Geist` 同字高且支持连续字重，杜绝伪加粗），配 `tabular-nums`。
     - **衬线保留 (`--lazu-font-display`)**：`Instrument Serif` 仅用于 **Seal 字标 `Lazu`**、社交分享图与整页状态标记（不小于 `20px`）。
     - **加载与渲染边界**：全部 Webfont 必须 **100% 本地自托管 OFL 1.1 `woff2`**（严禁外链 Google Fonts CDN，保证国内访问与离线 Docker 自建）；纯黑暗房统一开启 `-webkit-font-smoothing: antialiased`；邮件客户端保持系统安全字栈。
  7. **控制台大尺度留白与全局顶栏**：主内容居中 `max-width: 1120px`（宽屏左右留白 `48px–64px`）；顶栏 `52px` 超轻全局生态导航；左侧栏 `212px` `#F3F2EE`；表头 11.5px、字距 `.04em`、字重 500、`--lazu-text-muted`。
  8. **首期不变范围**：`API Keys`（`/console/token`）、`钱包`（`/console/wallet`）、`模型健康`（`/console/health`）在 G2 第一阶段保持既有锁定布局不变，仅随全局 token 同步暖石墨白瓷底色、状态与圆角。

---

## 3. Color system & iron rules

Shared palette for Console, public web, and Docs. Pages never invent private hex values or route-scoped palettes. Canonical CSS tokens live in `brand/tokens/colors.css` and `brand/tokens/data-viz.css`.

### 3.1 Surface, border & typography ramp

| Role                         | Token                                     | Light（暖石墨白瓷）         | Dark（1:1 纯黑暗房）     | Usage                                                         |
| ---------------------------- | ----------------------------------------- | --------------------------- | ------------------------ | ------------------------------------------------------------- |
| Page canvas                  | `--lazu-page`                             | `#FAFAF8`                   | `#000000`                | 官网、控制台主画布、顶栏底色                                  |
| Primary card / reading       | `--lazu-surface`                          | `#FFFFFF`                   | `#0D0D0C`                | 数据卡、表单卡、文档阅读区、高对比内容面板                    |
| Secondary / sidebar / header | `--lazu-sidebar` / `--lazu-surface-muted` | `#F3F2EE`                   | `#090908` / `#141412`    | 侧栏、表头、分组底、中性 Info 标签                            |
| Dialog / popover             | `--lazu-surface-raised`                   | `#FFFFFF`                   | `#161614`                | 居中弹窗、浮层菜单、日期选择器                                |
| Selected row / active nav    | `--lazu-surface-selected`                 | `#ECEBE5`                   | `#1C1C19`                | 选中导航项、表行选中、Lazu 对比行高亮                         |
| Hairline border (90%)        | `--lazu-border`                           | `#E7E5E0`                   | `rgb(248 248 246 / 10%)` | 卡片、表格、按钮、分区发丝线                                  |
| Strong border (≤10%)         | `--lazu-border-strong`                    | `#D6D3CB`                   | `rgb(248 248 246 / 22%)` | 悬停态、次强调边框、输入描边                                  |
| Focus / ink edge             | `--lazu-focus`                            | `#20201D`                   | `#F8F8F6`                | `focus-visible` 焦点环（`2px solid`，offset `2px`）、焦点大框 |
| Primary ink / CTA            | `--lazu-ink` / `--lazu-action`            | `#20201D` (16.2:1)          | `#F8F8F6`                | 主标题、主数值、主按钮底（文字 `#F8F8F6` / 深色 `#0B0B0A`）   |
| Body ink                     | `--lazu-ink-body`                         | `#44403C` (10.1:1)          | `#D6D3CB`                | 段落正文、文档阅读正文、表格值                                |
| Muted ink                    | `--lazu-text-muted`                       | `#6B665F` (5.6:1)           | `#A8A29E`                | 辅助说明、表头、次要元数据                                    |
| Faint / subtle ink           | `--lazu-text-faint`                       | `#8C867E`                   | `#78716C`                | 占位符、快捷键、时间戳、页脚次级文字                          |
| Code / workbench             | `--lazu-code-bg`                          | `#0B0B0A` (outer `#111110`) | `#0B0B0A`                | 代码块、协议工作台、行内账本证据面板                          |

### 3.2 Hero & architectural photography 4-tier warm grey overlay

压在深色建筑或电影级摄影之上的文字严禁全部使用纯白，必须按 4 级暖灰建立明度层级：

| Tier               | Token                                     | Value                 | Element                                            |
| ------------------ | ----------------------------------------- | --------------------- | -------------------------------------------------- |
| 1 · Peak           | `--lazu-hero-ink-1`                       | `#F8F8F6`             | H1 主声明、白色主 CTA 底色                         |
| 2 · Secondary      | `--lazu-hero-ink-2`                       | `#E7E5E0`             | 首屏底部 4 栏标题、高优先级指标值                  |
| 3 · Control / Lead | `--lazu-hero-ink-3` / `--lazu-hero-ink-4` | `#D6D3CB` / `#C9C6BE` | 次按钮文字（`#D6D3CB`）、主副标题导语（`#C9C6BE`） |
| 4 · Meta / Caption | `--lazu-hero-eyebrow` / `--lazu-hero-sub` | `#A8A29E` / `#9C978F` | 眉标（`#A8A29E`）、底部 4 栏说明小字（`#9C978F`）  |

### 3.3 Status semantics (G1 + G3 + D2)

色彩仅表达真实运行状态，且必须与形状或文字配对（绝不单靠颜色）。禁止淡粉红框（`#FEF2F2`/`#FECACA`）与彩色底填充卡片：

1. **G1 — 独立状态徽章 / 卡片（正常 / 预警 / 中性信息）：**
   - 容器保持纯白 `#FFFFFF` + `1px solid #E7E5E0` + `#20201D` 文字（深色 `#0D0D0C` + `10%` 白描边 + `#F8F8F6` 文字），左侧 `6px` 实心圆点表达信号：
     - **OK / 正常：** `#16A34A`（深色 `#4ADE80`）
     - **WARN / 预警：** `#D97706`（深色 `#FBBF24`）
   - **INFO / 中性提示：** 零色相——使用石膏灰底 `#F3F2EE` + 墨字 `#20201D`（深色 `#1C1C19` + `#F8F8F6`），禁止使用蓝色或靛蓝底。
2. **D2 — 高危警报 / 402 硬停熔断（墨黑反白硬停）：**
   - 浅色主题：实心墨黑 `#20201D`（`--lazu-danger-hard-bg`）+ 亮瓷字 `#F8F8F6`（`--lazu-danger-hard-fg`）+ `8px` 实心红方 `#EF4444`（`--lazu-danger-hard-mark`）+ 右侧等宽 `STOP` 标签 `#F87171`（`--lazu-danger-hard-tag`）。
   - 深色主题：`#1C1C19` 底 + `1px solid rgba(248, 248, 246, 0.38)` 强白边（`--lazu-danger-hard-border`）+ `#F8F8F6` 字 + `#EF4444` 红方 + `#F87171` `STOP`。
3. **G3 — 密集表格单元格（瑞士无框排版）：**
   - 模型列表、日志行、健康率表格内不套边框与药丸底，直接用形状 + 数值/短词：
     - 正常：`● 99.9%`（`#15803D` / 深色 `#4ADE80`）
     - 降级：`◆ 99.2%`（`#B45309` / 深色 `#FBBF24`）
     - 停机/失败：`× 停机`（`#DC2626` / 深色 `#F87171`）

### 3.4 Pure Warm Graphite monochrome charts

全站数据图表坚持 **100% 暖石墨单色体系**（严禁彩虹多色堆叠与翡翠绿柱图）：

1. **控制台默认总览（单序列单色柱图 + Top Models 联动）：** 默认柱体 `#78716C`（深色 `#8C867E`），峰值或当前聚焦柱体 `#20201D`（深色 `#F8F8F6`）；右侧配可点击 **Top Models** 拆解列表，点击任意模型即可实时按单模型过滤联动柱图。
2. **多模型堆叠图（5 阶暖石墨 + 2px 间隙 + 聚焦隔离）：** 仅当需要同时对比多个系列时，使用 5 阶暖石墨——`#20201D` / `#57534E` / `#9C978F` / `#D6D3CB` / 45° 斜纹填充（深色依次 `#F8F8F6` / `#A8A29E` / `#6B665F` / `#3A3834` / 斜纹），段间保留 `2px` 卡片底色间隙；悬停或点击图例时仅聚焦当前系列、其余退至低透明度。
3. **双折线趋势对比：** 主曲线为实线 `#20201D`（深色 `#F8F8F6`），对比周期为虚线 `#78716C`（深色 `#8C867E`）；**仅真实异常点（如 402/5xx 尖峰）允许标记 `#DC2626`（深色 `#F87171`）红点**。

### 3.5 Links, focus, selection & iron rules

1. **Ink primary buttons & zero-hue links/focus.**
   - Primary buttons are pure graphite ink (`#20201D` fill / `#F8F8F6` text light; `#F8F8F6` fill / `#0B0B0A` text dark) in every scope, one primary per task region.
   - Text links stay ink `#20201D` with `1px` `#C9C6BE` underline (dark `#F8F8F6` with `rgba(248,248,246,0.34)`), deepening to solid ink on hover; external links append `↗`.
   - Keyboard focus uses `2px solid #20201D` (dark `#F8F8F6`) with `2px` offset (`--lazu-focus`).
   - Switches, checkboxes, active tabs and progress bars use graphite ink (`#20201D` / `#F8F8F6`), never teal or blue.
2. **Two-tier border discipline.** 90% of cards, tables and controls use `#E7E5E0` light hairline (`rgba(248,248,246,0.10)` dark); at most 10% (selected card, active focus, primary focal frame) upgrade to `#D6D3CB` / `#20201D` (`rgba(248,248,246,0.22–0.38)` dark).
3. **Selection, `::selection` & zero accent stripes (IRON RULE).**
   - Component selection uses background (`#ECEBE5` / `#1C1C19`), weight and foreground only — never rails, brackets or arrows.
   - **Browser text selection (`::selection` · S1 Warm Graphite Wash, 2026-12-01):** Use `--lazu-selection-bg` / `--lazu-selection-fg` (`rgb(32 32 29 / 14%)` on `#141412` in light porcelain; `rgb(232 226 214 / 22%)` on `#FFFFFF` in darkroom, 12.9:1 AAA). Never paint solid-white inversion bars (`#F8F8F6` on `#000000`) over darkroom copy.
   - **No accent stripes, anywhere:** a card, row, panel, callout or quote is never marked by a coloured bar down one edge (`border-left: 3px`, `box-shadow: inset 3px 0 0`, a `::before` bar) for either selection or status. Show state with a G1/G3/D2 badge or text, list grouping, a status column, or a neutral tint of the whole row. `apps/web/scripts/check-brand-contract.mjs` (`brand:check`) enforces this in CI.
4. **Module surface mapping.**
   - **官网 / 落地页 / 模型广场 / 博客：** `#FAFAF8` 画布 + `#FFFFFF` 内容卡 + `#F3F2EE` 对比表头 + `#111110/#0B0B0A` 协议工作台 + 建筑摄影 4 级暖灰 Hero。
   - **控制台（Console）：** `#FAFAF8` 画布 + `#F3F2EE` 212px 左侧栏 + `#FFFFFF` 数据卡 + `#ECEBE5` 选中态 + 纯灰联动图表 + G1/G3/D2 状态。
   - **文档站（Docs）：** `#FFFFFF` 主阅读列 + `#FAFAF8` 侧栏 + `#0B0B0A` 接口工作台与代码块。
   - **深色模式（全站）：** `#000000` 主画布 + `#090908` 侧栏 + `#0D0D0C` 卡片 + `#161614` 弹窗 + `#1C1C19` 选中态与 D2 硬停卡。
5. **Elevation.** Shadows express real elevation only (`0 1px 2px rgba(32,32,29,0.04)` card lift; real shadow on dialogs; zero shadows on dark cards).
6. **Feedback & states.** Regular in-page notices stay on white/obsidian surface with 1px ink border (G1); high-severity hard stops (e.g., 402 budget exhaustion) use D2 obsidian inversion; full details in [console.md](console.md).

---

## 4. Shared component contracts

Canonical React primitives live in `apps/web/src/components/ui/`. Pages compose them and never fork private button, field, status, table or overlay systems.

| Primitive               | Visual contract                                                                                                                                         | Interaction & accessibility contract                                                                                            |
| ----------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| Button                  | `6px` control radius (`4px–6px` public web); one ink primary (`#20201D`) per task region; white secondary with `#E7E5E0` hairline; ghost in dense tools | `focus-visible` ink ring (`2px solid #20201D`); distinct disabled/loading; loading exposes `aria-busy`; `variant` prop required |
| Field                   | `6px` radius; white surface (`#0D0D0C` dark); muted placeholder (`#8C867E`); `#20201D` focus border; error uses danger border + adjacent text           | Programmatic label; `aria-invalid` on errors; errors never colour-only                                                          |
| Badge / status          | G1 pure-white card + `6px` dot (`4px–5px` radius); G3 zero-box text in dense tables; D2 solid obsidian for hard stops; neutral `#F3F2EE` for info       | Healthy circle, degraded diamond, down cross/square; visible text accompanies operational status                                |
| Table                   | `12px 16px` row padding (`13px` value, `12px` label); 11.5px uppercase muted header (`#F3F2EE`); `1px #E7E5E0` hairline rows; subtle hover tint         | Native header semantics; keyboard-reachable actions; horizontal scroll on narrow screens                                        |
| Tabs                    | `2px` ink underline for peer views; neutral segmented box (`6px` radius, `#F3F2EE` track / `#FFFFFF` active) for 2–4 filters or display modes           | Arrow-key navigation from shared primitive; active state never colour-only                                                      |
| Overlay                 | `10px` radius; semantic scrim; centered dialog (`#FFFFFF` / `#161614`; bottom full-screen sheet `< 768px`)                                              | Popover for quick choices; centered dialogs for edits/confirmations; inline read-only details; **zero side drawers**            |
| Empty / error / loading | Follow [console.md § Feedback & system states](console.md); zero decorative framing for frequent states                                                 | Real progress when measurable; route skeleton; `prefers-reduced-motion` preserves essential feedback                            |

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
5. **Theme chrome & inline media.** Sync `<meta name="theme-color">` with the resolved light/dark theme (`#FAFAF8` light / `#000000` dark) on initial boot and every theme switch. Every `<video>` element includes `playsInline` so iOS does not hijack playback into fullscreen. Locked-camera ambient `<video>` loops (`autoPlay muted loop playsInline`, with `defaultMuted = true` and the `muted` attribute set in React 18) must **not** be gated or hidden by `prefers-reduced-motion: reduce` (many macOS users enable Reduce Motion solely to disable desktop-switching animations); reserve `prefers-reduced-motion: reduce` for UI transforms/transitions and rely on `navigator.connection?.saveData`, off-screen `IntersectionObserver` pause, and `visibilitychange` pause for media hygiene.
6. **Narrow screens (`360px` floor) & OTP.** Long unbroken strings (API keys, model IDs, URLs) sit in `min-width: 0` containers; wide tables sit in horizontal-scroll wrappers without overflowing `360px`. One-time-code inputs use a single `autoComplete="one-time-code"` `<input>` (`type="text"`, `inputMode="numeric"`, `pattern="[0-9]*"`, `maxLength={6}`) overlaid on visual slots so tapping any slot triggers OS autofill and avoids Android virtual-keyboard backspace bugs.

---

## 5. Logo system · Seal

- **Mark (`C · 印章 / Seal`):** 64×64 grid circle `(32, 32, r=32)` containing geometric `L` from `(18, 17)` (stem 10×30, foot 10 high to `x=46`) and dot `(41, 23, r=5)`. Never stretch, rotate, outline, add gradients/shadows, or alter dot position.
- **Wordmark (`W1 · Instrument Serif`):** Title-case `Lazu` in Instrument Serif Regular with `L–a` kerned `-30/1000 em`, sourced solely from path-outlined SVGs in `brand/assets/logo/current/lazu-wordmark-*.svg` (never typeset with Geist or live webfont fallback). Minimum cap height `17px` (use Icon-only below that).
- **Theme pairing:**
  - Light background → **Graphite** (`#20201d` container, `#f8f8f6` mark, `#20201d` wordmark).
  - Dark background → **Paper** (`#f8f8f6` container with 3/1024 subtle edge, `#20201d` mark, `#f8f8f6` wordmark).
  - Status dot override (danger / warning / success) is allowed ONLY on PWA badges, OS notifications and status pages — never in website, console or docs chrome.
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
