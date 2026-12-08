# Lazu Glossary & Localization Rules

> 全站四语（`zh-CN` / `zh-TW` / `en` / `ja`）的唯一术语与翻译母版。控制台界面、公开官网、文档站（`apps/docs/`）、邮件模板及扩展页面共用本表；其他文档只引用本文件，不重复拷贝词表。

---

## 1. Core vocabulary（核心术语）

### 1.1 Customer-facing（对外可见，严格隔离内部供给）

| Concept | 简体中文 (`zh-CN`) | 繁体中文 (`zh-TW`) | English (`en`) | 日本語 (`ja`) | Scope & notes |
| --- | --- | --- | --- | --- | --- |
| Model creator | **厂商** | **廠商** | **Author** | **開発元** | 训练模型的 AI 公司（如 OpenAI、Anthropic、Google、DeepSeek）。对外不使用 `Vendor` 或 `Maker`。 |
| Model | **模型** | **模型** | **Model** | **モデル** | 对外目录与计费模型 ID；品牌名与模型 ID 四语均不翻译。 |
| Service tier | **线路** | **線路** | **Lane** | **レーン** | 对客户可见的唯一服务档位；售价挂在 `(Model, Lane)` 上。 |
| ├ Stable tier | **稳定** | **穩定** | **Stable** | **安定** | 高可用商业或直连线路。 |
| └ Agent tier | **Agent 专线** *(窄列 `Agent`)* | **Agent 專線** *(窄列 `Agent`)* | **Agent** | **Agent 専用** *(窄列 `Agent`)* | 高性价比编码 Agent 线路，不自动回切稳定线。 |
| Custom discounts | **专属折扣** | **專屬折扣** | **Custom pricing** | **専用割引** | 优先级顺序：`模型 › 厂商 › 全场`（`Model › Author › All`）。 |

### 1.2 Operator-only（仅平台管理员可见）

| Concept | 简体中文 (`zh-CN`) | 繁体中文 (`zh-TW`) | English (`en`) | 日本語 (`ja`) | Scope & notes |
| --- | --- | --- | --- | --- | --- |
| Supply / host entity | **上游** | **上游** | **Provider** | **プロバイダー** | 供货方或自建算力的归组名，渠道列表按它分组并合计花费。 |
| Concrete credential / pool | **渠道** | **渠道** | **Channel** | **チャネル** | 某个上游下的一把 Key、一个号池或一个自托管推理实例；一个渠道一把 Key，只进一条线路。 |
| Per-model routing | **路由** | **路由** | **Routes** | **ルート** | 某个 `(Model, Lane)` 下参与调度的渠道及其角色。 |

### 1.3 Channel kinds（货源 · 联动默认成本与线路提醒）

新建渠道时只给 `official`、`unofficial`、`account_pool`、`self_hosted` 四类；`cloud` 和 `aggregator` 保留给已有渠道。`unofficial` 在代码里的值是 `reverse`。

| Code slug | 简体中文 (`zh-CN`) | 繁体中文 (`zh-TW`) | English (`en`) | 日本語 (`ja`) | Default cost & lane policy |
| --- | --- | --- | --- | --- | --- |
| `official` | **官方直连** | **官方直連** | **Official** | **公式直接** | 默认按官价或固定单价；准入全线。 |
| `cloud` | **云平台** | **雲端平台** | **Cloud** | **クラウド** | 授权云托管（Azure / Bedrock / Vertex 等）；全站仅模型研发方独占「厂商」二字。 |
| `aggregator` | **商业聚合** | **商業聚合** | **Aggregator** | **アグリゲーター** | 默认按官价折扣；准入全线。 |
| `self_hosted` | **自建算力** | **自建算力** | **Self-hosted** | **セルフホスト** | 自托管 GPU / 开源模型推理；默认固定单价；准入全线。 |
| `account_pool` | **号池** | **帳號池** | **Account pool** | **アカウントプール** | 多账号轮转池；默认进 `Agent` 线路，放进稳定线路时提醒、不拦截。 |
| `unofficial` | **非官方** | **非官方** | **Unofficial** | **非公式** | 第三方非官方中转；默认按官价折扣；默认进 `Agent` 线路，放进稳定线路时提醒、不拦截。 |

### 1.4 Routing roles, cost modes & runtime status（路由角色、成本与运行态）

