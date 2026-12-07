# identity / authz 收尾切片计划（2026-12-07）

> 性质：施工计划。上游台账见 [task 控制面施工文档](task-control-plane-construction.md) §「债务」与 [接手单](task-control-plane-handoff-2026-12-06.md) §5.2。
> 前提：task 控制面 T1–T4 收口之后串行开工。同一时刻只有一条施工线写代码。

## 1. 结论

`internal/identity` 和 `internal/authz` 的**契约层已经建好**：`Principal` 有 `Actor/Owner/Capabilities`，`authz.Factory` 只从纯事实铸造主体，`Registry` 做 target 授权，`ScopeRegistry` 做 scope 解析，`NarrowPrincipal` 是唯一允许的收窄入口。

剩下的不是“再建一个包”，而是**把已经存在的旁路关掉**。侦察结果（2026-12-07，pr3 worktree）：

| 旁路 | 生产调用点 | 债务 |
| --- | --- | --- |
| `identity.OwnerScopes()` 自造 owner 全权主体 | 3 处 | `ID-08` |
| `commands.NewService(repo, ServiceOptions{})` 空授权 | 4 处 | `ADAPTER-01` |
| `userGroupAccess` 模型可见性策略分散在 app | 17 文件 / 53 处 | `AUTHZ-01` |
| worker 领取未绑定签名 grant | T3 承接 | `TASK-WORKER-01/02` |
| cloud agent 旧路径缺 run grant 事实 | 未逐点核 | `CLOUD-AGENT-IDENTITY-01` |

### 1.1 三处 `OwnerScopes()` 的真实形态

1. `internal/task/canvasbinding/materializer_lease.go:138`：`materializationAuthority` 的 legacy 分支。lease 非空时已正确使用 `lease.Owner` + `lease.Capabilities`；只有直接 `Materialize`（无 lease）才回落到 owner 全权。**这是 task 侧，T2/T4 一并处理，不归本计划。**
2. `internal/app/canvas_storyboard_split.go:121`：`prepareCanvasStoryboardSplit` 从 `userID` 直造 principal 去读画布快照。
3. `internal/app/canvas_storyboard_split.go:262`：`storyboardSplitReplay` 同样直造 principal。

第 2、3 处是真正的“业务包自行拼 owner 权限”，也是本计划的主目标。

## 2. 切片（串行，一次一个）

| 切片 | 范围 | 退出条件 | 关闭债务 |
| --- | --- | --- | --- |
| I1 principal 铸造收口 | `internal/app/canvas_storyboard_split.go`、`internal/app` 内既有身份 helper | 两处直造 principal 改为调用统一 `authz.Factory().User` 适配（复用 T1 引入的 `TaskPrincipal`），缺失账号/禁用账号 fail closed | `ID-08` 的 app 段 |
| I2 空授权命令服务 | `canvas_bridge.go`、`creation_canvas.go`、`canvas/host.go`、`canvas_storyboard_split.go` | 每个 `commands.NewService(repo, ServiceOptions{})` 要么注入严格 authorizer，要么删除调用点；不允许保留空 options | `ADAPTER-01` |
| I3 模型访问策略 | 新增 `internal/access/modelaccess`（不含 app 依赖）+ app 适配器 | `userGroupAccess` 的解析逻辑收敛到策略包；app 只保留薄适配 | `AUTHZ-01` |
| I4 worker grant | 与 T3 合并 | `ClaimNext` 绑定 `identity/worker` 签名 grant；无 grant 不领取 | `TASK-WORKER-01/02` |
| I5 cloud agent 身份 | cloud agent 读写画布调用点 | 无 run grant 事实时 fail closed，不再回落到 owner | `CLOUD-AGENT-IDENTITY-01` |

I4 与 task T3 是同一处代码，**不要拆成两条施工线**；本计划只保留占位。

## 3. I1 的具体做法（已侦察，可直接派）

- `prepareCanvasStoryboardSplit(ctx, userID, canvasID, ...)` 与 `storyboardSplitReplay(ctx, userID, canvasID, ...)` 的入参都是裸 `userID`。
- 正确形态：把调用方已有的 `identity.Principal` 一路传进来，而不是在函数内部按 `userID` 重建。若上游 handler 目前只有 `userID`，先在 handler 层用 `TaskPrincipal(userID)` 铸造一次，再向下传 principal。
- 过渡期允许保留 `userID` 参数，但 principal 必须来自 `authz.Factory().User`（DB 角色 + active 状态），**不得**再出现 `Scopes: identity.OwnerScopes()`。
- `Scopes` 字段只作为 legacy 别名；新 principal 只填 `Actor/Owner/Capabilities`。`commands.Service` 的 legacy 分支目前读 `HasScope`，所以 I1 期间需要让 `authz` 铸造的 principal 同时带上 `canvas.read/canvas.write` 等 legacy scope，或在 I2 一并把 commands 切到 capability。**两者必须同批完成，否则画布读取会 fail closed。**

结论：I1 与 I2 应作为一个切片交付（记作 I1+I2），因为拆开会让中间状态既不能用旧 scope 也不能用新 capability。

## 4. 硬约束

- 不得新增 `backend/internal/app` 生产 `.go` 文件；新策略包进 `internal/access/**` 或 `internal/authz/**`。
- 不得放宽守卫，不得往 `app_shrink_baseline.json` 加文件。
- 只 `git add -- <精确路径>`。
- 每个切片窄检查即可：`go build ./...`、`go vet` 目标包、`gofmt -l`、`go test ./internal/authz ./internal/identity`。
- 安全不变量是硬门禁：空 principal、禁用账号、跨 owner、过期 grant 必须 fail closed，不得为“先跑通”放宽。

## 5. 与 app 拆解的关系

本计划不新增 app 文件，也不改变 app 的对外门面，因此**不会阻塞** W 系列拆解。I3 的 `internal/access/modelaccess` 是新包，需要先在 `package_roles.go` 登记角色（由调度方合并时统一改，子 agent 不改该文件）。
