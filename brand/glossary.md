# Lazu Glossary & Localization Rules

> 全站四语（`zh-CN` / `zh-TW` / `en` / `ja`）的唯一术语与翻译母版。控制台界面、公开官网、文档站（`apps/docs/`）、邮件模板及扩展页面共用本表；其他文档只引用本文件，不重复拷贝词表。

---

## 1. Core vocabulary（核心术语）

### 1.1 Customer-facing（对外可见，严格隔离内部供给）

| Concept | 简体中文 (`zh-CN`) | 繁体中文 (`zh-TW`) | English (`en`) | 日本語 (`ja`) | Scope & notes |
| --- | --- | --- | --- | --- | --- |
| Model creator | **厂商** | **廠商** | **Author** | **開発元** | 训练与发布模型的 AI 公司（如 OpenAI、Anthropic、Google、DeepSeek），沿用 OpenRouter 的 `Author` 术语。对外不使用 `Vendor`、`Maker` 或 `供应商`。 |
| Model | **模型** | **模型** | **Model** | **モデル** | 对外目录与计费模型 ID；品牌名与模型 ID 四语均不翻译。 |
| Service tier | **线路** | **線路** | **Lane** | **レーン** | 对客户可见的唯一服务分档；售价挂在 `(Model, Lane)` 上。禁用 `档位`、`选档`、`通道`（指线路）与 `分组`。 |
| ├ Stable tier | **稳定** | **穩定** | **Stable** | **安定** | 高可用商业或直连线路。 |
| └ Agent tier | **Agent 专线** *(窄列 `Agent`)* | **Agent 專線** *(窄列 `Agent`)* | **Agent** | **Agent 専用** *(窄列 `Agent`)* | 高性价比编码 Agent 线路，不自动回切稳定线。 |
| Custom discounts | **专属折扣** | **專屬折扣** | **Custom pricing** | **専用割引** | 优先级顺序：`模型 › 厂商 › 全场`（`Model › Author › All`）。 |
| Fingerprint check | **指纹核对** | **指紋核對** | **Fingerprint check** | **フィンガープリント照合** | 定期让模型报一串随机整数，与公开参考库比对，对 `(Model, Lane)` 给出的统计结论；不是身份证明。控制台里状态胶囊写成 `指纹一致` 等，带 `指纹` 前缀。 |
| ├ Consistent | **与参考一致** | **與參考一致** | **Consistent with reference** | **参照データと一致** | 页面上的模型排第 1；写日期，不写概率。 |
| ├ Inconsistent | **不一致** | **不一致** | **Inconsistent** | **不一致** | 排第 1 的是别的模型，且立刻复核一轮仍是。 |
| ├ Inconclusive | **无法判定** | **無法判定** | **Inconclusive** | **判定不能** | 有效回答不足、前两名分不开，或复核结果不同。 |
| ├ Checking | **核对中** | **核對中** | **Checking** | **照合中** | 线路里还有没核对过的部分，全部核对完才给结论；不写成 `无法判定`。 |
| ├ Not in library | **未收录** | **未收錄** | **Not in library** | **未収録** | 参考库没有这个模型，不做核对。 |
| └ Reference library | **参考库** | **參考資料庫** | **Reference library** | **参照データ** | dubias 的公开参考指纹库，页面写明构建日期。 |

### 1.2 Operator-only（仅平台管理员可见）

| Concept | 简体中文 (`zh-CN`) | 繁体中文 (`zh-TW`) | English (`en`) | 日本語 (`ja`) | Scope & notes |
| --- | --- | --- | --- | --- | --- |
| Supply / host entity | **上游** | **上游** | **Provider** *(复数 `Providers`)* | **プロバイダー** | 供货方或自建算力的归组名，渠道列表按它分组并合计花费。日语禁用假朋友 `上流`。 |
| Concrete credential / pool | **渠道** | **渠道** | **Channel** *(复数 `Channels`)* | **チャネル** | 某个上游下的一把 Key、一个号池或一个自托管推理实例；一个渠道一把 Key，只进一条线路。禁用 `节点`、`通道`、`来源`、`Source`、`ソース`。 |
| Channel type field | **类型** *(列头 `类型 · 线路`)* | **類型** *(列頭 `類型 · 線路`)* | **Type** *(column `Type · Lane`)* | **種別** *(列見出し `種別 · レーン`)* | 渠道采购/承载分类字段标签，禁用 `货源` 与 `Source`。 |
| Per-model routing | **路由** | **路由** | **Routes** | **ルート** | 某个 `(Model, Lane)` 下参与调度的渠道及其角色。 |

