# `transport/json_response.go`

> 域：provider · 角色：JSON 响应解码 + 业务失败识别 · 迁移判断：保留并重写 · 代码量：约 42 行

## 1. 角色（承担什么）

transport 层的统一 JSON 响应解码器：调 `Client.Do` 取回 body/mime，先校验是不是 JSON，再反序列化到调用方目标，然后对两种常见目标（`generation.ImageResponse`、`map[string]interface{}`）识别 HTTP 200 内的业务失败并转成归类文案。属于“响应翻译/错误归一”层。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`decodeJSONResponse(client, req, target)`：`client.Do(req.Context(), req)` 返回 `(data, mimeType, err)`，err 直接返回（`json_response.go:13-17`）。
- ✅ 沿用：只有“mime 不含 `json` **且** body 不是合法 JSON”才报 `provider.ResponseDecodeError{Err: "接口返回非 JSON 内容：<mime>"}`；即 body 是合法 JSON 时即使 content-type 不是 json 也接受（`:18-20`）。
- ✅ 沿用：`json.Unmarshal` 失败 → `provider.ResponseDecodeError{Err: err}`（`:21-23`）。
- ✅ 沿用：目标为 `*generation.ImageResponse` 时：`Error != nil && Error.Message != ""` → `errors.New(provider.PayloadErrorMessage(...))`；`Code != nil && *Code != 0` → 用 `Msg` 走 `PayloadErrorMessage`（`:24-31`）。
- ✅ 沿用：目标为 `*map[string]interface{}` 时：`provider.PayloadBusinessFailure(*payload)` 命中即 `generation.NewPayloadError(raw, 归类文案)`；否则若 `error.message` 非空同样按 payload 错误返回（`:32-40`）。
- ❓ 待确认：只有 `*ImageResponse` 与 `*map[string]interface{}` 两种目标做业务失败识别，其他强类型响应（如视频/音频结构）若返回 HTTP 200 + 业务错误不会被这里捕获；是否为各协议有意分工需核对调用方（调用方可能自行检查）。另：`errors.New(PayloadErrorMessage(...))` 生成的是纯文本错误，丢失原始业务码，只有 map 分支保留 `rawMessage` 到 `PayloadError`。

## 3. 连接（谁用它 / 它用什么）

- 上游：transport 的请求执行器（图像/通用 JSON 调用）用它解码响应。
- 下游：`*Client.Do`（HTTP + 响应上限/超时）、`provider.ResponseDecodeError`/`PayloadErrorMessage`/`PayloadBusinessFailure`（provider 根包的转发门面）、`generation.NewPayloadError`/`ImageResponse`、`encoding/json`、`net/http`。
- 跨域边：`transport → provider(根) → generation` 的错误/文案链；绿地应让 transport 直接返回自己的协议级错误，分类与文案由 `generation` 的 api 做。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：解码器按具体目标类型做 type-switch（`*generation.ImageResponse`、`*map[string]interface{}`）并深抄 `provider.PayloadErrorMessage`，把上游错误文案策略耦合进传输层；新增响应类型必须改这里。
- 反例：非 JSON 判定是“mime 不含 json 且 body 非合法 JSON”，如果上游返回 HTML 错误页但恰好不是合法 JSON 仍能报对；但若 mime 错误而 body 是合法 JSON 会被接受——作为宽容策略可接受，但应在观测上区分。
- 可复用内核：**HTTP 200 仍是业务失败**的识别与“原始文案只进内部、对外只给归类安全文案”；mime 兜底用 `json.Valid` 而非只看 header；`ResponseDecodeError` 作为独立错误类应保留。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/transport` 的响应解码（或各 `provider/<axis>` 适配器的 `Parse*`）；业务失败码提取与安全文案归 `capability/protocol`/`generation` 的失败归类，transport 只回传原始业务失败（code/message）。
- 保留：合法 JSON 即接受、mime 仅兜底诊断；解码失败分类；HTTP 200 业务失败必须转错；`NewPayloadError` 的原始+对外文案双轨。
- 改变：去掉按 `*generation.ImageResponse`/`*map` 的类型特判，改由适配器 `Parse*` 统一检查业务失败；`provider.PayloadErrorMessage` 门面不再使用；错误类型由 transport/protocol 自己的 api 定义。
- 最小测试点：非 JSON 报解码错；合法 JSON+text/plain 接受；ImageResponse `Error.Message`/`Code!=0` 转错；map 的 `error.message` 与业务失败码转 `PayloadError`；未知类型不吞。

## 6. 证据

- `backend/internal/provider/transport/json_response.go:13-23` — `Client.Do`、mime/JSON 校验、反序列化错误。
- `backend/internal/provider/transport/json_response.go:24-31` — `ImageResponse` 业务失败分支。
- `backend/internal/provider/transport/json_response.go:32-40` — map payload 业务失败分支。
- `backend/internal/provider/transport/json_response.go:3-11` — import `net/http`、`generation`、`provider`。
- `backend/internal/generation` — `ImageResponse`/`NewPayloadError` 定义（调用方契约）。
