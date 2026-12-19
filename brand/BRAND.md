# Lazu Brand — Canonical Reference (F1 · 清风纸境)

> 仓库内唯一的品牌与设计母版。所有产品 UI（控制台、公开官网、文档站、邮件）遵守本目录规范；实现稿不得反向定义规范。正文只写当前生效的标准，历史方案由 Git 保留。

## 1. Directory & reading order

1. **`brand/BRAND.md`**（本文件）：视觉方向、色板、状态与图表、铁律、组件契约、移动端规则、标志系统。
2. **`brand/console.md`**：控制台壳层、双宽度舞台、全局搜索、各业务页面与反馈状态。
3. **`brand/public-web.md`**：官网首页、模型目录、登录、文档站与博客。
4. **`brand/emails.md`**：三层邮件体系（墨头 / 纸面 / 运维）。
5. **`brand/glossary.md`**：全站四语（`zh-CN` / `zh-TW` / `en` / `ja`）唯一术语词表、禁用旧词与翻译本地化规范。
6. **`brand/tokens/`**：机器可读 CSS token（`colors.css`、`ui.css`、`public-web.css`、`data-viz.css`），单向同步至 `apps/web/src/styles/brand.generated.css` 与 `apps/docs/public/brand.generated.css`。本文件里的数值与 token 一致，改值先改 token 再同步本文件；代码只引用 token 变量，不写颜色或尺寸字面量。
7. **`brand/assets/`**：K2 标志母版、栅格、社交图、字体与可复现生成脚本。

---

## 2. Visual direction · F1 清风纸境（2026-12-05 锁定）

**定义：** 纯白无框顶栏与侧栏 × `#FAFAFA` 开阔画布 × `12px` 白卡；深色为深炭（Elevated Charcoal）；官网首页独立保留 `#000000` 纯黑暗房。

1. **绝对中性。** 浅色全部 `R = G = B`，零黄偏、零蓝偏。顶栏与侧栏 `#FFFFFF`，画布 `#FAFAFA`，卡片 `#FFFFFF`（`12px` 圆角、`#E5E5E5` 外框、`0 1px 2px rgb(0 0 0 / 4%)` 微影，内部分割线 `#EFEFEF`）。主墨 `#111111`，主按钮 `#141414`。
2. **两种暗色，各有分工。**
   - **官网首页**：`#000000` 纯黑，让建筑摄影与环境视频融入屏幕黑边。
   - **控制台、目录、阅读面**：深炭 `#111112` 画布、`#171718` 卡片、`#0D0D0E` 顶栏与侧栏，正文 `#EDEDED`。避免纯黑配纯白造成的眩光。
3. **容器宽度与大气感。** 大气感来自少而大的区块、明确的主次和稳定的节奏，以及内容与壳层连成一整块，不靠颜色、装饰或空数据：
   - **控制台铺满主区**：总览、钱包、用量与日志、API Keys、模型状态、模型与运营表等控制台页，内容铺满顶栏下、侧栏右侧的主区，左右各 `28–32px` 内边距，不设 `980px` 或 `1240px` 上限；只在主区宽于 `1504px` 时把内容封顶在 `1440px` 并居中。窄栏浮在大片灰底上、表格被挤窄，是控制台显得小气的主因。
   - **展示页节奏**（总览、钱包等"一眼读结论"的页面）：页顶 `36px`、区块间距 `22–24px`、卡内边距 `20–28px`。一页最多 6 个区块（横幅不计），每个区块只回答一个问题；区块在全宽里排成多列卡片，不收成一条窄栏。摘要卡最多 3 行明细，多出的放进"查看全部"；展示页主视图不塞多列宽表（账单与收据流水用精简轻列表承载）。同一行的卡片等高、边缘对齐；大数字 `22–24px` 配 `12–13px` 标签，靠字号对比而不是加粗或颜色分主次。
   - **工作台节奏**（用量与日志、API Keys、模型状态、模型目录与运营表）：页顶 `32px`、区块间距 `18px`。表格行高不低于 `44px`，默认可见列不超过 7 列，次要字段放进行内展开或详情弹窗；工具栏只占一行。不缩小字号、不压扁行高。
   - **`980px` 只留给表单与阅读**：个人设置、付款与引导流程等单列读写页面收在居中的 `980px`（表单本身 `760px`）；公开页的阅读宽度见 [public-web.md](public-web.md)。
   - **按真实条件检验**：只在 `1280px` 和 `1440px` 两个宽度下评判（侧栏展开时主区约 `1072px` 和 `1232px`），不以 `1600px` 截图定稿。按真实数据量（几十个 Key、上百行日志）和空状态各看一遍，总览要在横幅关闭时同样成立。
