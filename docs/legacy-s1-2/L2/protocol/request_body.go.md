# `protocol/request_body.go`

> 域：protocol · 角色：RequestSpec 请求体编码（JSON/表单/multipart/二进制） · 迁移判断：收敛合并 · 代码量：约 191 行

## 1. 角色（承担什么）

把已求值的 `RequestSpec` 物化成实际字节流：`EncodeRequestBody(ctx, spec, loadFile)` 按 contentType 编码 JSON / `x-www-form-urlencoded` / `multipart/form-data` / `application/octet-stream`，返回 reader、实际 Content-Type 与错误；multipart 的文件字节经注入的 `FileLoader` 获取，网络/凭据/大小/SSRF 仍是宿主责任。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`EncodeRequestBody`：`Body==nil` 且无 Files → 返回 `nil,"",nil`；contentType 取 `;` 前小写；`""` 或 `application/json`→`json.Marshal(spec.Body)` + `application/json`（Go map 键有序，输出确定）；`application/x-www-form-urlencoded`→form；`multipart/form-data`→multipart；`application/octet-stream`→二进制；其它报“声明式协议暂不支持 %s 请求体”（`request_body.go:23-47`）。
- ✅ 沿用：form：`url.Values`；遍历 `bodyObject` 的 key/值；`formValues`：nil 跳过、`[]any` 递归展开、string、bool→`true/false`、float64→去尾零格式、int、其它→JSON 文本；`values.Encode()`（按 key 排序）（`request_body.go:49-57, 132-157`）。
- ✅ 沿用：multipart：body 字段 key 排序后逐值 `WriteField`；`spec.Files` 按声明顺序：`loadFile==nil` 报“未配置文件读取器”；`loadFile` 错误包“读取 multipart 文件 <name> 失败”；文件名经 `safeProtocolFilename`（去路径、删控制字符与 `"`、空→`upload.bin`）；MIME 优先 file.MIMEType，否则 detectedMIME，否则 `application/octet-stream`；`Content-Disposition: form-data; name=%q; filename=%q`；写入后返回 `writer.FormDataContentType()`（带 boundary）（`request_body.go:59-107, 159-174`）。
- ✅ 沿用：二进制：`[]byte`→原样；string 且以 `data:` 开头→`decodeProtocolDataURL` 解 base64（要求 `;base64` 后缀）并尽量用 data MIME（为空用 contentType）；其它 string→原文；其它类型报错（`request_body.go:109-125, 176-184`）。
- ✅ 沿用：`bodyObject` 非 map 返回 nil（即 form/multipart 遇到非 map body 会得到空字段，不报错）；`decodeProtocolDataURL` 要求 `data:` 前缀与 `;base64` 结尾，否则“data URL 格式无效”。
- 测试断言：`request_body_test.go` 覆盖未知 JSON 字段保留、form 顺序与非法 body、multipart 字段/文件/MIME、二进制 data URL。

## 3. 连接（谁用它 / 它用什么）

- 上游：`generation/protocol_runtime.go:486-490`（`ProtocolRequestBody`）调用 `protocol.EncodeRequestBody(ctx, spec, loadFile)`，`loadFile` 回落到 `e.ProtocolMediaBytes`（宿主负责下载/读取/限流）；这是 protocol 进入“字节层”的唯一入口。
- 下游：`bytes`、`context`、`encoding/base64`、`encoding/json`、`fmt`、`io`、`mime/multipart`、`net/textproto`、`net/url`、`sort`、`strconv`、`strings`。
- 跨域边：`generation → protocol.EncodeRequestBody`（执行前编码）；`provider/transport`（绿地职责）替代此层。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：确定性的 JSON/form/multipart 编码、文件名清洗（路径分隔符与引号/控制字符）、MIME 优先级、data URL 解 base64；`FileLoader` 回调设计正确地把网络/SSRF/大小限制留在宿主（注释明确）。
- 位置：请求字节编码属于“执行/传输”层（绿地 `capability/provider/transport`）；放在 protocol 会让翻译包依赖 `io`/`mime/multipart` 并承担“怎么发”的职责。PR13 04 §1.3 的 protocol 只输出 `RequestSpec`，`transport` 做执行；绿地 transport 目前明确不支持 multipart（`provider/transport/internal/transport.go:93-94` 返回 ErrInvalidRequest），若 W1 要 multipart 需在 transport 补编码而不是回到 protocol。
- 不足：`bodyObject` 非 map 静默当空；form 对嵌套对象/数组的序列化规则是 JSON 文本（可能不符合上游对 `x-www-form-urlencoded` 的期望）；`safeProtocolFilename` 不处理 Unicode 控制/双向文本（小问题）；multipart 无大小上限（依赖宿主 `FileLoader` 与响应端 64MB 限制）。
- 说明：旧 `RequestSpec.Files` 只在 multipart 有效（`types.go:455-463`），本文件不重复校验。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/transport`（中性执行器内做 JSON/form/multipart 编码）；`capability/protocol` 只产出 `RequestSpec`/`RequestFilePart`。
- 保留：JSON 确定性编码；form 展平规则；multipart 字段排序与文件声明顺序、文件名清洗、MIME 优先级；二进制 data URL 解码；`FileLoader`/`Fetch` 注入边界；不支持的 contentType 显式报错。
- 改变：非 map body 在 form/multipart 下报错；multipart 增加总大小/文件数上限（由 transport 配置）；head 中的 `Content-Disposition` 用标准库/安全转义；对 JSON content-type 的 `; charset` 处理保持一致。
- 最小测试点：JSON 保序/未知字段；form 数组/嵌套/bool/数字；multipart 字段顺序、文件 MIME/文件名清洗、nil loader；二进制 data URL 成功/非法；不支持 contentType 报错；空 body。

## 6. 证据

- `backend/internal/protocol/request_body.go:23-57` — 入口/form。
- `backend/internal/protocol/request_body.go:59-125` — multipart/二进制。
- `backend/internal/protocol/request_body.go:132-184` — 值格式化/文件名/data URL。
- `backend/internal/generation/protocol_runtime.go:486-490` — 宿主调用与 FileLoader。
- `backend/internal/protocol/request_body_test.go` — 4 个测试。
- 绿地对照：`capability/provider/transport/internal/transport.go:93-94`（当前不支持 multipart）。
