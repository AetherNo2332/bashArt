# `protocol/manifest_request.go`

> 域：protocol · 角色：manifest 请求求值与平台请求投影 · 迁移判断：改判修订 · 代码量：约 549 行

## 1. 角色（承担什么）

声明式请求的核心求值器：把 `ManifestOperation`（method/path/pathTemplate/headers/query/body/fields/files/contentType）在 env 上求值成 `RequestSpec`；同时把平台的 `GenerationRequest` 投影成清单可读的 JSON 形状（`manifestRequestValues`），并实现旧 `fields` 表达式与 transform 管道。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`buildManifestOperationWithEnv`：env = `{request, taskId}` + 调用方追加变量（如 upload 的 `media`），**追加变量不能覆盖已有 key**（`manifest_request.go:21-28`）。
- ✅ 沿用：body：有 `Body` 用表达式求值并 `normalizeManifestValue`；否则若有旧 `Fields`：逐 key 用 `manifestExpressionValue` 求值，nil 跳过，`setMapPath` 写嵌套（`manifest_request.go:29-46`）。
- ✅ 沿用：path：`PathTemplate` 优先；求值后先替换 `{{taskId}}`（`url.PathEscape`）与 `{{model}}`（`url.PathEscape` 但 `%2F` 还原为 `/`，允许 `openai/gpt-image/edit` 这类带斜杠模型），再做 `interpolateManifestString`；最后 `isRelativePath` 必须为真（以 `/` 开头、无 scheme/host/userinfo、非 `//`）（`manifest_request.go:47-64`；`manifest_values.go:45-48`）。
- ✅ 沿用：headers：求值后 trim 非空的字符串 map，空丢弃；query：值按数组展开、trim 非空追加；contentType：`ContentTypeTemplate` 优先、求值后默认 `application/json`；files：`evaluateManifestFiles` 逐 part 求 source/filename/mimeType，source 可展开为数组，媒体项按 `mediaReferencesFromManifestValue` 转 `RequestFilePart`，filename 缺省参考媒体名再缺省 `<part.Name>-<index+1>`**（index 从 0 起，所以首文件是 `name-1`）**，mime 缺省参考媒体 MIME（`manifest_request.go:65-159`）。
- ✅ 沿用：`normalizeManifestValue`：map 若键恰为连续 `"0".."n-1"` 则转数组（清单可用数字键对象表达数组），递归处理 map/[]any（`manifest_request.go:161-195`）。
- ✅ 沿用：旧 `fields` 表达式：`taskId` 取任务 ID；`request.<path>` 取 `manifestRequestValues` 的路径；其余当字面量；`|` 后是 transform 管道，任一步返回 nil 即停止（`manifest_request.go:197-222`）。
- ✅ 沿用：`manifestRequestValues` 投影：`messages` = `Instructions`（当无 system 消息时自动插入为 `{role:"system",content}`）+ 原 `Messages`（role 空或 content nil 的跳过）+ 由 Prompt/Images/Videos/Audios 构造的 user 消息；`inputs` 为空时用 Images+Videos+Audios 合并；`output` 用请求顶层旧字段补齐（Count←ImageCount、Duration、AspectRatio、Resolution、Quality），`GenerateAudio`/`Watermark` 用 **OR** 合并；`providerOptions` 缺省 `{}`；输出字段含 capability/model/prompt/instructions/messages/inputs/images/videos/audios/imageCount/duration/aspectRatio/resolution/quality/generateAudio/watermark/operation/output/providerOptions/extra；text 能力额外产出 `textMessages`/`textInput`（调用 `manifest_text.go`，非 text 不重复解码媒体）（`manifest_request.go:224-309`）。
- ✅ 沿用：`hasSystemMessage` 大小写不敏感判定 role=system（`manifest_request.go:311-318`）；`requestAsManifestValue` 走 JSON round-trip 把 struct 变 map（`manifest_request.go:320-330`）。
- ✅ 沿用：`manifestModelID`：去最后一个 `::` 后的前缀、trim、小写（`manifest_request.go:332-338`）。
- ✅ 沿用：`manifestMediaValues`：每项输出 `uploadId`（`Metadata["uploadId"]`）、id/url/dataUrl/value（URL 优先 DataURL）、kind/role/mimeType/name/order/weight/metadata/source{type:data|url|unknown,value,mimeType}/ephemeral；`order` 为 0 且 index>0 时取 index（`manifest_request.go:340-388`）。
- ✅ 沿用：`applyManifestTransform`（旧 `fields` 用）：`bool/boolean`（字符串 true/1/yes 为真；非 bool/string/数字→false）、`int/integer`（字符串解析失败→0）、`omit_zero`（0/空串→nil）、按模型名条件省略 `omit_unless_model_contains:`/`omit_if_model_contains:`/`omit_unless_model_equals:`/`omit_if_model_equals:`（空 needle/target 时分别按“永省略/永不省略”处理）、`omit_empty`、`omit_auto`（空或 auto/default 省略）、`trim`、`lower/lowercase`、`upper/uppercase`、`resolution_p`（纯数字加 `p`）、`video-resolution` 兼容（纯数字加 p 否则小写）；未知 transform 原样返回（`manifest_request.go:390-509`）。
- ✅ 沿用：`pathValue` = `manifestPathValue`（`.` 分隔，数组按数字索引，越界/非容器→nil）；`firstPathValue` 只接受 string（`manifest_request.go:511-528`）。
- ✅ 沿用：`manifestSplitDataURL` 拆 `data:<mime>;base64,<data>`，要求 `;base64` 结尾、data 非空（`manifest_request.go:530-549`）。
- ❓ 隐式语义较多：Instructions 自动进 system、GenerateAudio/Watermark 的 OR 合并不可关闭、旧 `fields` 与 `body` 两套并存、transform 未知静默返回原值、`resolution_p` 每次调用重新 `regexp.MustCompile`（性能小问题）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`manifest_adapter.go`（BuildCreate/Poll/Cancel/Result/Agent/Upload）；`expression.go`（`evaluateManifestValue`、`interpolateManifestString`、`manifestPathValue`）；`manifest_text.go`（text 投影）；`manifest_values.go`；`image_parameters.go`。
- 下游：只 import 标准库（encoding/json、fmt、net/url、regexp、strconv、strings）。
- 跨域边：`generation → Adapter.BuildX` 传入 `GenerationRequest`；`provider/*` 若用 manifest 则依赖本投影；host 注入 `InterfaceType`/`LinePath`/`BaseURL` 影响 Claude 线判定（`manifest_message_content.go`）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：平台请求 → 清单 JSON 的稳定投影（媒体数组带 `value`/`source`/`order`/`uploadId`、`textMessages`/`textInput` 为增量视图）；`{{model}}` 分段转义保留 `/`；`isRelativePath` 的最终校验防止模板注入绝对 URL；instructions 自动进 system 避免静默丢失；`fields` 的模型条件省略是旧 1.0 插件的兼容层。
- 过度设计：为 70+ 官方 manifest 造了一门“请求 DSL”：旧 `fields` + transform 管道 + 新 `body` + `$` 表达式 + `${}` 引用 + `{{}}` 插值，四套机制并存，语义重叠（`$concat` vs `{{}}`、`$ref` vs `${}`）。PR13 04 §1.3 只要求“声明式 JSON manifest 加载”，没要求保留全部算子；绿地已落成 `{{var}}` 模板替换（`capability/protocol/manifest/internal/manifest.go:285-367`），说明可以大幅收口。
- 安全隐患（推断，需验证）：`interpolateManifestString` 的 `for {}` 无迭代上限、无输出上限；若被替换的值本身含 `{{...}}`（例如路径模板引用 `{{request.prompt}}`，而用户 prompt 是 `{{request.prompt}}`），会自引用死循环/内存膨胀（`expression.go:499-514`）。路径模板通常不引用 prompt，但表达式 `$ref` 也支持含 `{{}}` 的动态路径（`expression_operators.go:17-22`）。绿地应限制迭代次数与输出长度，或只做单遍替换。
- 安全边界：`isRelativePath` 只在求值后校验 path；headers/query 键值不做进一步白名单（宿主出站脱敏/SSRF 由 generation/outbound 负责，注释与 `generation/protocol_auth.go`）；模型名可含 `/`，`{{model}}` 替换进 path 时保留 `%2F` 还原——需确认不会造成路径穿越（PathEscape 后保留 `/` 但 `..` 会被转义？`url.PathEscape("..")` 不转义点，模型名 `../../x` 可产生 `..` 段；旧代码未显式拒绝。绿地应对模型名做字符白名单/路径段清理）。
- 命名：`isRelativePath` 实为“必须以 `/` 开头的根相对 URL 路径”，不是通常意义的 relative。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/protocol/manifest/internal`（当前绿地已有 template 版）；若保留旧 70+ 官方 manifest 兼容，需要单独兼容层评估（❓）；否则 provider 专属请求组装归 `capability/provider/<axis>`。
- 保留：`{{taskId}}`/`{{model}}` 替换与模型 `/` 保留、path 最终相对性校验；env 变量不可覆盖；media 投影的 `value`/`source`/`order`/`uploadId`；instructions 自动 system；output 顶层回填（仅当调用方仍传旧字段）；`manifestSplitDataURL`。
- 改变：只留一种模板机制；删除旧 `fields` + transform 管道与 `$` 全量算子（或标为兼容开关）；插值加迭代/长度上限；模型名做安全字符校验；`GenerateAudio`/`Watermark` 用显式覆盖而非 OR；错误不静默。
- 最小测试点：path 模板（taskId 转义、model 含 `/`、非法绝对 URL 拒绝）；headers/query 空值丢弃；files 多值与默认名；数字键对象→数组；instructions 插入与已有 system 去重；output 回填；media 投影；data URL 拆分；map path 嵌套写入。

## 6. 证据

- `backend/internal/protocol/manifest_request.go:21-87` — 操作求值与请求构建。
- `backend/internal/protocol/manifest_request.go:125-195` — files/normalize。
- `backend/internal/protocol/manifest_request.go:197-222, 390-509` — 旧字段表达式与 transform。
- `backend/internal/protocol/manifest_request.go:224-388` — 平台请求投影与媒体值。
- `backend/internal/protocol/manifest_request.go:530-549` — data URL 拆分。
- `backend/internal/protocol/expression.go:499-514` — 插值循环（无上限）。
- 绿地对照：`capability/protocol/manifest/internal/manifest.go:285-367`（只做 `{{var}}` 模板）。
