# Lazu Brand — Canonical Reference

> 仓库内品牌母版。所有锁定决议先在这里登记，再同步到产品代码。未锁定项不得被实现稿反向定义。历史已废止方案由 Git 保留，正文只保留当前有效规范。

## Locked visual direction · G2（2026-11-29）

- **Locked:** 2026-11-29
- **Definition:** `宽广通透 × 建筑蓝图 × 黑曜石光学中枢`（纯白通透底 + 轻发丝线建筑方角 + 高反差黑曜石代码/证据核心 + 1:1 纯黑深色模式）

核心规则（官网与控制台同源，按任务语境微调密度与圆角）：

1. **纯白通透地面（浅色）**：主画布为纯白 `#FFFFFF`；控制台左侧栏为极浅 `#FAFAFA`（右侧一根 `1px #E5E7EB` 发丝线）；白底白卡依靠 `1px #E5E7EB` 轻描边、大幅留白与微弱阴影建立秩序，实色表面不加 `backdrop-filter`。
2. **1:1 同构纯黑深色模式**：深色主画布为纯黑 `#000000`，侧栏 `#050608`，卡片 `#08090C`，弹层 `#111318`，描边 `rgba(255, 255, 255, 0.10)`（焦点/强描边 `0.22–0.28`），正文 `#FFFFFF` / 次要 `#A1A1AA`，主按钮反白（`#FFFFFF` 底 `#000000` 字）。
3. **两档建筑圆角**：
   - **公开官网 / 模型 / 文档 / 博客 / 登录**：`2px–6px` 建筑方角（焦点大卡、双视图 Tab、代码容器 `0px–2px`；常规按钮/输入框 `4px–6px`），支持轻量 `1px #E4E4E7` 蓝图细网格与 `+` 十字准星锚点。
   - **控制台（Console）**：`6px` 控件与输入框、`8px` 卡片与数据表格、`10px` 弹窗与浮层。
4. **双层边框纪律**：全站 90% 容器使用 `1px solid #E5E7EB` 轻发丝线；仅当前选中的主卡片、核心输入焦距或活动焦点使用 `1px solid #111111`（深色 `rgba(255,255,255,0.28)`）强边框，严禁整页黑框堆砌。
5. **高反差黑曜石中枢（公开页）**：在纯白建筑蓝图画布上，将代码示例、实时交互工作台、多模态渲染舞台与登录右侧品牌证据面收敛进 `#090A0D` / `#000000` 纯黑曜石容器，形成「纯白通透 × 纯黑深邃」的视觉锚点。
6. **主按钮 = 墨，证据色 = 清亮青绿（Emerald-Teal）**：`--lazu-action` 保持纯黑墨底（深色反白），任何范围里的 `.lazu-button--primary` 都是墨；链接、焦点、选中控件与图表主序列使用清亮青绿 `#0D9488` / `#00B686`（深色 `#2DD4BF` / `#14B8A6`），不做大面积按钮填充。预算/额度金额条用墨。
7. **全站无衬线展示标题**：公开页与控制台的所有 H1/H2、文档标题、KPI 数字与金额均统一使用 `Geist` + 系统无衬线中文（`700/800`，紧凑字距 `-0.03em` 至 `-0.035em`）；`IBM Plex Mono` 专用于数字、价格、代码、模型 ID 与状态标牌。`Instrument Serif` 仅保留给 **Seal 字标 `Lazu`** 及整页状态标记（`paper-states.md`），且不小于 20px。
8. **控制台大尺度留白与全局顶栏**：控制台主内容区居中约束在 `max-width: 1120px`（宽屏左右留白 `48px–64px`）；顶栏为 `52px` 超轻全局生态导航（项目切换器 + `⌘K` + 跨面直达入口 + 余额/账户）；左侧栏固定 `212px` `#FAFAFA`。表头 11.5px、字距 `.04em`、字重 500、`text-muted`。
9. **全站红线（零例外）**：
   - **零彩色侧边强调条**：任何卡片、行、面板、提示或引用均不得在单侧加彩色竖条（`border-left: 3px`、`inset` 色条等，详见 [color-system.md](foundations/color-system.md) 规则 3，`brand:check` 自动拦截）。
   - **零侧边抽屉**：任何详情或编辑均为居中弹窗，手机为底部全屏 Sheet；只读单行用量记录行内展开（详见 [console-system.md](foundations/console-system.md) 规则 3）。
   - **选中态三样**：只用底色 + 字重 + 前景色，禁止竖线、箭头、括号与扫光。
   - **静默滚动**：全局不显示滚动条（唯一实现在 `tokens/ui.css` 末尾的 `*` 规则，组件不得局部覆盖）。
   - **提醒条**：白底 + 1px 墨边（深色 14% 白线），语义只由图标与标题字色承载。
   - **首期不变范围**：`API Keys`（`/console/token`）、`钱包`（`/console/wallet`）、`模型健康`（`/console/health`）在 G2 第一阶段保持既有锁定布局与交互结构不变，仅随全局 token 同步底色与圆角。