4. **壳层与减噪。** 顶栏 `58px`、可折叠侧栏 `208px ⇄ 56px`（规格见 §4 与 [console.md](console.md) §1）。顶栏与侧栏保持极轻发丝线、零厚墙感；顶栏辅控件为无框柔灰底；展示页 KPI 用独立舒展白卡（不压成紧凑窄格）；每屏最多 1 个实墨主按钮。
5. **零品牌色相。** 不设装饰性品牌主色：链接、焦点、选中、图表一律中性墨色（线路图表的四个线路色与 Agent 节省胶囊是仅有的例外，见 §3.4 第 5 条与 §3.3 第 5 条）；不用蓝色信息标签或蓝色日期区间，不用粉红警报框，浅色页不出现大面积黑块（§2.8 总览横幅是唯一例外）。颜色只表达真实运行状态（§3.3）。图标统一 `1.5px` 单色线框；视频预览保持无遮挡 `16:9`，不压角标或水印。
6. **圆角阶梯（公开页与控制台共用）。**

   | 元素                                 | 圆角                                                   |
   | ------------------------------------ | ------------------------------------------------------ |
   | 输入框、状态微壳                     | `6px`（`--lazu-radius-input` / `--lazu-radius-badge`） |
   | 按钮、顶栏控件、筛选分段器           | `8px`（`--lazu-radius-control`）                       |
   | Tooltip                              | `7px`                                                  |
   | 菜单、下拉浮层、Toast                | `10px`                                                 |
   | 卡片、表格容器、日历面板、总览横幅   | `12px`                                                 |
   | 居中弹窗                             | `14px`                                                 |
   | 官网 Hero 摄影、蓝图区、文档代码容器 | `0–6px` 建筑方角                                       |

7. **字体：`Geist` + `Geist Mono` + 0 KB 原生 CJK。**
   - **无衬线（`--lazu-font-sans`）**：标题、正文、KPI、金额统一用自托管可变字体 `Geist`（`@fontsource-variable/geist`，注册为 `"Geist Variable"`）。标题字重 `600`，正文常规字重，拉丁字距 `-0.03em ~ -0.04em`，不用 `800/900`。东亚文字回退系统黑体（`PingFang SC/TC`、`Hiragino Sans`、`Microsoft YaHei/JhengHei`、`Yu Gothic UI`；韩语 `Pretendard` 仅在启用 `/ko/` 路由时引入）。完整 `:lang()` 字栈见 `brand/tokens/ui.css`。
   - **等宽（`--lazu-font-mono`）**：代码、接口路径、模型 ID、单价、Request ID 与数字列用 `Geist Mono`（`"Geist Mono Variable"`），配 `tabular-nums`。
   - **无衬线到底**：全站不用衬线体；不堆全大写等宽眉标，等宽字只给真实数据。
   - **加载**：Webfont 全部本地自托管 OFL 1.1 `woff2`，不外链字体 CDN；深色开启 `-webkit-font-smoothing: antialiased`；邮件用系统无衬线字栈。
8. **总览上新横幅（可选）。** 仅控制台总览顶部，高 `144–156px`、宽与下方内容对齐、`12px` 圆角的暗房建筑摄影条：必须使用 Lazu 自有建筑/海岸实景摄影配暗角渐层与 §3.2 4 级灰白叠字，带 `1 / 2 ‹ › ×`，用于旗舰模型发布或降价，关闭后不再弹出。横幅是与官网首页呼应的品牌记忆点，不是大气感的来源：没有公告或用户关闭后，页面直接从标题开始。不用无摄影底图的纯黑文字条或彩色营销海报。

---

## 3. Color system & iron rules

页面不自创颜色或路由私有色板。权威 token 在 `brand/tokens/colors.css` 与 `brand/tokens/data-viz.css`。

### 3.1 Surfaces, borders & ink

