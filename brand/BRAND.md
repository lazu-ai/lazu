# Lazu Brand — Canonical Reference (P1 · Pure Neutral & Elevated Charcoal)

> 仓库内唯一的品牌与设计母版。所有产品 UI（控制台、公开官网、文档站、邮件）必须遵守本目录规范；未锁定项不得由实现稿反向定义。历史方案由 Git 保留，正文只保留当前生效的 **P1 · 纯净中性白盒 × 深炭暗房（Pure Neutral & Elevated Charcoal，2026-12-01 锁定）** 标准。

## 1. Directory & reading order

`brand/` 精简为 **4 份正式规范 + 机器 token + 标志资产**：

1. **`brand/BRAND.md`**（本文件）：P1 纯净中性白盒 × 深炭暗房设计理念、色板与模块映射、去框减噪纪律、状态/图表体系、红线约束、组件契约与 Seal 标志系统。
2. **`brand/console.md`**：控制台嵌板壳层、总览、用量三视图、弹窗、反馈与状态面、以及各业务页面规范。
3. **`brand/public-web.md`**：纯黑暗房官网首页、模型目录、登录分屏、Docs B 工作台与博客。
4. **`brand/emails.md`**：全站邮件三层体系（墨头 / 纸面 / 运维；邮件视觉暂保持既有锁定版，后续单独升级）。
5. **`brand/tokens/`**：机器可读 CSS token（`colors.css`、`ui.css`、`public-web.css`、`data-viz.css`），单向同步至 `apps/web/src/styles/brand.generated.css` 与 `apps/docs/public/brand.generated.css`。
6. **`brand/assets/`**：Seal Logo 母版/栅格/社交图、字体与可复现生成脚本。

---

## 2. Locked visual direction · P1 纯净中性白盒 × 深炭暗房（2026-12-01）