### 1.3 Channel types（渠道类型 · 联动默认成本与线路提醒）

新建渠道时提供 `official`、`reverse`、`account_pool`、`self_hosted` 四类；`cloud` 和 `aggregator` 保留给已有渠道。`reverse` 在界面上统一译为 **转售 / Reseller**。

| Code slug | 简体中文 (`zh-CN`) | 繁体中文 (`zh-TW`) | English (`en`) | 日本語 (`ja`) | Default cost & lane policy |
| --- | --- | --- | --- | --- | --- |
| `official` | **官方直连** *(窄列 `官方`)* | **官方直連** *(窄列 `官方`)* | **Official** | **公式直接** *(窄列 `公式`)* | 默认按官价或固定单价；准入全线。 |
| `cloud` | **云平台** | **雲端平台** | **Cloud** | **クラウド** | 授权云托管（Azure / Bedrock / Vertex 等）；全站仅模型研发方独占「厂商」二字。 |
| `aggregator` | **商业聚合** *(窄列 `聚合`)* | **商業聚合** *(窄列 `聚合`)* | **Aggregator** | **アグリゲーター** | 默认按官价折扣；准入全线。 |
| `self_hosted` | **自建算力** | **自建算力** | **Self-hosted** | **セルフホスト** | 自托管 GPU / 开源模型推理；默认固定单价；准入全线。 |
| `account_pool` | **号池** | **帳號池** | **Account pool** | **アカウントプール** | 多账号轮转池；默认进 `Agent` 线路，放进稳定线路时提醒、不拦截。 |
| `reverse` | **转售** | **轉售** | **Reseller** | **リセラー** | 第三方转售/中转渠道；默认按官价折扣；默认进 `Agent` 线路，放进稳定线路时提醒、不拦截。 |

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
| Quota usage | **配额用量** | **配額用量** | **Quota usage** | **クォータ使用率** | 上游当前周期配额已用百分比；禁用 `容量水位`。 |
| Quota pacing | **配额调速** | **配額調速** | **Quota pacing** | **クォータ調整** | 随配额用量自动分档调速；四档为 **正常 / 降速 / 低速 / 暂停**（`Normal / Paced / Trickle / Paused`），颜色仅体现在 5.5px 状态点，不使用 `绿区 / 黄区 / 红区`。 |
| Rate-limited fallback | **限流转备用** *(窄列 `转备用`)* | **限流轉備用** *(窄列 `轉備用`)* | **Rate-limited fallback** *(short `Fallback`)* | **予備へ切替** | 并发、RPM 或 TPM 达限时在路由前直接切至备用渠道，不计入故障率。 |
| Shared limit group | **共享限流组** | **共用限流群組** | **Shared limit group** | **共有制限グループ** | 同一上游额度池下共用并发、RPM 与 TPM 上限的渠道组名。 |
| Recovery buffer | **恢复缓冲** | **恢復緩衝** | **Recovery buffer** | **復帰マージン** | 配额调速回落防抖余量；禁用 `回落滞回`。 |
| Redundancy degraded | **冗余受损** | **備援能力下降** | **Redundancy degraded** | **冗長性低下** | 管理员可见；备用渠道连续探测失败，或主渠道故障而由备用承接。不会改变客户线路状态。 |

### 1.5 Console navigation & settings tabs（控制台导航与设置分组）