| Role                  | Token                                          | Light                 | Dark                             | Usage                                                       |
| --------------------- | ---------------------------------------------- | --------------------- | -------------------------------- | ----------------------------------------------------------- |
| Topbar & sidebar      | `--lazu-sidebar`                               | `#FFFFFF`             | `#0D0D0E`                        | 控制台顶栏与侧栏、文档侧栏                                  |
| Page canvas           | `--lazu-page`                                  | `#FAFAFA`             | `#111112`                        | 控制台与公开页主画布（官网首页为 `#000000`）                |
| Card surface          | `--lazu-surface`                               | `#FFFFFF`             | `#171718`                        | 卡片、表格卡、表单卡、KPI 卡、文档阅读区                    |
| Inset ledger          | `--lazu-surface-inset`                         | `#F7F7F7`             | `#111112`                        | 行内展开的计费账本底槽                                      |
| Muted control         | `--lazu-surface-muted`                         | `#F4F4F4`             | `#1A1A1C`                        | 无框搜索框、分段器底槽、中性信息条、表头辅面                |
| Dialog & popover      | `--lazu-surface-raised`                        | `#FFFFFF`             | `#1E1E20`                        | 居中弹窗、菜单、日期面板                                    |
| Selected              | `--lazu-surface-selected`                      | `#F1F1F1` / `#ECECEC` | `#202022` / `#242426`            | 侧栏激活项 / 表行选中                                       |
| Inner hairline        | `--lazu-border`                                | `#EFEFEF`             | `rgb(255 255 255 / 7.5%)`        | 表格行线、卡内分区                                          |
| Card frame            | `--lazu-border-card`                           | `#E5E5E5` + 4% 微影   | `rgb(255 255 255 / 9%)`          | 卡片外框（深色零阴影）                                      |
| Input & strong border | `--lazu-border-input` / `--lazu-border-strong` | `#CCCCCC` / `#DFDFDF` | `rgb(255 255 255 / 18%)` / `15%` | 输入框描边 / 悬停与次按钮外框                               |
| Focus                 | `--lazu-focus` / `--lazu-focus-ring`           | `#141414` / 9% 光晕   | `#EDEDED` / 14% 光晕             | `2px` 焦点环；输入框 `3px` 淡光晕                           |
| Ink & CTA             | `--lazu-ink` / `--lazu-action`                 | `#111111` / `#141414` | `#EDEDED`                        | 标题、主数值、主按钮（按钮字 `#FFFFFF` / 深色 `#111112`）   |
| Body ink              | `--lazu-ink-body`                              | `#404040`             | `#C4C4C6`                        | 正文、表格值                                                |
| Muted ink             | `--lazu-text-muted`                            | `#6E6E6E`             | `#8E8E93`                        | 所有可读弱文字：时间戳、占位符、表头、说明、页脚（≥ 4.5:1） |
| Faint                 | `--lazu-text-faint`                            | `#8C8C8C`             | `#6E6E73`                        | 仅限分隔符、禁用图标与图表辅助线（≥ 3:1，不承载正文）       |
| Code block            | `--lazu-code-bg`                               | `#0B0B0C`             | `#0B0B0C`                        | 代码块与 cURL / SDK 工作台（不用于计费账本）                |

### 3.2 Text over photography

压在官网首页、总览横幅或建筑摄影上的文字分 4 级，不全用纯白：

| Tier | Token                                     | Value                 | Element                  |
| ---- | ----------------------------------------- | --------------------- | ------------------------ |
| 1    | `--lazu-hero-ink-1`                       | `#F8F8F6`             | H1、白色主按钮底         |
| 2    | `--lazu-hero-ink-2`                       | `#E7E5E0`             | 首屏底部栏标题、重点指标 |
| 3    | `--lazu-hero-ink-3` / `--lazu-hero-ink-4` | `#D6D3CB` / `#C9C6BE` | 次按钮文字 / 导语        |
| 4    | `--lazu-hero-eyebrow` / `--lazu-hero-sub` | `#A8A29E` / `#9C978F` | 眉标 / 底部说明小字      |

### 3.3 Status colors & alerts

颜色只表达真实运行状态，并且总与形状或文字同时出现，从不单靠颜色。

| State              | Dot token         | Text token       | Light dot / text      | Dark dot / text       |
| ------------------ | ----------------- | ---------------- | --------------------- | --------------------- |
| OK                 | `--lazu-ok-dot`   | `--lazu-success` | `#3D8B62` / `#15803D` | `#52B788` / `#4ADE80` |
| Warn / 波动 / 留存 | `--lazu-warn-dot` | `--lazu-warning` | `#C27803` / `#B45309` | `#E09F3E` / `#FBBF24` |
| 402 / Error / Down | `--lazu-danger`   | `--lazu-danger`  | `#C81E1E`             | `#E5484D`             |

红色用收敛的深砖红，不用荧光红 `#EF4444`。

