<!-- Lazu · Lazu — 開源 AI 閘道：原生接入程式設計 Agent、圖像與影片模型 · https://lazu.ai/zh-TW/ -->

# 一個帳戶，呼叫全端前沿模型。

內建帳本與單卡影片推論加速的開源 AI 閘道。以原生協定直連 Claude、GPT、Gemini、MiniMax-H3、Veo 與 Seedance，內建工作階段快取鎖定、按 Key 硬預算上限、逐筆帳單與可重現的單卡影片加速評測。

## 專為多輪程式設計 Agent 解決的兩件事

- **同一個工作階段，不半路換帳號** — 提示詞快取和推理簽章都綁在上游帳號上。同一工作階段固定送往上一輪成功的上游，快取不重付、思考不中斷。
- **百次呼叫收成一列，超額即停** — Claude Code、Codex 同一任務的請求與子 Agent 自動歸組；沒有工作階段 ID 的依 Key 與日期彙總，觸頂前直接攔截。

## 不改寫請求，每筆帳可自查

- **四種原生協定，不默默刪參數** — 原樣透傳 Prompt Caching、思考區塊與工具呼叫；遇到上游不支援的參數，呼叫上游前直接回傳點名的 400。
- **每筆請求帶 Request-Id 可自查** — 逐行列出輸入、快取讀取與輸出 token，發出請求的 Key 本身可查明細，並附不列印提示詞的離線對帳腳本。
- **穩定線與 Agent 專線界線清楚** — 正式環境程式走官方穩定線；程式設計 Agent 可選成本更低的訂閱池專線，波動時不會悄悄切回穩定線計費。

## 圖像與影片，共用同一個餘額

提交時預留，成功按實際退差，失敗無產出全額退回。

- 01 · 提交預留: 回傳 202，鎖定最高費用
- 02 · 進度追蹤: ?wait=60 或 SSE 即時串流
- 03 · 退差或全退: ● 成功退差，失敗實扣 $0

## 改一個位址，接上常用工具

- [Claude Code](https://lazu.ai/docs/zh-TW/integrations/claude-code) (/v1/messages)
- [Codex CLI](https://lazu.ai/docs/zh-TW/integrations/codex) (/v1/responses)
- [OpenCode](https://lazu.ai/docs/zh-TW/integrations/opencode) (多協定)
- [Goose](https://lazu.ai/docs/zh-TW/integrations/goose) (OpenAI 相容)
- [cc-connect](https://lazu.ai/docs/zh-TW/integrations/cc-connect) (內建預設)
- Python SDK (官方直用)
- TypeScript SDK (官方直用)
- Cursor / Cline / cURL (/v1/models)

## 與其他 LLM 閘道的差別

| 專案        | 形態                                 | 定位             | 預算與攔截                   | 用量與工作階段                       | 授權                          |
| ----------- | ------------------------------------ | ---------------- | ---------------------------- | ------------------------------------ | ----------------------------- |
| Lazu · 本站 | Go 閘道 + 帳本 + 控制台，一套 Docker | 團隊與多輪 Agent | 呼叫前預留攔截；影片失敗全退 | 固定上游；工作階段歸組；上游實報明細 | AGPL-3.0                      |
| LiteLLM     | Python 閘道 + SDK                    | 平台團隊         | 超過 max_budget 攔截         | 花費日誌；部分屬企業版               | MIT / enterprise              |
| New API     | Go 閘道 + 控制台                     | 多使用者營運     | 403 額度不足                 | 稽核日誌與核算                       | AGPL-3.0 附署名               |
| One API     | Go 閘道 + 控制台                     | OpenAI 自架      | 403 額度不足                 | 額度明細                             | MIT 附署名；2025-02 後無更新  |
| Bifrost     | Go 閘道 + 介面                       | 平台團隊         | 402 budget_exceeded          | 日誌與 Prometheus                    | Apache-2.0                    |
| Portkey     | TypeScript 閘道                      | 應用程式開發者   | 企業版 Key 過期              | 本機日誌；依方案保留                 | MIT；2026-05 後無提交         |
| Helicone    | 觀測平台 + 閘道                      | AI 工程師        | 依時間窗限流                 | 費用、延遲與 token                   | Apache-2.0                    |
| Kong AI     | Kong 外掛                            | Kong 企業        | 超限後攔下一個請求           | Kong 計量                            | 核心 Apache-2.0；企業外掛閉源 |
| OpenRouter  | 僅雲端服務                           | 免維運開發者     | 子 Key 上限拒絕              | 活動頁與查費介面                     | 閉源                          |

**怎麼選：**需要替人和 Agent 管帳戶、保住工作階段快取並留下上游實報明帳，選 Lazu；只要 Python SDK 看 LiteLLM，已在跑 Kong 看 Kong AI，只做日誌追蹤看 Helicone。

## 註冊免綁卡，按量預付無月費

開箱即用，依實際用量即時扣費；支援支付寶與 Visa/Mastercard 線上儲值，隨時在控制台查看每筆帳單。

## 完整開源，一套 Docker 自架

閘道、帳本、控制台與文件站全部開源在 GitHub。支援在自有伺服器一鍵部署，請求與日誌完全留在內網。 https://github.com/lazu-ai/lazu

## 原生協定與按 Key 預算契約

- Anthropic Messages: `https://api.lazu.ai/v1/messages`
- OpenAI Responses: `https://api.lazu.ai/v1/responses`
- OpenAI Chat Completions: `https://api.lazu.ai/v1/chat/completions`
- Google Gemini Native: `https://api.lazu.ai/v1beta/*`
- Async Video & Image: `https://api.lazu.ai/v1/videos` (MiniMax-H3, Veo, Seedance) · `https://api.lazu.ai/v1/images`
- 預算超限回傳 HTTP 402（Messages）/ HTTP 429（OpenAI），均附帶 `x-should-retry: false`

## 常見問題

### 為什麼同一工作階段要固定上游？

快取和推理簽章都綁在上游帳號上。固定走上一輪成功的上游可保住快取命中，只有在不健康時才切換。

### 怎麼看單次 Agent 任務花了多少？

控制台「Agent 工作階段」會自動把同一任務的請求歸成一列，含子 Agent 與壓縮次數；日誌過期後彙總仍在。

### 穩定線路和 Agent 專線怎麼選？

正式環境程式用官方穩定線路；Claude Code / Codex 等工具可選成本更低的訂閱池專線，失敗不會自動切到穩定線。

### 影片和生圖失敗會扣費嗎？

不會。提交時預留最高費用，成功按實際退差，失敗無產出全額退回帳戶。

### 資料隱私怎麼保障？為什麼會保存請求日誌？

Lazu 不會用你的資料訓練模型，也不會販售你的資料。遇到問題時，我們可以透過請求 ID 協助查詢。自 2026 年 12 月 18 日（UTC）起，請求與回應的內容最多保留 30 天，先前的最多保留 180 天。用量中繼資料保留 90 天。你也可以使用 AGPL-3.0 原始碼自行架設。

### 可以自己部署 Lazu 嗎？

可以。閘道、帳本、控制台和文件站全部以 AGPL-3.0 開源在 GitHub，Docker Compose 一鍵執行；如果業務要求資料完全不出內網，建議直接自架。

Live model catalog: https://lazu.ai/zh-TW/models · Machine-readable prices: https://lazu.ai/models.json · Docs: https://lazu.ai/docs · Open-source core: https://github.com/lazu-ai/lazu