- **Definition:** `纯净中性白盒（Pure Neutral Light）× 外壳嵌板秩序 × 深炭暗房（Elevated Charcoal Dark）× 首页纯黑剧场（#000000）`
- **设计理念与为什么是 P1：**
  1. **100% 绝对中性浅色（彻底去黄、零蓝偏）**：浅色组严格保持 `R = G = B` 绝对无色相中性灰——主画布与内容卡纯白 `#FFFFFF`，外壳与左侧栏极浅中性灰 `#F7F7F7`，无框轻控件底 `#F4F4F4`，选中态 `#ECECEC`，极轻发丝线 `#EEEEEE`（强边框 `#DFDFDF`），主墨 `#111111` / 主 CTA `#141414`。彻底消除此前暖黄石膏底（Stone 系蓝通道偏低）在广色域屏上带来的「泛黄/旧纸感」，同时不引入冷蓝偏色。
  2. **双层暗房分工（首页电影纯黑 + 控制台/阅读面深炭护眼）**：
     - **官网首页（Marketing Darkroom）**：保留 **`#000000` 纯黑电影暗房**，让建筑摄影与环境循环视频无缝融入屏幕黑边，保持最强视觉锋芒。
     - **控制台、目录与长文阅读（Elevated Charcoal）**：主工作区抬升为 **深炭 `#111112`**，外壳与侧栏 **`#0A0A0B`**，卡片 **`#171718`**，浮层 **`#1E1E20`**，选中态 **`#242426`**，代码块 **`#0B0B0C`**，发丝线 `rgb(255 255 255 / 8%)`（强边 `15%`），正文采用柔和亮白 **`#EDEDED`**（次字 `#8E8E93`）。既与纯黑首页气质一脉相承，又彻底消除 `#000000` 死黑配刺眼纯白字造成的眩光（Halation）与盯屏压抑感。
  3. **外壳嵌板与「去框减噪」纪律**：纯白页面上每一根 `1px` 线都会被视觉放大，必须克制线框噪点：
     - 控制台采用 **外壳嵌板（Inset Shell）**：`#F7F7F7`（深色 `#0A0A0B`）外壳自然托起整块圆角 `#FFFFFF`（深色 `#111112`）主工作区，直接减少一层嵌套边框。
     - **顶栏辅助控件无框化**：搜索栏、工作区切换器、语言/主题按钮、时间分段器优先用极浅填色（`#F4F4F4` / `#1F1F21`）或透明悬停态，不套硬描边。
     - **KPI 合并细线网格**：多指标总览优先合并为单张发丝线分割网格，不做 5 张独立重框卡片并排堆砌。
     - **表格去药丸化**：行内厂商名、原生协议路径直接以次级等宽文字排版，避免每行挂满带框小胶囊。
  4. **零品牌色相纪律**：全站不设装饰性品牌主彩——不使用翡翠青绿（emerald-teal）作链接/焦点/柱图/强调底染，不在品牌铬件或导航中加朱红点，不使用蓝色/靛蓝 info 标签，不使用淡粉红警报框（`#FEF2F2`/`#FECACA`），也不在浅色页中横插大面积实心黑砖警告条。色彩严格只保留给真实运行状态。
  5. **两档建筑圆角**：
     - **公开官网 / 模型 / 文档 / 博客 / 登录**：`2px–6px` 建筑方角（焦点大卡、双视图 Tab、代码容器 `0px–4px`；常规按钮/输入框 `4px–6px`），支持轻量 `1px` 蓝图细网格与 `+` 十字准星锚点。
     - **控制台（Console）**：`6px` 控件与输入框、`8px–10px` 卡片与表格、`12px` 嵌板主工作区与弹窗浮层。
  6. **全站沉稳无衬线与同源等宽（A2 · `Geist` + `Geist Mono` + 0 KB 原生 CJK，2026-12-01 锁定）**：
     - **无衬线主力 (`--lazu-font-sans`)**：全站标题、正文、KPI 与金额统一使用本地自托管可变字体 **`Geist`**（`@fontsource-variable/geist` 注册为 `"Geist Variable"`；展示标题字重 `600`、拉丁字距 `-0.04em`，严禁 `800/900` 超粗体），东亚文字回退至 `0 KB` 系统原生黑体（`PingFang SC/TC`、`Hiragino Sans`、`Microsoft YaHei/JhengHei`、`Yu Gothic UI`；韩语 `Pretendard` 仅在启用 `/ko/` 路由时按需引入）。完整 `:lang()` 字栈定义于 `brand/tokens/ui.css`。
     - **同源等宽 (`--lazu-font-mono`)**：代码、接口路径、模型 ID、价格、眉题与数字列统一使用本地自托管可变字体 **`Geist Mono`**（`@fontsource-variable/geist-mono` 注册为 `"Geist Mono Variable"`，与 `Geist` 同字高且支持连续字重，杜绝伪加粗），配 `tabular-nums`。
     - **100% 全无衬线 UI（`--lazu-font-display` 映射至 `--lazu-font-sans`，2026-12-03 锁定）**：全站彻底退役 `Instrument Serif` 衬线体；展示标题、大数字与整页状态标记统一使用 `Geist 600`（紧凑字距 `-0.03em ~ -0.04em`）+ 0 KB 原生中文。品牌词标 `Lazu` 仅以矢量轮廓存在于 K2 Logo SVG 中。
     - **加载与渲染边界**：全部 Webfont 必须 **100% 本地自托管 OFL 1.1 `woff2`**（严禁外链 Google Fonts CDN，保证国内访问与离线 Docker 自建）；深色暗房统一开启 `-webkit-font-smoothing: antialiased`；邮件客户端保持系统安全字栈。
  7. **控制台大尺度留白与全局顶栏**：主内容居中 `max-width: 1080px–1120px`（宽屏左右留白 `44px–64px`）；顶栏 `52px` 超轻全局生态导航；左侧栏 `208px–212px` `#F7F7F7`（深色 `#0A0A0B`）；表头 11.5px、字距 `.04em`、字重 500、`--lazu-text-muted`。
  8. **首期不变范围**：`API Keys`（`/console/token`）、`钱包`（`/console/wallet`）、`模型健康`（`/console/health`）在第一阶段保持既有锁定布局不变，仅随全局 token 同步 P1 纯净中性白盒与深炭暗房底色、告警与圆角。