1. **胶囊告警条（7C）**：常规提醒、单 Key 预算触顶、48h 留存提醒。卡片底（`--lazu-notice-bg`）+ `1px` 卡片外框，单行为胶囊圆角、折行后改 `12px`；左侧等宽语义前缀（`402` / `48h`，`InlineNotice` 的 `prefix`，替代图标），右侧一个文字动作（`调整上限 →`）。中性信息用 `#F4F4F4` 底 + `#111111` 字（深色 `#1A1A1C` + `#EDEDED`）。
2. **全账号阻断（Alert D）**：只用于余额归零或服务整体停摆。纯卡片底，外框换成柔红发丝边（`rgb(200 30 30 / 24%)` / 深色 `rgb(229 72 77 / 30%)`）+ `STOP` 等宽标识 + 紧凑动作按钮。
3. **表格状态与线路微壳（8M1）**：线路、短规格与运行态放在 `6px` 中性柔灰壳里（`#F2F2F2` / `#222226`）。`稳定` 线路用实墨壳（`#141414` / `#EDEDED`），`Agent` 线路用柔灰壳。状态只靠壳内 `5.5px` 状态点表达（`• 正常` / `• 波动` / `• 已达上限`），文字保持中性，`已达上限` 用砖红字。每行最多 3 个微壳。预算进度条单色：常态 `#737373`，≥ 80% 加深为实墨，100% 停服才转红。健康率等纯数字格可不加壳，直接写 `● 99.9%` / `◆ 98.4%` / `× 402`。
4. **禁止**：粉红底告警框（`#FEF2F2` / `#FECACA`）、浅色页的大面积黑块、彩色底的表格徽章、任何左侧彩条。
5. **价格与节省（S1，2026-12-13 锁定）**：线路价格的数字一律墨色。Agent 线路比官方价便宜时，官方价写在旁边并加删除线（次级字色，`<s>` 语义标签），节省比例放进一枚绿色胶囊（`--lazu-success-soft` 底 + `--lazu-success` 字，等宽 `11px`，`999px` 圆角），胶囊里只写比例（`省 38%` / `−38%`），不写金额。整页只有这一种绿色胶囊；稳定线路与官方同价时不出胶囊，也不出删除线。

### 3.4 Monochrome charts

除第 5 条的线路图表外，图表全部纯中性，不用彩虹色或绿色柱。

1. **平滑曲线面积图（总览默认）与单序列柱图**：总览消耗趋势优先采用 `1.5px` 实墨平滑曲线（`#141414` / 深色 `#EDEDED`）配 `8% → 0%` 同色渐隐底影与微弱水平基线；按日/按月柱图默认 `#D4D4D4`（深色 `#2A2A2E` / `#3A3A3D`），峰值或聚焦 `#141414`（深色 `#EDEDED`），旁边可配可点击的 Top Models 列表联动筛选。
2. **多系列堆叠**：5 阶中性灰 `#141414` / `#525252` / `#9A9A9A` / `#D4D4D4` / 45° 斜纹（深色 `#EDEDED` / `#9E9EA3` / `#636368` / `#3A3A3D` / 斜纹），段间留 `2px` 底色间隙；悬停图例时只突出当前系列。
3. **双折线对比**：本期实线 `#141414`（深色 `#EDEDED`），对比期虚线 `#8C8C8C`（深色 `#6E6E73`）。
4. **异常**：只有真实异常点（402 / 5xx 尖峰）可以标 `#C81E1E`（深色 `#E5484D`）。
5. **线路图表（调色板 D + M1，2026-12-13 锁定）**：可用率、TTFT、输出速度这类按线路分开的折线图，是唯一使用色相的图表。颜色跟着线路走，不跟名次：`稳定` 青绿 `--lazu-chart-lane-stable`，`Agent` 琥珀 `--lazu-chart-lane-agent`，以后新增的公共渠道线路依次取 `--lazu-chart-lane-3`、`--lazu-chart-lane-4`；同一张图最多 4 条彩色线，其余线路一律 `--lazu-chart-lane-other` 灰色虚线，图例写明名字。筛选掉某条线时，其余线路的颜色不变。不做按渠道拆开的表格或图（M1），渠道切换只体现在线路的可用率里。线路色只用于图表的线和图例色块，不用于按钮、徽章、文字或背景；`brand:check` 会拒绝其他地方引用 `--lazu-chart-lane-*`。

### 3.5 Iron rules

1. **墨色主按钮与零色相交互。**
   - 主按钮为中性墨（`#141414` 底白字；深色 `#EDEDED` 底 `#111112` 字），每个任务区最多一个。
   - 文字链接为墨色 + `1px` `#C8C8C8` 下划线（深色 `#EDEDED` + `rgb(255 255 255 / 30%)`），悬停加深；站外链接加 `↗`。
   - 键盘焦点 `2px solid` 墨色、`2px` 偏移（`--lazu-focus`）。
   - 开关、复选框、激活标签、进度条一律中性墨色。
