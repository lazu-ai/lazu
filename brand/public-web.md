# Public web system — P1 · Pure Neutral & Elevated Charcoal

**Status: LOCKED (P1 纯净中性白盒 × 深炭暗房 · 官网首页纯黑电影暗房 · 2026-12-01)**
**Canonical tokens:** `tokens/colors.css`, `tokens/data-viz.css`, `tokens/public-web.css`

## Intent

Lazu 的公开网页是 P1 纯净中性白盒 × 深炭暗房（Pure Neutral & Elevated Charcoal）产品系统面向访客的建筑表达层。其中**官网首页 (`/`) 独立保留 `#000000` 纯黑电影暗房**，让海岸建筑摄影与环境循环视频无缝融入屏幕黑边；其余公开页（模型目录、单模型详情、文档站、博客、登录分屏）与控制台共享 `R = G = B` 绝对中性浅色（纯白 `#FFFFFF` 画布与内容卡、极浅 `#F7F7F7` 辅面与侧栏、极轻 `#EEEEEE` 发丝线、`#111111 / #141414` 主墨）与护眼深炭暗房（`#111112` 主画布、`#0A0A0B` 侧栏、`#171718` 卡片、`#EDEDED` 柔白正文）、零品牌色相克制表达（仅状态用彩 Alert A/D + G3 无框纯文、纯中性单色图表）与 `Geist` / `Geist Mono` 字体栈，同时坚持去框减噪（无框顶栏辅控件、表格去药丸化），允许更锋利的建筑方角（`2px–6px`）与 `#0B0B0C` 交互代码/多模态证据模块。

公开网页的识别点是 **纯净中性建筑秩序 × 纯黑电影首页 / 深炭工程台 × 真实透明的模型与账单证据**。大标题全语种采用沉稳无衬线（`Geist 600` + 原生 CJK 黑体），`Geist Mono` 用于眉题、编号、价格、模型 ID 与代码，`Instrument Serif` 仅保留在 Seal 字标 `Lazu` 与整页状态标记上。

## 1. Visual foundations

| #   | Area             | Locked direction           | Implementation rule                                                                                                                                                                                                                                                                                                                                                          |
| --- | ---------------- | -------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 01  | Display headings | **Geist 600 × 原生无衬线** | 英文及欧洲拉丁语（`en` / `de` / `es` / `fr`）Hero 主声明、章节标题与文档 H1 锁定 **`Geist`（字重 `600`，字距 `-0.04em`，严禁 `800/900`）**；东亚语种由 `Geist` 优先渲染拉丁词与数字，汉字/假名回退至各系统原生黑体（`ko` 若后续启用按需引入 `Pretendard`）。`Geist Mono` 专用于眉题、编号、价格、模型 ID 与代码；`Instrument Serif` 仅保留于 Seal 字标与整页状态标记。全局字体加载与 `::selection` 规范见 [BRAND.md](BRAND.md)。 |
| 02  | Reading          | **舒展阅读**               | 正文 16–17px / 1.7（日文 `1.74`），单栏阅读宽度约 720px；长文与文档正文不铺满 1280px 容器。                                                                                                                                                                                                                                                                                  |
| 03  | Type scale       | **宽屏表达阶**             | Display `44–58px`（拉丁 `600` `-0.04em` / CJK `600–700` `-0.025em`，行高 `1.04`；小屏下限 42px），H2 `30–44px`（`600–700`，字距 `-0.03em`），H3 `20–22px`（`600`）；响应式使用 `clamp()`。                                                                                                                                                                                   |
| 04  | Spacing          | **4/8 自适应阶**           | 组件内部坚持 4/8 倍数；页面级间距允许 24/48/72/96/120 形成节拍。                                                                                                                                                                                                                                                                                                             |
| 05  | Grid             | **1280 十二列**            | 内容最大宽度 1280px，12 列、24px gutter；蓝图区可叠加极淡 `1px #E7E5E0` 网格线与 `+` 十字准星；长文和表单使用子网格收窄。                                                                                                                                                                                                                                                    |
| 06  | Section rhythm   | **章节留白**               | 主章节间距 72–120px；相关子区块使用 48–80px，依靠大留白与发丝线建立呼吸感，不用连续卡片墙堆砌页面。                                                                                                                                                                                                                                                                          |
| 07  | Radius           | **建筑方角**               | 常规控件与按钮 `4px–6px`，焦点大卡、蓝图分区、双视图切换器与代码容器 `0px–2px`，弹窗浮层 `8px–10px`；pill 仅用于极短状态标签与悬浮公告。                                                                                                                                                                                                                                     |
| 08  | Surface          | **纯净中性白 × 深炭暗房**  | 浅色主画布与内容卡纯白 `#FFFFFF`、侧栏与辅面 `#F7F7F7`、轻控件 `#F4F4F4`（绝对 `R=G=B` 零黄零蓝）；深色模式中首页独立保持 `#000000` 纯黑电影暗房，其余公开页与文档采用护眼深炭（`#111112` 主底、`#0A0A0B` 侧栏、`#171718` 卡片、`#EDEDED` 正文）；90% 容器用 `1px #EEEEEE`（深色 `8%` 白）极轻发丝线，代码工作台与多模态证据落在 `#0B0B0C` 容器内。                                                                                                      |

