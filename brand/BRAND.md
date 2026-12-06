# Lazu Brand — Canonical Reference (F1 · 清风纸境 / Pure Neutral & Elevated Charcoal)

> 仓库内唯一的品牌与设计母版。所有产品 UI（控制台、公开官网、文档站、邮件）必须遵守本目录规范；未锁定项不得由实现稿反向定义。历史方案由 Git 保留，正文只保留当前生效的 **F1 · 清风纸境（Airy Paper Expanse × Pure Neutral & Elevated Charcoal，2026-12-05 锁定）** 标准。

## 1. Directory & reading order

`brand/` 精简为 **4 份正式规范 + 机器 token + 标志资产**：

1. **`brand/BRAND.md`**（本文件）：F1 清风纸境设计理念、P1 纯净中性浅色 × 深炭暗房色板、双容器宽度体系、去框减噪纪律、状态/图表体系、红线约束、组件契约与 K2 标志系统。
2. **`brand/console.md`**：控制台无框顶栏/侧栏壳层、`980px / 1240px` 双宽舞台、顶部可关闭暗房上新横幅、总览、高密度工作台（请求日志 / API Keys / 模型健康 / 异步任务）、弹窗与反馈规范。
3. **`brand/public-web.md`**：纯黑暗房官网首页、模型目录、登录分屏、Docs B 工作台与博客。
4. **`brand/emails.md`**：全站邮件三层体系（墨头 / 纸面 / 运维），统一遵循 F1 纯净中性零衬线视觉语言。
5. **`brand/tokens/`**：机器可读 CSS token（`colors.css`、`ui.css`、`public-web.css`、`data-viz.css`），单向同步至 `apps/web/src/styles/brand.generated.css` 与 `apps/docs/public/brand.generated.css`（待前端实施波次按 §3.1 与 §4 目标值统一同步代码层 token）。
6. **`brand/assets/`**：K2 Logo 母版/栅格/社交图、字体与可复现生成脚本。

---

## 2. Locked visual direction · F1 清风纸境（2026-12-05 锁定）

