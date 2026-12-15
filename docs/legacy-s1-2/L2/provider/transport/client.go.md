# `transport/client.go`

> 域：provider · 角色：出站 HTTP 唯一执行边界（超时/响应上限/渠道槽位/熔断/审计观察） · 迁移判断：保留并重写 · 代码量：约 211 行

## 1. 角色（承担什么）

旧仓 `provider` 的**单一 HTTP 边界**（注释自称 “the single HTTP boundary for provider JSON, streams and downloads”）：统一设置出站 URL 安全校验、默认头、超时与响应体上限，经 `outbound.OutboundHTTPClientWithProxy` 发请求，并把错误归为 `provider` 错误类型、把渠道槽位/熔断/调用观察交给 `generation.TransportEffects`。它也承担外部素材下载的入口（`DownloadExternal`/`DownloadBinary`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：常量 `HTTPTimeout = 5 * time.Minute`、`MaxResponseBytes = 64 << 20`（64MB）（`client.go:19-20`）；`Client{Effects generation.TransportEffects; Ingestor *assets.MediaIngestor}` 由 `New(effects)` 构造（`:23-28`）。
- ✅ 沿用：`Do` 委托 `DoWithConsumer(ctx, req, nil)`；`c == nil || req == nil || req.URL == nil` → `generation.ErrExecutionUnavailable`（`:29-35`）。
- ✅ 沿用：`prepare`（`:90-142`）：
  1. 超时默认 5m，若 `req.Context()` 有更早 deadline 则取剩余时间（剩余 ≤0 时保留 5m 并交给后续 ctx 取消）（`:91-96`）；
  2. `ExecutionRequestKind` 为 `cache-create`/`cache-delete` 时 `cacheManagement=true`，跳过熔断、槽位、渠道结果记账（`:97-98,123-125,185`）；
  3. 取 `ExecutionFromContext`；`SuppressTransportEffects` 直接放行不加效果（`:99-102`）；`effects.Transport` 可覆盖 `c.Effects`；无 effect 且无 metadata 时放行（`:107-109`）；缺失关键方法 → `ErrExecutionUnavailable`（`:110-112`）；
  4. `ResponseLimit(ctx)` 失败或 `<= 0` → 报错（`:115-122`），覆盖默认 64MB；
  5. `CircuitOpen` 为真 → `provider.CircuitOpenError{}`；`slotID` 为 `channelID`，空则 `"custom:"+strings.ToLower(host)`（`:126-136`）；
  6. `AcquireChannelSlot(ctx, channelID, slotID, requestTimeout+1m)`；拿到槽位后回写 `metadata.ConcurrencyLimit` 并用 `WithExecutionMetadata` 重注入 ctx；返回的 release 在 `DoWithConsumer` defer 释放（`:137-141,38-40`）。
- ✅ 沿用：`DoWithConsumer`（`:32-79`）顺序：`prepare` → `outbound.ValidateOutboundURLForAPI(req.URL)`（SSRF；失败也记观察，`:45-48`）→ `ApplyDefaultOutboundHeaders` → `OutboundHTTPClientWithProxy(timeout, channelProxyURL)` → `client.Do`；网络错误包为 `provider.ConnectionError` 并 `RecordChannelResult(failed=true)`（`:51-57`）。
- ✅ 沿用：响应上限：`Content-Length > limit` 直接 `ResponseTooLargeError`（`:59-63`）；实际读取由 `readProviderResponseBody` 用 `io.LimitReader(limit+1)` 按 32KB 块读，超限返回已读字节 + `ResponseTooLargeError`；`onChunk(mimeType, chunk)` 用于流式消费；读错误包 `provider.ConnectionError`（`:157-183`）。
- ✅ 沿用：非 2xx → `provider.HTTPError{StatusCode, Status, Body: string(data), RetryAfter: ParseRetryAfter(...)}`；仅 `>=500` 才记渠道失败（`:70-75`）。2xx 返回 `(data, mimeType, nil)`（`:76-78`）。
- ✅ 沿用：`recordProviderChannelResult`（`:184-192`）：无 effects 或 cache 管理跳过；有 cause 时 `failed = !errors.Is(cause, context.Canceled)`，即**客户端主动取消不算渠道失败**；`RecordChannelResult` 错误被忽略。
- ✅ 沿用：`ReadResponseBody` 导出，供流式 HTTP 与“有界临时下载”共用（`:194-197`）。
- ✅ 沿用：`DownloadExternal`（`:198-206`）：要求 `Ingestor` 非空；构造只带 `ApplyAuth(config)` + `ApplyOutboundHeaders(config.Headers)` 的凭据头，调 `Ingestor.FetchProvider(ctx, config.BaseURL, rawURL, headers, c.Do)`——**provider 凭据只作用于该次上游抓取，不泄漏给任意外部 URL**，由 `client_test.go:94-122` 断言。
- ✅ 沿用：`DownloadBinary`（`:207-215`）：`GET provider.APIURL(config.BaseURL, path)`，`Authorization: Bearer <APIKey>` + 出站头，走 `c.Do`。
- ✅ 沿用：`ResponseTooLargeError` 文案用 `storage.FormatStorageLimit(limit)`（`:216-218`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`transport` 内各协议/视频执行器（`transport/video.go`、`transport/style.go` 等）经 `decodeJSONResponse` 调 `Client.Do`；`generation.Transport` 端口（`generation/deps.go:46-47`）由本类型实现，`generation/protocol_result.go:267` 调 `DownloadExternal`；`tools/workflow/application` 也注入 `DownloadExternal` 做产物抓取（`provider.go:260`、`outputs.go:201`）。
- 下游：`outbound`（URL 校验、默认头、带代理 HTTP client）、`generation`（`ExecutionFromContext`/`TransportEffects`/错误类型）、`provider`（`ApplyAuth`、`HTTPError`、`ConnectionError`、`ParseRetryAfter`）、`assets.MediaIngestor.FetchProvider`、`storage`。
- 跨域边：`generation / tools.workflow → provider/transport.Client → outbound → 上游 HTTP`；效果端口（渠道槽位、熔断、调用观察）由 `assembly`/旧 bootstrap 实现后注入。

