# `jimeng.go`

> 域：provider · 角色：即梦（火山 CV 签名异步）图片适配器 · 迁移判断：保留并重写 · 代码量：约 209 行

## 1. 角色（承担什么）

即梦图片协议：用火山引擎 CV SDK 对 `CVSync2AsyncSubmitTask` / `CVSync2AsyncGetResult` 做 AK/SK 签名，提交后轮询，结果既有 `image_urls` 也有 `binary_data_base64`。是 `legacymedia` 中**唯一自己签凭据**的适配器，也是唯一直接 import `outbound` 与外部 SDK 的文件。

## 2. 业务逻辑（可验证的事实）

- ✅ 协议标识：`IsVolcengineJiMengProtocol(protocol)` 认 `volcengine-jimeng-image` 与 `volcengine-jimeng-video`（`jimeng.go:40-42`）；图片入口 `RunVolcengineJiMengImageTask` 在 `image_openai.go:28-30` 被路由。视频由 transport 的声明式/协议链路处理，不在本文件。
- ✅ 沿用：蒙版拒绝（“…即梦图片协议不支持蒙版编辑…”）；请求体 `req_key=Config.Model`、`prompt=withSystemPrompt(...)`、`force_single=true`；`width/height` 仅当 `JiMengImageDimensions(Config.Size)` 返回正整数才写（`:44-56`）。
- ✅ 沿用（硬数值）：参考图**最多 14 张**，超限报“即梦图片协议最多支持 14 张参考图”；每张经 `mediaBytes` 取字节（优先 DataURL）后 base64 放入 `binary_data_base64`（不是 URL 数组）（`:57-70`）。
- ✅ 沿用：`JiMengImageDimensions`：`NormalizePixelSize` 后按 `WxH` 解析正整数；像素面积必须落在 `[1024*1024, 4096*4096]`，否则返回 `(0,0)` → 不传宽高（`:194-209`）。
- ✅ 沿用：`SubmitJiMengTask`：`ResumedProviderRequestID(ctx)` 非空直接复用（断点恢复不重复提交）；否则以 request kind=`create` 调 `PostJiMengJSON(..., jiMengSubmitAction, ...)`，`ValidateJiMengResponse` 后取 `data.task_id`，空则“即梦接口没有返回任务 ID”（`:98-114`）。
- ✅ 沿用：`PollJiMengTask` 以 kind=`poll` 调 `CVSync2AsyncGetResult`，body `{req_key, task_id[, req_json]}`；成功码唯一判据 `code == 10000`，否则拼 `message`（缺省“未知错误”）与可选 `request_id` 报错（`:116-170`）。
- ✅ 沿用：轮询循环到 `PollingDeadline(ctx)`（默认 1h），每次带 `req_json={"return_url":true}`；`data.status` 小写：`done` → `JiMengImageDataURLs`；`not_found|expired` → “即梦图片任务 %s 已失效，请重新生成”；其余状态继续等；间隔 `3s`，用 `polling.SleepContext` 支持取消；超时报“即梦图片生成超时”（`:76-96`）。**状态 `failed` 等失败态没有分支**，会一直等到超时 ❓。
- ✅ 沿用：`PostJiMengJSON`：请求 URL 由 `Config.BaseURL` 解析，**Path 强置为 `/`**，query 追加 `Action` 与 `Version=2022-08-31`；`Content-Type: application/json`；`ApplyOutboundHeaders(Config.Headers)` + `ApplyDefaultOutboundHeaders`；凭据 `AccessKeyID=Config.APIKey`、`SecretAccessKey=Config.SecretKey`、`Region="cn-north-1"`、`Service="cv"`，`credentials.Sign(req)` 后经注入的 `DoJSON` 发送（`:128-156`）。
- ✅ 沿用：结果读取 `JiMengImageDataURLs`：`image_urls` 逐个 `GetExternalBinary`（kind=`download`）并 `NormalizedMediaMimeType(mime,data)` 包成 data URL；`binary_data_base64` 逐个 base64 解码，声明 MIME 固定 `image/png` 后仍由 `NormalizedMediaMimeType` 归一；两者都空报“任务已完成但没有返回图片”（`:172-192`）。**不检查 `GeneratedFileLimit`/`MaxResponseBytes`，也不限制图片数量** ❓。

## 3. 连接（谁用它 / 它用什么）