---

## 3. Color system & iron rules

Shared palette for Console, public web, and Docs. Pages never invent private hex values or route-scoped palettes. Canonical CSS tokens live in `brand/tokens/colors.css` and `brand/tokens/data-viz.css`.

### 3.1 Surface, border & typography ramp (P1)

| Role                         | Token                                     | Light（纯净中性白盒 `R=G=B`） | Dark（深炭暗房 Elevated Charcoal） | Usage                                                                   |
| ---------------------------- | ----------------------------------------- | ----------------------------- | ---------------------------------- | ----------------------------------------------------------------------- |
| Outer shell / sidebar        | `--lazu-sidebar`                          | `#F7F7F7`                     | `#0A0A0B`                          | 控制台外壳与侧栏、文档侧栏、嵌板托底                                    |
| Page canvas / workspace      | `--lazu-page`                             | `#FFFFFF`                     | `#111112`                          | 公开页与控制台主工作区（官网首页独立保留 `#000000` 电影暗房）           |
| Primary card / reading       | `--lazu-surface`                          | `#FFFFFF`                     | `#171718`                          | 数据卡、表单卡、文档阅读区、合并 KPI 网格                               |
| Muted / ghost control fill   | `--lazu-surface-muted`                    | `#F4F4F4`                     | `#1F1F21`                          | 无框搜索框、时间分段器底槽、中性 Info 标签、表头辅面                    |
| Dialog / popover             | `--lazu-surface-raised`                   | `#FFFFFF`                     | `#1E1E20`                          | 居中弹窗、浮层菜单、日期选择器                                          |
| Selected row / active nav    | `--lazu-surface-selected`                 | `#ECECEC`                     | `#242426`                          | 选中导航项、表行选中、Lazu 对比行高亮                                   |
| Whisper hairline (90%)       | `--lazu-border`                           | `#EEEEEE`                     | `rgb(255 255 255 / 8%)`            | 卡片、表格、分区极轻发丝线                                              |
| Strong border (≤10%)         | `--lazu-border-strong`                    | `#DFDFDF`                     | `rgb(255 255 255 / 15%)`           | 悬停态、次强调边框、输入描边                                            |
| Focus / ink edge             | `--lazu-focus`                            | `#141414`                     | `#EDEDED`                          | `focus-visible` 焦点环（`2px solid`，offset `2px`）                     |
| Primary ink / CTA            | `--lazu-ink` / `--lazu-action`            | `#111111` / `#141414`         | `#EDEDED`                          | 主标题、主数值、主按钮底（文字 `#FFFFFF` / 深色 `#111112`）             |
| Body ink                     | `--lazu-ink-body`                         | `#404040`                     | `#C4C4C6`                          | 段落正文、文档阅读正文、表格值                                          |
| Muted ink                    | `--lazu-text-muted`                       | `#737373`                     | `#8E8E93`                          | 辅助说明、表头、次要元数据                                              |
| Faint / subtle ink           | `--lazu-text-faint`                       | `#9A9A9A`                     | `#636368`                          | 占位符、快捷键、时间戳、页脚次级文字                                    |
| Code / workbench             | `--lazu-code-bg`                          | `#0B0B0C` (outer `#111112`)   | `#0B0B0C`                          | 代码块、协议工作台、行内账本证据面板                                    |

### 3.2 Hero & architectural photography 4-tier warm-neutral overlay

