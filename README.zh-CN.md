<!-- README.md 与 README.zh-CN.md 内容一致，改动定位文案时请在同一个 PR 里与 apps/web/src/marketing/marketing.*.json 同步更新。 -->

<p align="center">
  <a href="https://lazu.ai">
    <img src="./brand/assets/logo/social/lazu-github-social-1280x640.png" alt="Lazu — 一个账户，调用全栈前沿模型。面向编程 Agent、图像与视频生成的统一网关。" width="100%" />
  </a>
</p>

<p align="center">
  <a href="https://lazu.ai"><strong>lazu.ai</strong></a> ·
  <a href="https://lazu.ai/docs/zh">文档</a> ·
  <a href="https://lazu.ai/docs/zh/integrations/overview">接入指南</a> ·
  <a href="https://lazu.ai/docs/zh/compare/overview">网关对比</a> ·
  <a href="./gpu/README.md">GPU 加速评测</a> ·
  <a href="./LICENSE">AGPL-3.0</a> ·
  <a href="./README.md">English</a>
</p>

Lazu 是自带账本与单卡视频推理加速的开源 AI 网关。一把 API Key 以原生协议调用 Claude、GPT、Gemini、DeepSeek 及 MiniMax-H3、Veo、Seedance，内置会话缓存锁定、按 Key 硬预算上限、逐笔可查账单与可复现的单卡视频加速评测。