| Dimension | 简体中文 (`zh-CN`) | 繁体中文 (`zh-TW`) | English (`en`) | 日本語 (`ja`) | Rules |
| --- | --- | --- | --- | --- | --- |
| Active role | **主用** | **主用** | **Primary** | **メイン** | 正常承接流量；多个主用平级并行，按分流占比分配。 |
| Failover role | **备用** | **備用** | **Fallback** | **予備** | 平时 0 流量；所有主用不可用时按 `备用 1 → 备用 2` 顺序接管。 |
| Staging role | **观察中** | **觀察中** | **Observing** | **検証中** | 不接用户流量，后台自动探活与准入验收，达标后手动转主用或备用。 |
| Multi-primary split | **分流** · **占比** | **分流** · **佔比** | **Traffic split** · **Share** | **振り分け** · **割合** | 单主用时隐藏；多主用显示归一化百分比（如 `70%` / `30%`），支持一键均分。 |
| Cost: discount | **按官价折扣** | **依官價折扣** | **List discount** | **定価割引** | 官价 × 折扣系数。 |
| Cost: fixed | **固定单价** | **固定單價** | **Fixed rate** | **固定単価** | 合同价、官价 100% 或按条/按秒固定单价。 |
| Manual switch | **启用 / 已停用** | **啟用 / 已停用** | **Enabled / Disabled** | **有効 / 無効** | 停用后不接流量也不消耗探活预算。 |
| Runtime health | **正常 / 波动 / 故障** | **正常 / 波動 / 異常** | **Healthy / Degraded / Unhealthy** | **正常 / 不安定 / 障害** | 系统自动判定，与人工开关分离。 |
| Auto-bypass hint | **已自动绕过 · Xm 后重试** | **已自動略過 · Xm 後重試** | **Auto-bypassed · Retry in Xm** | **自動回避中 · X分後に再試行** | 故障暂避提示，到期自动复测恢复。 |

### 1.5 Platform admin navigation（平台管理导航）

| Route area | 简体中文 (`zh-CN`) | 繁体中文 (`zh-TW`) | English (`en`) | 日本語 (`ja`) |
| --- | --- | --- | --- | --- |
| Customer ledger & discounts | **客户** | **客戶** | **Customers** | **顧客** |
| Models, providers & channels | **模型与供应** | **模型與供應** | **Models & Supply** | **モデル・供給** |
| Announcements & growth ops | **增长与内容** | **成長與內容** | **Growth** | **グロース** |
| Platform configuration | **设置** | **設定** | **Settings** | **設定** |

---

## 2. Forbidden terms & mistranslation traps（禁用旧词与误译防线）

| Locale | Never use | Use instead | Why |
| --- | --- | --- | --- |
| `zh-CN` | `节点`、`通道`、`来源`（指接入实例） | **渠道**（实例）/ **上游**（归组） | 区分供货主体与具体接入实例，避免多义混用。 |
| `zh-CN` | `档位`、`选档`、`分组`（指服务档） | **线路** | 全站统一为线路（`稳定` / `Agent 专线`）。 |
| `zh-CN` | `供应商`（指代模型厂商） | **厂商** | 价格方案优先级必须写 `模型 › 厂商 › 全场`。 |
| `zh-CN` | `库存`、`仅探活`、`兜底`、`已熔断`、`自动禁用`、`权重`（界面文案） | **观察中** / **备用** / **故障（已自动绕过）** / **分流 · 占比** | 去除仓库词与后端黑话，统一自然产品语言。 |
| `zh-TW` | `默认`、`信息`、`账号`、`号池`、`云厂商`、`占比`、`增长`、`并发`、`绕过` | **預設** / **資訊** / **帳號** / **帳號池** / **雲端平台** / **佔比** / **成長** / **並行** / **略過** | 禁止大陆用词机械简转繁，按台湾工程社区习惯本地化。 |
| `en` | `Vendor` / `Maker`（对外界面）、`Self-pool`、`Inventory`、`Standby`（路由策略） | **Author** / **Account pool** / **Observing** / **Fallback** | 对齐国际 AI 网关通行术语，避免中式英语。 |
| `ja` | `著者`（指厂商）、`上流`（指上游）、`在庫`（指观察中）、`観察中`、`自建` | **開発元** / **プロバイダー** / **検証中** / **セルフホスト** | 禁止汉字直译假朋友（`上流` 在日语指需求分析阶段，`著者` 指图书作者）。 |

---

## 3. Localization & copywriting rules（四语写作与翻译规范）

1. **四语同 PR 交付，禁止机械转换**：新增或修改 UI 文案（`apps/web/src/i18n/locales/*.json`）、公开文档（`apps/docs/pages/`）或邮件时，四语同步更新；`zh-TW` 必须按台湾惯用技术词汇审校，不得直接用简繁转换脚本交差；`ja` 必须使用现代云服务/开发者日语（行业标准片假名 + 简洁动词，避免生硬汉译与老旧机房术语）。
2. **英语统一 sentence case**：按钮、表头、导航与标题均使用 sentence case（仅首词与专有名词大写，如 `Traffic split`、`Custom pricing`），克制陈述事实，不加感叹号与营销夸饰。
3. **专有名词与代码标识不翻译**：品牌名（`Lazu`、`OpenAI`、`Anthropic`、`Stripe`）、模型 ID、API 路径、HTTP 状态码、环境变量、CLI 命令与 JSON 字段名在四语中保持原样。
4. **告警与报错遵循「事实 → 影响 → 一个动作」**：四语均先陈述客观状态与影响，再给出明确可执行的下一步，不直接透出原始堆栈或裸错误码。
5. **内外边界不越界**：面向客户的页面（模型目录、模型状态、客户日志、文档站）绝不出现 `上游`、`渠道`、`路由`、`成本`、`毛利`、`号池` 等平台内部词汇。
