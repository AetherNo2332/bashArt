# canvas 账号归属与授权接入指南（骨架 · 2026-12-16）

> 状态：**方向已裁决（2026-12-16）：canvas 直接消费 identity 契约；身份投影 /
> Grant 翻译 / TTL 缓存适配器归零**。真实 store / assembly 接线未到（见 §7 边界）。
> 本文只描述**契约与端口**，不重复声明代码里的字段清单 / 端口签名；任何形状以
> `modules/canvas/api/` 与 identity 契约类型（物理落点见代码）为准。
> 本文遵守 `declaration-ledger.md` 的三件套：唯一真源在代码，指南是消费说明，不是第二份清单。

## 0. 这份指南解决什么

canvas 域把三类常被混称为 "scope" 的判定拆成三条独立不变量，各自有唯一落点：

| 判定 | 落点 | 不归谁 |
| --- | --- | --- |
| 这块画布属于哪个账号 | `Store` 的复合主键 `(owner_scope, canvas_id)` | 不靠"先取行再比对 owner" |
| 这个主体能不能读/写这块画布 | `api.Authorizer`（fail-closed，端口 = identity 授权合同） | 不由 surface / 字段声明判，也不由 canvas 自己判 |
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

## 2. 身份投影：canvas 直接消费 identity 契约的 Principal

认证边界（OIDC / OAuth2 + JWT / JWKS，见 `capability/identity`）铸造出身份契约类型的
`Principal`（含 `UserID` 等字段）。canvas **直接消费这个类型**，不再有 canvas 自造的
`canvasapi.Principal{Subject, Scope}` 投影器：

```go
// canvas 读/写门面直接接收身份契约 Principal；owner scope 取其 UserID。
// 形状以代码为准，此处只示意消费方式，不声明字段清单。
Apply(ctx, p identityapi.Principal, …)   // p.UserID == ownerScope
```

- **owner scope = 账号 ID = `p.UserID`**（与 §1 一致），canvas 不再另设 Subject/Scope 字段。
- **fail-closed 校验由 identity 在铸造 Principal 时完成**（空账号、非 active、缺有效期、
  已过期、有效期反序等一律拒绝），canvas 不重复投影、不重复校验状态与时钟。
- canvas 域不 import 任何身份实现；身份契约类型的物理落点见代码。

**外部开发者注意**：不必再写 `Project(now, …)` 投影函数，也不必在 canvas 侧维护
`StatusActive` 之类的状态字面量镜像——这些判断归 identity，canvas 只消费结果。

## 3. 授权判定：直接复用 identity 授权合同

`api.Authorizer` 的端口签名与 identity 的授权合同**逐字一致**：

```go
Authorize(ctx, Principal, AccessRequest) error   // error == nil 即允许
```

- 不再有 canvas 自造的 `Action` / `TargetRef` / `Grant` 类型；也不再有 `Allowed=false`
  这类 canvas 侧结论字段——一切非 nil error 即拒绝（fail-closed）。
- 由于签名一致，`identity.Module` **天然满足**该端口，由 `assembly/` 直接注入；
  canvas 侧无需任何投影 / Grant 翻译 / 缓存适配器。旧的
  `surface/identity.Cached` / `VersionSource` / `InvalidateScope` TTL 缓存方案作废，
  不再是本指南的一部分。
- `AccessRequest` 由 canvas 按读 / 写语义构造：`Kind = "canvas"`、
  `Capability = read | write`、`Owners = [p.UserID]`。账号状态、owner 归属、能力判定全部
  由 identity 在 `Authorize` 内完成，canvas 只负责给出请求形状。
- kind `"canvas"` 必须注册进 identity 的 scopes（target-kind allowlist，见身份
  `Deps.Scopes`），未注册的 kind 一律被授权拒绝。

## 4. 装配层接线（本批未做，留作正式 canvas slice）

接线只在 `assembly/` 组合根发生，canvas 域本身不 import 任何身份实现：

```
HTTP surface
  → identity.ResolveSession        // OIDC/JWT/JWKS 铸造身份契约 Principal（含 fail-closed 校验）
  → canvas.Read/Write.Apply(identity Principal, …)  // 域内以 Principal.UserID 作 ownerScope
       ├─ Authorizer = identity.Module（端口签名天然一致，直接注入）
       └─ Store      = (owner_scope, canvas_id) 复合键的真实 store
```

G2 依赖纪律：canvas 域根 / 不变量子包不得 import `store/` 或 `surface/` 实现；
装配层负责把实现注入 `api.Deps`。canvas 只依赖身份契约类型（物理落点见代码），
不 import 身份实现，保持跨域只走 `api/` 边。

## 5. 双数据库注意

真实 store 落地时必须同时支持 SQLite 与 PostgreSQL（见 `backend/ARCHITECTURE.md`
「双数据库硬要求」）：复合主键 `(owner_scope, canvas_id)` 用可移植 DDL，占位走
`foundation/sqltext.Rebind`，复合键定位与跨账号隔离两方言都要有测试。SQLite 通过不等于 PG 可用。

## 6. 外部开发者最小接入清单

1. 实现 `api.Store`，四个方法都按 `(owner_scope, canvas_id)` 复合键定位，**空 scope 拒绝**（fail-closed）。
2. 把 kind `"canvas"` 注册进 identity 的 scopes（target-kind allowlist）；未注册则授权拒绝。
3. 用 `contracttest.Run(t, newModule)` 验收，一并跑过「跨账号同 canvasID 互不可见」。
4. `Authorizer` 直接用 `identity.Module` 注入（端口签名与 identity 授权合同一致）；
   **不必实现身份投影，也不必写 Grant 翻译 / TTL 缓存适配器**——这两类 canvas 侧适配已归零。

## 7. 边界与债

- 本批**只有契约 + 本文**：真实 SQL store、migration、assembly 接线、前端 OIDC client 均未落地。
- 身份投影器 / `StatusActive` 镜像 / `Cached` 版本源均已从新方向中删除，不再列为 canvas 侧的债。
- **待决**：身份契约类型（`Principal` / `AccessRequest` / `Authorize` 合同）的物理落点见代码；
  canvas 侧只依赖该契约、不 import 任何身份 / 存储实现。落点选择由装配 / 架构裁决，
  本文不预设其归属，形状一律以代码为准。
