# `text/geminicache/identity.go`

> 域：provider · 角色：缓存身份（作用域哈希）、可用性判定与资源名安全校验的纯函数 · 迁移判断：保留并重写（安全边界需加固） · 代码量：约 109 行

## 1. 角色（承担什么）

定义“什么算同一个 Gemini Prompt Cache”以及“什么算可安全使用的缓存”：选择稳定前缀、计算 `cache_key`、30 秒过期余量判定、最小 token 门槛与粗估、`cachedContents/...` 资源名校验、模型名 canonical 化。全部无 IO，可脱离 store/HTTP 做表驱动测试。

## 2. 业务逻辑（可验证的事实）

- ✅ 可用判定 `geminiCacheUsable`：`cache != nil` 且 `ValidateResourceName(ResourceName)==nil` 且 `ExpireTime.After(now+30s)`——**过期余量 30 秒**（`identity.go:16-18`）。
- ✅ 稳定前缀 `geminiStableAgentPrefix`：只取 `systemInstruction`、`tools`、`toolConfig` 三个 key；不存在或值为 nil 则跳过；全都没有 → 不合格（不缓存）；返回的字节用于 token 粗估（`identity.go:20-37`）。
- ✅ **缓存键维度**（`identity.go:39-67`）：`sha256(JSON{formatVersion:"v2", userID, credentialHash:sha256(APIKey), channelID(trim), model(canonical), baseURL(去尾"/"), apiFormat(trim), headers(规范化), stable})`。headers 的 `Name` 小写/trim、`Value` trim，按 Name→Value 排序；`stable` 是上述三字段原值。结果 64 位 hex；`credentialHash` 单独返回供落库（`identity.go:40,66`）。
- ✅ 因此**不参与键**的：`contents`、`generationConfig`/温度、task ID、请求路径/方法、`formatVersion` 以外的版本。**参与**的：用户、凭据指纹、渠道、模型、BaseURL、APIFormat、全部自定义头、稳定前缀正文。相同用户换渠道/换 Key/换模型/换 BaseURL/改头都会得到新 key，旧行留在表里不自动回收。
- ✅ 最小 token 门槛（`identity.go:69-78`）：模型名小写后含 `"gemini-2.5"` → `2048`，其余 → `4096`；注释说明未知模型取保守值：显式缓存少了会整单上游失败，跳过是安全的。估算 `estimateGeminiCacheTokens = (len(stableJSON)+3)/4`（`identity.go:80-82`）——按字节数除 4 的**近似**，不是真 tokenizer。
- ✅ 资源名校验 `ValidateResourceName`（`identity.go:89-105`）：trim 后必须以 `cachedContents/` 开头；后缀非空且不是 `.`/`..`；只允许 `[A-Za-z0-9._-]`；拒绝路径穿越、query、空白。用于上游响应校验、落库行与 DELETE 路径构造（`create.go:57`、`bootstrap/text_gemini.go:73`）。测试覆盖合法名/缺前缀/`..`/`?x=1`/空（`identity_test.go:9-29`）。
- ✅ `canonicalGeminiModelName`：trim 后去掉前导 `models/`（`identity.go:107-109`）；`geminiCacheHash` 为 SHA-256 hex（`identity.go:84-87`）。
- ❓ 凭据指纹是**无盐** `sha256(APIKey)` 且原样落库（`cloud_agent_gemini_cache.go:14`）；DB 泄露后可离线校验猜测。API Key 熵高，但绿地建议改 HMAC（服务端密钥）或仅保留在派生 key 内。
- ❓ 最小门槛用子串 `gemini-2.5` 分类，且基于字节估算；不同模型/版本与真实 token 数可能不符；上游是否接受“只有 systemInstruction/tools/toolConfig 而无 contents 的缓存”只有 httptest 假响应证明（`step16_text_gemini_test.go:43-49`），需真 Key 验证。

## 3. 连接（谁用它 / 它用什么）

- 上游：`prepare.go:25,29-31,36`（前缀/门槛/键）与 `prepare.go:107`（可用性）；`create.go:57,65`（资源名校验/模型 canonical）；`bootstrap/text_gemini.go:73`（DELETE 前校验）。
- 下游：仅 `model.CloudAgentGeminiCache`（可用性入参）与 `outbound.OutboundHeader`（头类型）；`crypto/sha256`、`encoding/json`、`sort`、`time`。无 DB/HTTP 依赖，是本子包最干净的内核。
- 跨域边：无直接跨域调用；身份输入里的 userID 来自 `generation.ExecutionFromContext`（在 `prepare.go:32-37` 取出后传入），不是本文件直接 import。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：把 `credentialHash` 纳入身份，防跨凭据复用同一远端缓存（模型注释 `cloud_agent_gemini_cache.go:5-7` 明确此意图）；30s 过期余量防“读时可用、发时过期”；最小 token 门槛“宁可不建也不让整单失败”；资源名白名单挡住 DELETE 路径注入；头规范化与排序消除无关差异。
- 反例：缓存身份包含“全部自定义头 Value 哈希”，但若线上有每次请求变化的头（请求 ID/trace），命中率会被打到 0；是否只应纳入影响上游响应的头，旧代码没有说明，需核实 `config.Headers` 的稳定集合。
- 反例：身份维度改变（换 Key/模型/渠道/头/formatVersion）后旧行永久留表、只靠同键访问时懒清理，无 TTL 巡检；表会随配置轮换单调增长，远端资源也只能等 3600s。绿地应有按 `expire_time` 的清理或短保留策略。
- 反例：`geminiCacheUsable` 接收整行 `model` 类型只为读两个字段；`ValidateResourceName` 既做安全校验又做可用性判定，把“存储坏数据”与“上游返回坏数据”混为一谈，排障时分不清来源。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text/internal/geminicache` 的纯函数文件（无 IO）；身份入参改为显式不可变结构（`Scope{UserID, ChannelID, Model, BaseURL, APIFormat, Headers, FormatVersion}` + `StablePrefix`），不再依赖上下文或旧 model 行。
- 必须改变：`credentialHash` 改 HMAC（或只存在于派生 key）；把常量（30s、2048/4096、`v2`、TTL 3600s）集中命名并单测；明确头白名单；清理策略按 `expire_time` 建档或登记为运维任务。
- 最小测试点：同一输入键稳定；任一维度变化键必变；header 顺序/空白不影响、value 变化必影响；`gemini-2.5` 与其它模型的 2048/4096 边界（估算 2047/2048、4095/4096）；过期余量 30s 边界；资源名 5 个负例；`models/` 前缀等价。

## 6. 证据

- `backend/internal/provider/text/geminicache/identity.go:16-37` — 可用性与稳定前缀选择。
- `backend/internal/provider/text/geminicache/identity.go:39-67` — 缓存键的全部维度与头规范化。
- `backend/internal/provider/text/geminicache/identity.go:69-87` — 最小 token 门槛、估算与哈希。
- `backend/internal/provider/text/geminicache/identity.go:89-109` — 资源名白名单与模型 canonical。
- `backend/internal/provider/text/geminicache/identity_test.go:9-29` — 资源名负例。
- `backend/internal/model/cloud_agent_gemini_cache.go:5-19` — 行字段与“不存凭据、只存 hash”的声明。