- **Definition:** `F1 清风纸境（#FFFFFF 通透无框顶栏与侧栏 × #FAFAFA 开阔纸白旷野 × 12px 极轻发丝白卡）× 深炭暗房（Elevated Charcoal Dark）× 首页纯黑剧场（#000000）`
- **设计理念与核心原则：**
  1. **100% 绝对中性浅色（彻底去黄、零蓝偏、零脏灰）**：浅色组严格保持 `R = G = B` 绝对无色相中性灰——单层无框顶栏与通透侧栏为纯白 `#FFFFFF`（激活导航柔填 `#F1F1F1`），主内容区为极轻开阔的 `#FAFAFA` 纸白旷野，卡片与表格容器为纯白 `#FFFFFF` 配 `12px` 圆角、清晰外框 `#E5E5E5`（`--lazu-border-card`，1.21:1）+ 极微发丝投影 `0 1px 2px rgb(0 0 0 / 4%)`（内部表格与分区横线保持极轻 `#EFEFEF`，确保 Retina 屏通透的同时在普通低色域办公屏上卡片轮廓依旧分明），浅色行内展开计费账本使用 `#F7F7F7` 柔灰内嵌槽（`--lazu-surface-inset`，消除浅色页大黑块），无框轻控件底 `#F4F4F4`，选中态 `#F1F1F1`/`#ECECEC`，主墨 `#111111` / 主 CTA `#141414`。取代此前 `#F7F7F7` 外壳嵌板与更早的暖石膏底，既彻底消除泛黄与冷蓝偏色，又避免满屏重框切块带来的紧绷感，让画面自带开阔通透的大气感。
  2. **双层暗房分工（首页电影纯黑 + 控制台/阅读面深炭护眼）**：
     - **官网首页（Marketing Darkroom）**：保留 **`#000000` 纯黑电影暗房**，让建筑摄影与环境循环视频无缝融入屏幕黑边，保持最强视觉锋芒。
     - **控制台、目录与长文阅读（Elevated Charcoal）**：顶栏与无框侧栏采用 **`#0D0D0E`**（激活导航 `#202022`），主画布旷野与行内凹陷账本采用 **深炭 `#111112`**，卡片 **`#171718`**（`12px` 圆角 + `rgb(255 255 255 / 9%)` 外框 / `7.5%` 内线、零投影），浮层弹窗 **`#1E1E20`**，无框轻控件 **`#1A1A1C`**，选中态 **`#202022`/`#242426`**，代码块保持 **`#0B0B0C`**，正文采用柔和亮白 **`#EDEDED`**（次字 `#8E8E93`，5.49:1）。既与纯黑首页气质一脉相承，又彻底消除 `#000000` 死黑配刺眼纯白字造成的眩光（Halation）与盯屏压抑感。
  3. **双容器宽度体系（外松内密，兼顾大气与高密度）**：
     - **大气展示宽度 `max-width: 980px`**（宽屏两侧自然留白）：用量总览、钱包充值、偏好设置、关于页、FAQ 等聚焦“一眼读清核心结论”的页面。
     - **宽幅工作台 `max-width: 1240px`**（同一套无框顶栏与侧栏，主舞台平滑拓宽近 30%）：请求日志（`/console/usage`）、API Keys（`/console/token`）、模型健康探针（`/console/health`）、视频与异步任务（`/console/usage?tab=tasks`）、模型目录（`/models`）及平台运维表。高密度页依靠宽容器 + `8M1` 去彩中性柔壳与合并列 + 主题自适应行内账本渐进披露承载最大数据量，绝不靠缩字号硬塞或丢失呼吸感。
  4. **Shell 2 + 2T2 顶栏与可折叠侧栏 + 去框减噪纪律**：
     - **顶栏（`58px`，`#FFFFFF` / `#0D0D0E`）**：左上为纯中性头像全能下拉（`[Avatar] Personal ⌄`，收拢工作区切换、快捷跳转、语言、主题、退出登录），居中为无框柔灰 `⌘K` 全局搜索框，右侧清空多余图标仅留跨站链接（`首页 · 模型 · 文档 · 对比`）与 `2T2` 实时余额+充值按钮；未登录公开页顶栏左上展示官方完整 Lazu Logo。
     - **可折叠侧栏（`208px ⇄ 56px`，`#FFFFFF` / `#0D0D0E`）**：单层平铺目录（顶部 `⇤/⇥` 折叠钮），底左展示完整 Lazu 字标（折叠至 `56px` 自动切换为完整 K2 矩阵图标，点击回首页），底右保留克制退出登录图标（点击弹二次确认）；绝不做强迫 `< 返回` 的深层迷宫子菜单。
     - **去框减噪**：顶栏辅控件采用 `#F4F4F4` / `#1A1A1C` 无框柔填；多指标总览优先合并为发丝线统一网格；表格彻底去掉花哨红黄绿药丸底色（采用 `8M1` 全中性柔灰壳 + `5.5px` 低饱和微点，单行微芯片 ≤3 个）；每屏最多 1 个实心墨主按钮（`#141414` / `#EDEDED`）。
  5. **零品牌色相与真实媒体纪律**：全站不设装饰性品牌主彩——不使用翡翠青绿作链接/焦点/柱图/强调底染，不在品牌铬件或导航中加朱红点，不使用蓝色/靛蓝 info 标签或蓝色日历区间，不使用淡粉红警报框（`#FEF2F2`/`#FECACA`），也不在浅色页横插大面积实心黑砖警告条或黑底计费账本。色彩严格只保留给真实运行状态（`7C` 胶囊前缀 / Alert D 柔红细边 / `8M1` `5.5px` 微点）。全站图标统一 `1.5px` 单色线框；视频生成样片与任务预览坚持纯净无遮挡 `16:9` 画幅（不在画面上压角标或水印）。
  6. **全站统一阶梯圆角（消除公开页与控制台跨页跳变）**：
     - **跨站共享锚点（零跳变）**：全站 `Shell 2` 顶栏控件与按钮统一 **`8px`**（`--lazu-radius-control`）；全站表单输入框（`5C`、登录、搜索筛选）与 `8M1` 中性微壳统一 **`6px`**（`--lazu-radius-input` / `--lazu-radius-badge`），公开页切入控制台顶栏纹丝不动。
     - **容器气质区隔**：官网首页 Hero 摄影、蓝图区与文档代码容器保留偏锐利的建筑方角（`0px–6px`）；数据卡片工作台（`/models`、`/console/*`）统一采用 **`12px`** 柔和发丝白卡与 **`14px`** 居中弹窗浮层（`4C`），Tooltip 用 **`7px`**。
  7. **全站沉稳无衬线与同源等宽（A2 · `Geist` + `Geist Mono` + 0 KB 原生 CJK）**：
     - **无衬线主力（`--lazu-font-sans`）**：全站标题、正文、KPI 与金额统一使用本地自托管可变字体 **`Geist`**（`@fontsource-variable/geist` 注册为 `"Geist Variable"`；展示标题字重 `600`、拉丁字距 `-0.03em ~ -0.04em`，严禁 `800/900` 超粗体），东亚文字回退至 `0 KB` 系统原生黑体（`PingFang SC/TC`、`Hiragino Sans`、`Microsoft YaHei/JhengHei`、`Yu Gothic UI`；韩语 `Pretendard` 仅在启用 `/ko/` 路由时按需引入）。完整 `:lang()` 字栈定义于 `brand/tokens/ui.css`。
     - **同源等宽（`--lazu-font-mono`）**：代码、接口路径、模型 ID、单价、Request ID 与数字列统一使用本地自托管可变字体 **`Geist Mono`**（`@fontsource-variable/geist-mono` 注册为 `"Geist Mono Variable"`），配 `tabular-nums`。
     - **100% 全无衬线 UI 与冷静文案**：全站彻底退役 `Instrument Serif` 与 `Georgia` 衬线体；文案语气克制自然，不滥用喧闹的全大写等宽眉标，把等宽字体留给真正的数据、接口与账单公式。
     - **加载与渲染边界**：全部 Webfont 必须 **100% 本地自托管 OFL 1.1 `woff2`**（严禁外链 Google Fonts CDN）；深色暗房统一开启 `-webkit-font-smoothing: antialiased`；邮件客户端使用系统无衬线安全字栈。
  8. **顶部可关闭 V3 建筑暗房上新横幅（总览页专属）**：控制台总览页顶部允许展示一条高约 `144–156px`、`12px` 圆角的暗房建筑摄影新闻/上新条（带 `1 / 2 ‹ › ×` 切换与关闭），用于重要旗舰模型发布或阶梯降价，关闭后不重复强弹。