压在官网首页（`#000000` 电影暗房）或建筑摄影之上的文字严禁全部使用纯白，按 4 级灰白建立明度层级：

| Tier               | Token                                     | Value                 | Element                                            |
| ------------------ | ----------------------------------------- | --------------------- | -------------------------------------------------- |
| 1 · Peak           | `--lazu-hero-ink-1`                       | `#F8F8F6`             | H1 主声明、白色主 CTA 底色                         |
| 2 · Secondary      | `--lazu-hero-ink-2`                       | `#E7E5E0`             | 首屏底部 4 栏标题、高优先级指标值                  |
| 3 · Control / Lead | `--lazu-hero-ink-3` / `--lazu-hero-ink-4` | `#D6D3CB` / `#C9C6BE` | 次按钮文字（`#D6D3CB`）、主副标题导语（`#C9C6BE`） |
| 4 · Meta / Caption | `--lazu-hero-eyebrow` / `--lazu-hero-sub` | `#A8A29E` / `#9C978F` | 眉标（`#A8A29E`）、底部 4 栏说明小字（`#9C978F`）  |

### 3.3 Status & alert semantics (Alert A + Alert D + G3)

色彩仅表达真实运行状态，且必须与形状或文字配对（绝不单靠颜色）。**严禁淡粉红框（`#FEF2F2`/`#FECACA`）、严禁在浅色页横插大面积实心黑砖警告条（旧 D2 正式退役）、严禁左侧彩条**。采用克制的两级告警与无框表格状态：

1. **Alert A — 常规告警与单 Key 预算触顶（默认标准）：**
   - 容器保持与页面融合的极轻底面：`#FAFAFA`（`--lazu-notice-bg`）+ `1px solid #EEEEEE`（`--lazu-notice-edge`）+ `#111111` 文字（深色 `#171718` + `rgb(255 255 255 / 9%)` + `#EDEDED` 文字），左侧 `7px` 收敛圆点 + 右侧纯文字动作链接（如 `调整上限 →`）：
     - **OK / 正常：** `#16A34A`（深色 `#4ADE80`）
     - **WARN / 预警：** `#D97706`（深色 `#FBBF24`）
     - **402 触顶 / 错误：** 收敛深砖红 `#C81E1E`（深色柔红 `#E5484D`，禁用刺眼荧光红 `#EF4444`）
   - **INFO / 中性提示：** 零色相——使用 `#F4F4F4` 底 + `#111111` 字（深色 `#1F1F21` + `#EDEDED`），禁止使用蓝色或靛蓝底。
2. **Alert D — 全账号级高危阻断（仅限账户余额归零 / 服务彻底停摆）：**
   - 保持纯纸面/炭灰底色不染粉红（浅色 `#FFFFFF` / 深色 `#171718`），仅将 `1px` 边框升级为低饱和柔红发丝边（`rgb(200 30 30 / 24%)` light / `rgb(229 72 77 / 30%)` dark）+ `#C81E1E` / `#E5484D` 圆点或线框标识 + 紧凑次按钮，在保持页面克制的前提下明确区分全账号停服优先级。
3. **G3 — 密集表格单元格（瑞士无框排版）：**
   - 模型列表、日志行、健康率表格内不套边框与药丸底，直接用形状 + 数值/短词：
     - 正常：`● 99.9%`（`#15803D` / 深色 `#4ADE80`）
     - 降级：`◆ 99.2%`（`#B45309` / 深色 `#FBBF24`）
     - 停机/失败：`× 停机`（`#C81E1E` / 深色 `#E5484D`）

### 3.4 Pure Neutral monochrome charts

全站数据图表坚持 **100% 纯中性单色体系**（严禁彩虹多色堆叠与翡翠绿柱图）：