### 6-language typography matrix (LOCKED 2026-11-29)

规则落于 `brand/tokens/ui.css`（`:lang()` 选择器）与 `brand/tokens/public-web.css`，零新增 CSS 文件：

| Locale             | Font stack (`--lazu-font-sans`)                                                                               | Display weight / tracking | Extra font bytes   | Notes                             |
| ------------------ | ------------------------------------------------------------------------------------------------------------- | ------------------------- | ------------------ | --------------------------------- |
| `en`               | `'Geist', -apple-system, sans-serif`                                                                          | `600` / `-0.04em`         | `0 KB`（已内置）   | 严禁使用 `800/900` 超粗体         |
| `zh`               | `'Geist', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Noto Sans SC', sans-serif`                   | `600–700` / `-0.025em`    | `0 KB`（系统原生） | 拉丁词与数字自动走 `Geist`        |
| `zh-TW`            | `'Geist', 'PingFang TC', 'Microsoft JhengHei', 'Noto Sans TC', sans-serif`                                    | `600–700` / `-0.02em`     | `0 KB`（系统原生） | 严格区分台港繁黑字形              |
| `ja`               | `'Geist', 'Hiragino Sans', 'Hiragino Kaku Gothic ProN', 'Yu Gothic UI', 'Meiryo', 'Noto Sans JP', sans-serif` | `600` / `-0.02em`         | `0 KB`（系统原生） | 正文行高 `1.74`                   |
| `ko`               | `'Geist', 'Pretendard', 'Apple SD Gothic Neo', 'Malgun Gothic', 'Noto Sans KR', sans-serif`                   | `600` / `-0.025em`        | 仅 `/ko/` 动态子集 | 配 `word-break: keep-all`         |
| `de` / `es` / `fr` | `'Geist', -apple-system, sans-serif`（`latin-ext`）                                                           | `600` / `-0.04em`         | `0 KB`（已内置）   | 复用内置 `geist-latin-ext` 变音符 |

## 2. Shared public chrome

| #   | Area              | Locked direction  | Implementation rule                                                                                                                   |
| --- | ----------------- | ----------------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| 09  | Announcement      | **悬浮胶囊**      | 用于发布、活动和非阻断更新；居中悬浮、可关闭，不挤压 Header。维护和故障仍使用正式通知。                                               |
| 10  | Header            | **G2 轻量化顶栏** | 单层 56–64px 顶栏：Seal 字标、主要导航、低频全局控件、登录和唯一墨色主 CTA。                                                          |
| 11  | Active navigation | **Neutral Fill**  | 当前项使用中性填充与较重文字；零彩色侧边强调条。                                                                                      |
| 12  | Global controls   | **独立图标**      | 语言、主题和账户保持独立、带 tooltip 的图标按钮；不可只依赖图形含义。                                                                 |
| 13  | Mobile navigation | **底部 Sheet**    | 小屏保留 Logo 与主要 CTA，完整导航从底部 Sheet 展开；支持拖拽关闭、ESC 和焦点锁定。                                                   |
| 14  | Page heading      | **任务页头**      | Breadcrumb、标题、摘要和相关动作构成稳定二级页头；避免纯装饰封面。                                                                    |
| 15  | Footer            | **结构化五栏**    | 产品、接入指南、开发者、网关对比、关于与法律五组（2026-12-01）；底部只留版权、许可与上游署名行。语言和主题只在 Header（2026-09-30）。 |

## 3. Marketing and proof modules