---

## 3. Color system & iron rules

Shared palette for Console, public web, Docs, and emails. Pages never invent private hex values or route-scoped palettes. Canonical CSS tokens live in `brand/tokens/colors.css` and `brand/tokens/data-viz.css`.

### 3.1 Surface, border & typography ramp (F1 · Pure Neutral & Elevated Charcoal)

| Role                         | Token                                     | Light（F1 清风纸境 `R=G=B`） | Dark（深炭暗房 Elevated Charcoal） | Usage                                                                   |
| ---------------------------- | ----------------------------------------- | ---------------------------- | ---------------------------------- | ----------------------------------------------------------------------- |
| Topbar & borderless sidebar  | `--lazu-sidebar`                          | `#FFFFFF`                    | `#0D0D0E`                          | 控制台无框顶栏（`58px`）与通透左侧栏（`208px`）、文档侧栏               |
| Page canvas / open expanse   | `--lazu-page`                             | `#FAFAFA`                    | `#111112`                          | 控制台与宽幅工作台开阔主画布（官网首页独立保留 `#000000` 电影暗房）     |
| Primary card / table surface | `--lazu-surface`                          | `#FFFFFF`                    | `#171718`                          | `12px` 白卡、表格卡片、表单卡、文档阅读区、合并 KPI 网格                |
| Inset ledger surface         | `--lazu-surface-inset`                    | `#F7F7F7`                    | `#111112`                          | 主题自适应行内展开计费账本（浅色柔灰内嵌槽 + 白卡，深色凹陷深炭）       |
| Muted / ghost control fill   | `--lazu-surface-muted`                    | `#F4F4F4`                    | `#1A1A1C`                          | 无框 `⌘K` 搜索框、时间分段器底槽、`8M1` 中性微壳、表头辅面              |
| Dialog / popover             | `--lazu-surface-raised`                   | `#FFFFFF`                    | `#1E1E20`                          | `4C` 居中弹窗、浮层菜单、日期选择器                                     |
| Active nav / selected row    | `--lazu-surface-selected`                 | `#F1F1F1` / `#ECECEC`        | `#202022` / `#242426`              | 侧栏激活项（`#F1F1F1`/`#202022`）、表行选中、Lazu 对比行高亮            |
| Inner whisper hairline (90%) | `--lazu-border`                           | `#EFEFEF`                    | `rgb(255 255 255 / 7.5%)`          | 表格内部行线、KPI 内部分割、分区极轻发丝线                              |
| Card outer frame             | `--lazu-border-card`                      | `#E5E5E5` + `4%` 微影        | `rgb(255 255 255 / 9%)`            | 浅色白卡外框（1.21:1 + `0 1px 2px rgb(0 0 0 / 4%)`，低色域屏轮廓清晰）  |
| Input / strong border (≤10%) | `--lazu-border-input` / `--lazu-border-strong` | `#CCCCCC` / `#DFDFDF`   | `rgb(255 255 255 / 18%)` / `15%`   | `5C` 输入框清晰描边、悬停态、次按钮外框                                 |
| Focus / ink edge             | `--lazu-focus` / `--lazu-focus-ring`      | `#141414` / `9%` 光晕        | `#EDEDED` / `14%` 光晕             | `focus-visible` 焦点环（`2px solid`）与 `5C` 输入 `3px` 淡聚焦外光晕    |
| Primary ink / CTA            | `--lazu-ink` / `--lazu-action`            | `#111111` / `#141414`        | `#EDEDED`                          | 主标题、主数值、`1A` 主按钮底（文字 `#FFFFFF` / 深色 `#111112`）        |
| Body ink                     | `--lazu-ink-body`                         | `#404040`                    | `#C4C4C6`                          | 段落正文、文档阅读正文、表格值                                          |
| Muted ink (WCAG AA+)         | `--lazu-text-muted`                       | `#6E6E6E` (`5.10:1`)         | `#8E8E93` (`5.49:1`)               | 时间戳、占位符、表头、辅助说明、页脚链接（所有可读弱文字统一收敛至此）  |
| Faint / decorative only      | `--lazu-text-faint`                       | `#767676` (`4.54:1`)         | `#8A8A8F` (`5.21:1`)               | 仅限装饰分隔符与禁用图标，严禁用于时间戳、占位符或页脚可读文案          |
| Executable code block        | `--lazu-code-bg`                          | `#0B0B0C`                    | `#0B0B0C`                          | 代码块、cURL / SDK 协议工作台（与计费账本严格区分）                     |

### 3.2 Hero & architectural photography 4-tier warm-neutral overlay

压在官网首页（`#000000` 电影暗房）、总览 V3 暗房横幅或建筑摄影之上的文字严禁全部使用纯白，按 4 级灰白建立明度层级：