落地路径：`tokens/colors.css`、`tokens/ui.css`、`tokens/public-web.css` → `bun run brand:sync` → 控制台与官网代码改造；契约检查 `apps/web/scripts/check-brand-contract.mjs`。

## Shared foundations

- **色彩与红线**：[color-system.md](foundations/color-system.md)（G2 纯白/纯黑双主题、双层边框、清亮青绿、零强调条）
- **控制台系统**：[console-system.md](foundations/console-system.md)（G2 壳层、总览、用量三视图、弹窗、设置行、钱包、模型健康、客户账户）
- **公开官网与文档**：[public-web-system.md](foundations/public-web-system.md)（G2 建筑蓝图、黑曜石中枢、模型双视图、50/50 登录分屏、Docs B 工作台、博客与运营）
- **共享组件契约**：[component-contracts.md](foundations/component-contracts.md)（按钮、表单、徽标、表格、Tab、弹窗与 120–180ms 无回弹动效）
- **反馈系统**：[feedback-system.md](foundations/feedback-system.md)（纸上批注 + 墨条 Toast + 执行与撤销）
- **系统状态面**：[paper-states.md](foundations/paper-states.md)（`StatusPage` 整页状态标记、虚线位空态、断线行内错误、发丝线小圈加载）
- **标志系统**：[logo-system.md](foundations/logo-system.md)（`Seal` 印章 + `Instrument Serif` 字标 `Lazu`，资产由 `assets/logo/generate-assets.mjs` 统一生成）

## Surface decisions index

| Surface | Status | Rules |
| --- | --- | --- |
| Console shell, overview, usage & logs (API 调用 / Agent 会话 / 生成任务), dialogs, wallet, model status cards C′, settings, customer ledger | Locked (G2) | [console-system.md](foundations/console-system.md) |
| Public web, Models dual-view, Auth 50/50 split, Docs B workbench, Blog & SEO surfaces | Locked (G2) | [public-web-system.md](foundations/public-web-system.md) |
| API Keys & connect dialog (B + E, multi-address) | Locked (Phase-1 unchanged) | [api-keys.md](foundations/api-keys.md) |
| Model operations ledger (R1–R5, R6/R6b, E1, ratio pricing) | Locked | [model-ops-ledger.md](foundations/model-ops-ledger.md) |
| Team projects & reasoning-effort cap (A2 填线) | Locked | [team-projects.md](foundations/team-projects.md) |
| E-mails (C 分层、付款邮件墨头一封版、用量周报与月报) | Locked | [emails.md](foundations/emails.md) |

### Key product constraints summary

- **Dashboard incident treatment:** 正常状态不显示独立「服务状态」区块；仅在续航不足或错误率达降级阈值时在主内容显示紧凑 `NeedsLine` inline notice，持续记录进入全局 Status Center。
- **Team projects:** 只有一种 Key（属于项目和一名成员）；移出/离开立即停用（10 分钟撤销窗口不变）；邀请链接 3 天有效；每人每项目最多 200 把未删除 Key；思考深度上限 `minimal < low < medium < high < xhigh < max` 三层只收窄不拒绝，成员详情为 520px 居中弹窗。
- **Usage & logs:** 三同级视图拆分（`API 调用` / `Agent 会话` / `生成任务`）；`API 调用` 线路标签挂模型名后，行内展开 M3 黑曜石用量记录 + F2 账本 + S1 官方价对比（计费时快照，省 < 1% 不显示，不提供「查看原始数据」）。
- **E-mails:** 按新闻归入墨头 / 纸面 / 运维三层，640px 外框、卡片外页脚、一个主按钮 + 一个文字链接；付款成功只发一封英文邮件（不发 Invoice PDF，指向 Stripe hosted Invoice 页）；后台不再编辑邮件模板。
- **Public web & Docs:** Docs 采用 `B · 工作台`（接口页分栏 + 深墨代码块 + `Copy page ▾` + 实时 Send request）+ G2 首页建筑大卡；公开页头 模型 · 文档 · 博客 · 常见问题，页脚含 DUBRIO LLC 法律行；运营台四标签（上新 · 公告 · 博客 · 配图）。