1. **控制台默认总览（单序列单色柱图 + Top Models 联动）：** 默认柱体 `#D4D4D4`（深色 `#3A3A3D`），峰值或当前聚焦柱体 `#141414`（深色 `#EDEDED`）；右侧配可点击 **Top Models** 拆解列表，点击任意模型即可实时按单模型过滤联动柱图。
2. **多模型堆叠图（5 阶纯中性灰 + 2px 间隙 + 聚焦隔离）：** 仅当需要同时对比多个系列时，使用 5 阶中性灰——`#141414` / `#525252` / `#9A9A9A` / `#D4D4D4` / 45° 斜纹填充（深色依次 `#EDEDED` / `#9E9EA3` / `#636368` / `#3A3A3D` / 斜纹），段间保留 `2px` 卡片底色间隙；悬停或点击图例时仅聚焦当前系列、其余退至低透明度。
3. **双折线趋势对比：** 主曲线为实线 `#141414`（深色 `#EDEDED`），对比周期为虚线 `#9A9A9A`（深色 `#636368`）；**仅真实异常点（如 402/5xx 尖峰）允许标记 `#C81E1E`（深色 `#E5484D`）红点**。

### 3.5 Links, focus, selection & iron rules

1. **Ink primary buttons & zero-hue links/focus.**
   - Primary buttons are pure neutral ink (`#141414` fill / `#FFFFFF` text light; `#EDEDED` fill / `#111112` text dark) in every scope, one primary per task region.
   - Text links stay ink `#111111` with `1px` `#C8C8C8` underline (dark `#EDEDED` with `rgb(255 255 255 / 30%)`), deepening to solid ink on hover; external links append `↗`.
   - Keyboard focus uses `2px solid #141414` (dark `#EDEDED`) with `2px` offset (`--lazu-focus`).
   - Switches, checkboxes, active tabs and progress bars use neutral ink (`#141414` / `#EDEDED`), never teal or blue.
2. **Whisper border & de-boxing discipline.** 90% of structural dividers use whisper hairlines (`#EEEEEE` light / `rgb(255 255 255 / 8%)` dark); at most 10% (hover/focus/primary frame) upgrade to `#DFDFDF` / `#141414` (`rgb(255 255 255 / 15%)` dark). Ghost topbar controls use soft fill (`#F4F4F4` / `#1F1F21`) with zero border; table cells render metadata as clean mono text without bordered pills.
3. **Selection, `::selection` & zero accent stripes (IRON RULE).**
   - Component selection uses background (`#ECECEC` / `#242426`), weight and foreground only — never rails, brackets or arrows.
   - **Browser text selection (`::selection` · S1 Neutral Wash):** Use `--lazu-selection-bg` / `--lazu-selection-fg` (`rgb(17 17 17 / 12%)` on `#000000` in light; `rgb(237 237 237 / 20%)` on `#FFFFFF` in darkroom, AAA contrast). Never paint solid-white inversion bars over darkroom copy.
   - **No accent stripes, anywhere:** a card, row, panel, callout or quote is never marked by a coloured bar down one edge (`border-left: 3px`, `box-shadow: inset 3px 0 0`, a `::before` bar) for either selection or status. Show state with Alert A/D, G3 text, list grouping, a status column, or a neutral tint of the whole row. `apps/web/scripts/check-brand-contract.mjs` (`brand:check`) enforces this in CI.
4. **Module surface mapping.**
   - **官网首页（`/`）：** 独立保持 `#000000` 纯黑电影暗房 + 建筑摄影/环境循环视频 + 4 级灰白叠字。
   - **公开模型广场 / 博客 / 登录：** 浅色 `#FFFFFF` 主画布 + `#F7F7F7` 辅面 + `#EEEEEE` 发丝线 + `#0B0B0C` 协议工作台；深色 `#111112` 主画布 + `#171718` 卡片。
   - **控制台（Console）：** `#F7F7F7` 外壳与侧栏托起 `#FFFFFF` 圆角嵌板主工作区（深色 `#0A0A0B` 外壳托起 `#111112` 主工作区 + `#171718` 卡片）+ `#ECECEC`/`#242426` 选中态 + 纯灰联动图表 + Alert A/D & G3 状态。
   - **文档站（Docs）：** `#FFFFFF` 主阅读列 + `#F7F7F7` 侧栏 + `#0B0B0C` 接口工作台与代码块（深色 `#111112` 阅读列 + `#0A0A0B` 侧栏）。
