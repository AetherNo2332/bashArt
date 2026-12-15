# `model_test_port.go`

> 域：channeladmin · 角色：模型在线探测端口与请求类型（纯类型/端口） · 迁移判断：改判修订（W1 不做 ModelProbe） · 代码量：约 26 行

## 1. 角色（承担什么）

定义 `ModelTestRequest`（管理端模型测试的完整入参）与 `ModelTestPort` 接口 `RunAdminModelTest(context.Context, ModelTestRequest) error`。注释明确：这是「deliberately task-free provider probe」——真实调用一次上游、复用运行时分析/并发/熔断策略，但**不得创建 task 或 billing order**；能力画像单独传（`generation.Input` 的 JSON 不包含它们）。

## 2. 业务逻辑（可验证的事实）

- ✅ `ModelTestRequest`（10-20）：`UserID`、`ChannelID`、`Capability`、`Model`、`VideoSeconds`、`ProxyURL`、`Input json.RawMessage`（序列化后的 `generation.Input`）、`ImageCapability json.RawMessage`、`VideoCapability json.RawMessage`。
- ✅ `ModelTestPort`（24-26）：单方法 `RunAdminModelTest(ctx, req) error`；无返回值（成功= nil，耗时由调用方计时，见 `runtime_model_probe.go:121-130`）。
- ✅ 语义约束（注释 22-23）：必须复用现有 runtime 的 analytics/concurrency/circuit policy；**不得建任务或订单**；`Setup` 由 bootstrap 注入真实实现（`runtime_adapters.go:16-25` 的 `ModelTestFunc` 适配）。
- ✅ 无其它逻辑；属于端口声明文件。

## 3. 连接（谁用它 / 它用什么）

- 上游：`runtime_model_probe.go:180-194`（`runModelTestProbe` 组装请求并调用）、`runtime.go:24-28`（要求 `deps.ModelTests != nil`）、`runtime_adapters.go:16-25`（`ModelTestFunc` 实现）。
- 下游：具体实现由 `cmd/server/bootstrap` 注入（旧仓 `ModelTests` 回调 → generation runtime 真实调用）；本文件只依赖 `context`/`encoding/json`。
- 02 边：`channeladmin ⇄ generation`（测试请求执行端口）；W1 取消该边。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：「不建任务/订单但真实消耗上游费用」的旁路缺少配额/计费/审计/频控约束；`ModelTestRequest` 把 `generation.Input` 序列化成 raw JSON 再传，端口边界不透明。
- 病灶：端口定义在 `channeladmin`（消费方）而实现是 `bootstrap` 的闭包，方向本身可接受，但 `ModelTestPort` 只是把 `generation` 的能力包一层；绿地若恢复，应让 `generation` 提供显式只读 `Probe` 端口或由 `provider` 提供，而不是在 channeladmin 定义。
- 可复用内核（若恢复）：端口必须带 `UserID/ChannelID/Capability/Model` 以便审计/统计；能力画像与输入分开传；禁止建 task/order 的语义写进合同注释。

## 5. 绿地重写落点（What if rewriting）

- 落点：**W1 不落（改判延后，不是永久退役）**。PR13 §1.1 与 `docs/distilled/02-task-generation-models.md` 四.3 明确 ModelProbe 延后、不收敛进 `task`。若未来恢复：由 `capability/generation` 暴露只读探测端口（带配额/审计/超时），`channeladmin` 只提供模型契约与默认参数，不定义该端口。
- 必须保留（若恢复）：不建 task/order、必须复用并发/熔断/超时、能力画像显式传递。
- 必须改变：补配额与审计、去 raw JSON 合同、端口归执行域。
- 最小测试点（若恢复）：成功/失败/超时；不产生 task/order/ledger 记录；并发槽被占用；审计一条。

## 6. 证据

- `backend/internal/channeladmin/model_test_port.go:8-26` — 请求字段与端口合同（含 task-free 注释）。
- `backend/internal/channeladmin/runtime_model_probe.go:180-194` — 调用点。
- `backend/internal/channeladmin/runtime_adapters.go:16-25` — 函数适配。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.1；`PR13 docs/distilled/02-task-generation-models.md` 四.3 — W1 不做 ModelProbe。
