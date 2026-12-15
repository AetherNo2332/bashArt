# `text/geminicache/wire.go`

> 域：provider · 角色：请求 JSON 的保真拆装（保留非 body 字段/大整数，改写 body 为 cachedContent） · 迁移判断：保留并重写（隐式 JSON 形状契约需显式化） · 代码量：约 55 行

## 1. 角色（承担什么）

在不认识 `protocol.RequestSpec` 类型的情况下，用 JSON 层拆装 Gemini Agent 请求：`decodeRequest` 把顶层 `body` 解码为 `map[string]any`（`UseNumber`），其余字段保持原始 `json.RawMessage`；`cached` 从 body 删除三个稳定前缀字段并写入 `cachedContent` 后重新拼装；`cachedName` 从已准备请求读回资源名。

## 2. 业务逻辑（可验证的事实）

- ✅ 结构（`wire.go:11-16`）：`requestWire{fields map[string]json.RawMessage; body map[string]any}`；注释声明“保留每个非 body 字段为 raw JSON，包括请求文件元数据；`UseNumber` 防稳定前缀里的大整数变 float64”。
- ✅ `decodeRequest`（`wire.go:18-35`）：顶层必须是 JSON 对象（`fields==nil` 报“必须是 JSON 对象”；非对象/非法 JSON 报“复制 Gemini Agent 请求体失败”）；若 `fields["body"]` 非空，则 `json.Decoder.UseNumber()` 解码进 `map[string]any`，失败报“Gemini Agent 请求体必须是 JSON 对象：%w”。`body` 缺失或 `null` → `body==nil`（后续资格门判不合格/报“请求体必须是 JSON 对象”）；`body` 为数组/字符串 → 解码报错。
- ✅ `cached(name)`（`wire.go:36-47`）：从 `w.body` 删除 `systemInstruction`、`tools`、`toolConfig`，设 `w.body["cachedContent"]=name`；`json.Marshal` body → `w.fields["body"]=raw` → `json.Marshal(w.fields)`。**其余顶层字段（method/path/contentType/headers/query/files 等）原字节保留**；只对 body 重新序列化（键序、空白、HTML 转义可能被规范化，语义等价）。它会原地修改 `w.body`，但每次 `decodeRequest` 都产出新 map，调用方原始 `raw` 不受影响。
- ✅ `cachedName`（`wire.go:48-55`）：重新 `decodeRequest`；`body["cachedContent"].(string)` trim 后返回；解码失败或非字符串 → `""`。`Execute` 用它判断“是否真的用了缓存”。
- ✅ 测试断言（`runtime_test.go:49-54,86-104`）：稳定前缀中的 `9007199254740993`（>2^53）与 `files[].reference.metadata.big` 都保持原值；prepare 后原 raw 不变；prepared 中 `cachedContent` 存在且三个稳定字段消失（`step16_text_gemini_test.go:58-69,146-153`）。
- ❓ 这里的“请求形状”完全靠约定：顶层 `fields["body"]`、body 里三个 key、`cachedContent`。它对应 bootstrap 序列化的 `protocol.RequestSpec`（`bootstrap/text_gemini.go:51`；`protocol/types.go:124-134`），但本文件不 import 该类型也不校验版本；字段改名/嵌套变化会静默失效（不命中而非报错）。
- ❓ body 重序列化会重排所有键并用 Go 默认 HTML 转义；若 body 内有对原始字节敏感的字段（签名/哈希）会被破坏。对 Gemini generateContent 语义无影响，但绿地若扩到其他 wire 需注意。
- ❓ `cachedName` 对“非字符串 cachedContent”静默返回 `""`，`Execute` 随后不会自愈（条件要求 name!=""）；属于静默退化。

## 3. 连接（谁用它 / 它用什么）

- 上游：`prepare.go:47,64,80`（解码、改写、返回）；`execute.go:34`（`Invalidate` 解码）、`execute.go:78`（`cachedName`）。
- 下游：纯 `encoding/json`/`bytes`/`strings`；不 import 其他业务包（本子包最内层）。
- 跨域边：无直接 import 边；实际输入是 `bootstrap` 用 `json.Marshal(protocol.RequestSpec)` 产生的字节（`bootstrap/text_gemini.go:51,84-89`），输出再被 `Operations.Execute` 解码回 `protocol.RequestSpec`——**JSON 形状是 provider 与 protocol 之间未写进类型的契约**。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：非 body 字段逐字节保留 + `UseNumber` 保真大整数，是改动请求体时最容易被忽略、却会静默损坏文件元数据/工具参数的细节；只删缓存的三个稳定字段、不动 `contents` 等其余 body，边界清晰；原请求不可变。
- 反例：以无类型 map + 字符串 key 做协议手术，等于把 `protocol.RequestSpec` 的 JSON 形状复制一份在这里；`body` 里出现同名业务字段或协议调整就无声错位。绿地应由 `protocol` 的 Agent 请求类型/方法提供“取稳定前缀、注入 cachedContent”的显式能力（或本包定义接收强类型 `AgentBody`），而不是 provider 自己猜字段。
- 反例：`cached` 接收者可变，靠调用约定保证“每次 decode 都是新 map”；若未来复用同一个 `requestWire` 调两次 `cached` 会叠加状态。绿地应做成纯函数 `PrepareBody(body, name) → newBody`。
- 反例：只校验“是 JSON 对象”，不校验是否是 Gemini generateContent 形状；任何自定义插件的 JSON 对象只要含三个 key 就可能被套上缓存语义。需按接口版本/协议标识限定。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text/internal/geminicache` 的纯变换函数；若保留 JSON 契约，至少定义独立的 `agentRequestEnvelope` 结构与 round-trip 测试；更优是把它并回 `capability/protocol` 的 Gemini Agent 请求 DTO/序列化器——provider 只调用“摘出 stable / 注入 cachedContent”方法。
- 必须改变：显式 schema 版本与字段校验；body 变换为纯函数；不再依赖 `protocol.RequestSpec` 的字符串布局；若 body 存在对字节敏感的内容（签名字段），先证明该接口不需要。
- 最小测试点：非 body 大整数与文件元数据保留；body 大整数保留；原 raw 不变；恰好删 3 个 key、其余 body key（`contents`/`generationConfig`/未知 key）保留；`cachedContent` 被覆盖写入；`body` 缺失/null/数组报错；`cachedName` 非法返回 `""`；重复 prepare 幂等。

## 6. 证据

- `backend/internal/provider/text/geminicache/wire.go:11-35` — `requestWire` 与 `decodeRequest` 的保真解码。
- `backend/internal/provider/text/geminicache/wire.go:36-47` — `cached` 的三字段删除与 `cachedContent` 注入。
- `backend/internal/provider/text/geminicache/wire.go:48-55` — `cachedName`。
- `backend/internal/provider/text/geminicache/runtime_test.go:49-54,86-104` — 大整数保真与原请求不变断言。
- `backend/cmd/server/bootstrap/text_gemini.go:51`、`backend/internal/protocol/types.go:124-134` — 输入字节来自 `protocol.RequestSpec` 的 JSON。
- `backend/cmd/server/bootstrap/step16_text_gemini_test.go:146-153` — 准备后的 body 形状断言。