2. **发丝线与减框。** 九成分割线用内部发丝线（`#EFEFEF` / `rgb(255 255 255 / 7.5%)`），只有悬停、焦点和主框升级到 `#DFDFDF` / 墨色。顶栏辅控件无边框、柔灰底。表格里的厂商、接口路径、额度规则写成等宽次级文字，不加壳；线路、状态与短规格按 §3.3 第 3 条用微壳。
3. **选中态与零强调条（IRON RULE）。**
   - 组件选中只用中性底色（`#F1F1F1` / `#ECECEC`；深色 `#202022` / `#242426`）、字重和前景色，不用竖条、括号或箭头。
   - 浏览器文字选区用 `--lazu-selection-bg` / `--lazu-selection-fg`（浅色 `rgb(17 17 17 / 12%)` 配 `#000000`；深色 `rgb(237 237 237 / 20%)` 配 `#FFFFFF`），不在深色正文上刷纯白反色条。
   - **任何地方都没有强调条**：卡片、行、面板、提示、引用从不用一侧的彩色竖条（`border-left: 3px`、`box-shadow: inset 3px 0 0`、`::before` 竖条）表示选中或状态。改用告警条、状态点、分组、状态列或整行中性底色。`apps/web/scripts/check-brand-contract.mjs`（`brand:check`）在 CI 中拦截。
4. **各区域底色。**
   - **官网首页（`/`）**：`#000000` 纯黑 + 建筑摄影 / 环境视频 + 4 级叠字。
   - **模型目录、博客、登录**：浅色 `#FAFAFA` / `#FFFFFF`，深色 `#111112` / `#171718`；代码工作台 `#0B0B0C`。
   - **控制台**：按 §2 与 §3.1。
   - **文档站**：浅色 `#FFFFFF` 阅读列 + `#FAFAFA` 侧栏；深色 `#111112` 阅读列 + `#0D0D0E` 侧栏；代码块 `#0B0B0C`。
5. **阴影只表达真实层级。** 浅色卡片 `0 1px 2px rgb(0 0 0 / 4%)`；弹窗 `0 18px 42px rgb(0 0 0 / 10%)`；深色卡片零阴影。

---

## 4. Shared components

React 原件在 `apps/web/src/components/ui/`。页面只组合原件，不另起私有的按钮、输入、状态、表格或浮层体系。代号（如 `1A`）对应终稿画布页面。

### 4.1 Core components

| #       | Component                  | Visual                                                                                                                                                                                                                                                                                          | Interaction & accessibility                                                                                                |
| ------- | -------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| 1A      | **Button**                 | `8px` 圆角，高 `28 / 34 / 40px`。主按钮实墨；次按钮白底 + `#E6E6E6` 细边；Ghost 无框 `#F3F3F3`（深色 `#1E1E20`）；危险态柔红边或实红底                                                                                                                                                          | 必须指定 `variant`；`focus-visible` 墨色焦点环；禁用与加载态可区分，加载锁定宽度并带 `aria-busy`                           |
| Shell 2 | **Topbar × Sidebar**       | `58px` 无框顶栏横跨整窗：左上头像 + 账户下拉（以当前项目或账户命名，`Personal ⌄`），居中 `⌘K` 搜索，右侧跨站链接 `首页 · 模型 · 文档 · 对比` + 余额与 `充值`。侧栏单层、可折叠 `208px ⇄ 56px`，底部左侧为 Lazu 字标（折叠时换成 K2 图标），右侧为退出图标。未登录的公开页左上显示完整 Lazu 标志 | `⌘B` 折叠；折叠态悬停显示 Tooltip；退出需轻量二次确认。详见 [console.md](console.md) §1                                    |
| 4C      | **Dialog**                 | `14px` 圆角居中弹窗（`#FFFFFF` / `#1E1E20`），固定底栏 `#FAFAFA` / `#141416`，左取消右主按钮；不可逆操作用 `GateModal` 输入名称确认；全站不用侧边抽屉                                                                                                                                           | 头部与底栏固定，只滚动正文（`max-height: 86dvh`）；不叠第二层弹窗；`< 768px` 变为底部全屏面板                              |
| 5C      | **Input & OTP**            | `6px` 圆角、`#CCCCCC` 描边、`3px` 淡焦点光晕、错误时红色光晕；开关为中性墨色；OTP 为 6 格连体单框                                                                                                                                                                                               | 有程序可读的标签；错误带 `aria-invalid` 且不只靠颜色；触屏 `≥ 16px` 字号；OTP 用单个 `autoComplete="one-time-code"` 输入框 |
| 6A      | **Tabs, Menu, Pagination** | 同级视图用卡片外 `2px` 墨色下划线；局部筛选用无框柔灰分段器（`#EFEFEF` / `#1A1A1C` 底槽）；菜单中性选中 + 尾部 `✓`；表格下方数字页码                                                                                                                                                            | 方向键切换标签；标签与页码写入 URL（`?tab=&page=`）                                                                        |
| 7C      | **Notice & Toast**         | 胶囊告警条与 Alert D（§3.3）；Toast 为墨纸反转（浅色墨底亮字、深色纸底墨字），`10px` 圆角，底部居中，撤销类带 10 秒倒计时细线                                                                                                                                                                   | 文案顺序 **事实 → 影响 → 一个动作**；撤销支持 `⌘/Ctrl+Z`，离开页面用 `keepalive` 提交；错误带 `role="alert"`               |
| 8M1     | **Badge & table row**      | §3.3 第 3 条的中性微壳 + 状态点；行悬停整行柔灰（`#F7F7F7` / `#1E1E21`）                                                                                                                                                                                                                        | 每行最多 3 个微壳；原生表头语义                                                                                            |
| 9E3     | **Empty state**            | 极淡 `16px` 点阵 + 居中 K2 标记 + 一句标题 + 一个主按钮                                                                                                                                                                                                                                         | 空表格隐藏表头；加载用骨架屏，加载失败用 `ErrorState`，两者都不显示空状态                                                  |
| 10N3    | **404 / 500**              | 保留全局顶栏 + 完整 Lazu 标志 + 状态码 + 一句说明 + 纠偏按钮 + 3 个常用入口卡；500 附 Trace ID                                                                                                                                                                                                  | 编辑距离 ≤ 2 时给出纠偏路由；500 带 `role="alert"`，旧 chunk 自动重载一次；加载中不闪 404                                  |

