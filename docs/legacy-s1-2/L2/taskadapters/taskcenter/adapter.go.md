# `taskcenter/adapter.go`

> 域：taskadapters · 角色：任务中心读侧聚合查询适配（scope 授权→task.ControlPlane 分页） · 迁移判断：改判修订 · 代码量：约 269 行

## 1. 角色（承担什么）

`QueryAdapter` 是任务中心的唯一读侧聚合点：消费 `task.ControlPlane` + `authz.ScopeRegistry`，不读 repository。空 scope=只看自己；显式 scope 经 authz 解析/收窄后查 task；多 owner 结果有界并标注来源 owner；单任务 `Get` 永远只按调用者 owner（`backend/internal/taskadapters/taskcenter/adapter.go:53-108`）。**它不是 TargetAuthorizer/ResultSink**，是读模型聚合器，归属上应从“纯适配器集合”中拆出。

## 2. 业务逻辑（可验证的事实）

- ✅ 构造：`ControlPlane/Scopes/Now` 任一 nil→`ErrUnavailable`；`MaxTotal` 0→`100`，`<0 || >500`→`ErrResultLimitExceeded`（`:63-80`）。
- ✅ `ready`：nil 依赖→`ErrUnavailable`；ctx nil→`ErrUnavailable`；ctx 错误上抛；Principal 的 `Subject` 非空、`Actor.Valid()`、`Owner.Valid()` 缺一→`ErrPrincipalRequired`（`:255-268`）。
- ✅ 空 scope → `listOwn`：直接 `control.List(principal, filter)`，结果 owner 标 `principal.Owner`；返回条数 `> maxTotal`→`ErrResultLimitExceeded`；`NextCursor` 原样透传（`:88-90,110-123`）。
- ✅ 显式 scope：`len(scopes) > authz.MaxResolvedOwners`→`ErrScopeLimitExceeded`；`ScopeRef` 去重；`ScopeUser` 走 `Resolve`，其它 kind 走 `ResolveSet`（`ErrInvalidScopeResolver` 时回退 `Resolve`），空集合→`ErrEmptyResolvedScope`；owner 去重；最终 owner 数 `> MaxResolvedOwners`→`ErrScopeLimitExceeded`（`:172-203,227-253`）。
- ✅ `narrow`：每个解析结果必须 owner 有效、capabilities 有效、`ExpiresAt` 非零；`now` 非零；`now.Before(ExpiresAt)` 否则 `ErrScopeExpired`；然后 `authz.NarrowPrincipal(principal, resolved)`（`:207-222`）。
- ✅ 单 owner：narrow 后查 control，`NextCursor` 透传，items 标 resolved owner（`:125-142`）。
- ✅ 多 owner：`filter.After != ""`→`ErrCursorUnsupported`（多 owner 聚合不支持单游标）；逐 owner 查，`remaining=maxTotal-len(items)`；每次 limit = `min(remaining+1, 100)`（且若调用方 filter.Limit 更小则取更小）；返回条数 `> remaining`→`ErrResultLimitExceeded`；若 `page.NextCursor != ""`→`ErrAggregationIncomplete`（不静默截断）；items 标各 resolved owner（`:144-170,271-289`）。
- ✅ `Get`：只调 `control.Get(principal,id)`，不接 scope 列表（跨 owner 读取由 control plane 拒绝）（`:101-108`）。
- 17 个测试覆盖：空 scope 仅自己、单 user scope 收窄、未注册 kind 拒绝、空 resolved 集合、跨账户 scope、过期 scope、空 principal、nil 依赖、owner 去重、超硬上限、scope 列表过大、不完整聚合、多 owner 游标拒绝、聚合标注 owner、聚合上限、Get 用自己 owner、control 错误透传。

## 3. 连接（谁用它 / 它用什么）

- 上游：`internal/taskcenter/service.go:19,42,51` 持有 `*QueryAdapter` 作为 `Query`；`handler/task_center_port.go:15-29` 的 `TaskCenterQuery` 窄端口由 service 适配后供任务中心路由；`task_center_routes_test.go`。
- 下游：`task.ControlPlane`（List/Get）、`authz.ScopeRegistry/ScopeRef/ResolvedScope/NarrowPrincipal/MaxResolvedOwners`、`identity.Principal`。
- 跨域边：`taskcenter handler → taskcenter service → QueryAdapter → task.ControlPlane`（读）+ `authz`（scope 解析/收窄）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：空 scope=自己（绝不等于全部）、授权解析后再查询、按适配器时钟校验 scope 过期、聚合时带上来源 owner、满额前多取 1 行检测溢出、不完整聚合显式报错而非截断、多 owner 拒绝游标。
- 病灶/归属：① 它是“任务中心读模型”的规则（默认上限 100、硬上限 500、多 owner 游标语义、跨 owner 聚合页），不是 `capability/taskadapters` 应有的职责；PR13 §2.1 将 taskcenter 列为 adapter 消费者，但实则查询聚合器，若继续放 taskadapters 会把读模型业务规则混进“纯适配器包”。② `MaxTotal` 默认/硬上限与 task 控制面 `TasksForControlOwner` 的分页上限（100/500）是两个地方各自硬编码，易漂移。③ `resolveScope` 用 `errors.Is(err, authz.ErrInvalidScopeResolver)` 回退 `Resolve`，把“没有 set resolver”当正常回退，语义靠错误值约定。④ 先 `listOwn` 再判断 `> maxTotal`，若 control 返回超过上限则整页失败而非截断—严格但可能与 UI 预期不符（❓）。

## 5. 绿地重写落点（What if rewriting）

- 落点：**不进 `capability/taskadapters`**；迁到 `modules/taskcenter`（或后续任务中心消费域的 service/views 子包），依赖 `capability/task/api` 的只读查询端口 + `capability/identity/api` 的 scope 授权端口。W1 不建 taskcenter 模块时，先不下沉这些规则。
- 保留：全部边界（100/500、MaxResolvedOwners、cursor 语义、owner 标注、聚合溢出与不完整报错、空 scope 默认自己、scope 过期校验）。
- 改变：上限由 task 读端口或配置统一导出，不在 adapter 复制；用 `task/api` 的读模型 DTO 取代 `task.View/Filter` 实现类型；授权解析的错误分类显式化；多 owner 聚合可考虑数据库侧 UNION/keyset（若规模需要），但语义保持“宁可报不完整也不静默截断”。
- 最小测试：沿用 17 个用例；额外覆盖 `remaining==0` 时的溢出（多查 1 行）、调用方小 limit 优先、`MaxTotal=1`、narrow 后 control 错误透传、scope 恰好过期边界。

## 6. 证据

- `backend/internal/taskadapters/taskcenter/adapter.go:22-28,63-80` — 上限常量与构造。
- `backend/internal/taskadapters/taskcenter/adapter.go:84-99,110-170` — List 三分支。
- `backend/internal/taskadapters/taskcenter/adapter.go:172-253` — scope 解析/收窄。
- `backend/internal/taskadapters/taskcenter/adapter.go:271-289` — 有界 limit。
- `backend/internal/taskadapters/taskcenter/adapter_test.go` — 17 个测试。
- `backend/internal/taskcenter/service.go:19,42,51` — 上游持有。