| #   | Area              | Locked direction            | Implementation rule                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| --- | ----------------- | --------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 16  | Homepage Hero     | **建筑摄影 + 4 级暖灰排印** | 满幅清水混凝土/建筑光影摄影首屏（高度 `100svh` 基准）：压在深色画面上的文字严禁全白，严格使用 4 级暖灰阶梯（主标题与主 CTA `#F8F8F6` → 底部 4 栏标题 `#E7E5E0` → 次按钮 `#D6D3CB` → 导语 `#C9C6BE` → 眉标 `#A8A29E` → 底部 4 栏小字 `#9C978F`）；下方接实时模型状态带（G3 无框 `● 99.9%` / `◆ 99.2%`）与 Agent 账本演示区（含 G1 正常/预警徽章、D2 墨黑硬停警报与纯灰联动图表）及 `#111110`/`#0B0B0A` 暖黑曜石交互协议工作台。不放装饰性伪终端，状态带的近 7 天数字目前是定稿写死的数字（后端尚无按入口的 7 天聚合），有真实数据后改为实时。 |
| 17  | Providers         | **线下三个数字**            | 模型数、供应商数、当前可用率来自 `/api/pricing` 与状态接口，取不到就整条隐藏；不堆 Logo、不写死数字。                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| 18  | Core capabilities | **能力工作台**              | Route/Observe/Control 以证据、操作和结果组成局部工作台，避免同构营销卡片墙。                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| 19  | Proof modules     | **账本条目**                | 「四个头疼」是一份编号账本：衬线编号、标题与说明在左，真实控制台面（模型价目、额度、Key、月账）在右，全部用发丝线分区，不用卡片。                                                                                                                                                                                                                                                                                                                                                                                                            |
| 20  | How it works      | **三行编号**                | 注册并充值 → 配置 → 建 Key，三列并排、衬线编号、一条墨线起头；不做卡片墙。                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| 21  | Use cases         | **任务清单**                | 按任务和目标组织场景，不按模糊人物画像组织；每项指向具体能力或指南。                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| 22  | Architecture      | **Kumo Flow**               | 客户端、Lazu、供应商和观测层使用清晰节点流；连线表达方向，不做装饰拓扑。                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| 23  | Quickstart        | **代码 + 回执**             | 示例旁必须显示响应、模型、路由、延迟或成本回执，让接入结果可验证。                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| 24  | Pricing           | **价格卡片**                | 用少量清楚方案卡解释开源、云与企业路径；复杂能力差异另用比较表。                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| 25  | Final CTA         | **Kumo 行动带**             | 页面末尾使用短标题、一个墨/纸主动作和一个中性次动作，不重复整页销售叙事。                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |

## 4. Actions, forms and discovery

| #   | Area           | Locked direction        | Implementation rule                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| --- | -------------- | ----------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 26  | Buttons        | **中性墨/纸 primary**   | 主按钮为纯中性墨底白字（`#141414` / `#FFFFFF`；深色 `#EDEDED` / `#111112`），带 `#EEEEEE`/`#DFDFDF` 极轻边 secondary、无框 ghost、语义 danger；同一区域仅一个 primary。                                                                                                                                                                                                                                                                                                                                                                                                                   |
| 27  | Links          | **墨色下划线链接**      | 零色相链接：文字使用主墨 `#111111` 配 `1px #C8C8C8` 下划线（悬停加深至 `#111111`；深色 `#EDEDED` 配 `rgb(255 255 255 / 30%)`），外链标记 `↗`。禁用青绿或蓝色链接。                                                                                                                                                                                                                                                                                                                                                                                                                        |
| 28  | Badge and tag  | **Alert A/D · G3 无框** | 表格内元数据（厂商名、协议路径）去药丸化，改用次级等宽字直接排印；中性标签使用 `#F4F4F4` 底 + `#111111` 字（深色 `#1F1F21` / `#EDEDED`，零蓝色）；常规告警用 Alert A（纸面发丝线 + 收敛深砖红/琥珀/绿小点），全账号停服用 Alert D（纯底 + 柔红细边），表内状态用 G3 无框纯文。                                                                                                                                                                                                                                                                                                         |
| 29  | Forms          | **字段 + 说明**         | 标签在上，帮助和影响说明与字段相邻；验证信息说明原因并给出恢复动作。                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| 30  | Search         | **命令面板**            | `⌘K` 同时支持站点跳转、模型/文档搜索与高频动作；基本导航不能因此被隐藏。                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| 31  | Authentication | **35/65 蓝图栏 + 照片** | 登录与注册仍是同一扇门：桌面端左侧 35%（不窄于 `420px`）为白瓷蓝图表单栏（`#FAFAF8` 底、`48px` `#E7E5E0` 细网格、左上十字准星，Seal 字标与主题/语言控件在顶，`380px` 表单列居中：暖灰 mono 眉题 `#6B665F`、标题、SSO、凭据分段切换、表单与 `#20201D` 墨主按钮、条款脚注），右侧 65% 为一张建筑/城市摄影（4 级暖灰叠字），左上角 mono 招牌两行、底部一行 mono 脚注，照片只作装饰（`aria-hidden`）。控件 `44px`、主按钮 `46px`、圆角 `4px`。两种凭据（邮箱验证码、密码）由分段控件切换，仅剩一种时分段整体消失；SSO 仅在后端实际配置了供应商时出现。小屏（`< 900px`）收拢为单栏，照片隐藏。 |