| Tier               | Token                                     | Value                 | Element                                            |
| ------------------ | ----------------------------------------- | --------------------- | -------------------------------------------------- |
| 1 · Peak           | `--lazu-hero-ink-1`                       | `#F8F8F6`             | H1 主声明、白色主 CTA 底色                         |
| 2 · Secondary      | `--lazu-hero-ink-2`                       | `#E7E5E0`             | 首屏底部 4 栏标题、高优先级指标值                  |
| 3 · Control / Lead | `--lazu-hero-ink-3` / `--lazu-hero-ink-4` | `#D6D3CB` / `#C9C6BE` | 次按钮文字（`#D6D3CB`）、主副标题导语（`#C9C6BE`） |
| 4 · Meta / Caption | `--lazu-hero-eyebrow` / `--lazu-hero-sub` | `#A8A29E` / `#9C978F` | 眉标（`#A8A29E`）、底部 4 栏说明小字（`#9C978F`）  |

### 3.3 Status & alert semantics (7C Capsule Strip + Alert D + 8M1 Neutral Shells)

色彩仅表达真实运行状态，且必须与形状或文字配对（绝不单靠颜色）。**严禁淡粉红框（`#FEF2F2`/`#FECACA`）、严禁在浅色页横插大面积实心黑砖警告条、严禁花花绿绿的彩色表格药丸底、严禁左侧彩条**：

1. **7C — 常规告警、单 Key 预算触顶与 48h 留存提醒（默认标准）：**
   - 容器保持与 F1 纸境融合的极轻底面：`#FFFFFF` 或 `#FAFAFA`（`--lazu-notice-bg`）+ `1px solid #E5E5E5`（深色 `#171718` + `rgb(255 255 255 / 9%)`），单行轻告警采用胶囊圆角（多行折行自动切 `12px` 圆角防变形），左侧带等宽语义前缀徽章（`402` / `48h`）+ 右侧纯文字动作链接（如 `调整上限 →`、`筛选即将过期 →`）：
     - **OK / 正常：** 静默低饱和绿点 `#3D8B62`（文字 `#15803D`，深色点 `#52B788`）
     - **WARN / 波动 / 留存：** 收敛琥珀点 `#C27803`（文字 `#B45309`，深色点 `#E09F3E`）
     - **402 触顶 / 错误：** 收敛深砖红 `#C81E1E`（深色柔红 `#E5484D`，禁用刺眼荧光红 `#EF4444`）
   - **INFO / 中性提示：** 零色相——使用 `#F4F4F4` 底 + `#111111` 字（深色 `#1A1A1C` + `#EDEDED`），禁止使用蓝色或靛蓝底。
2. **Alert D — 全账号级高危阻断（仅限账户余额归零 / 服务彻底停摆）：**
   - 保持纯纸面/炭灰底色不染粉红（浅色 `#FFFFFF` / 深色 `#171718`），仅将 `1px` 边框升级为低饱和柔红发丝边（`rgb(200 30 30 / 24%)` light / `rgb(229 72 77 / 30%)` dark）+ `STOP` 等宽标识 + 紧凑动作按钮，明确区分全账号停服优先级。
3. **8M1 — 密集表格状态与线路微壳（去彩极简纯中性壳）：**
   - 彻底剔除绿/黄/粉红彩色胶囊底与黄色进度条：线路、核心属性与运行态统一包裹在纯中性 `6px` 柔灰壳（`#F2F2F2` / `#222226`）内——**`稳定` 线路使用实墨壳（`#141414`/`#EDEDED`）**，**`Agent` 线路使用柔灰壳**；状态仅靠壳内 `5.5px` 低饱和微点表达（`• 正常` / `• 波动` / `• 已达上限` 砖红字），单行微芯片严格控制在 ≤3 个；预算进度条全程单色黑白灰（常态 `#737373`，高耗 ≥80% 加深为实墨 `#141414`/`#EDEDED`，仅 100% 停服转红）。健康率极密数字格亦可用无框 G3 排印（`● 99.9%` / `◆ 98.4%` / `× 402`）。

### 3.4 Pure Neutral monochrome charts

全站数据图表坚持 **100% 纯中性单色体系**（严禁彩虹多色堆叠与翡翠绿柱图）：

1. **控制台默认总览与请求直方图（单序列纯灰 + 峰值墨色 + Top Models 联动）：** 默认柱体 `#D4D4D4`（深色 `#2A2A2E` / `#3A3A3D`），峰值或聚焦柱体 `#141414`（深色 `#EDEDED`）；右侧配可点击 **Top Models** 拆解列表，点击任意模型即可实时按单模型过滤联动。
2. **多模型堆叠图（5 阶纯中性灰 + 2px 间隙 + 聚焦隔离）：** 仅当需要同时对比多个系列时，使用 5 阶中性灰——`#141414` / `#525252` / `#9A9A9A` / `#D4D4D4` / 45° 斜纹填充（深色依次 `#EDEDED` / `#9E9EA3` / `#636368` / `#3A3A3D` / 斜纹），段间保留 `2px` 卡片底色间隙；悬停或点击图例时仅聚焦当前系列、其余退至低透明度。
3. **双折线趋势对比：** 主曲线为实线 `#141414`（深色 `#EDEDED`），对比周期为虚线 `#9A9A9A`（深色 `#636368`）；**仅真实异常点（如 402/5xx 尖峰）允许标记 `#C81E1E`（深色 `#E5484D`）红点或异常红柱**。