5. **Elevation.** Shadows express real elevation only (`0 1px 2px rgb(0 0 0 / 4%)` subtle lift; real shadow on dialogs; zero shadows on dark cards).
6. **Feedback & states.** Regular notices and single-Key cap alerts use Alert A (whisper hairline + muted dot); account-wide blocking stops use Alert D (subtle crimson hairline on pure surface); full details in [console.md](console.md).

---

## 4. Shared component contracts

Canonical React primitives live in `apps/web/src/components/ui/`. Pages compose them and never fork private button, field, status, table or overlay systems.

| Primitive               | Visual contract                                                                                                                                           | Interaction & accessibility contract                                                                                            |
| ----------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| Button                  | `6px` control radius (`4px–6px` public web); one ink primary (`#141414` / `#EDEDED`) per task region; clean secondary with `#EEEEEE`/`#DFDFDF`; ghost bar | `focus-visible` ink ring (`2px solid`); distinct disabled/loading; loading exposes `aria-busy`; `variant` prop required         |
| Field                   | `6px` radius; `#FFFFFF` (`#171718` dark) or borderless `#F4F4F4` (`#1F1F21` dark) for topbar search; `#141414` focus border; error uses crimson + text    | Programmatic label; `aria-invalid` on errors; errors never colour-only                                                          |
| Badge / status          | Alert A whisper card + `7px` muted dot; Alert D pure surface + 24% crimson hairline for account stops; G3 zero-box text in dense tables; `#F4F4F4` info   | Healthy circle, degraded diamond, down cross/square; visible text accompanies operational status                                |
| Table                   | `12px 16px` row padding (`13px` value, `12px` label); 11.5px muted header; `1px #EEEEEE` whisper rows; zero pill-box spam for metadata                    | Native header semantics; keyboard-reachable actions; horizontal scroll on narrow screens                                        |
| Tabs                    | `2px` ink underline for peer views; borderless soft segmented track (`6px` radius, `#F4F4F4` / `#1F1F21` track, `#FFFFFF` / `#171718` active)             | Arrow-key navigation from shared primitive; active state never colour-only                                                      |
| Overlay                 | `10px–12px` radius; semantic scrim; centered dialog (`#FFFFFF` / `#1E1E20`; bottom full-screen sheet `< 768px`)                                           | Popover for quick choices; centered dialogs for edits/confirmations; inline read-only details; **zero side drawers**            |
| Empty / error / loading | Follow [console.md § Feedback & system states](console.md); zero decorative framing for frequent states                                                   | Real progress when measurable; route skeleton; `prefers-reduced-motion` preserves essential feedback                            |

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
5. **Theme chrome & inline media.** Sync `<meta name="theme-color">` with the resolved light/dark theme (`#ffffff` light / `#111112` dark; `#000000` on homepage darkroom) on initial boot and every theme switch. Every `<video>` element includes `playsInline` so iOS does not hijack playback into fullscreen. Locked-camera ambient `<video>` loops (`autoPlay muted loop playsInline`, with `defaultMuted = true` and the `muted` attribute set in React 18) must **not** be gated or hidden by `prefers-reduced-motion: reduce` (many macOS users enable Reduce Motion solely to disable desktop-switching animations); reserve `prefers-reduced-motion: reduce` for UI transforms/transitions and rely on `navigator.connection?.saveData`, off-screen `IntersectionObserver` pause, and `visibilitychange` pause for media hygiene.
6. **Narrow screens (`360px` floor) & OTP.** Long unbroken strings (API keys, model IDs, URLs) sit in `min-width: 0` containers; wide tables sit in horizontal-scroll wrappers without overflowing `360px`. One-time-code inputs use a single `autoComplete="one-time-code"` `<input>` (`type="text"`, `inputMode="numeric"`, `pattern="[0-9]*"`, `maxLength={6}`) overlaid on visual slots so tapping any slot triggers OS autofill and avoids Android virtual-keyboard backspace bugs.

