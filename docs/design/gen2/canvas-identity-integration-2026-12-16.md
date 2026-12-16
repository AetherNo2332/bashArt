# canvas 账号归属与授权接入指南（骨架 · 2026-12-16）

> 状态：**契约骨架已落地，真实 store / assembly 接线未到**（见 §7 边界）。
> 本文只描述**契约与端口**，不重复声明代码里的字段清单 / 端口签名；任何形状以
> `modules/canvas/api/` 与 `modules/canvas/surface/identity/` 的源码为准。
> 本文遵守 `declaration-ledger.md` 的三件套：唯一真源在代码，指南是消费说明，不是第二份清单。

## 0. 这份指南解决什么

canvas 域把三类常被混称为 "scope" 的判定拆成三条独立不变量，各自有唯一落点：

| 判定 | 落点 | 不归谁 |
| --- | --- | --- |
| 这块画布属于哪个账号 | `Store` 的复合主键 `(owner_scope, canvas_id)` | 不靠"先取行再比对 owner" |
| 这个主体能不能读/写这块画布 | `api.Authorizer`（fail-closed） | 不由 surface / 字段声明判 |
| 某节点属于哪个容器 | 画布内 `scopeId` 字段 + `node` 声明 | 与账号归属无关 |

本指南讲前两条如何由外部实现方 / 装配层接入；第三条见 `canvas2/02-node-model.md`。

## 1. 归属模型：owner scope = 账号 ID

**定稿语义**：canvas 的归属范围就是拥有该画布的账号 ID，与
`identity.Principal.UserID` 同值。它不引入独立的 tenant/org 实体（pre-launch 无存量，
不为假想的多租户预留第二套归属体系）。

由此推出物理与契约两条约束：

1. `api.Store` 的四个方法（`Snapshot` / `Commit` / `Command` / `History`）第一参数都是
   `ownerScope`。所有读写必须在账号边界内定位，**空 scope 必须被实现方拒绝**（fail-closed），
   不得退化成跨账号查询。
2. 实现方的物理主键为复合键 `(owner_scope, canvas_id)`；revision CAS 与 op_id 唯一都只在
   复合键内成立。同一 `canvas_id` 在不同账号下是两块独立画布。

> 唯一真源：`modules/canvas/api/deps.go` 的 `Store` 接口注释。
> 行为证据：`api/contracttest/run.go` 的用例「跨账号同 canvasID 互不可见」——真实实现必须跑过它。

## 2. 身份投影：identity → canvas

认证边界（OIDC / OAuth2 + JWT / JWKS，见 `capability/identity`）铸造出
`identity.Principal`。canvas 不认识它的实现，只经适配面投影：

```go
// modules/canvas/surface/identity/principal.go
func Project(now time.Time, in identityapi.Principal) (canvasapi.Principal, error)
```

- `Subject = UserID`，`Scope = UserID`（与 §1 一致）。
- fail-closed：空账号、非 active、缺有效期、已过期、有效期反序，一律拒绝，绝不产出可用主体。
- 时钟由调用方注入，适配面不读系统时间。

**外部开发者注意**：`StatusActive = "active"` 是适配面保留的常量（不 import identity 实现）。
若你的身份系统状态字面量不同，改这一处并在 `principal_test.go` 钉住，不要在别处再写一份判断。

## 3. 授权判定：TTL 缓存 + version 失效

`api.Authorizer` 是唯一的授权端口（`Authorize → (Grant, error)`，任何 error 或
`Allowed=false` 都是拒绝）。为避免每请求回读账号状态，`surface/identity` 提供包装器：

```go
// modules/canvas/surface/identity/cache.go
type Cached struct { /* 包住 canvasapi.Authorizer */ }
func New(deps Deps) (*Cached, error)
```

要点（对应工业界的 cookieCache + version 失效 / Zanzibar consistency token 思路）：

| 机制 | 实现 | 目的 |
| --- | --- | --- |
| TTL 命中 | `Deps.Now` + `Deps.TTL`（默认 5m） | TTL 内复用本地结论，省掉账号回读 |
| scope 隔离 | 缓存键含 `scope` | 跨账号绝不复用同一条结论 |
| version 失效 | `Deps.Versions.Version(ctx, scope)` | 版本变化即穿透到 Inner 重判 |
| 显式失效 | `InvalidateScope(scope)` | 账号状态变更 / 权限撤销时装配层主动清缓存 |
| fail-closed | 版本读取失败 / 判定失败不缓存 | 短暂故障不固化成放行结论 |

**外部开发者接自己的身份系统时**：实现 `VersionSource`（返回每个 scope 的当前版本号），
在账号/权限变更事件里调用 `InvalidateScope`。两个都不接也能用 Inner 直接判定，只是没有缓存收益。

## 4. 装配层接线（本批未做，留作正式 canvas slice）

接线只在 `assembly/` 组合根发生，canvas 域本身不 import 任何身份实现：

```
HTTP surface
  → identity.ResolveSession        // OIDC/JWT/JWKS 铸造 principal
  → surface/identity.Project       // 投影成 canvas.Principal
  → canvas.Read/Write.Apply(p, …)  // 域内授权 + 取数
       ├─ Authorizer = surface/identity.Cached{Inner: scopeauthz, Versions: …}
       └─ Store      = (owner_scope, canvas_id) 复合键的真实 store
```

G2 依赖纪律：canvas 域根 / 不变量子包不得 import `store/` 或 `surface/` 实现；
装配层负责把实现注入 `api.Deps`。投影器用本地输入形状 + `identity/api` 类型，不 import
identity 实现，保持跨域只走 `api/` 边。

## 5. 双数据库注意

真实 store 落地时必须同时支持 SQLite 与 PostgreSQL（见 `backend/ARCHITECTURE.md`
「双数据库硬要求」）：复合主键用可移植 DDL，占位走 `foundation/sqltext.Rebind`，
版本源查询两方言都要有测试。SQLite 通过不等于 PG 可用。

## 6. 外部开发者最小接入清单

1. 实现 `api.Store`，四个方法都按 `(owner_scope, canvas_id)` 定位，空 scope 拒绝。
2. 用 `contracttest.Run(t, newModule)` 验收，一并跑过「跨账号同 canvasID 互不可见」。
3. 实现 `api.Authorizer`（或直接用 `Cached` 包住你自己的判定器）。
4. 实现身份投影：把你系统的主体映射成 `canvas.Principal{Subject, Scope}`，规则见 §2。
5. 若用 `Cached`，接上 `VersionSource` 并在变更事件里调用 `InvalidateScope`。

## 7. 边界与债

- 本批**只有契约 + 适配骨架 + 本文**：真实 SQL store、migration、assembly 接线、前端 OIDC client 均未落地。
- `StatusActive` 常量是身份状态字面量的单份镜像，已由 `principal_test.go` 钉住；身份系统改字面量需同步。
- `Cached` 不接真实版本源，仅提供端口与行为骨架；生产一致性窗口由装配层按业务定。