| Area / route | 简体中文 (`zh-CN`) | 繁体中文 (`zh-TW`) | English (`en`) | 日本語 (`ja`) |
| --- | --- | --- | --- | --- |
| Workspace · Overview | **总览** | **總覽** | **Overview** | **概要** |
| Workspace · Models | **模型** | **模型** | **Models** | **モデル** |
| Workspace · Health | **模型状态** | **模型狀態** | **Model status** | **モデルの状態** |
| Workspace · Keys | **API Keys** | **API Keys** | **API Keys** | **API キー** |
| Workspace · Usage | **用量与日志** | **用量與日誌** | **Usage & logs** | **使用量とログ** |
| Workspace · Tasks | **生成任务** | **生成任務** | **Tasks** | **生成タスク** |
| Workspace · Docs | **文档** | **文件** | **Docs** | **ドキュメント** |
| Account · Balance | **钱包** | **錢包** | **Credits** | **クレジット** |
| Account · Personal | **个人设置** | **個人設定** | **Personal settings** | **個人設定** |
| Admin · Users | **用户** | **使用者** | **Users** | **ユーザー** |
| Admin · Supply | **模型与供应** | **模型與供應** | **Models & supply** | **モデル・供給** |
| Admin · Operations | **运营** | **營運** | **Operations** | **運用** |
| Admin · Audit logs | **审计日志** | **稽核日誌** | **Audit logs** | **監査ログ** |
| Admin · Settings | **设置** | **設定** | **Settings** | **設定** |
| Settings · Accounts | **注册与访问** | **註冊與存取** | **Access** | **アクセス** |
| Settings · Billing | **充值与计费** | **儲值與計費** | **Billing** | **課金・請求** |
| Settings · Site | **站点与邮件** | **網站與郵件** | **Site & email** | **サイト・メール** |
| Settings · Upstream | **请求与上游** | **請求與上游** | **Routing & providers** | **ルーティングとプロバイダー** |
| Settings · Observability | **日志与监控** | **日誌與監控** | **Observability** | **オブザーバビリティ** |

*(Deployments with extensions may register additional workspace or admin sidebar entries via the generic extension hook.)*


### 1.6 Request log metrics（请求日志指标）

四语都跟主流模型榜单（Artificial Analysis、OpenRouter）的写法：`TTFT`、`Token`、`Key` 照用英文。数值四语写法一致（`55 tok/s`、`10.3s`、`82ms`）。汇总值写明分位：用户页只给 P50，管理和公开页另给 TTFT P95。

| Concept | zh-CN | zh-TW | en | ja | Notes |
| --- | --- | --- | --- | --- | --- |
| Time to first token | **TTFT** | **TTFT** | **TTFT** | **TTFT** | 从请求到达网关到第一个输出 Token，推理 Token 也算输出。上游是流式就有值，客户要不要流式都算。 |
| Output speed | **输出速度** | **輸出速度** | **Output speed** | **出力速度** | 值写 `tok/s`。输出 Token ÷（最后一个输出 Token 时间 − 第一个输出 Token 时间）。带推理的回复只算答案：答案 Token ÷（最后一个输出 Token 时间 − 第一个答案 Token 时间），因为推理可能不下发或只下发摘要。不足 2 个 Token、或这段用时不到 500 毫秒（整段一次到达）时不显示，只记 TTFT。 |
| Complete response | **完整响应** | **完整回應** | **Full response** | **応答完了** | 从收到请求到网关写完响应。 |
| Duration | **用时** | **用時** | **Duration** | **所要時間** | 请求总用时；在请求详情里，列表显示 TTFT 和输出速度。 |
| Usage | **用量** | **用量** | **Usage** | **使用量** | 列表列名，合并输入与输出（`104.8K → 412`）。 |
| Charged | **实扣** | **實扣** | **Cost** | **請求額** | 这次请求实际扣的钱。 |
| Estimated cost (operators only) | **估算** | **估算** | **Estimate** | **推定** | 采购成本旁的标签，只在上游没给成本、网关按渠道成本价算出时出现，毛利同标；上游给的真实成本不标。不写 `网关估算`、`上游计量`、`补查`。 |
| Hold | **预扣** | **預扣** | **Held** | **仮押さえ** | 生成任务提交时先扣、完成后结算或退回的金额。 |
| Retries | **重试** | **重試** | **Retries** | **リトライ** | 实际发送的次数减一。 |
| Attempts | **尝试** | **嘗試** | **Attempts** | **試行** | 每次发送一行；只对平台管理员显示渠道。 |

---

## 2. Forbidden terms & mistranslation traps（禁用旧词与误译防线）

