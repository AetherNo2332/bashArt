# `runtime.go`

> 域：provider · 角色：旧媒体执行器的依赖袋（18 个注入函数字段） · 迁移判断：明确退役（仅作反例） · 代码量：约 33 行

## 1. 角色（承担什么）

`Runtime` 是 `legacymedia` 所有手写协议共享的执行上下文：18 个可导出函数字段，由 `bootstrap` 在 `legacyMediaRuntime()` 中一次性填满，覆盖 HTTP 发送（JSON/表单/二进制/Gemini/外部下载）、限额与 deadline、执行上下文读取、声明式回退、结果恢复与校验。不是接口实现，只是一个可变结构体。

## 2. 业务逻辑（可验证的事实）

- ✅ 事实：18 个字段分五组——HTTP 效果：`PostJSON/GetJSON/PostBinary/GetBinary/GetExternalBinary/PostGeminiJSON/PostForm/DoJSON`；限额：`GeneratedFileLimit/FormatStorageLimit/MaxResponseBytes`；执行上下文：`PollingDeadline/ResumedProviderRequestID/WithProviderRequestKind`；生成引擎：`RunDeclarative/RecoverProtocolMedia/FinishImageResult`；音频：`ValidateAudioBinding`（`runtime.go:14-33`）。
- ✅ 事实：包注释自称“keeps provider protocol rules independent of application state and storage”，独立性靠注入实现；装配点唯一在 `bootstrap/generation_legacy_media.go:12-28`，测试在 `legacy_step16_provider_legacy_test.go:67-80` 另造一份 `Runtime`（这导致测试与生产装配存在漂移可能）。
- ❓ 待确认：大多数方法（如 `audio.go`、`image_ark.go`）直接调用 `r.PostJSON` 等而不判 nil，字段漏配会 panic 而非显式 `ErrExecutionUnavailable`；只有 `FinishImageResult` 的 bootstrap 包装做 `r.ready()` 检查。绿地不存在此结构，无需逐项核对。

## 3. 连接（谁用它 / 它用什么）

- 上游：`bootstrap` 构造；`audio.go`、`image_*`、`jimeng.go`、`image_result.go`、`generation_ports.go`、`staged_image.go` 的全部 `Runtime` 方法以此为接收者。
- 下游：字段类型引用 `generation.Config/Input`、`protocol.MediaReference`、`http.Request`；实际效果来自 `bootstrap` 注入的 `postJSON/getJSON/...`、`generation.Execution*`、`r.engine.RunDeclarative`、`r.recoverProtocolMedia`。
- 跨域边：`bootstrap → provider/legacymedia`（装配）；`provider/legacymedia → generation`（字段签名即依赖）。这两条边正是绿地要拆掉的。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例（核心）：**18 字段依赖袋**，远超 G4 “依赖袋 ≤4 个 func 字段”的纪律；字段既含传输、限额、时钟/上下文，又含生成引擎与校验，任何适配器拿到的能力都远大于它需要的，无法从类型上看清依赖，也无法独立替换实现。
- 反例：可导出可变结构体 = 隐式全局服务定位器；无构造函数、无默认值、无必填校验，装配错误延迟到运行时 panic；测试要手动拼 18 个字段，极易与 `bootstrap` 不一致。
- 反例：用 `context.Context` 的键值（`WithProviderRequestKind`、`ExecutionProviderRequestID`）在包间传递执行状态，调用方必须记得在每次 poll/download 时写入 kind；漏写会让日志/恢复归因失真。应改为显式参数或结构化执行句柄。
- 可复用内核：`GeneratedFileLimit`/`MaxResponseBytes`/`FormatStorageLimit` 的限额语义、`PollingDeadline` 的 1h 默认、`ResumedProviderRequestID` 的断点恢复标记都是真实业务需求，需在新结构中保留为显式参数/端口，而不是保留这个袋子。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**该类型，不迁移。每个 `provider/<axis>` 适配器只接收 1–3 个窄端口（`transport.Fetch`、限额/时钟、必要时的能力快照），由 `assembly` 构造并注入 `module.New`；`api.Deps` 不暴露此结构。
- 要保留的语义：限额读取、1h 轮询 deadline、断点恢复判定、请求 kind 归因、结果恢复/校验 → 分别归 `transport`、`generation/polling`、`task`、`assets`、`generation`；最小测试点：缺端口时构造失败（不是运行时 panic）；每个适配器可用假 Fetch 独立测试。

## 6. 证据

- `backend/internal/provider/legacymedia/runtime.go:1-33` — 包注释与 18 字段定义。
- `backend/cmd/server/bootstrap/generation_legacy_media.go:12-28` — 唯一生产装配点。
- `backend/cmd/server/bootstrap/legacy_step16_provider_legacy_test.go:67-80` — 测试侧第二份装配。
- `backend/internal/provider/legacymedia/audio.go:43,58,77` — 未判 nil 直接调用注入字段。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.3` 与 `01-method-and-doc-contract.md §5` — 中性 Fetch/窄端口/G4 约束。