可以直接用托管版 [lazu.ai](https://lazu.ai)，也可以用这份代码自己部署。

| | 托管版 — [lazu.ai](https://lazu.ai) | 自托管 — 本仓库 |
| --- | --- | --- |
| 模型 | 平台提供，按量付费 | 接入你自己的上游账号 |
| 开始 | 注册后创建 Key | `docker compose up`（见[快速自托管](#快速自托管docker)） |
| Claude Code 地址 | `ANTHROPIC_BASE_URL=https://api.lazu.ai` | `ANTHROPIC_BASE_URL=http://localhost:3001` |

## 工作方式

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./brand/assets/readme/flow-zh-dark.png" />
  <img alt="Claude Code、Codex CLI、OpenCode、Gemini SDK 与视频/图像任务各用原生协议调用 Lazu；Lazu 预扣 Key 预算、无损透传并路由到 Anthropic、OpenAI、Google、DeepSeek 及 H3/Veo/Seedance，最终结算到同一账本。" src="./brand/assets/readme/flow-zh-light.png" width="100%" />
</picture>

## 核心能力

- **一个入口，四种原生协议。** 原生提供 OpenAI Chat Completions / Responses、Anthropic Messages 与 Gemini `generateContent`。跨协议仅在无损前提下桥接，不兼容字段明确返回 `400` 指出原因，绝不静默丢弃参数（[协议架构](./docs/PROTOCOL.md)）。
- **账户、Key 与硬预算。** 支持用户、团队、项目与按 Key 预算上限；请求前预扣、结束后严格按上游真实计数结算（[计费契约](./docs/GATEWAY.md)）。
- **每笔请求可读账单。** 记录归一化 Token 与 Prompt Cache 维度、计费明细行与耗时，Key 所有者可按请求 ID 随时查回（[请求详情](https://lazu.ai/docs/zh/endpoints/usage-requests)）；编程 Agent 会话自动归组，支持离线脚本对账（[`summarize-agent-session.py`](./ops/scripts/summarize-agent-session.py)）。
- **图像、视频与语音同一把 Key。** `/v1/images/generations`、异步 `/v1/videos` 任务与音频接口，计入同一本账（[媒体接口](https://lazu.ai/docs/zh/endpoints/media)）。
- **单卡视频加速与拼屏评测。** [`gpu/`](./gpu/README.md) 目录提供独立 Apache-2.0 协议的纯 PyTorch 单卡加速脚本与同步拼屏对比工具（单卡 B200 跑原版 MiniMax-H3：`768p` `31.7s` / `480p` `10.4s`，峰值显存 `88.8 GB`，跨横竖屏零重编译），与 Go/TypeScript 网关构建完全解耦。
- **可见路由与自动容灾。** 同一模型可挂多条上游线路，按优先级和权重调度，异常线路自动进入健康观察窗，并通过 `x-session-id` 保持多轮会话 Prompt Cache 命中。
- **扩展点而非 Fork。** 商业或定制部署通过 [docs/EXTENSIONS.md](./docs/EXTENSIONS.md) 的通用钩子编入，核心仓库保持独立可运行。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./brand/assets/readme/ledger-zh-dark.png" />
  <img alt="统一流水账本将 Claude、GPT 文本调用与 MiniMax-H3、Veo-3、Seedance 异步视频渲染计入同一本账，支持失败自动全额退还与 402/429 硬上限，右侧展示 1080p 成片输出监视器。" src="./brand/assets/readme/ledger-zh-light.png" width="100%" />
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./brand/assets/readme/session-zh-dark.png" />
  <img alt="一次 24 次调用的 Claude Code 会话，缓存命中 92%，每次花费按输出、新输入、缓存写入、缓存读取拆开。" src="./brand/assets/readme/session-zh-light.png" width="100%" />
</picture>

### 与普通薄代理的区别

| 常见痛点 | 普通薄代理 | Lazu |
| --- | --- | --- |
| 跨协议参数不兼容 | 静默丢弃 | 明确返回 `400` 指明不支持字段 |
| 余额或预算耗尽 | 客户端死循环重试 | 返回 SDK 不会重试的终止状态（Messages 为 `402`，OpenAI 为 `429`，并带 `x-should-retry: false`） |
| 计费与缓存命中 | 黑盒扣额度 | 单次调用可查 Token / Cache 明细与账单行 |
| 客户端模型发现 | 手动抄写模型名 | 免 Key 公开 `GET /v1/models` 自动发现 |

## 生态与客户端接入

### 内置供应商预设

| 项目 | 使用方式 | 接入指南 |
| --- | --- | --- |
| **[Vercel AI SDK（`lazu-ai`）](https://www.npmjs.com/package/lazu-ai)** | 官方 AI SDK 7 Provider（[仓库](https://github.com/lazu-ai/ai-sdk-provider)），支持 Chat、Responses、向量与图片 | [Vercel AI SDK 指南](https://lazu.ai/docs/zh/integrations/vercel-ai-sdk) |
| **[cc-connect](https://github.com/chenhg5/cc-connect)** | 已内置 Lazu 预设（覆盖 Claude Code、Codex `wire_api: "responses"`、OpenCode），运行 `cc-connect provider presets` 即可选用 | [cc-connect 指南](https://lazu.ai/docs/zh/integrations/cc-connect) |
| **[llama.vscode](https://github.com/ggml-org/llama.vscode)** | 已内置在 OpenAI 兼容服务商选择器中（`https://api.lazu.ai`），选定并填入 Key 即可拉取模型 | [llama.vscode 指南](https://lazu.ai/docs/zh/integrations/llama-vscode) |
| **[cockpit-tools](https://github.com/jlcodes99/cockpit-tools)** | 已内置 Claude Code、Claude Desktop 与 Codex（原生 Responses API）的 Lazu 预设 | [cockpit-tools 指南](https://lazu.ai/docs/zh/integrations/cockpit-tools) |
| **[DeepChat](https://github.com/ThinkInAIXYZ/deepchat)** | 已内置 **Lazu** 模型服务商（`https://api.lazu.ai/v1`），填入 Key 自动同步 `/v1/models` | [DeepChat 指南](https://lazu.ai/docs/zh/integrations/deepchat) |
| **[PublicProviderConf](https://github.com/ThinkInAIXYZ/PublicProviderConf)** | 已接入实时 `lazu` 数据源（同步自 `GET https://lazu.ai/api/pricing`），供下游客户端自动读取 | [接入总览](https://lazu.ai/docs/zh/integrations/overview) |

### 主流编程 Agent 与客户端

| 客户端 | 协议 | 接入指南 |
| --- | --- | --- |
| **Claude Code** | 原生 Anthropic Messages（`https://api.lazu.ai`） | [Claude Code 指南](https://lazu.ai/docs/zh/integrations/claude-code) |
| **Codex CLI** | 原生 OpenAI Responses（`wire_api = "responses"`） | [Codex CLI 指南](https://lazu.ai/docs/zh/integrations/codex) |
| **Cline** | OpenAI Compatible（`https://api.lazu.ai/v1`）或 Anthropic 自定义地址 | [Cline 指南](https://lazu.ai/docs/zh/integrations/cline) |
| **OpenCode** | OpenAI 兼容（`https://api.lazu.ai/v1`） | [OpenCode 指南](https://lazu.ai/docs/zh/integrations/opencode) |
| **Goose** | 自定义 Provider JSON | [Goose 指南](https://lazu.ai/docs/zh/integrations/goose) |
| **Cursor、Cherry Studio、Chatbox、SDK** | OpenAI 兼容 + 公开 `GET /v1/models` | [接入总览](https://lazu.ai/docs/zh/integrations/overview) |

> **客户端或模型目录维护者**：`GET https://api.lazu.ai/v1/models` 与 `GET https://lazu.ai/api/pricing` 均公开免 Key，可直接用于实时模型与能力发现。官方 SVG/PNG 图标位于 [`brand/assets/logo/current/`](./brand/assets/logo/current/)。

## 快速自托管（Docker）

```bash
cp .env.example .env        # 设置 ROOT_PASSWORD 与数据库密码
docker compose --env-file .env -f platform/docker/docker-compose.yml up --build -d
```

打开 <http://localhost:3000>，使用 `ROOT_USERNAME` / `ROOT_PASSWORD`（默认 `root` / `change-me-local-root`）登录。在 **模型运营** 添加上游渠道、创建 API Key 后，即可请求 `http://localhost:3001/v1/chat/completions`：

```bash
curl http://localhost:3001/v1/chat/completions \
  -H "Authorization: Bearer $LAZU_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"<目录中的模型 ID>","messages":[{"role":"user","content":"Hello"}]}'
```

完整部署清单与可选集成（邮件、支付、R2 存储）见 [docs/DEPLOYMENT.md](./docs/DEPLOYMENT.md)。

---

<details>
<summary><strong>开发者与本地调试说明</strong> — 仓库目录、<code>./run.sh</code>、文档构建与安全规范</summary>

- **快速启动**：`./run.sh`（复用现有依赖与缓存）；干净重建：`./rebuild.sh`；其他命令：`make help`。
- **本地端口**：PostgreSQL `127.0.0.1:10000`、Redis `127.0.0.1:10001`、API `3000`、Web `5173`、Docs `3002`。
- **文档开发**：`cd apps/docs && npm install && npm run dev -- --port 3002`。
- **完整维护者说明**：仓库目录、Docker 可选集成与配置加载顺序见[英文 README](./README.md#maintainer--local-development-guide) 的折叠段。
- **安全与贡献**：请勿提交真实密钥；漏洞反馈见 [SECURITY.md](./SECURITY.md)，贡献规范见 [CONTRIBUTING.md](./CONTRIBUTING.md)。

</details>
