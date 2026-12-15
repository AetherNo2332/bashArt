# `protocol/errors.go`

> 域：protocol · 角色：不可用协议错误类型 · 迁移判断：保留并重写 · 代码量：约 19 行

## 1. 角色（承担什么）

定义 `UnavailableError{Protocol, Reason}` 与内部构造器 `unavailable(metadata)`；是 `UnavailableAdapter`、`metadataAdapter`（未实现可选 facet 时）与 `builtinAdapter`（缺少 create/poll/cancel 函数时）共用的错误出口。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`Error()` 输出 `protocol <ID> is unavailable`；`Reason` 非空时追加 `: <Reason>`（`errors.go:10-15`）。
- ✅ 沿用：`unavailable(metadata)` 用 `metadata.ID` 与 `metadata.UnavailableReason` 构造错误（`errors.go:17-19`）。
- ✅ 沿用：该错误是旧包唯一“协议不可用”的显式类型；区别于上游失败（`StatusFailed`）、响应解析错误（普通 `fmt.Errorf`）与请求校验错误。宿主用 `metadata.Enabled && UnavailableReason==""` 在选路前就过滤不可用协议（`registry.go:93, 115`），`UnavailableAdapter` 只是兜底防穿透。

## 3. 连接（谁用它 / 它用什么）

- 上游：`adapter.go:80-97`（`UnavailableAdapter` 的 5 个方法）、`manifest.go:210-232`（`metadataAdapter` 未实现 `ResultAdapter`/`AgentAdapter` 时）、`builtin.go:26-59`（缺少操作函数时）。
- 下游：仅 `fmt`。
- 跨域边：`plugincenter` 登记加载失败的 `UnavailableAdapter`（`plugincenter/reload.go:85-91`），错误文本会进入插件管理视图的 `error`/`UnavailableReason`；`channeladmin` 目录可展示原因。属 protocol→plugincenter/channeladmin 的数据流，不是强契约边。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：按领域保留“不可用”独立错误语义，而不是压成通用 invalid；符合 PR13 “端口不统一失败语义”（`domain-package-discipline` §6 补充、greenfield/05 第 28 行）。
- 不足：错误是普通 struct，没有哨兵/`errors.Is` 支持，调用方只能看字符串或断言类型；`unavailable` 是包内私有函数，外部无法复用构造。绿地应以 `api.ErrUnavailable`/`ErrInvalidMetadata` 等哨兵 + `%w` 包装，保留“不可用”与“不支持”的区分。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/protocol/api/errors.go`（哨兵 `ErrInvalidMetadata`/`ErrDuplicateAdapter`/`ErrInvalidManifest` 等；当前绿地见 `api/errors.go`）。
- 保留：不可用原因透出（`UnavailableReason` 进 `Metadata`，`List(includeUnavailable=true)` 可见），不要吞成“未安装”。
- 改变：不用 `fmt.Errorf` 拼业务错误；保留可 `errors.Is` 的分类（invalid / duplicate / unavailable / unsupported）。
- 最小测试点：未实现 facet 的面调用返回可识别“不可用/不支持”错误；重复 ID/别名冲突返回可识别错误；错误文本包含 ID 与原因。

## 6. 证据

- `backend/internal/protocol/errors.go:5-19` — 类型与文本。
- `backend/internal/protocol/adapter.go:80-97` — 不可用占位方法。
- `backend/internal/protocol/manifest.go:210-232` — 缺 facet 时返回 `unavailable`。
- `backend/internal/protocol/builtin.go:26-59` — 缺操作函数时返回 `unavailable`/不支持取消。
- `backend/internal/plugincenter/reload.go:85-92` — 失败插件登记为不可用。
