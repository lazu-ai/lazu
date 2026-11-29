<!-- Lazu · Lazu｜编程 Agent、多模态与自动化任务的模型账户：Claude、GPT、Gemini 一个 Key · https://lazu.ai/zh/ -->

# 编程 Agent、多模态与自动化任务的模型账户。

把多平台账号收进一个开源网关：原生协议直连前沿模型，同时提供图像与视频模型。

## 一个账户，每个 Agent 一把 Key

- **不用一家家开账号充值** — Claude、GPT、Gemini、DeepSeek 都在 lazu 里。充一次钱，全公司都能用，不用每家单独注册、单独充值、单独看账单。
- **给每个人一份额度，用完就停** — 新同事进来给他 $50，脚本给 $30。花到上限自动停，不会等到月底看账单才发现有人跑飞了。
- **一人一把 Key，出事只停一把** — 不用全公司共用一把 Key。谁的 Key 传到 GitHub 上了，停他那把就行，别人照常用。
- **账单能看懂，也能交给财务** — 谁、用了哪个模型、什么时候、花了多少，一条条列出来。可以按人或按模型汇总，导出成表格。

## 三步，十分钟内跑通

1. **注册并充值** — 注册就有一个团队账户。充 $10 起,第一次充值多送 10%。
2. **配置网关** — 在控制台选择要使用的模型和路由。
3. **创建 Key 开始用** — 把 Key 填到工具里即可调用，控制台会展示用量。

## 直接接入你正在用的工具

原生协议免改代码，公开 /v1/models 自动发现模型；已进入 cc-connect 官方内置预设。

- [cc-connect](https://lazu.ai/docs/zh/integrations/cc-connect) (内置预设) — 在飞书、钉钉、Telegram 里遥控本地 Agent，预设列表直接选择 Lazu。
- [Claude Code](https://lazu.ai/docs/zh/integrations/claude-code) (原生 Messages) — 保留 Prompt Cache 与思考块，预算触顶返回标准 402 立即停机。
- [Codex CLI](https://lazu.ai/docs/zh/integrations/codex) (原生 Responses) — 支持 wire_api = "responses"，完整保留工具调用与推理强度。
- [OpenCode](https://lazu.ai/docs/zh/integrations/opencode) (OpenAI 兼容) — 填入 api.lazu.ai/v1，一站切换 Claude、GPT、Gemini 与 DeepSeek。
- [Goose](https://lazu.ai/docs/zh/integrations/goose) (自定义 JSON) — 复制一份自定义 Provider JSON 即可导入，自动通过 /v1/models 拉取目录。
- [更多客户端与 SDK](https://lazu.ai/docs/zh/integrations/overview) (免 Key 发现) — Cursor、Cline、Cherry Studio、Chatbox 与任意 OpenAI SDK 通用接入。

## 原生协议与硬预算契约

- Anthropic Messages: `https://api.lazu.ai/v1/messages`
- OpenAI Responses: `https://api.lazu.ai/v1/responses`
- OpenAI Chat Completions: `https://api.lazu.ai/v1/chat/completions`
- Google Gemini Native: `https://api.lazu.ai/v1beta/*`
- Async Video & Image: `https://api.lazu.ai/v1/videos` · `https://api.lazu.ai/v1/images`
- 硬预算超限返回 HTTP 402（Messages）/ HTTP 429（OpenAI），均携带 `x-should-retry: false`

## 对比概览

| 能力维度              | Lazu（云端 / AGPL 自托管）                                                      | 官方多平台直连         | OpenRouter          | LiteLLM 自建             |
| --------------------- | ------------------------------------------------------------------------------- | ---------------------- | ------------------- | ------------------------ |
| 原生协议直通          | Anthropic Messages、OpenAI Responses、Chat、Gemini `/v1beta` 原生无损透传       | 需分别维护多个平台账号 | 主走 OpenAI 转译层  | 需自行维护上游兼容       |
| 单 Key 硬预算与防重试 | 硬上限即停（Messages 返回 402 / OpenAI 返回 429，均带 `x-should-retry: false`） | 仅账号级粗粒度限额     | 支持 Key 额度上限   | 需自配数据库与代理       |
| 图像与视频管线        | 同一余额调用 `/v1/videos`、`/v1/images`，失败自动全额退还预扣                   | 分散在多个独立平台     | 以文本对话模型为主  | 无统一异步预扣退差账本   |
| 开源自托管            | AGPL-3.0 完整网关与控制台开源                                                   | 闭源                   | 闭源                | 开源（部分企业能力收费） |
| 计费与透明度          | 按上游真实计数结算，$0 固定月费，每笔请求生成完整用量记录                       | 官方标准目录价         | 官方价 + 平台手续费 | 上游费用 + 运维人力      |

## 开始之前你可能想问

### 要绑卡吗？

注册不用。可以先看界面、建 Key；真正调用前要先充值，最低 $10，第一次充值多送 10%（最多 $10）。充值后不退款。

### 额度用完了会怎样？

那个人的请求会被拒绝，返回明确的「额度已用完」，不会继续扣钱。你在后台加一点，下一条请求就恢复。其他人不受影响。

### 模型价格如何计算？

模型用量按所选稳定线路或 Agent 专线的公示价计费；控制台会在发送流量前显示适用的通道价格。

### 已经在用某一家，搬过来麻烦吗？

不用一次性搬。可以先拿一小批请求过来跑，两边的花费和延迟都能对比，觉得合适再多切一些。

Live model catalog: https://lazu.ai/zh/models · Machine-readable prices: https://lazu.ai/models.json · Docs: https://lazu.ai/docs · Open-source core: https://github.com/lazu-ai/lazu
