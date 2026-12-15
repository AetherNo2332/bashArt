# `media/provider.go`

> 域：taskadapters · 角色：媒体视频状态查询的协议解析/延迟查询适配 · 迁移判断：收敛合并 · 代码量：约 94 行

## 1. 角色（承担什么）

把 task 媒体恢复所需的“查询上游视频任务状态”接到单一 `generation.Engine` 与 `protocol.Registry`：严格解码媒体 config/Input，解析配置，校验协议适配器，返回一个延迟执行的 `MediaVideoQuery` 闭包；`ResolveConfigRaw` 另做 raw config 的严格解码+解析。核心是生成/协议规则，不是业务授权。

## 2. 业务逻辑（可验证的事实）

- ✅ `VideoQueryOptions` 四项 `Resolve/WithTask/ProtocolRegistry/Engine` 必须全非空，否则 `ErrMediaUnavailable`；`VideoEngine` 仅需 `QueryProtocolVideoTask(ctx, generation.Input, protocol.Adapter, id) (map[string]interface{}, string, error)`（`backend/internal/taskadapters/media/provider.go:17-31,52-55`）。
- ✅ `decodeWire`：`json.Decoder.UseNumber()` 保留数字精度；第一次 Decode 后必须再读到 `io.EOF`，否则 `"unexpected trailing media JSON"` 或解码错误（`:86-101`）。
- ✅ `ResolveConfigRaw`：resolve 为 nil→`ErrMediaUnavailable`；严格解码为 `generation.Config`；resolve(config)；重新 marshal 返回（`:35-48`）。
- ✅ `PrepareVideoQuery`：严格解码 `generation.Input`；`Resolve(input.Config)` 后回填；给 ctx 注入 `ProtocolRegistry` 与 `EnsureOfficialProtocolAdapter(ctx, InterfaceType)`；`DeclarativeProtocolAdapterForContext` 不命中→`kernel.BadAuthRequest("该任务的请求协议不支持安全查询上游状态")`（`:56-70`）。
- ✅ 返回闭包：`t==nil`→`ErrMediaUnavailable`；`WithTask(queryCtx,*t)`；再次注入 registry；`Engine.QueryProtocolVideoTask(queryCtx, input, adapter, id)`；err 或 result nil→原样返回；否则 `json.Marshal(result)` 返回（`:71-83`）。
- 🔁 结构重写：闭包捕获的是 `input`/`adapter` 值，registry 每次重新取（避免快照），但依赖仍由调用方传入函数，且返回 `map[string]interface{}` 旧形状。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/task_media_provider.go:11` 装配 task 媒体查询端口；`taskapp.MediaRuntime` 的恢复/对账路径调用查询闭包。
- 下游：`generation.Config/Input/Engine/WithProtocolRegistry/EnsureOfficialProtocolAdapter/DeclarativeProtocolAdapterForContext`、`protocol.Registry/Adapter`、`kernel.BadAuthRequest`、`model.Task`。
- 跨域边：`task media recovery → media adapter → generation（QueryProtocolVideoTask/协议适配）`；generation 拥有协议与上游查询，task 拥有状态机。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：严格 JSON 规则（UseNumber、拒绝尾随 token）、查询前校验协议支持并返回用户可读错误、每次查询重新取 registry 与 task scope（不捕获旧快照）、结果 nil 视为失败。
- 病灶：`taskadapters/media` 承载了 `generation` 的协议选择/查询逻辑，属于放错层；`VideoQueryOptions` 四个函数字段 + 闭包捕获让依赖与生命周期不透明；`map[string]interface{}` 弱类型；错误借 `kernel.BadAuthRequest` 表达 400 用户错误。
- 查询本身应是 generation 的 API（如 `QueryProtocolVideoTask` 的公开面），task 仅通过元数据端口调用，不应由 adapter 决定“official/declarative adapter”是否命中。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation` 的 query/polling 子包（协议适配与状态查询），由 `capability/task` 的 media 端口经 `api` 调用；不保留 `taskadapters/media`。
- 保留：严格 JSON 解码、配置解析、协议未支持时的显式拒绝、registry/task scope 按次解析、结果序列化。
- 改变：返回强类型结果（或至少 `json.RawMessage`）；端口化 `VideoEngine` 为 `generation/api` 的窄接口；禁止用 `BadAuthRequest` 表达协议能力错误，改用显式 `ErrProtocolUnsupported` 分类；去掉函数字段袋。
- 最小测试：非法 JSON/尾随 token 拒绝；数字精度保留；协议不支持返回明确错误；t=nil 拒绝；engine 错误与 nil 结果原样；每查询取当前 registry（两次请求不同 registry 生效）。

## 6. 证据

- `backend/internal/taskadapters/media/provider.go:17-31` — 接口与选项。
- `backend/internal/taskadapters/media/provider.go:35-83` — `ResolveConfigRaw`/`PrepareVideoQuery`。
- `backend/internal/taskadapters/media/provider.go:86-101` — `decodeWire`。
- `backend/cmd/server/bootstrap/task_media_provider.go:11` — 装配引用。