## 5. Content and data components

| #   | Area           | Locked direction     | Implementation rule                                                                                                                                     |
| --- | -------------- | -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 32  | Tabs           | **Action Underline** | 页面同级视图使用墨色下划线；互斥显示模式仍可使用 neutral segmented。                                                                                    |
| 33  | FAQ            | **分组问答**         | 按真实主题分组；每个问题带锚点，答案常开。折叠会把答案藏在一次点击后面——读者要找的就是答案，而爬虫不会点。（2026-09-20 修订：原「单项展开」条款退役。） |
| 34  | Resource cards | **身份条目**         | 每个资源突出类型、标题、摘要和唯一动作；优先条目/列表结构，不默认做悬浮卡片。                                                                           |
| 35  | Public tables  | **Subtle Header**    | 表头使用 subtle surface 与 muted text；48px 行高，支持排序、窄屏横向滚动和文本摘要。                                                                    |
| 40  | Pagination     | **数字分页**         | 明确当前页、总页数和前后动作；数据列表保留 URL 状态，避免刷新后丢失位置。                                                                               |

## 6. Feedback and recovery

| #   | Area                | Locked direction              | Implementation rule                                                                                                                             |
| --- | ------------------- | ----------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| 36  | Callout and banner  | **时间线通知**                | 更新、维护和弃用附时间、影响范围与下一步；按时间顺序呈现时不混用普通营销 Banner。                                                               |
| 37  | Overlays            | **居中 Dialog（零侧边抽屉）** | 所有详情、配置、长任务与确认均采用居中 Dialog（手机 `< 768px` 转为底部全屏 Sheet），严禁从左右边缘滑出侧边抽屉或 Side Sheet（与全站红线一致）。 |
| 38  | Toast               | **状态中心**                  | 短 Toast 只作即时回执；后台任务和持续通知汇入可再次打开的状态中心。                                                                             |
| 39  | Empty/loading/error | **恢复任务态**                | 说明事实、影响和恢复动作；局部失败不伪装成全页错误，真实进度必须显示真实数值。                                                                  |

## Composition rules

1. 全语种展示标题统一无衬线重字重；Mono 专用于眉题、编号、价格、模型 ID 与代码；`Instrument Serif` 仅保留在 Seal 字标与整页状态标记上。
2. 纯白画布（`#FFFFFF`）与极轻发丝线（`#EEEEEE`）不等于没有边界；卡片、表格、表单、焦点和浮层仍必须提供足够对比，焦点容器升级至 `1px #DFDFDF` / `#141414` 强边框；同时坚持去框减噪（顶栏辅控件无框化、表格元数据去药丸化）。
3. 公开网页与控制台共用 P1 纯净中性白盒 × 深炭暗房语义 token 与红线规则（零品牌色相、零强调条、零侧边抽屉、Alert A/D + G3 状态、纯中性单色图表），官网首页独立保留 `#000000` 纯黑电影暗房，其余公开页深色采用 `#111112` 深炭暗房并允许 `#0B0B0C` 代码证据模块。
4. 实时路由、成本、延迟和可靠性数字只有在有口径或真实数据源时才可使用；示意稿必须标记 demo。
5. 每个模块只保留一个主要动作。命令面板、居中 Dialog 和状态中心是增强入口，不取代基础导航与页面内反馈。

## Responsive baseline

- `>= 1280px`：完整 12 列；Hero、登录页与接口工作台可分屏。
- `768–1279px`：保持 8 或 12 列逻辑，容器边距缩小；指标带允许 2×2。
- `< 768px`：单列内容；Header 导航与 Dialog 统一转为底部 Sheet；表格横向滚动。
- `< 480px`：Display 最低 42px；CTA 可纵向排列；悬浮公告不得覆盖主要导航和浏览器安全区。