### 3.5 Links, focus, selection & iron rules

1. **Ink primary buttons & zero-hue links/focus.**
   - Primary buttons are pure neutral ink (`#141414` fill / `#FFFFFF` text light; `#EDEDED` fill / `#111112` text dark) in every scope, at most one solid primary per screen/task region.
   - Text links stay ink `#111111` with `1px` `#C8C8C8` underline (dark `#EDEDED` with `rgb(255 255 255 / 30%)`), deepening to solid ink on hover; external links append `↗`.
   - Keyboard focus uses `2px solid #141414` (dark `#EDEDED`) with `2px` offset (`--lazu-focus`).
   - Switches, checkboxes, active tabs and progress bars use neutral ink (`#141414` / `#EDEDED`), never teal or blue.
2. **Whisper border & de-boxing discipline.** 90% of structural dividers use whisper hairlines (`#EFEFEF` light / `rgb(255 255 255 / 7.5%)` dark); at most 10% (hover/focus/primary frame) upgrade to `#DFDFDF` / `#141414` (`rgb(255 255 255 / 15%)` dark). Ghost topbar controls use soft fill (`#F4F4F4` / `#1A1A1C`) with zero border; table cells render metadata as clean mono text without bordered pills.
3. **Selection, `::selection` & zero accent stripes (IRON RULE).**
   - Component selection uses neutral background (`#F1F1F1`/`#ECECEC` light; `#202022`/`#242426` dark), weight and foreground only — never rails, brackets or arrows.
   - **Browser text selection (`::selection` · S1 Neutral Wash):** Use `--lazu-selection-bg` / `--lazu-selection-fg` (`rgb(17 17 17 / 12%)` on `#000000` in light; `rgb(237 237 237 / 20%)` on `#FFFFFF` in darkroom, AAA contrast). Never paint solid-white inversion bars over darkroom copy.
   - **No accent stripes, anywhere:** a card, row, panel, callout or quote is never marked by a coloured bar down one edge (`border-left: 3px`, `box-shadow: inset 3px 0 0`, a `::before` bar) for either selection or status. Show state with Alert A/D, G3 text, list grouping, a status column, or a neutral tint of the whole row. `apps/web/scripts/check-brand-contract.mjs` (`brand:check`) enforces this in CI.
4. **Module surface mapping.**
   - **官网首页（`/`）：** 独立保持 `#000000` 纯黑电影暗房 + 建筑摄影/环境循环视频 + 4 级灰白叠字。
   - **公开模型广场 / 博客 / 登录：** 浅色 `#FAFAFA` / `#FFFFFF` 纯净中性画布 + `#EFEFEF` 发丝线 + `#0B0B0C` 协议工作台；深色 `#111112` 主画布 + `#171718` 卡片。
   - **控制台（Console · F1 清风纸境）：** `#FFFFFF` 通透无框顶栏与可折叠侧栏（`Shell 2 + 2T2`）+ `#FAFAFA` 开阔主画布 + `#FFFFFF` `12px` 卡片（`#E5E5E5` 外框 + 4% 微影、`#EFEFEF` 内线）+ `#F7F7F7` 浅色内嵌计费账本（深色 `#0D0D0E` 顶栏/侧栏 + `#111112` 主画布与内嵌账本 + `#171718` 卡片）+ `980px` / `1240px` 双容器宽度 + 纯灰联动图表 + `7C` / Alert D & `8M1` 去彩中性壳状态。
   - **文档站（Docs）：** `#FFFFFF` 主阅读列 + `#FAFAFA`/`#FFFFFF` 无压迫侧栏 + `#0B0B0C` 接口工作台与代码块（深色 `#111112` 阅读列 + `#0D0D0E` 侧栏）。
5. **Elevation.** Shadows express real elevation only (`0 1px 2px rgb(0 0 0 / 4%)` subtle card outline lift on light `#FAFAFA` for low-gamut legibility; neutral `0 18px 42px rgb(0 0 0 / 10%)` on dialogs; zero shadows on dark cards).
6. **Feedback & states.** Regular notices and single-Key cap alerts use `7C` capsule strip; account-wide blocking stops use Alert D (subtle crimson hairline on pure surface); full details in [console.md](console.md).

---

## 4. Shared component contracts (10 Core + 6 Derived · LOCKED 2026-12-05)

Canonical React primitives live in `apps/web/src/components/ui/`. Pages compose them and never fork private button, field, status, table or overlay systems.

### 4.1 Core foundational components (10 locked)

