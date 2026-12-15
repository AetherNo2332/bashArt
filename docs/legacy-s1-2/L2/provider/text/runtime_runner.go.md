# `text/runtime_runner.go`

> 域：provider · 角色：运行期 Runner 装配（复制 Host 并覆盖传输回调） · 迁移判断：仅作反例（结构重写） · 代码量：约 40 行

## 1. 角色（承担什么）

`NewRuntimeRunner`：从 `RuntimeRunnerOptions`（Host + 9 个回调）复制一份 Host，用 options 覆盖 PostJSON/PostStream/ImageInputURL/VideoInputURL/ExecuteCachedAgent/ExecuteProtocol/ExecuteStream/DeclarativeTask，并把 `ResponsePayloads` 固定为 `analytics.ProviderResponsePayloads`；strict-tools 与 stop-reason 钩子保持 Host 原值，返回 `*Runner`。

## 2. 业务逻辑（可验证的事实）

- ✅ `RuntimeRunnerOptions` 字段：`Host`、`PostJSON`、`PostStream`、`ImageInputURL`、`VideoInputURL`、`ExecuteCached`、`ExecuteProtocol`、`ExecuteStream`、`DeclarativeTask`（`runtime_runner.go:14-24`）。
- ✅ 覆盖规则：`host := opts.Host`；上述 8 个字段逐一赋成 options 值；`host.ResponsePayloads = analytics.ProviderResponsePayloads`（**不可由 options 覆盖**）；`host.ExecuteCachedAgent = opts.ExecuteCached`（字段名不同）；strict-tools 与 `StopReasons` 保持原 Host（`runtime_runner.go:28-39`）。
- ✅ 返回 `&Runner{Host: host}`（指针）；旧方法多为值接收者，`*Runner` 可用。
- ❓ 部分 options 字段为零值时是否允许（例如只替换 PostJSON 而留其余 nil）——无校验，运行时可能 panic；调用方在 bootstrap（`host_1.go` 等）。
- ❓ 为什么 `ResponsePayloads` 固定为 analytics 而其他可注入——推测是避免重复装配，但无注释说明；需核 `analytics.ProviderResponsePayloads` 的行为（`runtime_test.go` 可佐证）。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧 bootstrap 构造运行时 Runner（`grep NewRuntimeRunner`，见 `cmd/server/bootstrap`）。
- 下游：`Host`、`Runner`（`runner.go`）、`analytics.ProviderResponsePayloads`、`generation`/`protocol` 类型。
- 跨域边：`bootstrap → provider/text`（运行时装配）；`provider/text → analytics`（响应 payload 投影的硬编码依赖）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：在构造器里“先复制一个已经填了一半的 Host，再覆盖部分字段”，所有权与字段来源不清；调用者无法从类型上知道哪些字段必须给、哪些会被忽略；`ResponsePayloads` 被硬编码为 analytics，文本包因此知道 analytics 域。
- 反例：`RuntimeRunnerOptions` 与 `Host` 字段大量重复（8 个同签名回调），只是命名/默认值稍有差异；这是 Host 依赖袋在装配层的二次膨胀。
- 可复用内核：把“谁提供传输/媒体 URL”集中在一个装配点、让 Runner 不自己建 HTTP 客户端的方向是对的（对应绿地 `assembly` 注入 `Fetch` 端口）。

## 5. 绿地重写落点（What if rewriting）

- 落点：删除；由 `assembly` 在构造 `capability/provider` 的 `module.New(deps)` 时一次性注入中性 `Fetch` 端口与必要的解析选项，不再存在“运行期覆盖 Host 字段”的构造器。
- 必须改变：所有依赖在构造时确定且不可变（G4 禁后置注入）；响应 payload 投影若有多种实现，用显式注入的接口/函数，不硬编码 analytics。
- 最小测试点：装配后 Runner 的所有解析路径在缺依赖时返回错误；不存在 nil 回调 panic；`ResponsePayloads` 可由测试注入替身。

## 6. 证据

- `backend/internal/provider/text/runtime_runner.go:11-40` — options、复制覆盖规则与硬编码 analytics。
- `backend/internal/provider/text/runner.go:14-29` — 被覆盖的 Host 字段全集。
- `backend/internal/provider/text/runtime_test.go` — 运行期装配/解析测试（相关断言）。
