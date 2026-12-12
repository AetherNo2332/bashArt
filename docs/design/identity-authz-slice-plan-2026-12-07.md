# identity / authz 收尾切片计划（2026-12-07）

> **现状校正（2026-12-11）**：文中 `internal/app/canvas_storyboard_split.go`、`cloud_agent_principal.go`、`ecommerce_task_runtime.go` 已随 `internal/app` 删除（step 18，`9aada8da2`）；分镜拆分现落在 `backend/internal/canvas/application/storyboard.go` 与 `backend/internal/canvas/agentadapter/runops/storyboard_split.go`，principal 铸造在 `backend/internal/authz`。
> §4 的「不得新增 `backend/internal/app` 生产文件」已升级为 `app_shrink_target` 守卫：重新出现该目录生产文件即失败。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](./architecture-current-state-2026-12-11.md)。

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

**交付边界（2026-12-07）：本 PR 只建能力包、门面、DTO 与公共协议；消费者迁移和旁路消除由 PR 合入后的主仓库维护者完成。** 因此下表只有 I3 属于本 PR，其余都是给维护者的移交清单。

| 切片 | 范围 | 退出条件 | 关闭债务 | 归属 |
| --- | --- | --- | --- | --- |
| I3 模型访问策略 | 新增 `internal/access/modelaccess`（不含 app 依赖） | 包内提供纯策略类型与解析门面；DTO/错误语义固定 | `AUTHZ-01` 的契约段 | **本 PR 已交付** |
| I1 principal 铸造收口 | `internal/app/canvas_storyboard_split.go` | 两处直造 principal 改为调用统一 `authz.Factory().User` 适配 | `ID-08` 的 app 段 | PR 后维护者 |
| I2 空授权命令服务 | `canvas_bridge.go`、`creation_canvas.go`、`canvas/host.go`、`canvas_storyboard_split.go` | 每个空 options `commands.NewService` 注入严格 authorizer 或删除 | `ADAPTER-01` | PR 后维护者 |
| I4 worker grant | `internal/task/controlplane.go`、`app/task_worker.go` | `ClaimNext` 绑定 `identity/worker` 签名 grant；无 grant 不领取 | `TASK-WORKER-01/02` | PR 后维护者 |
| I5 cloud agent 身份 | cloud agent 读写画布调用点 | 无 run grant 事实时 fail closed，不再回落到 owner | `CLOUD-AGENT-IDENTITY-01` | PR 后维护者 |

I1 与 I2 必须同批：`commands.Service` 的 legacy 分支读 `HasScope`，单独换 capability 会让画布读取 fail closed。I4 与 task T3 是同一处代码，不拆两条施工线。

### 2.1 I3 已交付内容（`e5a4c2266`）

| 文件 | 内容 |
| --- | --- |
| `internal/access/modelaccess/account.go` | `AccountFacts(*model.User, capabilities)` 把持久化账号映射为 `authz.UserFacts`（角色只接受 user/admin，状态原样交给 authz 判断）；`DefaultCapabilities()`；`IsAdmin()` |
| `internal/access/modelaccess/policy.go` | `Policy`/`View`/`Override` DTO；`AllowsChannel`、`OverrideFor`、`EffectiveMultiplierBPS`、`PointsRate` 四个纯决策方法 |
| `internal/access/modelaccess/doc.go` | 包边界说明：纯策略，不碰存储/HTTP/app |
| `internal/architecture/package_roles.go` | 登记 `access` 为 domain 角色 |

这三处 `authz.UserFacts{}` 手写点（`internal/taskcenter/service.go:89`、`internal/app/cloud_agent_principal.go:164`、`internal/app/ecommerce_task_runtime.go:121`）逻辑一致但各自实现，后续维护者可直接改用 `modelaccess.AccountFacts`；本 PR 不改调用点。

## 3. I1 的具体做法（已侦察，移交维护者）

- `prepareCanvasStoryboardSplit(ctx, userID, canvasID, ...)` 与 `storyboardSplitReplay(ctx, userID, canvasID, ...)` 的入参都是裸 `userID`。
- 正确形态：把调用方已有的 `identity.Principal` 一路传进来，而不是在函数内部按 `userID` 重建。若上游 handler 目前只有 `userID`，先在 handler 层用 `TaskPrincipal(userID)` 铸造一次，再向下传 principal。
- 过渡期允许保留 `userID` 参数，但 principal 必须来自 `authz.Factory().User`（DB 角色 + active 状态），**不得**再出现 `Scopes: identity.OwnerScopes()`。
- `Scopes` 字段只作为 legacy 别名；新 principal 只填 `Actor/Owner/Capabilities`。`commands.Service` 的 legacy 分支目前读 `HasScope`，所以 I1 期间需要让 `authz` 铸造的 principal 同时带上 `canvas.read/canvas.write` 等 legacy scope，或在 I2 一并把 commands 切到 capability。**两者必须同批完成，否则画布读取会 fail closed。**

结论：I1 与 I2 应作为一个切片交付（记作 I1+I2），因为拆开会让中间状态既不能用旧 scope 也不能用新 capability。

## 4. 硬约束

- 不得新增 `backend/internal/app` 生产 `.go` 文件；新策略包进 `internal/access/**` 或 `internal/authz/**`。
- 不得放宽守卫，不得往 `app_shrink_baseline.json` 加文件。
- 只 `git add -- <精确路径>`。
- 本片检查包括 `go build ./...`、`go vet` 目标包、`gofmt -l`，以及本片搬迁或改契约触及测试的同批迁移/改写与专项通过（`AGENTS.md` §10.11）；不得把测试留给后续维护者补齐。
- 安全不变量是硬门禁：空 principal、禁用账号、跨 owner、过期 grant 必须 fail closed，不得为“先跑通”放宽。

## 5. 与 app 拆解的关系

本计划不新增 app 文件，也不改变 app 的对外门面，因此**不会阻塞** W 系列拆解。I3 的 `internal/access/modelaccess` 是新包，需要先在 `package_roles.go` 登记角色（由调度方合并时统一改，子 agent 不改该文件）。