- 上游：`image_openai.go:28-30` 在 `InterfaceType == ChannelInterfaceVolcengineJiMengImage` 时调用；`task/application/worker_polling.go:78-84` 用 `IsVolcengineJiMengProtocol` 判定**图片任务支持按上游任务 ID 续查**（`imageProviderSupportsTaskResume`），使即梦任务可在分离轮询/恢复路径续查；测试经 `bootstrap/legacy_step16_provider_legacy_test.go:46-60` 暴露包装。
- 下游：`generation`（`Input/Config`、`DataURL/NormalizedMediaMimeType/StringField/NormalizePixelSize`）、`generation/polling.SleepContext`、`outbound`（`ApplyOutboundHeaders/ApplyDefaultOutboundHeaders`）、外部 `github.com/volcengine/volc-sdk-golang/base`（`Credentials.Sign`），以及 `Runtime` 注入的 `PostJiMengJSON` 之外由 `DoJSON`、`GetExternalBinary` 完成实际 HTTP/下载。
- 跨域边：`provider/legacymedia → generation + outbound`；凭据从 `generation.Config` 的 `APIKey/SecretKey` 流入 provider 自行签名。绿地应保持“签名属适配器/transport，凭据不落任务状态/日志”的边界。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：**凭据与签名逻辑写在协议执行层**，`Config.APIKey/SecretKey` 直接进 provider；且 `PostJiMengJSON` 自己构造 `*http.Request` 再调 `DoJSON`，绕过统一 `transport` 的 `Fetch` 端口/响应上限/重定向控制（bible §1.3 要求适配器经中性 `Fetch` 执行 `RequestSpec`）。绿地应把签名材料封装为受保护凭据读取 + transport 签名钩子，`provider` 只产出请求描述。
- 反例：`BaseURL` 被强置 `Path="/"` 并覆盖 query，破坏用户在中转 BaseURL 上配置的路径；若代理/网关 BaseURL 带路径会被静默丢弃。绿地需明确即梦的 endpoint 契约。
- 反例：轮询只认 `done/not_found/expired`，其它状态（如 `failed`）被当“继续等”；无 `MaxNotFoundMisses/MaxMalformedResponses`、无 3s 与圣经 2500ms/30s 节奏的对齐说明；单次轮询错误直接返回而非可容忍的 malformed。应复用 `generation/polling` 状态机并把即梦状态映射为统一 `pending/succeeded/failed/expired` 枚举。
- 反例：下载结果不校验大小/数量，`binary_data_base64` 不做大小上限；失败状态错误信息只给 `message`，对用户排障不足。
- 可复用内核：15 分钟外仍保留的签名协议知识（Action/Version、Region `cn-north-1`、Service `cv`、成功码 `10000`）；断点恢复复用 task_id；`not_found/expired` 直接失败不重试；`width/height` 面积区间门禁；`image_urls` 与 `binary_data_base64` 双结果源；图片数量上限 14。
- 最小测试点：签名头存在（见 `legacy_provider_jimeng_test.go:12-50`）；断点恢复不再 POST；`code!=10000` 错误带 request_id；`status=done` 两结果源；`not_found` 失败；参考图 15 张拒绝；面积越界不传宽高。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/image/` 的即梦适配器（内置或 manifest）；签名/凭据获取经 `transport` 的签名端口（凭据由受保护读取面提供，不进日志/DTO）；轮询映射接到 `capability/generation/polling`（超时 1h、间隔按非视频声明式口径对齐需裁决 3s→2500ms ❓）。
- 必须保留：Action/Version/Region/Service 协议事实、`code==10000` 判定、task_id 断点复用、`not_found/expired` 即失败、`force_single`、14 张参考图上限、面积区间、双结果源与 PNG 缺省、`{return_url:true}`。
- 必须改变：不 import `generation`；不直接 `http.NewRequest`/`DoJSON`；不覆盖 BaseURL 路径；失败状态显式映射；下载结果统一大小/数量校验走 `assets`/transport；凭据脱敏与轮转由 channeladmin/assembly 保障。
- 最小测试点：签名 URL 保留 BaseURL 路径的兼容性；`status=failed` 立即失败；`GeneratedFileLimit` 超限；凭据不出现在日志/错误文本；`version` 与 `Action` 参数。

## 6. 证据

- `backend/internal/provider/legacymedia/jimeng.go:21-42` — 常量、响应结构、协议标识。
- `backend/internal/provider/legacymedia/jimeng.go:44-96` — 图片请求、14 张限制、轮询状态机与间隔。
- `backend/internal/provider/legacymedia/jimeng.go:98-170` — 提交/轮询/签名请求构造/成功码校验。
- `backend/internal/provider/legacymedia/jimeng.go:172-209` — 结果两来源、大小/数量缺口、尺寸面积区间。
- `backend/internal/provider/legacymedia/image_openai.go:28-30` — 图片路由。
- `backend/internal/task/application/worker_polling.go:78-84` — task 用 `IsVolcengineJiMengProtocol` 决定图片任务可续查（`task → provider/legacymedia` 反向边）。
- `backend/cmd/server/bootstrap/legacy_provider_jimeng_test.go:12-50` — 签名异步协议测试。
- `backend/cmd/server/bootstrap/legacy_protocol_secret_key_test.go:33-35,74-86` — 即梦协议要求 AK/SK 契约。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.3` — `provider/{image,video}` 与 transport 中性 Fetch。