## Accessibility baseline

- 正文和控件不低于 WCAG AA 对比；浅色与纯黑深色主题分别校验。
- 所有独立图标控件有可读名称和 tooltip；Command Palette、Dialog、Tabs 与 Pagination 支持键盘。
- `prefers-reduced-motion` 下移除非必要移动，保留状态变化和即时反馈。
- 状态、价格与图表不得只靠颜色；代码示例提供复制成功反馈和可读文本。

## Locked Docs B workbench

Implementation: `apps/docs` (`public/styles.css`, `public/agent-actions.js`,
`components/endpoint-rail.tsx`, `components/docs-home.tsx`).

- **Chrome.** 56px top bar across the full width: Primary lockup + `DOCS`
  mono tag, Guides / API reference / Changelog, a 380px search
  ("Search docs or paste an error code"), language, theme and the ink
  Console button. A flat 244px sidebar with a hairline right edge; mono
  uppercase group labels; selection is fill + weight + foreground only.
- **Frame.** Sidebar 244 · 64 · article 720 · 64 · outline 244,
  1336px in all, centred on the screen; wider screens get equal space on
  both sides, so the article's centre is the screen's centre. The top bar
  sits on the same columns: lockup over the sidebar, section links from the
  article's left edge, search ending at its right edge, language, theme and
  Console over the outline. Without the outline (≤1280px) the article keeps
  its left edge; the endpoint workbench runs from the article to the screen
  edge; the docs home starts its column under the lockup.
- **Two page shapes.** Only pages that can send a request (the endpoint
  reference) are split: article on `#FFFFFF` light / `#111112` dark at left,
  a full-height dark charcoal workbench column (`--lazu-code-bg`, 440–720px) at
  right. Everything else (guides, lookups, changelog) is a single 720px
  column with inline code and a right outline. On narrow screens the
  workbench follows the article without overflowing the viewport.
- **Type (G2 · 2026-11-29).** H1 uses Geist / system CJK sans at 44–56px
  weight 700 (`letter-spacing: -0.03em`) across all locales; section headings
  are Geist 22/600; body Geist 15/1.7 at weight 400; mono for eyebrows,
  fields, types and code.
- **Docs Home (G2 · 2026-11-29).** Pure-white architectural index with `01–04`
  sharp-cornered (`2px`) quickstart cards (Quickstart / API Reference /
  Multimodal / Billing & Observability), unified with the Docs B endpoint
  workbench.
- **Code.** Obsidian dark ink in both themes; Shiki paints with the
  `--lazu-code-*` tokens (`lazu-ink` theme). Every block has a dark header
  row (language, tabs or title) with the copy control; long lines fade out
  at the right edge instead of drawing a scrollbar.
- **Workbench.** Top to bottom: send panel (key · model · Send request),
  request in cURL / Python / TypeScript with line numbers, response, usage
  record (request ID, model, lane, usage, elapsed time, key label, display
  total). The key lives only in the tab (`sessionStorage`); the model picker
  reads the public catalog and preselects the docs default model. Before a
  send the response and usage record are visibly labelled as examples;
  endpoints without a metered model never inherit a chat token charge. After
  a send both show the reader's own request from the body and `X-Lazu-*`
  headers, with a link to that request in the console.
- **Page actions.** One split button, `[ Copy page | ▾ ]`: the face copies
  the page as Markdown; the menu holds Copy (Markdown · Copy for agent) and
  Open in (ChatGPT · Claude · Gemini, which copies the prompt first because
  it has no prefill). "Copy for agent" is links + a prompt that states
  `base_url`, env-var auth and catalog model IDs and ends at "My task:". No
  "View as Markdown" item; the `.md` URL stays for agents and search.
- **Headings.** Every h2/h3 carries a focusable link control that copies the
  section URL; the ink toast confirms it.
- **Machine layer.** Each route ships a `.md` sibling with front matter
  (title, description, source, updated), served as `text/markdown`; pages
  link it with `rel="alternate" type="text/markdown"`, carry hreflang for
  every locale plus x-default, and answer on their slashless canonical URL
  without a redirect.
- **Method tags** on endpoint routes use pure neutral (`#F4F4F4` / `#111111`, dark `#1F1F21` / `#EDEDED`) for GET and solid neutral ink (`#141414` / `#FFFFFF`, dark `#EDEDED` / `#111112`) or G3 success green (`#15803D`) for POST — never teal or blue.