| # | Primitive | Locked Spec | Visual contract (F1 · 清风纸境) | Interaction & accessibility contract |
| - | --------- | ----------- | ------------------------------- | ------------------------------------ |
| 01 | **Button** | **`1A`** | `8px` 清风微圆角（高 `28 / 34 / 40px`）；每任务区最多 1 个纯中性墨主按钮（`#141414` / `#EDEDED`）；白底 `#E6E6E6` 轻边 secondary；无框 `#F3F3F3` / `#1E1E20` ghost；柔红边 / 实红 danger | `focus-visible` ink ring (`2px solid`); distinct disabled/loading; loading locks width & exposes `aria-busy`; `variant` prop required |
| 02 + 03 | **Topbar × Sidebar** | **`Shell 2 + 2T2`** | `58px` 无框顶栏：左上 `[Avatar] Personal ⌄` 全能下拉（工作区/跳转/语言/主题/退出）、居中无框 `⌘K` 搜索、右 `首页 · 模型 · 文档 · 对比 \| $128.40 + 充值`；可折叠单层侧栏 `208px ⇄ 56px`（底左完整 Lazu 字标、折叠切换完整 K2 图标，底右克制退出图标）；未登录公开页顶栏左上展示完整 Lazu Logo | `⌘B` 折叠快捷键；折叠态悬停显 `7C` Tooltip；退出动作弹轻量二次确认；全站顶栏控件统一 `8px` 跨页零跳变 |
| 04 | **Dialog** | **`4C`** | `14px` 圆角居中弹窗（`#FFFFFF` / `#1E1E20`），`#FAFAFA`/`#141416` 柔灰固定操作底栏（左取消右主钮）；高危不可逆操作走 `GateModal` 精确输入名称校验；**全站严禁侧边抽屉** | Pinned header/footer, body scroll (`max-height: 86dvh`); `< 768px` auto-transforms to bottom full-screen sheet (`1/3 + 2/3` `44px` actions); no stacked double modals |
| 05 | **Inputs & OTP** | **`5C`** | `6px` 工程清晰边框（`#CCCCCC` / `18%` 白）+ `3px` 淡聚焦外光晕（`--lazu-focus-ring`）+ 报错红光晕；纯中性墨开关；6 格连体单框 OTP | Programmatic label; `aria-invalid` on errors; touch devices enforce `>= 16px` + dual-theme `:-webkit-autofill`; single `autoComplete="one-time-code"` `<input>` |
| 06 | **Tabs / Menu / Pagination** | **`6A`** | 同级视图用白卡外 `2px` 墨下划线；局部筛选用无框柔灰分段槽（`#EFEFEF` / `#1A1A1C`）；纯中性下拉菜单带勾选 `✓`；表格外底部极简数字页码 | Arrow-key tab navigation; URL-persisted tab/page state (`?tab=&page=`); menu selection strictly pure neutral (zero colored fill) |
| 07 | **Alerts & Toast** | **`7C` + Alert D** | 常规单 Key/留存用胶囊状态徽章条（前缀 `402`/`48h` + 右文动作，多行自动切 `12px`）；全账号停服升级 Alert D 柔红细边；底部居中墨纸反转 Toast + 10s 倒计时细线 | Copy follows **事实 → 影响 → 一个动作**; undo toast binds `⌘/Ctrl+Z` + `keepalive` commit on leave; `role="alert"` for errors |
| 08 | **Badges & Table Rows** | **`8M1`** | 线路（`稳定` 实墨壳 / `Agent` 柔灰壳）、规格微壳与状态统一为纯中性 `6px` 柔灰壳（零彩色底块）+ 壳内 `5.5px` 低饱和信号点；预算进度条全程单色黑白灰（常态 `#737373`、≥80% 加深实墨，仅 100% 停服转红）；行悬停整行柔灰底 `#F7F7F7`/`#1E1E21` | 单行属性微芯片严格 ≤3 个；表头原生语义；**严禁左侧彩条** |
| 09 | **Empty States** | **`9E3`** | 极淡 `16px` 建筑点阵 + 官方完整正常 K2 徽印居中白卡，覆盖 4 类真实触发（零密钥 / 零调用 / 模块未用 / 筛选 0 匹配主动作切「清空全部筛选」） | 空表格隐藏表头；严格区分加载态 Skeleton 与红边 `ErrorState`（任何 5xx/超时严禁落入 `9E3`） |
| 10 | **404 / 500 Error Pages** | **`10N3`** | 保留全局 `Shell 2` 顶栏与 `⌘K` 搜索 + **官方完整正常 Lazu Logo（严禁残缺/变色/歪斜变形）** + 冷静说明与路径纠偏按钮 + 3 个高频直达卡 + 500 同构条（含 Trace ID） | 编辑距离 ≤2 自动给出纠偏路由；500 带 `role="alert"` 与旧 chunk 单次自动重载；加载中绝不闪现 404 |

### 4.2 Derived UI primitives (6 locked · 1:1 inherited from core)

