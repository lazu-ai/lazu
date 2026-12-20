# Lazu 协议转换设计基线

状态：Accepted

阅读顺序：先读稳定边界、流程与包职责；实现前问题移至文末历史背景。
后续计费与请求事实分别以 [Gateway & Billing Contract](GATEWAY.md) 和
[Gateway & Billing Contract](GATEWAY.md#1-request-lifecycle--usagefact) 为准。

日期：2026-09-01

范围：生成式文本协议的互转内核。首个交付覆盖 OpenAI Chat Completions ↔ OpenAI Responses 双向（含流式）；IR 与能力模型按四协议（Chat、Responses、Anthropic Messages、Gemini Generate Content）预留语义空间，在第一批真实 fixtures 验证后冻结为 v1。

## 摘要

协议互转是网关基础能力，不是渠道配置项。本设计的目标是让系统只有少数稳定扩展点：

- 新协议 = 增加一个 Codec；
- 新语义 = 在中心 Feature/参数表增加一项；
- 新 provider = 增加 transport 方言（认证、URL、header、错误、usage）；
- 新模型 = 绑定 model family profile + 价格，不写代码；
- 真实例外 = 具名、可测试的 quirk。

为此采用：分族语义 IR（textgen 一族）+ 版本化 fixture 的协议 Codec + 带约束与 revision 的 typed 能力快照 + 每次尝试重新生成的不可变 RelayPlan + 响应事件 IR 与有状态 emitter。

本设计有意不包含：planner 数值成本函数、identity raw-body 快速路径、协议版本号机制、能力表的 Evidence/过期复核机制、多层 profile 继承、lossy 显式放行策略、状态模拟。理由与恢复条件见「明确不做」。

## 三条不变边界

实现中任何局部决定都不得违反：

1. **原始请求不可变，计划按 attempt 生成。** 解析出的语义 IR 在请求生命周期内只读；每个重试渠道从原始 IR 重新规划、重新编译 outbound，禁止复用或二次解析上一次尝试的产物。attempt 级数据放 `RelayAttempt`，不污染 `RelayInfo.Request`。
2. **能力与模型名解耦，catalog 与 data plane 共用同一份快照。** 禁止新的模型名前缀判断（`o*`、`gpt-5*` 类）；`/api/models/catalog` 的 endpoint/参数能力从同一快照投影。
3. **不能保真就明确拒绝，不静默转换。** 首个交付只注册无损转换边；覆盖不到的 feature 在调用上游前返回稳定 400（含 feature ID 和字段路径）。没有"悄悄丢参数"模式。

## 总体流程与路由接入点

```text
client wire request
  → pre-routing parse middleware：协议 Codec 解析 → textgen 请求 IR（不可变，入 context）
                                  + Feature 提取（一次遍历 → RequestFeatureSet）
  → Distribute：候选渠道能力预筛（只读 bitset/约束索引）→ 健康度/优先级选 attempt 渠道
  → 每 attempt：PlanAttempt → RelayPlan（不可变）
  → 上游 Codec 编译 outbound payload
  → provider transport（现有 adaptor 的 URL/认证/HTTP 部分）
  → 上游响应/流 → 解码为响应事件 IR
  → 客户端 emitter → client wire response/SSE
  → UsageFact → 计费（与客户端协议无关）
```

**路由接入点**：现状是 `Distribute()` 中间件先选渠道、controller 才解析请求，能力预筛无处安放。解法采用轻量 pre-routing parse：在 Distribute 之前完成一次协议 DTO/IR 解码并把不可变 IR + feature set 放入 context，Distribute 据此过滤渠道，controller 复用同一 IR，不二次解码。不采用「controller 接管选路」的大改。

middleware 只挂到本次覆盖的 textgen 路由，不能挂到同时包含 image/audio/embedding 的共享 group。固定顺序为：

```text
Responses: body limit → rate limit → file dereference → textgen parse → distribute
Chat:      body limit → rate limit → textgen parse → distribute
```

`DereferenceFileIDs` 可能先做一次 JSON traversal，因此性能合同是「协议 DTO/IR 只解码一次」，不是字面上的「body 只被 JSON 读取一次」。Claude/Gemini 在尚未迁移 codec 时保持旧路由顺序。

预筛必须发生在随机/加权选中单个渠道**之前**，否则可能抽中不兼容渠道而失败，即使候选集合里存在可用渠道。重试只会换一次渠道（廉价档一次都不换），所以不能指望重试把这种失误兜回来。

路径偏好是固定顺序，不是成本函数：

```text
native（同协议直达） > lossless bridge（一次语义转换）
其余（lossy / unknown / unsupported） = 拒绝
```

自动路径最多一个语义 hop。Chat 显式声明搜索工具时，优先选择能返回搜索调用记录的 Responses 端点，仍须通过无损桥接检查。

## 包边界

不新建平行宇宙，在现有结构上收敛：

```text
internal/protocol/textgen/
  ir.go            # 请求 IR（typed，presence 语义）
  event.go         # 响应事件 IR
  features.go      # FeatureID 常量 + 从 IR 提取 FeatureSet
  params.go        # 中心参数语义表
  plan.go          # RelayPlan + PlanAttempt()
  codec/openai_chat/        # wire ↔ IR，含 SSE 解码/emitter
  codec/openai_responses/   # wire ↔ IR，含 SSE 解码/emitter

packages/domain/providercap/   # 从 bool Profile 演进为能力快照（见能力模型）
```

### 现有代码的归宿与复用清单

**作为新 Codec 起点与 golden baseline 复用，禁止从零重写**：

- Chat ↔ Responses 的消息、工具、JSON Schema、文本、tool call、annotations、usage 映射：已由 [codec/openai_responses](../internal/protocol/textgen/codec/openai_responses/) 承接；最初作为起点的 service 层转换函数已删除；
- [relay_responses.go](../internal/relay/channel/openai/relay_responses.go) 的流式兼容处理经验与 fixture；
- `ValidateOutboundResponsesStore` 的原生 Responses preflight；
- provider transport（URL、认证、header、HTTP client）、raw usage → UsageFact 映射；
- 现有计费、预扣、退款合同；unknown-field / disabled-field 的安全处理测试。

**迁移后删除**（在真实 E2E 与计费验证通过后，同一交付序列内）：

- `ResponsesFirstForChatEnabled`、`ResponsesCompatForChat`；
- `TextHelper` 中对 `RelayMode`/`RequestURLPath` 的临时修改及 response handler 识别兼容标志的分支；
- `shouldUseResponsesFirstForChat` 的模型/参数判断。

provider adaptor（[adapter.go](../internal/relay/channel/adapter.go)）长期只保留 transport 职责；Claude/Gemini adaptor 与 embeddings/图像/音频/Realtime 在本次交付中**不动**。

## 请求 IR

IR 表达语义，Codec 负责字段形状。typed、可演进，禁止 `map[string]any` 承载核心语义。

```go
type Request struct {
    Model        ModelRef
    Conversation []InputItem       // tagged union，保持顺序
    Instructions []Instruction     // system/developer
    Tools        []ToolDefinition  // function 与 hosted 分开建模
    ToolPolicy   ToolPolicy        // tool_choice、parallel
    Output       OutputConstraint  // json_object / json_schema / strict
    Sampling     SamplingOptions   // 全部 Option[T]，见 presence
    Reasoning    ReasoningOptions  // effort、summary
    Lifecycle    LifecycleOptions  // stream、stream usage、store、include
    Metadata     MetadataOptions   // metadata、user、safety_identifier
    Raw          RawRetention      // 仅同协议 round-trip 用，见未知字段
}
```

### Presence 语义

现有 DTO 用非指针标量 + `omitempty`，`temperature: 0`、`top_p: 0`、`store: false` 的显式提供会丢失（如 `dto.OpenAIResponsesRequest.Temperature float64`）。IR 中所有可选标量一律 `Option[T]`（或指针），区分「未提供」与「显式零值」。Codec 的 fixture 必须覆盖两者。

### InputItem

tagged union：message（含 text/image/audio/file content part）、function call、function result、reasoning item、reference。必须保持 item 顺序、role、call ID、内容类型；工具调用与结果不得折叠成字符串消息。provider opaque 内容（reasoning signature 等）随 item 保留，但只允许回传给来源相同的 provider dialect。

### 对 Claude / Gemini 的纸面试穿（冻结 IR v1 前的验证）

Claude/Gemini codec 不在本次交付内，但 IR v1 冻结前必须用现有真实 payload/fixture 验证装得下，避免 IR 退化成"换皮 OpenAI"。下表是最低覆盖清单，不以纸面映射替代 fixture：

| 协议概念 | IR 落点 |
| --- | --- |
| Claude `system`（string 或 block 数组） | `Instructions`（保持多段） |
| Claude `thinking` block + signature | `InputItem{Reasoning}`，signature 存 opaque 字段并绑定来源 dialect |
| Claude `tool_use`/`tool_result`（自有 ID 格式） | function call/result item；call ID 原样保留，不做格式归一 |
| Claude `tool_choice: {type: any}` | `ToolPolicy` 的 required 语义 |
| Gemini `systemInstruction` | `Instructions` |
| Gemini `functionCall`/`functionResponse`（无 ID，按顺序配对） | function call/result item；ID 为空时以顺序配对语义表达，Codec 侧生成/剥除合成 ID |
| Gemini `generationConfig.responseSchema` | `OutputConstraint` |
| Gemini `thinkingConfig` | `ReasoningOptions` |

实现 Chat/Responses codec 时如发现 IR 需要为上表让路的改动，先改 IR 再继续，不留"以后再兼容"。

## 中心参数语义表

普通标量参数只声明一次，不按模型适配：

```go
type ParameterSpec struct {
    ID              string     // "temperature"
    RequiredFeature FeatureID  // FeatureSamplingTemperature
    Conflicts       []string   // 互斥组
    Validate        func(v Value) error
}
```

新增一个普通采样参数的完整流程：① 在 IR 与参数表声明；② 在真正拥有该字段的协议 codec 里加读写映射；③ 各 model family 通过能力快照继承支持。没有第四步。

复杂参数（structured output、tools、reasoning、multimodal）有跨字段不变量，走 typed codec 逻辑，不进通用 rename 机制。

### 渠道 ParamOverride 分为两层

现状是 override 在转换后直接打在 raw JSON 上（`ApplyParamOverride`），可能绕过能力校验、注入 plan 未批准的 feature。目标分层：

1. **typed semantic override**（temperature、max tokens 等语义参数）：在候选渠道规划阶段应用到 IR 副本，随后**重新提取 effective feature set** 再进 plan；
2. **wire dialect patch**：outbound 编译后应用，只允许 provider 字段形状/URL 方言修补，应用后重跑 outbound 校验；不得改 model、新增 feature、改变工具执行责任。已落地为 `internal/relay/wirepatch`（注册表 + 每 handler 一个挂点，位于 ParamOverride 之后）；每个 quirk 是一条带 ID、方言、原因、来源链接和回归测试的注册项，细节见 [Wire dialect patch layer](#wire-dialect-patch-layer)，规则见 AGENTS.md Protocol Layer 第 6 条。

迁移前先盘点线上渠道 `param_override` 的真实使用情况，把存量配置归类进两层，避免破坏管理页面已有配置；盘点结果决定兼容期的解释规则。

## 能力模型

### 形状

```go
type CapabilityKey struct {
    Dialect     string  // openai / azure_openai / cloudflare_ai_v1 / anthropic / gemini ...
    ModelFamily string  // kimi-k2 / gpt-5 / claude-4 ...
}

type CapabilitySnapshot struct {
    Revision    string                      // 热更新原子换、审计、plan 记录、缓存 key
    Features    FeatureSet                  // bitset：有/无
    Constraints map[FeatureID]Constraint    // 数值/枚举约束：context window、max output、
                                            // schema 大小与嵌套、tool 数量、参数取值范围
}
```

### Capability identity、合成与迁移

能力的身份来源必须显式持久化，不能在热路径继续猜 base URL 或模型名前缀：

- `Dialect` 来自渠道的 `protocol_dialect` 设置。专用 provider 渠道由页面模板自动写入；Cloudflare Workers AI 使用 `cloudflare_ai_v1`；普通 OpenAI-compatible 渠道默认使用保守的 `openai_chat_compatible`。
- `ModelFamily` 来自模型元数据/价格配置中的显式 family。现有模型名推断只允许用于一次性 backfill 和人工复核，不能作为新 data-plane 决策逻辑。
- 现有 `ChannelOtherSettings.Capabilities` 收敛为 channel capability overlay，不另建平行的渠道能力系统。
- endpoint overlay 使用可选的 `supports_chat_completions` / `supports_responses`；仅显式 `false` 收窄 dialect 基线，缺省不改变老渠道行为，也不作为请求级协议开关。
- 老渠道迁移时按已知 channel type/provider 模板 backfill dialect；不能可靠识别的渠道落到保守 profile，不乐观声明 Responses 等 endpoint。

生效能力固定为：

```text
dialect baseline
  ∩ model-family profile
  ∩ channel capability overlay
  − operational disables
```

合并规则固定为：数值上限取最小值，枚举能力取交集，显式禁用优先；未声明按不支持。channel overlay 和运维配置默认只能收窄能力，不能凭空扩大；扩大能力必须修改 dialect/model profile 并通过 contract tests。合成后的整张快照产生新的 `Revision`。

- **endpoint 可用性建模为 feature**（`feature.EndpointChatCompletions`、`feature.EndpointResponses` 表示原生存在），key 保持两级，不为 endpoint 增加第三维；同一方言两个 endpoint 的 feature 差异记为 `EndpointGaps`（按方言声明，如 DeepSeek Chat 不收 json_schema），planner 据此把请求路由到另一端点，见 [Endpoint gaps and bounded degradation](#endpoint-gaps-and-bounded-degradation)；bridge 可用性由 planner 派生（原生 endpoint 缺失 + 存在无损边 + 请求 feature 全覆盖），不进快照。这直接修正 Cloudflare 误判：`cloudflare_ai_v1` dialect 不声明 `EndpointResponses`，planner 自然选 bridge 路径。
- dialect 决定 wire 层能力（endpoint、stream framing、usage 方言）；model family 决定语义能力与数值约束；单模型只在真实差异时 override 并写明依据；
- 运维临时禁用是 (key, feature) 黑名单，与快照一起原子热换，换后 `Revision` 变化；
- 没声明就是不支持（无 `Unknown` 态）。表的准确性靠"条目少而粗 + codec contract tests"维持；`Evidence`/过期复核机制暂缓（见明确不做），但 `Revision` 必须保留——否则热更、回滚、日志审计和 planner 缓存失效都无从谈起。

现有 [providercap/profile.go](../packages/domain/providercap/profile.go) 的四个 `Supports*` bool 演进为此快照；`IsSupported(apiType, relayFormat)` 的调用方迁移到 `Plan` 检查，签名可保留作过渡壳。

### Feature 清单（首个交付需要的最小集）

- endpoint：chat_completions、responses（原生存在性）；
- 输入：text、image、file、developer role；
- 工具：function、parallel、tool result、web search（hosted）；
- 输出：json_object、json_schema、strict；function tool 的 `strict` 也作为 tool 定义语义保留；
- 推理：effort、summary；
- 采样：temperature、top_p、seed、stop、n、logprobs、max output；
- 生命周期：stream、stream usage；
- `include` 按取值拆分（见拒绝语义），不作为单一 feature；
- 状态类（只用于拒绝）：previous_response、conversation、prompt template。

### Catalog 投影与聚合语义

`/api/models/catalog` 从同一快照投影，多渠道模型的聚合规则：

- token 可访问的渠道中，只要**至少一个**渠道能无损（native 或 lossless bridge）完成该 endpoint，就列为支持；
- planner 按本次请求 feature 选择真正兼容的渠道，catalog 声明与 plan 决策必须一致；
- transient 健康波动不改变"协议支持"；但该 endpoint 的全部兼容渠道被禁用后，应从 token-scoped catalog 消失；
- 管理端额外展示 native/bridged 区分，作为诊断元数据；
- 同一模型无论客户端走哪个协议，计费由同一上游 usage 与价格合同决定。

## RelayPlan

```go
type RelayPlan struct {
    ClientProtocol   Protocol   // {Family, Dialect}，无 Version 字段
    UpstreamProtocol Protocol
    RequestCodec     string
    ResponseEmitter  string
    Native           bool       // false = lossless bridge
    CapabilityRev    string     // 本次决策使用的能力快照版本
    Features         FeatureSet // 本次请求实际使用的
    Warnings         []Issue    // 如 stateless bridge 标记
    ChannelID        int
    UpstreamModel    string
}
```

一经创建不可修改。规划顺序：解析 canonical model → 提取 feature set →（typed semantic override 后重提取）→ 候选渠道能力预筛 → 健康度/优先级选 attempt 渠道 → 生成 plan → 编译 outbound → ParamOverride → wire dialect patch（[`internal/relay/wirepatch`](#wire-dialect-patch-layer)）→ outbound 校验。

## 响应与流式

### 事件 IR

请求 IR 与响应 IR 不复用。响应是**内容事件**序列（`internal/protocol/textgen/event.go`，2026-10-21 修订）：它只说"模型说了什么、按什么顺序"，不带任何一个协议的生命周期。Responses 的 item/content part/sequence_number、Anthropic 的 block、Chat 的 choice 都是各协议 emitter 自己的状态。

```go
type Event struct {
    Kind       EventKind   // start, turn, text, refusal, reasoning_start, reasoning,
                           // reasoning_signature, reasoning_sealed, tool_start,
                           // tool_arguments, tool_done, stop, usage, error
    Text       string      // 分片：回答、拒绝、推理、签名或参数
    ResponseID, Model string; CreatedAt int64   // start
    ItemID     string      // 上游给推理块或调用 item 的 id
    ToolIndex  int; ToolCallID, ToolName string // 调用按上游位置合并
    Stop       StopReason  // end / length / tool / filter
    Usage      *dto.Usage  // 共享用量事实
    Error      *SemanticError
    Sealed     json.RawMessage; SealedBy string // 密封推理，只回传给来源方言
}
```

每个协议有一个 **decoder**（上游 wire → 事件）和一个 **emitter**（事件 → 客户端 wire）；4 个协议 8 件，16 个组合全部由此得到。emitter 是显式状态机，持有 O(活跃 item/tool 数) 状态，自己分配 id、index 和 sequence。Responses emitter 的 terminal event 必须带完整 `output`，所以它保留一份受请求 max-output 约束的装配缓冲；禁止重复缓冲、无界队列或为日志再复制一份完整输出。推理块边界（`reasoning_start`）和密封推理（`reasoning_sealed`）在 IR 里表达，这样 Anthropic 的多段 thinking 和 Responses 的 reasoning item 不需要 emitter 之间互相认识对方的形状。

已落地（流层）：Chat decoder 与 emitter（`codec/openai_chat/stream.go`、`emitter.go`）、Responses decoder 与 emitter（`codec/openai_responses/decoder.go`、`stream.go`）、Anthropic decoder 与 emitter（`codec/anthropic_messages/stream.go`、`emitter.go`），以及把事件装配成整段回复的 `textgen.Collector`（非流式渲染和 emitter 的终态都从它读）。三个协议的 decoder 都有录制 fixture 驱动的测试，跨协议组合（Anthropic→Chat、Anthropic→Responses、Chat→Anthropic、Responses→Chat、Responses→Responses）各有一条端到端测试。

已接入 handler（2026-10-21，Messages hub）：规划器把 OpenAI 形状的客户端（Chat、Responses）在 Anthropic 方言渠道上规划为到 Messages 的 bridge（`FeatureEndpointMessages`，`bridgeOrder`，`messagesBridgeIssue`）；请求侧 `codec/anthropic_messages.Encode` 把 IR 编成 Messages 请求，渠道再按目录策略拟合 thinking（`claude.EncodeBridgedRequest`：`fitBridgedThinking` + `PrepareNativeThinking`）；响应侧 `claude.HubStreamHandler` / `HubHandler` 用 Anthropic decoder 解一次、按客户端协议的 emitter 发出，整段回复走 `Collector` + `openai_chat.Render`。Chat 请求的 OpenRouter 风格 `reasoning.max_tokens` 进 IR 为 `Reasoning.Budget`（feature `reasoning.budget`，Responses 上游不可承载则拒绝）。渠道探测（`channel-test.go`）用同一条 `textgenruntime.Parse` + `PrepareAttempt` 规划，走同一条 bridge。`relay-claude.go` 的 Chat↔Messages 逐对转换器（`RequestOpenAI2ClaudeMessage`、`StreamResponseClaude2OpenAI`、`ResponseClaude2OpenAI`）已删除，只留 `/v1/complete` 的 completion 模式；其 7 个 golden（`codec/anthropic_messages/testdata/golden/`）由 `TestEncodeMatchesLegacyGoldens` 守住。

已接入 handler（2026-10-25，目录拒绝的采样字段）：目录行 `unsupported_params` 列出的采样字段（`temperature`、`top_p`、`top_k`，`ModelPolicy.RefusedSampling`）不发给 Anthropic 方言的上游：`claude.DropRefusedSampling` 在 thinking 拟合之后去掉它们，桥接请求（`EncodeBridgedRequest`）和 Claude 客户端的 native 请求（`ClaudeHelper`）都走这一步，去掉后不补任何值，Messages 接受不带 temperature 的请求，与 thinking 开关无关。与 OpenAI 渠道的 `samplingRefusedWhileReasoning` 不同，这里不看 effort：5.5 代 Haiku 在 thinking 关闭时同样拒绝 temperature 0.2（2026-10-25 实测），所以按行声明一律不发。去掉的每个字段都告诉客户端：`X-Lazu-Warning: sampling_refused:<field>`（每字段一条，追加在规划器的警告之后，`relaycommon.WarnSamplingRefused`），请求详情的 `protocol_warnings` 同样记下；OpenAI 渠道对推理模型丢采样字段时（`samplingRefusedWhileReasoning`，typed 和 native 两条路）也发同一个警告。目录没有该模型的行、或行里没列采样字段时，请求照发，由上游决定，和以前一样。

已接入 handler（2026-10-21，Claude 客户端）：`/v1/messages` 先经 `middleware.ClaudeClientParse` 解析成 IR（`anthropic_messages.Decode`），和 Chat、Responses 一样逐次规划。Anthropic 渠道上是 native；OpenAI 形状的渠道上桥接到 Chat，没有 Chat 端点时桥接到 Responses（`bridgeOrder`）。请求由上游协议的 encoder 编码，`ClaudeHelper` 的桥接分支（`claudeClientBridgeBody`）交给渠道 adaptor；回复由 `openai.ClaudeClientStreamHandler` / `ClaudeClientHandler` 用 Chat 或 Responses decoder 解一次，再经 Anthropic emitter 发出。Gemini 渠道上 Claude 客户端桥接到 Gemini 端点（见下文 Gemini 渠道接入）。

Claude 客户端的映射以真实录制的 Claude Code 请求为准（`testdata/client/claude_code/`）：

- 会话中的 `system` 消息保持原位；带文字的 thinking 进 Chat 的 `reasoning_content`；只有签名、或 redacted 的 thinking 是 Anthropic 的密封推理，对其它厂商无用，桥接时不发，不算有损。
- tool_result 里的图片保留为图片：Chat 放在这组 tool 消息之后的一条 user 消息里，Responses 放进 function_call_output 的内容数组。目录未声明能看图的模型，桥接时把这些图片换成一句说明并加 `X-Lazu-Warning: omitted:tool_result_image`：会话历史里只要有一张图，之后每个请求都会被不能看图的上游拒绝，旧转换把图片当文字塞进 tool 消息，模型同样看不了。用户自己发的图片不变。`is_error` 以 "Error: " 前缀说明。
- `metadata` 原样保留（旧转换也原样转发）：Claude Code 的会话在 `metadata.user_id` 里，agent 会话和路由提示从解析后的请求读它。它不当作 OpenAI 的 `user`。
- Claude 客户端不做降级：native 路径发的是客户端原始字节，Messages 也没有 json_object 可替代；被拒绝的 schema 在发出前拒绝。`thinking: disabled` 只在模型能关闭推理时发 effort none。
- thinking 预算按档位映射为 effort（`textgen.EffortForBudget`，与 `model.EffortBudgetTokens` 反向同表），Chat 和 Responses 同一张表；Chat 客户端的 `reasoning.max_tokens` 到 Responses 也不再拒绝。目录未声明会推理的模型，桥接时不发 thinking（Claude Code 每个请求都带），与旧转换一致。
- `context_management` 只有 `clear_thinking_*` 时是提示性的；其它编辑、`mcp_servers`、Anthropic 自己执行的工具和 `server_tool_use` 历史，桥接时按字段路径拒绝，native 不受影响。
- `diagnostics`（Claude Code 请 Anthropic 解释缓存未命中）是提示性的，只有 Messages 上游会回答，桥接时不发、不拒绝（2026-11-03）。结构化输出 beta 的顶层 `output_format` 与 `output_config.format` 同义，进 IR 的 `Output`，两者都发时以 `output_config.format` 为准。

回退开关 `global.legacy_claude_client_conversion` 和请求方向的旧转换 `ClaudeToOpenAIRequest` 已删除（2026-10-26）：`/v1/messages` 总是解析、规划，OpenAI 和 Gemini 渠道走 Chat 桥接，Anthropic 渠道走 native。旧转换在它做对的用例上的输出存为 `internal/service/testdata/claude_bridge/`，由 `TestClaudeToChatMatchesTheGoldenFiles` 守住。响应方向的 `StreamResponseOpenAI2Claude`、`ResponseOpenAI2Claude` 随 Gemini 渠道接入 codec 一起删除（2026-10-26）。

已接入 handler（2026-10-21，Responses 上游的 Chat 客户端）：`relay_responses.go` 里逐事件拼 Chat chunk 的兼容分支删除，改为 `openai.chatClientResponsesStream`：Responses decoder 解一次，Chat emitter 发出，规则与另两个 hub 相同（首个内容之前什么都不写，之前的失败可重试，之后告知客户端且不重放），计费所需的副作用（内置工具计数、图片生成、finish reason、交换日志）保留，失败帧仍用错误目录的 `streamFailureFrame`。行为变化：内容之前的 `response.failed` 由「写给客户端、不重试」改为可重试（与 native Responses 路径一致）。顺带修正：Responses decoder 对只有 done 事件的 function_call 先发 start；Chat emitter 每个调用的 id 和 name 只写一次，逐段拼接的客户端不会把名字拼成两遍。整段回复仍走 `ResponsesResponseToChat`（它保留 annotations）。

派发统一（2026-10-21）：三个 hub 共用一个流运行器 `channel.RunHubStream`，各自只提供上游 decoder 和计费读的副作用，客户端协议的写出器由 `channel.HubClientFor` 按 plan 选（Chat、Responses、Messages）。运行器统一的规则：首个内容之前什么都不写（start、turn、usage 先扣住）；内容之前的失败按上游的话分类（`channel.FirstEventFailure`，重试还须满足下述统一的未执行证据和次数限制）；之后的失败用错误目录的帧（`channel.StreamFailureFrame`）告诉客户端、结算、不重放；没有 stop 就结束的流按截断处理；读到终止事件就停，不等 provider 的 EOF；每个 hub 都记交换日志。请求侧只剩一个 `relay.BridgeBody`：上游协议的 codec 编码 IR，渠道 adaptor 转换，删禁用字段，打方言补丁；桥接上不再应用原始 `param_override`（类型化的覆盖由规划器作用在 IR 上，其它覆盖在规划时拒绝），桥接到 Chat 流时总是请求 usage，渠道探测走同一个函数。

Gemini codec（2026-10-21，只有 codec，未接入）：`codec/gemini` 有请求 encoder（IR→generateContent，含 systemInstruction、function call/response、tools、toolConfig、responseSchema）、请求 decoder（Gemini 客户端→IR）、流 decoder、流 emitter 和整段 render。Gemini 的 schema 子集（`CleanFunctionParameters`、`CleanResponseSchema`）、usage 映射（`UsageOf`）和参数反转义（`UnescapeArguments`）从渠道移进 codec，渠道调用它们。thought signature 是绑定 `gemini` 方言的密封值：function call 上的签名随 `EventToolStart` 的 `Text`/`SealedBy` 走，文本上的签名是 `EventReasoningSignature`，只回到 Gemini。渠道策略（safety settings、按模型的 thinking、图片张数上限、response modalities）留在渠道。三个旧转换器接入前各由活的差分测试守住，接入时改为 golden（见下）。旧的流式回复转换器把 function call 的参数片段当成多个 functionCall 发出、丢掉推理，codec 的 emitter 不以它为准：一个调用结束时整体发出一次。

Gemini 渠道接入（2026-10-26）：gemini 方言的快照带 `FeatureEndpointGemini`，规划器把 Chat、Responses、Claude 客户端在 Gemini 渠道上规划为到 Gemini 端点的 bridge（`bridgeOrder`，`geminiBridgeIssue`：按 id 引用的文件拒绝，Chat 客户端沿用旧路径的宽松，其他客户端按到 Chat 的规则判断）。请求侧 `gemini.EncodeBridgedRequest` 用 codec 编码，再加渠道策略：媒体 URL 取回内联、图片张数上限、response modalities、safety settings，以及 thinking——`extra_body.google.thinking_config` 照旧接受，否则目录为模型列出的 effort 映射为 `thinkingLevel`、budget 映射为 `thinkingBudget`，并返回思考内容。没有规划的 Chat 请求（`ConvertOpenAIRequest`）也先解码成 IR 再走同一个函数。响应侧 `bridgedStreamHandler` / `bridgedHandler` 用 Gemini decoder 解一次，按客户端协议发出；上游没报输出用量且回复带内联媒体时，用量按 Gemini 的规则估算（`HubStream.Settle`：每张图 258，音频按时长），不把 data URL 当文本计。Chat 客户端的 function call thought signature 经 `extra_content.google.thought_signature` 往返：回复中写在调用的首个分片，历史里读回 `InputItem.Opaque`。旧的 `CovertGemini2OpenAI`、`GeminiChatStreamHandler` / `GeminiChatHandler`、thinking adapter（`gemini.thinking_adapter_*` 设置与 `-thinking` 后缀）一起删除；旧转换器在它做对的用例上的输出存为 `channel/gemini/testdata/chat_to_gemini/`，由 `TestBridgedChatToGeminiMatchesTheGoldenFiles` 守住。旧的流式回复把 function call 的参数片段拆成多个调用、丢掉推理，新路径整体发出调用并返回推理。

Gemini 客户端接入（2026-10-26）：`/v1beta/models/{model}:generateContent`（及 `/v1` 和 `streamGenerateContent`）先经 `middleware.GeminiClientParse` 解析成 IR（`runtime.ParseGemini`：模型和是否流式取自 URL），同一路由上的 embedContent 等动作不解析。规划与其他客户端相同：Gemini 渠道上是 native，上游拿到客户端自己的请求；其他渠道按 Chat、Responses、Messages 的顺序桥接（`bridgeOrder`），请求由上游协议的 encoder 编码（`GeminiHelper` → `BridgeBody`），回复由 hub 用 Gemini emitter 写出（`geminiHubClient`，整段回复 `gemini.Render`）。Gemini 客户端两条特有规则：`includeThoughts` 到 Chat 上游不拒（上游有推理就以 `reasoning_content` 返回，再成为 thought 部分）；最近一条用户消息之后带 thought signature 的请求不桥接（`geminiCurrentTurnSignature`），这一轮留在 Gemini 上游，已结束轮次的签名在其他厂商处没有意义，丢弃。解码器读 `parametersJsonSchema`（Gemini CLI 用它代替 `parameters`），旧转换器把这些工具的 schema 丢了。`internal/service/convert.go` 的 Gemini↔Chat 转换器、OpenAI adaptor 的 `ConvertGeminiRequest` 和 OpenAI handler 里的 Gemini 分支已删除；旧转换器在它做对的用例上的输出存为 `internal/service/testdata/gemini_to_chat/`（另加录下的 gemini-cli 请求，它的 golden 是新路径的输出）和 `internal/service/testdata/chat_to_gemini_reply/`。旧的流式回复把 function call 拆成多个 `functionCall` 发出并丢掉推理，新路径一次发出完整调用；Gemini 客户端看到的错误仍是 OpenAI 形状，和接入前一样。

### 上游流式与客户交付（2026-12-16）

客户协议、`stream` 选择和请求 IR 在入口确定。协议规划先选定原生或桥接路径。每次实际发送前，`channel.planAggregation` 再根据该次渠道、实际模型、协议对、方言、功能、请求大小和稳定分组决定是否改写出站副本。未声明的特性、有损降级、状态续轮、不透明扩展和服务端工具均保留原路径。不得以模型前缀推测能力。配置与逐组回退见 [GATEWAY.md](GATEWAY.md#delivery-plans)。

| 客户交付 | 收到上游 JSON | 收到上游 SSE |
| --- | --- | --- |
| 一次 JSON | 同一份响应走原有校验和计费 | 已准入的组合交给上游协议的 assembler，完成后才走原有整段交付。未准入的异常流按协议失败 |
| 实时 SSE | 校验整段后生成同协议事件，不把本地分帧计入 TTFT 或输出速度 | 实时解码写出。可旁路验证同一份流，旁路无写回和结算权 |

读取器识别状态与有界前缀，恢复预读字节。空行、注释、角色、usage 和心跳均不能代替有效内容。聚合保留协议原有的 ID、候选、签名、参数、引用、停止原因与尾部用量。只有客户输出器能提交状态、SSE 头和 Flush。上游开始生成后，即使客户还没收到任何字节，也禁止再次生成。入口协议决定对客错误格式，采购证据保留原始状态。

`internal/relay/channel/aggregation_test.go` 用四组录制的上游事件和故障样本验证结果。`internal/router/delivery_integration_test.go` 贯通 HTTP、交付、扣费和四处正文。增加适用范围前，按功能和协议方向验证下一轮历史能被对应 SDK 消费。

### 流式不变量（fixture 必须逐条覆盖）

- sequence 单调递增；response/item/content/tool call ID 全流稳定；
- added 先于首个 delta，done 晚于末个 delta；content_part added/done 成对；
- function arguments 分片不与文本 delta 混流；
- terminal event（completed/incomplete/failed）恰好一次，incomplete 必须带原因；
- 末 chunk 单独出现的 usage 必须并入同一 UsageFact；
- 客户端取消立刻取消上游 context；
- 已向客户端发出响应字节后禁止切换渠道重试；
- bounded buffer + 背压，慢客户端不得无限占用内存。

### 流中错误

header 未发出：普通 HTTP 错误。header 已发出：按客户端协议发合法 terminal error event、结束流、不重试，按是否已有可信 upstream usage 结算或退款。

## 拒绝语义与边界情况

### 转换错误不是渠道错误

本地无法转换 → 调用上游前返回 400。不消耗重试、不触发 auto-ban、不计入上游 5xx 与健康度、不包装成 502。上游 400 也**不是**"换个协议再试"的信号。

错误格式：

```json
{
  "error": {
    "type": "unsupported_feature",
    "code": "protocol_bridge_unsupported",
    "param": "previous_response_id",
    "message": "The selected route uses a stateless chat-completions upstream and cannot preserve previous_response_id.",
    "request_id": "req_..."
  }
}
```

### `store`：三态处理

Responses API 的 `store` 默认为 true；bridge 路径按取值区分，而不是一刀切：

| 请求取值 | bridge 路径行为 |
| --- | --- |
| `store: false` | 正常接受（bridge 本就无状态） |
| 未提供（SDK 默认） | 接受，request detail 标记 `stateless_bridge`，保证官方 SDK 默认请求可用 |
| 显式 `store: true` | 400 `unsupported_feature`——用户明确要求持久化而 bridge 无法提供；现在拒绝好过"稍后按 response id 取回"时静默失败 |

理由：一刀切 400 会打死所有 SDK 默认请求；一刀切 no-op 则改变了 OpenAI 字段语义、把显式意图静默吞掉。三态同时满足兼容性与「不能保真就明确拒绝」边界。native 路径 `store` 原样透传。

**Warning 载体**：`X-Lazu-Warning` 响应头 + request detail；不向标准 OpenAI response body 新增字段。实现时同步 OpenAPI、public API docs、Lazu API skill 和 CORS exposed headers，确保浏览器客户端可读取该 header。

### `include`：按取值拆 feature

`include` 不作为整体拒绝。各取值是不同 feature：`reasoning.encrypted_content` 在 bridge 路径 400；其余取值逐个判定可映射或拒绝，进能力快照与 contract tests。

### 其余 stateful 与 hosted

- `previous_response_id`、`conversation`、prompt template：bridge 路径 400；
- hosted tools：只有上游原生支持才声明支持；不得把 hosted tool 改写成 function tool 假装等价；
- Chat 的 `tools` 中显式声明的 `web_search` 和 `web_search_preview` 原样交给 Responses，按实际完成的搜索计数。搜索由上游执行，无需客户端续传推理状态。混合使用函数工具或带有函数调用历史时仍检查续传限制。若无法无损桥接或只有 Chat 端点，保留原生 Chat 路径。`web_search_options` 不自动转换；
- reasoning：只转换协议明确公开的内容（effort、summary、可见文本）；opaque item/signature 绑定来源 dialect，禁止跨 provider 转发；不承诺迁移隐藏思维链。

### 未知字段：跨协议一律 400

- 同协议：经 `Raw` 保留 round-trip（延续现有 `mergeUnknownResponsesFields` 行为，受 allowlist 与大小限制约束）；
- 跨协议：无法安全推断含义，400。代价是上游发布新字段后 bridge 路径需 Lazu 声明才可用（native 路径不受影响）——接受此代价，换取不静默改语义。
- 已声明的厂商字段不是未知字段（2026-10-21）：Anthropic 的 prompt-caching 标记（请求级、system 段、内容段、工具上的 `cache_control`）与 `speed` 档位经 Chat 送来时进 IR（`textgen.VendorOptions`、各项的 `CacheControl`），Messages encoder 原样写出，native 路径仍是透传。到其它协议的 bridge 上两者不同：`cache_control` 是提示性的，只影响成本、不影响模型输出，lazu 服务的 OpenAI 兼容接口都自行缓存，所以直接丢弃，不算有损；`speed` 改变请求的服务方式，按字段路径拒绝（`FeatureAnthropicOptions`，只用于命名拒绝，不参与能力声明）。旧的 Chat→Claude 转换器本就转发这些字段；删除它不能让它们变成 400。

## Usage 与计费

- provider raw usage 是首选事实，映射进现有 `UsageFact` 后再投影为客户端协议的 usage 输出；协议转换不改变账单。
- token 预估从入口 DTO 的 `ParseInput` 简化路径迁到 IR 规范化结果（文件、图片、tool schema、多段 content 同一遍提供给限流与预扣费）。**迁移期双算对比**，确认预扣差异可解释后再切换。
- 缺 usage 时的本地估算标记 estimated，遵循现有失败/退款合同。

## 可观测性

每请求记录（不含密钥与默认完整 payload）：client/upstream protocol、native/bridge、capability revision、feature set、warnings、conversion error 分类、planning/compile/TTFB/流转换耗时、UsageFact 来源。

指标：`protocol_plan_total{native|bridge}`、`protocol_conversion_failures_total`、`protocol_unsupported_total{feature}`、`protocol_stream_event_duration`。转换失败不进渠道健康率。管理后台请求详情展示转换摘要（plan、warnings、拒绝原因、能力版本）。

## 性能

工程目标（benchmark 校准，非 SLA）：协议 DTO/IR 只解码一次（pre-routing parse 是唯一协议解码点）；bridge 编译 P95 < 2ms；SSE 单事件转换 P95 < 100µs；无按 payload 大小的多余完整拷贝；能力快照只读 + 原子指针热换。

不做 raw-body identity 快速路径：现有链路本就全量解析，先保正确性；若 benchmark 显示同协议路径成为瓶颈，再作为独立优化立项（届时必须过 disabled fields、model mapping、隐私策略的安全审查）。

## 测试策略

1. **Golden baseline 先行**：把现有转换函数与测试固化为版本化 fixture，任何迁移不得改变既有正确行为。
2. **Codec contract fixtures**（每协议、版本化）：wire→IR、IR→wire、事件流→IR→客户端流；显式零值 vs 未提供；未知字段；malformed union；边界尺寸。
3. **无损 round-trip 属性测试**：对声明无损的 feature 验证 `wire A → IR → wire B → IR` 语义等价；event 序列恒满足状态机不变量；未知字段不跨 provider 泄漏；converter 不 panic、不产生重复 ID。
4. **能力快照 contract tests**：每个 (dialect, model family) 断言生效 feature set 与约束，防止表失真。
5. **E2E**（CF Kimi K2.6 + 一个原生 OpenAI 渠道）：Chat/Responses × stream/non-stream × tools/structured output；usage、钱包、请求详情；重试到不同 dialect 从原始 IR 重规划；客户端取消；不支持 feature 的稳定 400；store 三态行为。

测试矩阵按 feature class 组织，不做模型×参数笛卡尔积。

## 交付方式

「一次做完」= **一个完整项目、一个 PR**。原先列出的 6 项不是 6 个 PR，而是同一 PR 内的检查点；旧路径不跨 PR 长期并存。为控制风险，该 PR 按三个内部 checkpoint 实施和验证，但只在全部验收通过后一次提交评审：

1. **合同与内核**：固化 golden fixtures；落地 textgen IR、feature/参数表、能力身份/快照/backfill；实现 Chat/Responses 非流式 codec。
2. **流式与编排集成**：完成双向 SSE 状态机；接入 pre-routing parse、能力预筛、catalog 聚合、每 attempt 重规划；迁移现有 Chat→Responses；接入 UsageFact、指标与 request detail。
3. **验证与清理**：完成真实 Chat/Responses × stream/non-stream E2E、钱包/计费/取消/retry 验证；确认无回归后删除 `ResponsesFirstForChatEnabled`、`ResponsesCompatForChat`、`TextHelper` 的 RelayMode/URL 临时修改及相关兼容分支。

回滚单位是整个 PR/commit，不依赖继续保留旧 feature flag；这避免两套协议决策同时存在，也符合本次只交付一个 PR 的约束。

### 验收标准

- CF Kimi K2.6 同时通过 `/v1/chat/completions` 与 `/v1/responses` 正常访问，无渠道级协议开关；渠道实际打到 `/v1/chat/completions`（Cloudflare 不再被误判为原生 Responses）；
- 官方 SDK 默认参数可用；`store` 三态行为符合决策；
- 显式零值、未知字段、tool call ID、stream sequence（含 content_part 与 incomplete 终态）不丢失不重复；
- `previous_response_id` 等不可保真功能在上游调用前返回稳定 400；
- 转换失败不触发 auto-ban、不进上游健康失败指标；
- 重试到不同 dialect 时从原始 IR 重新规划，无上一 attempt 的状态残留；
- Chat 与 Responses 对同一次上游 usage 产生一致账单；
- catalog 展示的 endpoint 能力与实际 plan 决策一致（含多渠道聚合语义）；
- 旧 flag 与兼容分支已删除。

## 决策记录

定稿时确定的关键决策，便于回溯（详细理由见各对应章节）：

| 事项 | 裁决 |
| --- | --- |
| 执行与交付 | 每次发送独立决策。`IsStream` 只反映客户选择，`UpstreamStreaming()` 决定上游传输，实际格式以回包为准 |
| 生成重放 | 全链路共用一次额外发送预算，仅明确未执行且可安全重放的文本可用。媒体提交后禁重发 |
| `store` 在 bridge 路径 | 三态：false 接受；缺省接受 + request detail 标记；显式 true → 400 |
| Warning 载体 | `X-Lazu-Warning` 头 + request detail，不改标准 body |
| 跨协议未知字段 | 一律 400，接受"新字段需声明"的跟进成本 |
| Catalog 聚合 | ≥1 个无损渠道即列为支持；全禁用则从 token-scoped catalog 消失；管理端展示 native/bridged |
| 交付方式 | 完整项目 + 1 个 PR；3 个 checkpoint/原 6 项仅作内部验证清单；旧 flag 在该 PR 内删除 |
| 能力快照 | 显式 Dialect/ModelFamily + 现有 channel overlay；Features + Constraints + Revision；endpoint 建模为 feature |
| 事件 IR | 补全 ResponseID/ItemIndex/Status/content_part 生命周期/incomplete reason/metadata |
| ParamOverride | 拆 typed semantic override（规划前）与 wire dialect patch（编译后），迁移前盘点存量 |
| 路由接入点 | textgen 专属 pre-routing parse；Responses 在 file dereference 后、Distribute 前；协议 IR 只解码一次 |
| `include` | 按取值拆 feature，逐个判定 |
| web search 映射 | 显式搜索工具可无损桥接到 Responses，`web_search_options` 留在 Chat |
| 文档归宿 | 实现稳定后收敛为 ADR，保留 trade-off 历史，不删除 |

## 明确不做（及恢复条件）

| 项 | 状态 | 恢复条件 |
| --- | --- | --- |
| Claude/Gemini codec 迁移 | 推迟 | IR v1 先用其真实 fixture 验证后冻结；bridge 稳定后单独迁移 codec，届时收敛 adaptor 的 Convert* 接口 |
| lossy 显式放行（token/workspace policy） | 2026-10-20 部分放开 | 不做通用放行；只做有界降级注册表（固定规则、具名、带来源与测试、仅对渠道**已知**不支持的 feature 生效）加按端点的能力缺口路由，见 [Endpoint gaps and bounded degradation](#endpoint-gaps-and-bounded-degradation) |
| 状态模拟（ResponseStateStore） | 不做 | 明确客户需求 + 独立的存储/加密/保留期/租户隔离设计，单独 ADR |
| hosted tool 网关运行时 | 不做 | 产品层面决定做 tool 执行环境时 |
| planner 数值成本函数 | 不做 | 出现 >2 条候选路径需要权衡时（预计不会） |
| identity raw-body 快速路径 | 不做 | benchmark 证明同协议路径是瓶颈 |
| Capability Evidence/过期复核 | 不做（Revision 保留） | 能力表出现第三方/自动化来源时 |
| ProtocolID.Version | 不做 | 某协议真的发布不兼容版本时，在 codec 层加 |
| 通用 JSON 转换 DSL | 不做 | 永不（typed codec 是长期答案） |

## 文档生命周期

本文档是实现基线。实现合入并稳定后，收敛为 ADR（保留决策与 trade-off 历史），操作性内容沉淀到 `docs/request-lifecycle-contract.md` 与代码注释；本工作稿届时移除。

## 历史背景：2026-09-01 实现前现状与根因

以下记录设计提出时的问题，不代表当前分支仍有这些缺陷。

实现前的双向覆盖矩阵：

| 客户端协议 | 上游协议 | 现状 |
| --- | --- | --- |
| Chat | Chat | 正常主路径 |
| Chat | Responses | 已实现（`ResponsesFirstForChatEnabled` flag），能力覆盖有限 |
| Responses | Responses | 原生透传 |
| Responses | Chat | **未实现**（Kimi/CF 需要的方向） |

三个已确认的结构性问题，本设计必须一并解决，不允许旁挂修补：

1. **Cloudflare 被误判为原生支持 Responses。** CF Workers AI 以 `ChannelTypeOpenAI` 接入，[providercap](../packages/domain/providercap/profile.go) 里 `APITypeOpenAI.SupportsResponses = true` 一刀切，导致 Chat-only 方言被送往不存在的 `/responses`。这是 Kimi `/v1/responses` 不通的根因——不是缺转换器，而是能力判断的粒度错了。禁止用 `if cloudflare` 特例修补。
2. **兼容路径污染共享可变状态。** [compatible_handler.go](../internal/relay/compatible_handler.go) 的 Responses-first 分支直接改 `info.RelayMode`、`info.RequestURLPath`、`info.ResponsesCompatForChat`；上游调用已发出后再遇到可重试错误时不会恢复，下一个 attempt 复用同一 `RelayInfo`，可能带着上一次的决策走错 handler。「每 attempt 不可变 RelayPlan」是在修这个现存正确性风险，不是架构洁癖。
3. **协议语义散落三层**：service 转换函数、adaptor `Convert*Request`、response handler 兼容分支 + `RelayInfo` 标志 + `shouldUseResponsesFirstForChat` 的模型/参数判断。只补 Responses→Chat 会制造第二套决策与第二套流式状态，必须收敛编排层。

---

## Endpoint gaps and bounded degradation

Status: Accepted (2026-10-20). Amends the "lossy 显式放行 → 不做" row of
[核心架构](#lazu-协议转换设计基线):
the operator decided that a short, named, tested list of stand-ins is better
than a 400 for the two structured-output cases below. Everything else that
document says about refusing still holds.

### The problem it solves

A client sends a Chat Completions request with `response_format: json_schema`
to a channel whose Chat API takes `text | json_object` only (DeepSeek). Before
this change the planner saw a native Chat endpoint, sent the request as it
was, and the vendor answered 400. The model catalog could not express the
difference: `supports_response_schema` is one flag per model, and DeepSeek's
Responses API *does* take the schema.

### Two mechanisms, in order

#### 1. Endpoint gaps: route around a known gap

`CapabilitySnapshot.EndpointGaps` lists, per native endpoint, the features the
dialect's endpoint does not carry. It is a fact about the vendor's wire,
declared once per dialect in `packages/domain/providercap`
(`dialectEndpointGaps`), never about a model:

| Dialect | Endpoint | Gap |
| --- | --- | --- |
| `deepseek` | Chat Completions | `output.json_schema`, `output.json_schema.strict` |
| `anthropic` | Messages | `output.json_object` (Messages constrains output through a JSON schema only; structured-outputs doc, 2026-10-25) |

The planner (`textgen.PlanAttempt`) keeps native as the default. When the
request uses a feature the native endpoint lacks and the other endpoint
carries it, it plans the existing one-hop bridge to that endpoint, with every
bridge rule unchanged (reasoning state across tool calls still refuses the
Chat→Responses bridge). The plan carries the warning
`endpoint_bridge:<feature>`. If no lossless route exists, the request is
refused with the feature ID and field path, as before. A dialect with one
endpoint (Anthropic) has nowhere to route to: its gap makes the feature
unsupported on the channel, where only mechanism 2 can stand in.

Gaps are part of the snapshot `Revision`. `FeaturesOn(endpoint)` and
`UnsupportedEverywhere(required)` are the two readers.

#### 2. Bounded degradation: stand in for what no endpoint carries

`textgen.Degradations` (`internal/protocol/textgen/degrade.go`) is the
registry. A rule stands in for exactly one feature, and only when the channel
is **known** not to carry it anywhere:

- the operator denied it on the channel (`capabilities.supports_json_schema:
  false`, the new overlay flag), or
- it is gapped on every native endpoint the channel has.

Unknown is not unsupported: a model row that simply lacks a flag never
triggers a rule. The provider's own refusal reaches the client, as before.

| ID | Stands in for | What the client gets |
| --- | --- | --- |
| `json_schema_to_json_object` | `output.json_schema` | `json_object`, with the schema stated at the end of the instructions; only when some endpoint of the channel takes `json_object` |
| `json_schema_to_instruction` | `output.json_schema` | no format field; the schema stated in the instructions |
| `json_object_to_instruction` | `output.json_object` | no format field; "respond with a single JSON object" stated at the end of the instructions. A Chat client's `response_format: json_object` to a Claude model goes this way (before 2026-10-25 the Messages bridge refused it) |

Rules run in `runtime.PrepareAttempt`, before the upstream call, on a clone
of the immutable request; the caller's request never changes. Because they
run pre-flight, no retry-after-bytes question arises. Each applied rule adds
`degraded:<id>` to the plan's warnings, which reach the client in
`X-Lazu-Warning` (every warning, comma separated), the request detail
(`protocol_warnings`) and the hot-path counter `protocol.degraded.<id>`,
counted once for the attempt the controller chooses (routing plans every
candidate, so the counter is not in `PrepareAttempt`).

Three consequences of a plan being degraded:

- **It is sent from the IR.** The client's wire still carries the feature the
  rule stood in for, so a degraded plan never takes the native body path or
  pass-through: the handler encodes the degraded IR (`degradedChatRequest`,
  and `openai_responses.Encode` for Responses) and merges back only the
  client's top-level fields the IR records as unknown. A request with a
  nested field the IR does not model would lose it in that encoding, so it is
  not degraded at all and the denial stands.
- **It ranks below every lossless route.** Routing takes lossless native
  candidates first, then lossless bridges, and a degraded candidate only
  when neither exists (`RelayPlan.Degraded`).
- **It is scoped to its feature.** `supports_json_schema: false` denies the
  response-format schema only; a strict function tool raises the shared
  strict marker and is not affected.

### What this is not

- **Not learning.** Nothing here reads a vendor's 400 and remembers it.
  magpie's `unfit` memo does that for one user; on a multi-tenant gateway a
  memo keyed on provider+model that any tenant's request can poison is not a
  compatibility mechanism. A new gap or rule is a reviewed change with a
  source.
- **Not a general lossy mode.** Adding a rule means: one feature, one ID, a
  reason, a source link, a case in `TestDegradationRegistryIsComplete`
  (which fails on a rule without one), and a row in this table.
- **Not a catalog change.** The catalog's endpoint projection still answers
  "which endpoints serve this model"; gaps are feature-level within an
  endpoint and do not alter it.

### Adding a gap or a rule

1. Gap: add the dialect → endpoint → features row to `dialectEndpointGaps`
   with the vendor document and date in the comment; a planner test showing
   the routed and the refused case.
2. Rule: add a `DegradationRule` to `Degradations`, a case to
   `TestDegradationRegistryIsComplete`, a behaviour test, and a row above.
3. Say in the PR which warning string the client will see.

Rule: AGENTS.md, Protocol Layer 5.

---

## Wire dialect patch layer

Package: `internal/relay/wirepatch`. Rule: [AGENTS.md › Engineering Rules › Protocol Layer, rule 6](../AGENTS.md#protocol-layer). Design baseline: [渠道 ParamOverride 分为两层](#渠道-paramoverride-分为两层).

### What it is

A vendor sometimes rejects or mangles a body that is valid for the protocol it
claims to speak. That branch is the shape of the world, not of our code
(Principle 3), so it cannot be deleted, but it can be confined: it lives in
exactly one layer, under a name, with a source link and a regression test.
That layer is the wire dialect patch layer. Codecs convert protocols; channel
adaptors do transport; neither contains a vendor conditional.

### Position in the pipeline

```text
plan attempt
  → codec compiles the outbound body
  → RemoveDisabledFields
  → operator ParamOverride            (ApplyParamOverride, raw JSON)
  → wire dialect patch                (wirepatch.Apply(dialect, body))   ← here
  → outbound validation / transport
```

The hook is one marked line on each outbound path (a handler with two
compile paths has two), directly after ParamOverride where there is one, so
it runs exactly once per attempt and also covers bytes the operator
introduced:

- `internal/relay/channel/openai/native_request.go` (`ConvertNativeRequest`,
  the byte-preserving path every OpenAI-family channel takes; its result is
  cached per channel in `NativeBodyCache`, so retries on the same channel do
  not re-run it)
- `internal/relay/compatible_handler.go` (DTO conversion branch)
- `internal/relay/responses_handler.go` (DTO conversion branch, and the
  `bridgeToChat` branch a Responses client takes to a Chat-only vendor such
  as DeepSeek)
- `internal/relay/claude_handler.go`
- `internal/relay/gemini_handler.go`

Pass-through bodies are not patched: that setting means "send my bytes". The
`bridgeToResponses` branch in the compatible handler (a Chat client to a
Responses-only vendor) applies no ParamOverride today and carries no hook; no
registered patch targets a Responses-only dialect yet, and adding one there is
a one-line change at the same position.

The dialect is resolved by `wirepatch.ResolveDialect(info)`: the plan's
`UpstreamProtocol.Dialect` when an attempt was planned, otherwise the
channel's configured `protocol_dialect` normalised for its API type
(`providercap.NormalizeDialect`). A relay info without a channel yields "" and
the layer is a no-op.

### What a patch may do

- Fix provider wire shape: an escape the vendor's validator rejects, a field
  name the vendor reads under another key, a URL dialect.
- Return the body **unchanged, as the same slice**, when nothing matches, and
  otherwise splice only the affected bytes (gjson offsets), never re-encode
  the whole document. The bytes outside the quirk, and with them the prompt
  cache prefix, must stay identical.

A patch must not change the model, add a feature the plan did not approve, or
move tool-execution responsibility. Those are planning decisions and belong
before the body is compiled.

### Adding a quirk

A quirk is a registered `Patch` with all of:

| Field | Meaning |
| --- | --- |
| `ID` | stable snake_case name; the PR, the test and any request detail refer to it |
| `Dialects` | the `providercap.Dialect*` values it runs for |
| `Reason` | one line: what the vendor rejects or mangles without it |
| `Source` | a link to the evidence: vendor doc, issue, request ID, reference implementation |
| `Apply` | `func(body []byte, ctx Context) []byte` |

plus one regression test named after the ID in `internal/relay/wirepatch`.
`TestRegistryEntriesAreNamedJustifiedAndSourced` fails on an entry that is
missing any field or targets a dialect `NormalizeDialect` can never produce
(such a patch would never run, which Principle 7 forbids). If the vendor has no
dialect yet, add one: the constant in `packages/domain/providercap/profile.go`,
`NormalizeDialect`, the Chat-bridge list in `internal/protocol/textgen/plan.go`,
the legacy inference in `internal/model/protocol_capability_migration.go`, and
the console's dialect select and URL inference under `apps/web/src`.

### Registered quirks

| ID | Dialects | Reason | Source |
| --- | --- | --- | --- |
| `deepseek_tool_patterns` | `deepseek` | DeepSeek's schema validator rejects the ECMAScript null escape `\0` inside tool JSON-schema `pattern` fields ("Invalid schema for function ... is not a 'regex'"); `\u0000` is accepted. Rewritten in place under `tools[].function.parameters` (Chat) and `tools[].parameters` (Responses), following `properties`, `$defs`, `items` and the combinators; descriptions, enum values and anything outside `tools` are untouched. | [magpie `deepseek_schema.go`](https://github.com/yetone/magpie/blob/main/internal/gateway/deepseek_schema.go) (MIT) |


### 加密归档的分片与恢复

启用 packed 后，`LAZU_CAPTURE_PACK_MINUTES` 默认 1440（1–1440），`LAZU_CAPTURE_PACK_MIB` 默认 512（1–512）。本地写入仍按秒提交。到达目标大小、最长时长、UTC 日期边界、条目保护阈值或磁盘压力阈值后封包。最后一批数据与加密索引会令实际文件略大于目标值。进程重启沿用持久化目录，主机丢失时尚未发布的数据无法从远端恢复。

封包后追加独立认证的索引页和版本 3 的页目录。小索引仍使用原来的单页格式。正常读取按本地目录定位数据页，恢复时按顺序验证索引、偏移和总条目数。恢复只在隔离的空目录中使用原密钥进行。旧二进制无法恢复分页目录，发布后回退须保留支持分页读取的版本。

`LAZU_CAPTURE_INPUT_FILES=true` 可将 packed 请求中识别出的规范 Base64 图片、音视频和 PDF 提取为独立加密对象。位置和顺序保留在扁平引用列表中，内容标识按项目（无项目时按用户）和 UTC 日期隔离。未识别的请求字段保留可还原字节，不主动下载远端 URL。分片依赖的输入文件须先上传并校验。对象路径为 `media/inputs/YYYY-MM-DD/xx/<digest>.bin`，与请求分片使用相同的按日过期窗口。停写时可关闭开关，读取及清理仍须使用支持该格式的版本。

生成接口只存响应摘要及受管文件元数据。混合响应命中内联媒体标记时整条响应仅保留摘要，包括异常流。管理员主动预览会触发一次有审计记录的请求正文导出，校验后在浏览器本地解析。预览限定 16 MiB 内的请求及前 12 个受支持的内联图片，完整还原请导出。