## Locked SEO surfaces and 运营 (2026-09-29)

### Public surfaces

| Surface       | Locked direction                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | Implementation                                                         |
| ------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| Public header | 模型 · 文档 · 对比 · 常见问题 (extensions add their own items); current section = neutral fill. One primary button 登录 / 注册 (no separate sign-in link). Worn by every public page, app-owned ones too (payment returns, invites, 403). Languages are `<a href>` links to this page in each locale (crawlable; the static copy repoints them at the page's hreflang alternates). The prerender and crawlers see the signed-out button; a signed-in visitor gets 控制台 after load. On the home page it lies transparent over the hero photograph, dark in either theme, without the theme toggle | `components/marketing/PublicHeader.tsx`, `public-site/chrome.ts`       |
| Public footer | Brand block + five columns (产品 / 接入指南 / 开发者 / 网关对比 / 关于与法律; 热门模型 joins when the build names models), real links only. Legal line `© 2026 Lazu · Operated by DUBRIO LLC` · `AGPL-3.0 Open Source` · upstream notice. No language or theme control (header only, 2026-09-30). Black on the home page                                                                                                                                                                                                                                                                           | `components/marketing/PublicFooter.tsx`, docs `public/site-footer.js`  |
| /about        | Operator facts ledger (DUBRIO LLC, Delaware, contact, invoices, governing law) + machine-readable addresses                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | `pages/About`                                                          |
| /models       | **P1 双视图模型广场**：纯白 `#FFFFFF`（深色 `#111112`）宽幅画布 + 极轻 `#EEEEEE` 发丝线，表格元数据去药丸化，支持「比价雷达表 ⇄ 视效画廊」切换。列表态用 G3 无框状态直观对照模型名、上下文、实时输入/输出价、相对官方节省比例与健康率；多模态画廊态展示真实生成预览与定价；默认优先展示健康率 ≥ 99% 的稳定路由。服务端渲染确保价格进入 HTML；每项链接至模型详情页                                                                                                                                                                                                                                                       | `internal/publicsite/templates/models.gohtml`                          |
| Model page    | **A · single column**（纯净白盒/深炭画布 + `#0B0B0C` 黑曜石代码示例/多模态演示区）：lede sentence with prices, facts, price table with official row and 7-day bars, capabilities, sample, questions, same family, CTA.                                                                                                                                                                                                                                                                                                                                                               | `templates/model.gohtml`                                               |
| Blog          | **P1 建筑蓝图时间线**：纯白/深炭画布配极轻蓝图索引编号、等宽日期/分类标签与 2px 建筑方角封面；详情页 720px 单栏阅读、结论前置、`::model` / `::prices` 实时拉取目录数据                                                                                                                                                                                                                                                                                                                                                                                                                                | `templates/blog.gohtml`, `post.gohtml`                                 |
| Covers        | Five layouts, picked per post in the editor and exported as the 1200×630 share PNG: 改一行 (base_url diff, default for tool guides), 价目单 (stable-lane prices read from the catalog, default for launches), 模型 ID (ids sized to fit whole, default for comparisons), 刊头 and 大印章 (any post). A layout missing its data (no models / no prices) falls back to 刊头. Prices are never rounded. Until a PNG exists the public page draws the paper / ink card                                                                                                                                 | `pages/Console/Ops/BlogCover.tsx`, `templates/cover.gohtml` (fallback) |
| Docs          | Served at `lazu.ai/docs`; top bar gains Models; `docs.lazu.ai/*` answers 301                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | `apps/docs`                                                            |

The operator's legal name appears only in the footer line, `/about`, the legal
documents and the Organization schema (`legalName`) — never in titles or H1.

### 运营 (console)

平台管理 「公告」 is renamed 「运营」 with four tabs:

- **上新** — one record per model launch, opened automatically when a model in
  the public catalog is new; rows for model page, poster, notice, blog, share
  copy and search-engine ping, each read from the table that owns it.
- **公告** — the existing notice workbench.
- **博客** — one table of posts from three sources (editor, model draft,
  Markdown import); published only from the editor.
- **配图** — the poster studio plus the 1200×630 blog cover and X 16:9 formats.

Blog editor: 50/50 Markdown | live preview rendered by the public templates,
right pane tabs 预览 · 设置 · 搜索结果, publish confirmation that blocks on
`[placeholders]`, broken links or missing models.