| Primitive | Derivation & visual contract | Interaction & accessibility contract |
| --------- | ---------------------------- | ------------------------------------ |
| **Select** | `5C` 触发框（`6px` 边框 + `3px` 聚焦光晕）+ `6A` 纯中性浮层菜单（`10px` 圆角、柔灰选中行 + 尾随 `✓`） | Keyboard arrows / Enter / Escape; `< 768px` transforms to `48px`-row bottom picker sheet |
| **DateRange** | `5C` 触发框 + `12px` 日历面板；起止日实墨（`#141414`/`#EDEDED`）、区间内纯柔灰（`#EFEFEF`/`#242426`，**零蓝色区间**），左列附预设（`24h / 7d / 30d / 本月`） | Syncs range to URL query; keyboard grid nav; mobile bottom sheet |
| **CopyButton** | `1A` 无框 Ghost 图标钮（`28–34px`），点按原地切 `✓`（`1.5s` 自动回退），锁宽不抖动 | Synchronous click gesture (Promise-backed `ClipboardItem` for async secrets, never after `await`); visible under `@media (hover: none)` |
| **InlineSecret** | 默认 `Geist Mono` 脱敏（`sk-lz-••••9f2a`），明文态以 `#F4F4F4`/`#1E1E21` `6px` 柔壳包裹，右侧常显「眼睛显隐 + 复制」双图标 | Zero hover-only visibility; auto-hides revealed secret after 60s (30s in team views); never cached in browser storage |
| **Tooltip** | 复用 `7C` 墨纸反转（浅页 `#141414` 墨底白字，深页 `#EDEDED` 纸底墨字），`7px` 圆角、`11.5px` 字、无大箭头 | Hover + keyboard focus; never hide critical info or primary explanations inside touch-inaccessible tooltips |
| **CodeBlock** | 全站统一深炭 `#0B0B0C`（控制台 `10px` / 文档 `6px` 圆角），顶栏带语言切换（`cURL / Python / TypeScript`）+ 复制钮；低饱和暖沙/鼠尾草语法色（`--lazu-code-*`） | Strictly reserved for executable code & protocol snippets (never mixed with light-mode billing ledgers) |

- **Motion:** `120–180ms` direct ease (spatial layout changes capped at `240ms`), zero bounce/spring.
- **Tabular figures:** All KPIs, money amounts, rates, latencies and table numbers use `tabular-nums`.
- **Silent scroll:** Global `*` rule at the end of `brand/tokens/ui.css` hides scrollbars without removing wheel/keyboard scroll; components never redeclare scrollbar rules.
- **Verification:** `apps/web/src/components/ui/lazu-ui.contract.test.tsx`, `apps/web/scripts/check-brand-contract.mjs`, and `sync-brand-tokens.mjs --check`.

### 4.3 Locked mobile `< 768px` (`390×844`) component adaptations

手机端不是桌面等比缩放，全部 10 项核心组件与 6 项派生原语按统一触控规则变形，严守**「零侧边抽屉（全转底部 Sheet）+ 零横向滚动表格（8M1 卡片化）+ 零悬停隐藏操作」**：

| Component | Locked mobile `< 768px` adaptation |
| --------- | ---------------------------------- |
| **Shell 2 + 2T2** | 顶栏精简为左 `Personal ⌄` + 右 `🔍 · $128.40 · ☰`（深色同步 `theme-color: #0D0D0E`）；点头像向上弹「账号全能 Bottom Sheet」，点 `☰` 向上弹「导航 Bottom Sheet」（顶部搜索 + 2 列 `44px` 工作台入口 + 4 跨站入口 + 底左完整 Lazu Logo + 底右退出）——**手机端同样绝不做左右滑入侧边抽屉** |
| **1A Button** | 全宽 `44px` 主按钮或吸底 `1/3 取消 + 2/3 主钮` 分割栏（避让 Home Indicator）；表格与卡片行操作在 `@media (hover: none)` 下常显复制 / 编辑 / 吊销操作条 |
| **4C Dialog** | 所有居中弹窗与 `GateModal` 自动无缝转为顶部 `20px` 圆角底部 Sheet（`max-height: 86dvh`、`100dvh` 基准、`44px` 关闭键、固定 `#FAFAFA`/`#141416` 底栏 + `env(safe-area-inset-bottom)`） |
| **5C Inputs / OTP** | 所有可写输入框强制 `font-size: 16px` 彻底防 iOS 聚焦缩放；金额字段配 `inputMode="decimal"`；6 格连体单框 OTP 在 `390px` 满宽均匀撑开绝不折行，原生对接系统键盘快捷填充条 |
| **6A Tabs / Menu / Pagination** | 同级 `2px` 下划线 Tab 横向静默滑动；分段槽撑满整宽；下拉选择与日期筛选转 `48px` 行高纯中性 Bottom Picker Sheet；数字页码精简为拇指友好三段式（`← 上一页 · 2/85 · 下一页 →`） |
| **7C Alerts & Toast** | 单行胶囊告警在窄屏折行后自动切换 `12px` 圆角卡片（防变形），Alert D 全账号停服主钮满宽化；底部居中墨纸反转倒计时 Toast 悬浮于 Home 条上方 `16px`（遇吸底操作栏自动上移避让） |
| **8M1 Badges & Table Rows** | 5 列宽表拆解为零横向滚动的三层垂直卡片行（首行名称 + `8M1` 中性状态微点壳、次行线路壳 + ≤2 微芯片、末行单色 3px 进度条 + 常显 `编辑`/`提额`），延续零彩底纪律 |
| **9E3 Empty & 10N3 404/500** | `9E3` 紧凑居中确保 `390×844` 一屏露出满宽 `44px` 主按钮，严格隔离骨架屏与红边 `ErrorState`；`10N3` 保留手机 `Shell 2` 顶栏与官方正常完整 Lazu Logo，配满宽纠偏主钮、3 条 `48px` 纵向直达行与底部 500 同构条（含 Trace ID） |