### 4.2 Derived components

| Component        | Visual                                                                                                                                      | Interaction & accessibility                                                                        |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| **Select**       | 输入框外观的触发框 + `10px` 中性菜单（选中行柔灰 + `✓`）                                                                                    | 方向键 / Enter / Escape；`< 768px` 变为 `48px` 行高的底部选择面板                                  |
| **DateRange**    | 输入框外观的触发框 + `12px` 日历面板；起止日实墨，区间内柔灰（`#EFEFEF` / `#242426`）；左列预设 `24h / 7d / 30d / 本月`                     | 区间写入 URL；键盘可在日期格间移动；手机为底部面板                                                 |
| **CopyButton**   | Ghost 图标按钮（`28–34px`），点击后原地变 `✓`，`1.5s` 后恢复，宽度不变                                                                      | 在点击手势内同步复制（异步取值用 Promise 形式的 `ClipboardItem`，不在 `await` 之后复制）；触屏常显 |
| **InlineSecret** | 默认 `Geist Mono` 脱敏（`sk-lz-••••9f2a`），明文时包在 `6px` 柔灰壳里（`#F4F4F4` / `#1E1E21`）；右侧常显"显示"与"复制"两个图标              | 不依赖悬停；明文 60 秒后自动隐藏（团队成员视图 30 秒）；不写入浏览器存储                           |
| **Tooltip**      | 墨纸反转，`7px` 圆角，`11.5px` 字，无大箭头                                                                                                 | 悬停与键盘焦点都能触发；关键信息不放在触屏够不到的 Tooltip 里                                      |
| **CodeBlock**    | `#0B0B0C` 深炭底（控制台 `10px`、文档 `6px` 圆角），顶部语言切换（`cURL / Python / TypeScript`）+ 复制按钮；低饱和语法色（`--lazu-code-*`） | 只用于可执行代码与协议片段                                                                         |

- **Motion:** `120–180ms` 直接缓出（布局变化最长 `240ms`），不用弹跳。
- **Tabular figures:** KPI、金额、比率、延迟与表格数字一律 `tabular-nums`。
- **Silent scroll:** `brand/tokens/ui.css` 末尾的全局 `*` 规则隐藏滚动条但保留滚动；组件不重复声明滚动条样式。
- **Verification:** `apps/web/src/components/ui/lazu-ui.contract.test.tsx`、`apps/web/scripts/check-brand-contract.mjs`、`sync-brand-tokens.mjs --check`。

### 4.3 Phone (`< 768px`, reference `390×844`)

手机不是桌面的等比缩小。三条总则：不用侧边抽屉（一律底部面板）、表格不横向滚动（改成卡片行）、操作不依赖悬停。