---

## 5. Logo system · K2 Matrix & IC3 Icons (LOCKED 2026-12-03)

- **Mark (`K2 · 7-Block Architectural Matrix`):** 64×64 grid with sharp 90° corners (`rx=0`), `13×13` squares, `4px` gutters, origin `(8.5, 8.5)`: 5 primary blocks forming the structural `L` at `(8.5,8.5), (8.5,25.5), (8.5,42.5), (25.5,42.5), (42.5,42.5)`, 1 inner-corner echo block at `(25.5,25.5)`, and 1 top-right signal block at `(42.5,8.5)`. Never stretch, round corners, rotate, recolor with chromatic hues, or add shadows/gradients.
- **Wordmark (`K2 · Bricolage Grotesque 600 opsz=42`):** Title-case `Lazu` instantiated from `Bricolage Grotesque` Variable (`opsz=42, wdth=100, wght=600`, OFL 1.1) with optical pair kerning `L–a: -32`, `a–z: -18`, `z–u: -14`, sourced solely from frozen path-outlined SVGs in `brand/assets/logo/current/lazu-wordmark-*.svg`. Minimum cap height `16px` (use Icon-only below that).
- **Sub-brand & space lockups (`Scheme B · Architectural Slash`):** Main site, console, models, blog, auth, and emails use pure `[K2] Lazu`; Docs uses `[K2] Lazu / Docs` (`lazu-docs-{graphite,paper}.svg`) with a muted diagonal hairline slash and `Geist 500` space label.
- **Theme pairing (P1 Pure Neutral):**
  - **On light (`graphite`):** Primary `L` `#111111`, signal `#3D3D3D`, echo `#B2B2B2`, wordmark `#111111`.
  - **On dark (`paper`):** Primary `L` `#EDEDED` (`#FFFFFF` over photography), signal `#C2C2C7`, echo `#505056` (`#58585E` over photography), wordmark `#EDEDED`.
  - Monochrome `lazu-icon-flat-*` uses single-ink opacity tiers (`1.0 / 0.72 / 0.28`) for print, embossing, and stamping only.
- **IC3 Favicon & App Icons:**
  - **Browser favicons (`favicon.svg`, `favicon-graphite.svg`, `favicon-paper.svg`):** Frameless transparent K2 matrix with `@media (prefers-color-scheme: dark)` automatic light/dark swap (zero container box in browser tabs).
  - **App icons & avatars (`lazu-app-icon-{graphite,paper}.svg`, `lazu-{graphite,paper}-{16..1024}.png`, `apple-touch-icon.png`):** Paired inverse opaque tiles — dark `#0A0A0B` tile with light K2 matrix, and light `#FFFFFF` tile (`#E5E5E5` whisper hairline) with dark K2 matrix — centered in a 64% safe zone so circular and squircle platform crops never clip corners.
- **Master Share Image (`G5`):** Single `1200×630` OG (`lazu-og-1200x630.png`) and `1280×640` GitHub Social (`lazu-github-social-1280x640.png`) using Mist Bay Viaduct photography, K2 lockup, and 3-column index (`Coding Agents`, `Video & Image`, `Native APIs`).
- **Assets & regeneration:**
  - Font sources & license: `brand/assets/fonts/` (`BricolageGrotesque-Wordmark-600.ttf`, `geist-latin-wght-normal.woff2`, `geist-mono-latin-wght-normal.woff2`, OFL 1.1)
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