## 4. 反思（旧实现的反面教材或可复用内核）

- ✅ 该保留的**传输/安全边界**：唯一 HTTP 出口；5m 超时 + 64MB 响应上限且按流式读取执行（不是只信 Content-Length）；出站前必过 `ValidateOutboundURLForAPI`；凭据只随 provider 抓取发送；上游取消不误记渠道故障；Retry-After 解析；2xx 仍返回数据由协议层判断业务失败。
- 反例（越界依赖）：`Client` 同时依赖 `generation.TransportEffects`（`ExecutionFromContext` 从 ctx 取整个执行上下文）、`generation.RequestObservation`、`provider`、`assets.MediaIngestor`、`storage`；`generation.TransportEffects` 的 5 个方法把渠道熔断、槽位、限额、调用日志全塞进 transport，`transport` 实质是旧 “Host” 的一部分。绿地 `capability/provider/transport` 应只执行中性 `RequestSpec`/`Fetch` 端口，策略与日志由 `foundation/outbound` 与调用方注入（G5）。
- 反例：`ctx` 既传 deadline 又传执行元数据与 effects，`prepare` 用 `req.WithContext` 重写请求上下文；`AcquireChannelSlot` 的 release 只在 `prepare` 成功后 defer，若 `prepare` 在 acquire 之后返回 err（`:137-141`）仍有 defer（OK），但依赖调用方 `DoWithConsumer` 立即 defer，脆弱。
- 反例/风险：`HTTPError.Body` 与 `RequestObservation.Body` 携带**完整原始响应**（最多 64MB）；脱敏、截断（`generation.ErrorDetail` 1500 rune、`SafeLogError` 500 rune、HTTP 错误只记状态码，`provider/errors.go:97-107`）发生在更下游，边界自身未限制错误体。绿地要按圣经把错误截断 `64KB` 放在 transport 层，并把观察体脱敏后再交给日志（`foundation/redact`）。
- 反例：`recordProviderChannelResult` 吞掉 `RecordChannelResult` 错误；`recordRequest` 判断 `!ok` 与 `missing(port)` 后静默不记（`:143-156`）；`SuppressTransportEffects` 是全局布尔开关，真正的 Ark 控制面特例被塞进通用执行路径。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/transport`（经 `foundation/outbound` 中性 `Fetch` 端口注入执行器，G5：`internal/` 不直接 `net/http`）；请求构造/策略（超时 5m、响应 64MB、错误截断 64KB、安全头剥离、脱敏）由 `foundation/outbound` 与 transport 的 `RequestSpec` 表达；渠道槽位/熔断/调用日志移出 transport，由 `generation`/`channeladmin`/`calllog` 各自拥有、`assembly` 注入。
- 保留语义：5m 与 ctx 更早 deadline 取小；64MB 且流式执行；Content-Length 预检；URL 校验先于发送；`ConnectionError` 包装 EOF；非 2xx 携带状态码/Retry-After；`>=500` 记渠道失败、客户端取消不记；cache 管理请求不走渠道槽位/熔断；凭据作用域只限 provider 抓取。
- 必须改变：删除 `ExecutionFromContext`/`TransportEffects` 依赖袋与 `assets.MediaIngestor`、`storage` 依赖；`DownloadExternal`/`DownloadBinary` 收敛为 `Fetch` 端口的调用方策略；错误体进入 `HTTPError`/观察前先截断并脱敏；`RecordChannelResult` 错误不能静默吞。
- 最小测试点：超限响应（Content-Length 与流式两种）拒绝；`>=500` 记失败而 4xx 不记；取消不记失败；ctx deadline 覆盖 5m；非法 URL 拒绝；下载凭据仅发往 provider 域；错误体截断 64KB；release 在错误路径也被调用。

## 6. 证据

- `backend/internal/provider/transport/client.go:19-28` — 超时/上限常量与 `Client` 结构。
- `backend/internal/provider/transport/client.go:32-79` — 唯一出站执行顺序与错误归类。
- `backend/internal/provider/transport/client.go:90-142` — `prepare` 的超时、限额、熔断、槽位。
- `backend/internal/provider/transport/client.go:157-197` — 有界流式读取与共享 `ReadResponseBody`。
- `backend/internal/provider/transport/client.go:198-218` — 外部下载与错误文案。
- `backend/internal/provider/transport/client_test.go:94-122` — 凭据只作用于 provider 抓取的断言。
- `backend/internal/generation/execution_context.go:27-43` — `RequestObservation`/`TransportEffects` 契约。
- `backend/internal/provider/errors.go:97-107` — 日志错误截断/HTTP 只记状态码（对照：截断不在 client 层）。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.3` — transport 的 64MB/5m/64KB、安全头与脱敏口径。