| Component                  | Phone adaptation                                                                                                                                                                                                                                        |
| -------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Shell 2**                | `56px` 顶栏左为账户按钮，右为 `🔍`、余额、`☰`。账户按钮从底部弹出账户面板；`☰` 变为 `✕`，菜单盖住顶栏以下的页面：单列 `48px` 带图标的分组入口，底部 `首页 · 模型 · 对比` 与红色退出。详见 [console.md](console.md) Shell 一节 |
| **Button**                 | 主按钮通栏 `44px`，或吸底的 `1/3 取消 + 2/3 主按钮`，避让 Home 指示条；行操作常显                                                                                                                                                                       |
| **Dialog**                 | 所有弹窗与 `GateModal` 变为顶部 `20px` 圆角的底部面板（`max-height: 86dvh`、`44px` 关闭键、固定底栏 + `env(safe-area-inset-bottom)`）                                                                                                                   |
| **Input & OTP**            | 输入框 `font-size: 16px`；金额字段 `inputMode="decimal"`；OTP 在 `390px` 宽度内铺满不折行，对接系统键盘的验证码填充                                                                                                                                     |
| **Tabs, Menu, Pagination** | 下划线标签横向滑动；分段器撑满整宽；下拉与日期选择变为底部选择面板；页码改为 `← 上一页 · 2/85 · 下一页 →`                                                                                                                                               |
| **Notice & Toast**         | 告警条折行后改 `12px` 圆角；Alert D 主按钮通栏；Toast 悬浮在 Home 指示条上方 `16px`，遇到吸底栏自动上移                                                                                                                                                 |
| **Badge & table row**      | 宽表拆成三行卡片：名称 + 状态壳 / 线路壳 + 最多 2 个微壳 / 单色进度条 + 常显操作                                                                                                                                                                        |
| **Empty, 404 / 500**       | 空状态一屏内露出通栏 `44px` 主按钮；404 保留手机顶栏与完整标志，纠偏主按钮通栏，3 个入口改为 `48px` 纵向行                                                                                                                                              |

### Mobile & touch invariants

Every page (public web, auth, console, docs) follows six phone and touch rules enforced alongside the component contract:

1. **Viewport & safe area.** `apps/web/index.html` and server-rendered templates include `viewport-fit=cover` so `env(safe-area-inset-*)` resolves on notched and home-indicator screens. Never add bare `100vh` (phone toolbars make it taller than the visible frame); use `100dvh` for full-viewport shells and sheets, and `100svh` for hero bands so toolbar collapse does not trigger a layout jump. Fixed top/bottom bars and phone sheets pad for `env(safe-area-inset-*)`.
2. **Inputs, keyboards & autofill.** Touch devices (`@media (hover: none) and (pointer: coarse)`) render text inputs, textareas, and selects at `>= 16px` to stop iOS Safari focus zoom, with `touch-action: manipulation` and `-webkit-tap-highlight-color: transparent`. Disable `autoCapitalize`, `autoCorrect`, and `spellCheck` on emails, usernames, codes, and keys. Pair numeric fields with `inputMode="numeric" | "decimal"` and appropriate `enterKeyHint`. Override `:-webkit-autofill` so browser autofill matches both light and dark surfaces.
3. **Zero hover-only controls & touch targets.** Every interactive action (copy, edit, delete, open) stays visible under `@media (hover: none)`. Decorative `:hover` treatments belong inside `@media (hover: hover) and (pointer: fine)` to avoid sticky hover on iOS. Primary actions and close buttons stay `>= 44×44px`.
4. **Synchronous user-gesture APIs (iOS Safari).** Never call `window.open(..., '_blank')` or `navigator.clipboard.writeText()` after an `await`: iOS Safari blocks popups and rejects clipboard writes once the click activation expires. Reserve a blank window synchronously (clearing `.opener`) and navigate it on resolution (falling back to same-tab navigation if blocked); for async secrets, pass a Promise-backed `ClipboardItem` to `navigator.clipboard.write()` and reveal the secret if copy still fails.
5. **Theme chrome & inline media.** Sync `<meta name="theme-color">` with the resolved theme (`#ffffff` light / `#0d0d0e` dark console / `#111112` dark page / `#000000` homepage) on initial boot and every theme switch. Every `<video>` element includes `playsInline` so iOS does not hijack playback into fullscreen. Locked-camera ambient `<video>` loops (`autoPlay muted loop playsInline`, with `defaultMuted = true` and the `muted` attribute set in React 18) must **not** be gated or hidden by `prefers-reduced-motion: reduce` (many macOS users enable Reduce Motion solely to disable desktop-switching animations); reserve `prefers-reduced-motion: reduce` for UI transforms/transitions and rely on `navigator.connection?.saveData`, off-screen `IntersectionObserver` pause, and `visibilitychange` pause for media hygiene.
6. **Narrow screens (`360px` floor) & OTP.** Long unbroken strings (API keys, model IDs, URLs) sit in `min-width: 0` containers; wide tables either become stacked card rows (§4.3) or sit in horizontal-scroll wrappers without overflowing `360px`. One-time-code inputs use a single `autoComplete="one-time-code"` `<input>` (`type="text"`, `inputMode="numeric"`, `pattern="[0-9]*"`, `maxLength={6}`) overlaid on visual slots so tapping any slot triggers OS autofill and avoids Android virtual-keyboard backspace bugs.

