<!-- Lazu · Lazu — 开源 AI 网关：原生接入编程 Agent、图像与视频模型 · https://lazu.ai/zh/ -->

# 一个账户，调用全栈前沿模型。

自带账本与单卡视频推理加速的开源 AI 网关。以原生协议直连 Claude、GPT、Gemini、MiniMax-H3、Veo 与 Seedance，内置会话缓存锁定、按 Key 硬预算上限、逐笔账单与可复现的单卡视频加速评测。

## 专为多轮编程 Agent 解决的两件事

- **同一个会话，不半路换账号** — 提示词缓存和推理签名都绑在上游账号上。同一会话固定发往上一轮成功的上游，缓存不重付、思考不断裂。
- **百次调用收成一行，超额即停** — Claude Code、Codex 同任务请求与子 Agent 自动归组；无会话 ID 按 Key 与日期汇总，触顶前直接拦截。

## 不改写请求，每笔账可自查

- **四种原生协议，不静默删参** — 原样透传 Prompt Caching、思考块与工具调用；遇到上游不支持的参数，调上游前直接返回点名 400。
- **每笔请求带 Request-Id 可自查** — 逐行列出输入、缓存读与输出 token，发起请求的 Key 本身可查明细，附不打印提示词的离线核账脚本。
- **稳定线与 Agent 专线边界清楚** — 生产程序走官方稳定线；编程 Agent 可选成本更低的订阅池专线，波动时不会悄悄切回稳定线计费。

## 图像与视频，共用同一个余额

提交预留，成功按实退差，失败无产出全额退回。

- 01 · 提交预留: 返回 202，锁定最大费用
- 02 · 进度追踪: ?wait=60 或 SSE 实时流
- 03 · 退差或全退: ● 成功退差，失败实扣 $0

## 改一个地址，接上常用工具

- [Claude Code](https://lazu.ai/docs/zh/integrations/claude-code) (/v1/messages)
- [Codex CLI](https://lazu.ai/docs/zh/integrations/codex) (/v1/responses)
- [OpenCode](https://lazu.ai/docs/zh/integrations/opencode) (多协议)
- [Goose](https://lazu.ai/docs/zh/integrations/goose) (OpenAI 兼容)
- [cc-connect](https://lazu.ai/docs/zh/integrations/cc-connect) (内置预设)
- Python SDK (官方直用)
- TypeScript SDK (官方直用)
- Cursor / Cline / cURL (/v1/models)

## 与其他 LLM 网关的区别

| 项目        | 形态                                 | 定位             | 预算与拦截                 | 用量与会话                       | 许可                          |
| ----------- | ------------------------------------ | ---------------- | -------------------------- | -------------------------------- | ----------------------------- |
| Lazu · 本站 | Go 网关 + 账本 + 控制台，一套 Docker | 团队与多轮 Agent | 调前预留拦截；视频失败全退 | 固定上游；会话归组；上游实报明细 | AGPL-3.0                      |
| LiteLLM     | Python 网关 + SDK                    | 平台团队         | 超 max_budget 拦截         | 花费日志；部分企业版             | MIT / enterprise              |
| New API     | Go 网关 + 控制台                     | 多用户运营       | 403 额度不足               | 审计日志与核算                   | AGPL-3.0 附署名               |
| One API     | Go 网关 + 控制台                     | OpenAI 自建      | 403 额度不足               | 额度明细                         | MIT 附署名；2025-02 后无更新  |
| Bifrost     | Go 网关 + 界面                       | 平台团队         | 402 budget_exceeded        | 日志与 Prometheus                | Apache-2.0                    |
| Portkey     | TypeScript 网关                      | 应用开发者       | 企业版 Key 过期            | 本地日志；按套餐保留             | MIT；2026-05 后无提交         |
| Helicone    | 观测平台 + 网关                      | AI 工程师        | 按时间窗限流               | 费用、延迟与 token               | Apache-2.0                    |
| Kong AI     | Kong 插件                            | Kong 企业        | 超限后拦下一请求           | Kong 计量                        | 核心 Apache-2.0；企业插件闭源 |
| OpenRouter  | 仅云端服务                           | 免运维开发者     | 子 Key 上限拒绝            | 活动页与查费接口                 | 闭源                          |

**怎么选：**需要给人和 Agent 管账户、保会话缓存并留上游实报明账，选 Lazu；只要 Python SDK 看 LiteLLM，已在跑 Kong 看 Kong AI，只做日志追踪看 Helicone。

## 注册免绑卡，按量预付无月费

开箱即用，按实际用量实时扣费；支持支付宝与 Visa/Mastercard 在线充值，随时在控制台查看每笔账单。

## 完整开源，一套 Docker 自建

网关、账本、控制台与文档站全部开源在 GitHub。支持自有服务器一键部署，请求与日志完全留在内网。 https://github.com/lazu-ai/lazu

## 原生协议与按 Key 预算契约

- Anthropic Messages: `https://api.lazu.ai/v1/messages`
- OpenAI Responses: `https://api.lazu.ai/v1/responses`
- OpenAI Chat Completions: `https://api.lazu.ai/v1/chat/completions`
- Google Gemini Native: `https://api.lazu.ai/v1beta/*`
- Async Video & Image: `https://api.lazu.ai/v1/videos` (MiniMax-H3, Veo, Seedance) · `https://api.lazu.ai/v1/images`
- 预算超限返回 HTTP 402（Messages）/ HTTP 429（OpenAI），均携带 `x-should-retry: false`

## 常见问题

### 为什么同一会话要固定上游？

缓存和推理签名都绑在上游账号上。固定走上一轮成功的上游可保住缓存命中，仅在不健康时切换。

### 怎么看单次 Agent 任务花了多少？

控制台「Agent 会话」自动把同任务请求归成一行，含子 Agent 与压缩次数；日志过期后汇总仍在。

### 稳定线路和 Agent 专线怎么选？

生产程序用官方稳定线路；Claude Code / Codex 等工具可选成本更低的订阅池专线，失败不自动切稳定线。

### 视频和生图失败会扣费吗？

不会。提交时预留最大费用，成功按实退差，失败无产出全额退回账户。

### 数据隐私怎么保障？为什么会保存请求日志？

Lazu 不会用你的数据训练模型，也不会出售你的数据。排查问题时，我们可以按请求 ID 回查。自 2026 年 12 月 18 日（UTC）起，请求和响应内容最多保留 30 天，此前的最多保留 180 天。用量元数据保留 90 天。你也可以使用 AGPL-3.0 源码自行部署。

### 可以自己部署 Lazu 吗？

可以。网关、账本、控制台和文档站全部以 AGPL-3.0 开源在 GitHub，Docker Compose 一键运行；如果业务要求数据完全不出内网，推荐直接自建。

Live model catalog: https://lazu.ai/zh/models · Machine-readable prices: https://lazu.ai/models.json · Docs: https://lazu.ai/docs · Open-source core: https://github.com/lazu-ai/lazu