| Locale | Never use | Use instead | Why |
| --- | --- | --- | --- |
| `zh-CN` | `节点`、`通道`、`来源`（指接入实例）、`货源` | **渠道**（实例）/ **上游**（归组）/ **类型**（字段） | 区分供货主体与具体接入实例，避免多义混用与批发黑话。 |
| `zh-CN` | `档位`、`选档`、`分组`（指服务档） | **线路** | 全站统一为线路（`稳定` / `Agent 专线`）。 |
| `zh-CN` | `供应商`（指代模型厂商或渠道）、`模型运营`、`非官方` | **厂商** / **渠道** / **模型与供应** / **转售** | 价格方案优先级写 `模型 › 厂商 › 全场`，渠道类型统一用 `转售`。 |
| 全部 | `验真`、`真伪`、`正品`、`已验证`、`官方认证`、`置信度`（指指纹核对的结论） | **指纹核对** / **与参考一致** / **无法判定** | 指纹核对是统计比对，不是身份证明；公开页只写结论与日期，不写概率，也不暗示官方认证。 |
| `zh-CN` | `库存`、`仅探活`、`兜底`、`已熔断`、`自动禁用`、`权重`（路由界面文案） | **观察中** / **备用** / **故障（已自动绕过）** / **分流 · 占比** | 去除仓库词与后端黑话，统一自然产品语言。 |
| `zh-TW` | `默认`、`信息`、`账号`、`号池`、`云厂商`、`占比`、`增长`、`并发`、`绕过`、`檔位`、`選檔`、`通道`、`節點`、`供應商`、`庫存`、`權重`、`模型營運`、`非官方`、`文檔` | **預設** / **資訊** / **帳號** / **帳號池** / **雲端平台** / **佔比** / **成長** / **並行** / **略過** / **線路** / **渠道** / **廠商** / **觀察中** / **分流 · 佔比** / **模型與供應** / **轉售** / **文件** | 禁止大陆用词机械简转繁，按台湾工程社区习惯本地化。 |
| `en` | `Vendor` / `Maker`（模型厂商）、`Source`（指渠道或渠道类型）、`Self-pool`、`Inventory`、`Standby`（路由策略）、`Unofficial`、`API keys`、`Usage and logs` | **Author** / **Channel** / **Type** / **Account pool** / **Observing** / **Fallback** / **Reseller** / **API Keys** / **Usage & logs** | 对齐国际 AI 网关通行术语，避免中式英语与旧词回流。 |
| `ja` | `著者`（指厂商）、`上流`（指上游）、`在庫`、`観察中`、`自建`、`ベンダー` / `メーカー`（指厂商）、`ソース`（指渠道，`ソースコード` 除外）、`モデル運営` | **開発元** / **プロバイダー** / **検証中** / **セルフホスト** / **チャネル** / **モデル・供給** | 禁止汉字直译假朋友（`上流` 在日语指需求分析阶段，`著者` 指图书作者）。 |

---

## 3. Localization & copywriting rules（四语写作与翻译规范）

1. **四语同 PR 交付，禁止机械转换**：新增或修改 UI 文案（`apps/web/src/i18n/locales/*.json`）、公开文档（`apps/docs/pages/`）或邮件时，四语同步更新；`zh-TW` 必须按台湾惯用技术词汇审校，不得直接用简繁转换脚本交差；`ja` 必须使用现代云服务/开发者日语（行业标准片假名 + 简洁动词，避免生硬汉译与老旧机房术语）。
2. **英语统一 sentence case（专有组合词除外）**：按钮、表头、导航与标题均使用 sentence case（仅首词与专有名词大写，如 `Traffic split`、`Custom pricing`、`API Keys`），克制陈述事实，不加感叹号与营销夸饰。
3. **专有名词与代码标识不翻译**：品牌名（`Lazu`、`OpenAI`、`Anthropic`、`Stripe`）、模型 ID、API 路径、HTTP 状态码、环境变量、CLI 命令与 JSON 字段名在四语中保持原样。
4. **告警与报错遵循「事实 → 影响 → 一个动作」**：四语均先陈述客观状态与影响，再给出明确可执行的下一步，不直接透出原始堆栈或裸错误码。
5. **内外边界不越界**：面向客户的页面（模型目录、模型状态、客户日志、文档站）绝不出现 `上游`、`渠道`、`路由`、`成本`、`毛利`、`号池` 等平台内部词汇。