---

### 3.6 Maker logos

模型厂商的标志用厂商自己的原色版本（Google 四色、Anthropic 陶土色等），放在 `--lazu-surface` 底的 `1px` 中性发丝框里（`ProviderLogo` / 公开页 `lazu-logo`）；没有原色版本的厂商用单色版本，字色取 `--lazu-evidence-strong`。标志只表示「这是谁家的模型」，不表达状态，不拿来做按钮或筛选的选中色；同一行只放一个标志。

## 5. Logo system · K2 (2026-12-03 锁定)

- **Mark (`K2` 7-block matrix):** 64×64 grid with sharp 90° corners (`rx=0`), `13×13` squares, `4px` gutters, origin `(8.5, 8.5)`: 5 primary blocks forming the structural `L` at `(8.5,8.5), (8.5,25.5), (8.5,42.5), (25.5,42.5), (42.5,42.5)`, 1 inner-corner echo block at `(25.5,25.5)`, and 1 top-right signal block at `(42.5,8.5)`. Never stretch, round corners, rotate, recolor with chromatic hues, alter or remove blocks, or add shadows/gradients.
- **Wordmark:** Title-case `Lazu` instantiated from `Bricolage Grotesque` Variable (`opsz=42, wdth=100, wght=600`, OFL 1.1) with optical pair kerning `L–a: -32`, `a–z: -18`, `z–u: -14`, sourced solely from frozen path-outlined SVGs in `brand/assets/logo/current/lazu-wordmark-*.svg`. Minimum cap height `16px` (use the icon alone below that).
- **Lockups:** Main site, console, models, blog, auth, and emails use `[K2] Lazu`; Docs uses `[K2] Lazu / Docs` (`lazu-docs-{graphite,paper}.svg`) with a muted diagonal hairline slash and a `Geist 500` space label.
- **Theme pairing:**
  - **On light (`graphite`):** Primary `L` `#111111`, signal `#3D3D3D`, echo `#B2B2B2`, wordmark `#111111`.
  - **On dark (`paper`):** Primary `L` `#EDEDED` (`#FFFFFF` over photography), signal `#C2C2C7`, echo `#505056` (`#58585E` over photography), wordmark `#EDEDED`.
  - Monochrome `lazu-icon-flat-*` uses single-ink opacity tiers (`1.0 / 0.72 / 0.28`) for print, embossing, and stamping only.
- **Favicons & app icons:**
  - **Browser favicons (`favicon.svg`, `favicon-graphite.svg`, `favicon-paper.svg`):** Frameless transparent K2 matrix with `@media (prefers-color-scheme: dark)` light/dark swap.
  - **App icons & avatars (`lazu-app-icon-{graphite,paper}.svg`, `lazu-{graphite,paper}-{16..1024}.png`, `apple-touch-icon.png`):** Paired inverse opaque tiles — dark `#0A0A0B` tile with light K2 matrix, and light `#FFFFFF` tile (`#E5E5E5` hairline) with dark K2 matrix — centered in a 64% safe zone so circular and squircle crops never clip corners.
- **Share images:** `1200×630` OG (`lazu-og-1200x630.png`) and `1280×640` GitHub social (`lazu-github-social-1280x640.png`) using the Mist Bay viaduct photograph, K2 lockup, and a 3-column index (`Coding Agents`, `Video & Image`, `Native APIs`).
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

- `brand/` holds only the active specification, canonical tokens, and reproducible asset scripts.
- When a decision changes, rewrite the affected text in place; do not keep superseded wording, option codes from rejected rounds, or "replaces the old…" notes (Git keeps history).
- Local review captures go in `.local-results/` and are deleted once the task finishes.
- Design canvases and multi-option page comparisons are built as independent 1:1 desktop artboards at `1440×900`, with a `1280×800` check, never shrunk into miniature multi-up grids inside one board. Each page is drawn with realistic data volumes and its empty state, so spaciousness is judged under real conditions.
- Before removing or renaming any file in `brand/`, update references across `AGENTS.md`, `CONTRIBUTING.md`, code comments, and verify with `make test-docs`.
