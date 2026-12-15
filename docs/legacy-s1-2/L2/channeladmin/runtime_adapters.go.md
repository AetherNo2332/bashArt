# `runtime_adapters.go`

> 域：channeladmin · 角色：端口适配闭包（ModelTestFunc / CatalogHTTPFunc / CatalogFetcher / generation 引擎目录抓取） · 迁移判断：仅作反例 · 代码量：约 66 行

## 1. 角色（承担什么）

把「函数/延迟解析的引擎」适配成 `channeladmin` 定义的端口：`ModelTestFunc` 实现 `ModelTestPort`、`CatalogHTTPFunc` 实现 `CatalogHTTPPort`、`CatalogFetcher`（`func() *generation.Engine`）延迟解析引擎后实现 `CatalogHTTPPort`；`FetchChannelCatalog(engine, ctx, req)` 用 `generation.Engine.ExecuteProtocolRequest` 执行 GET `/models`。属于旧仓「组合根回调 + generation 逃生口」的适配器。

## 2. 业务逻辑（可验证的事实）

- ✅ `ModelTestFunc`（16-25）：`func(context.Context, ModelTestRequest) error`；nil → `ErrRuntimeUnavailable`；否则调用回调。注释：回调保持惰性，组合根可在其 owner 就绪前绑定。
- ✅ `CatalogHTTPFunc`（28-37）：`func(ctx, CatalogHTTPRequest) ([]byte, error)`；nil → `ErrRuntimeUnavailable`。
- ✅ `CatalogFetcher`（41-50）：`func() *generation.Engine`，调用时 `FetchChannelCatalog(f(), ctx, req)`；nil → `ErrRuntimeUnavailable`。
- ✅ `FetchChannelCatalog`（54-66）：engine nil → `ErrRuntimeUnavailable`；`url.Parse(req.URL)`；**只允许路径以 `/models` 结尾**，否则 `errors.New("仅允许获取模型目录")`；调用 `engine.ExecuteProtocolRequest(ctx, generation.Config{BaseURL: u.Scheme+"://"+u.Host, Headers: req.Headers}, protocol.RequestSpec{Method: GET, Path: u.RequestURI(), OriginPath: true})`。即借用生成引擎的出站策略（超时、SSRF、代理、响应上限、日志）完成目录 GET。
- ✅ 契约方向：`ModelTestPort`/`CatalogHTTPPort` 定义在 `channeladmin`（`model_test_port.go`、`runtime_ports.go`），适配器在同一包；真正实现由 `bootstrap` 的 `channel_runtime.go` 注入（`ModelTests`、`Catalog`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/channel_runtime.go:16-20` 把 `ModelTests`、`Catalog` 传入 `NewRuntime`；`runtime.go:24-28` 检查非 nil。
- 下游：`generation.Engine.ExecuteProtocolRequest`、`generation.Config`、`protocol.RequestSpec`、`net/url`、`context`。
- 02 边：`channeladmin → generation`（借引擎执行目录抓取）；W1 不做目录/测模，边消失。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：`channeladmin` 直接 import `generation` 并调用 `Engine.ExecuteProtocolRequest`，把「渠道管理」和「生成引擎」耦合在一个 capability 内；`generation.Config`/`protocol.RequestSpec` 本是生成执行合同，被复用为目录 GET 的载体——典型的「借道」而非独立窄端口。绿地若需目录能力应经 `foundation/outbound` 的中性 `Fetch` 端口。
- 病灶：延迟解析 `func() *generation.Engine` 是应对装配顺序的权宜；`NewRuntime` 里用 `reflect` 检查端口非 nil（`runtime_ports.go:77-87`），函数值非 nil 但返回 nil 时会在调用时 `ErrRuntimeUnavailable`（55-57），错误仍靠运行时兜底。
- 病灶：`CatalogHTTPFunc` / `ModelTestFunc` 导出在领域包里，让 `cmd` 依赖领域函数类型；绿地由 `assembly` 直接用 `api.Deps` 注入具体实现，不需要适配闭包。
- 可复用内核：只允许 `/models` 路径的白名单（防拿通用代理做任意请求）；nil 实现失败关闭返回 `ErrRuntimeUnavailable`；复用统一出站策略而非 `http.Client` 裸连。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**（W1 不做 ModelProbe/目录拉取）。若未来恢复：`foundation/outbound` 提供 `Fetch` 端口，由 `assembly` 注入 `channeladmin` 的窄接口（`CatalogFetcher` 也应由 `foundation` 或 `providercatalog` 拥有，不在 `channeladmin` 内 import `generation`/`protocol`）。
- 必须保留（若恢复）：只允许 `/models`；失败关闭；请求头透传但脱敏。
- 必须改变：去 generation 引擎借道与闭包延迟适配；端口归 `assembly` 注入的窄接口。
- 最小测试点（若恢复）：非 `/models` 路径拒绝；nil 引擎/回调返回不可用；请求方法 GET；响应体大小限制由出站层兜底。

## 6. 证据

- `backend/internal/channeladmin/runtime_adapters.go:14-25` — `ModelTestFunc` 适配。
- `backend/internal/channeladmin/runtime_adapters.go:27-50` — 目录 HTTP 函数与延迟引擎适配。
- `backend/internal/channeladmin/runtime_adapters.go:52-66` — `/models` 白名单与引擎调用。
- `backend/cmd/server/bootstrap/channel_runtime.go:15-20` — 适配器装配点。
- `backend/internal/channeladmin/runtime_ports.go:67-87` — 端口定义与 nil 检查。