### Mobile & touch invariants

Every page (public web, auth, console, docs) follows six phone and touch rules enforced alongside the component contract:

1. **Viewport & safe area.** `apps/web/index.html` and server-rendered templates include `viewport-fit=cover` so `env(safe-area-inset-*)` resolves on notched and home-indicator screens. Never add bare `100vh` (phone toolbars make it taller than the visible frame); use `100dvh` for full-viewport shells and sheets, and `100svh` for hero bands so toolbar collapse does not trigger a layout jump. Fixed top/bottom bars and phone sheets pad for `env(safe-area-inset-*)`.
2. **Inputs, keyboards & autofill.** Touch devices (`@media (hover: none) and (pointer: coarse)`) render text inputs, textareas, and selects at `>= 16px` to stop iOS Safari focus zoom, with `touch-action: manipulation` and `-webkit-tap-highlight-color: transparent`. Disable `autoCapitalize`, `autoCorrect`, and `spellCheck` on emails, usernames, codes, and keys. Pair numeric fields with `inputMode="numeric" | "decimal"` and appropriate `enterKeyHint`. Override `:-webkit-autofill` so browser autofill matches both light and dark surfaces.
3. **Zero hover-only controls & touch targets.** Every interactive action (copy, edit, delete, open) stays visible under `@media (hover: none)`. Decorative `:hover` treatments belong inside `@media (hover: hover) and (pointer: fine)` to avoid sticky hover on iOS. Primary actions and close buttons stay `>= 44×44px`.
4. **Synchronous user-gesture APIs (iOS Safari).** Never call `window.open(..., '_blank')` or `navigator.clipboard.writeText()` after an `await`: iOS Safari blocks popups and rejects clipboard writes once the click activation expires. Reserve a blank window synchronously (clearing `.opener`) and navigate it on resolution (falling back to same-tab navigation if blocked); for async secrets, pass a Promise-backed `ClipboardItem` to `navigator.clipboard.write()` and reveal the secret if copy still fails.
5. **Theme chrome & inline media.** Sync `<meta name="theme-color">` with the resolved light/dark theme (`#ffffff` light / `#0d0d0e` dark console / `#111112` dark page / `#000000` homepage darkroom) on initial boot and every theme switch. Every `<video>` element includes `playsInline` so iOS does not hijack playback into fullscreen. Locked-camera ambient `<video>` loops (`autoPlay muted loop playsInline`, with `defaultMuted = true` and the `muted` attribute set in React 18) must **not** be gated or hidden by `prefers-reduced-motion: reduce` (many macOS users enable Reduce Motion solely to disable desktop-switching animations); reserve `prefers-reduced-motion: reduce` for UI transforms/transitions and rely on `navigator.connection?.saveData`, off-screen `IntersectionObserver` pause, and `visibilitychange` pause for media hygiene.
6. **Narrow screens (`360px` floor) & OTP.** Long unbroken strings (API keys, model IDs, URLs) sit in `min-width: 0` containers; wide tables sit in horizontal-scroll wrappers without overflowing `360px`. One-time-code inputs use a single `autoComplete="one-time-code"` `<input>` (`type="text"`, `inputMode="numeric"`, `pattern="[0-9]*"`, `maxLength={6}`) overlaid on visual slots so tapping any slot triggers OS autofill and avoids Android virtual-keyboard backspace bugs.

---

## 5. Logo system · K2 Matrix & IC3 Icons (LOCKED 2026-12-03)

- **Mark (`K2 · 7-Block Architectural Matrix`):** 64×64 grid with sharp 90° corners (`rx=0`), `13×13` squares, `4px` gutters, origin `(8.5, 8.5)`: 5 primary blocks forming the structural `L` at `(8.5,8.5), (8.5,25.5), (8.5,42.5), (25.5,42.5), (42.5,42.5)`, 1 inner-corner echo block at `(25.5,25.5)`, and 1 top-right signal block at `(42.5,8.5)`. Never stretch, round corners, rotate, recolor with chromatic hues, or add shadows/gradients.
- **Wordmark (`K2 · Bricolage Grotesque 600 opsz=42`):** Title-case `Lazu` instantiated from `Bricolage Grotesque` Variable (`opsz=42, wdth=100, wght=600`, OFL 1.1) with optical pair kerning `L–a: -32`, `a–z: -18`, `z–u: -14`, sourced solely from frozen path-outlined SVGs in `brand/assets/logo/current/lazu-wordmark-*.svg`. Minimum cap height `16px` (use Icon-only below that).
- **Sub-brand & space lockups (`Scheme B · Architectural Slash`):** Main site, console, models, blog, auth, and emails use pure `[K2] Lazu`; Docs uses `[K2] Lazu / Docs` (`lazu-docs-{graphite,paper}.svg`) with a muted diagonal hairline slash and `Geist 500` space label.
- **Theme pairing (Pure Neutral):**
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
