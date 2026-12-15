# `doc.go`

> 域：modelaccess · 角色：包边界声明（共享模型访问策略） · 迁移判断：收敛合并 · 代码量：约 8 行

## 1. 角色（承担什么）
旧 `access/modelaccess` 的包注释：它是共享的模型访问策略——账号角色/状态→authz principal，用户分组的渠道可见性、价格覆盖、倍率如何决定；声明“纯策略包，只读模型结构，不碰存储/HTTP/app 服务”，消费者“稍后迁移”。

## 2. 业务逻辑（可验证的事实）
- 声明职责（`doc.go:1-8`）：account → authz principal；group 的 channel visibility、price override、multiplier。
- ✅ 这套策略应归绿地 `capability/logicalmodel/group`（可见性/倍率/币种）与 `capability/identity`（principal 铸造）。
- 🛠️ 实际包并不“纯”：`groups_admin.go`/`groups_read.go` 直接依赖 `GroupStore`（存储写/缓存/默认分组补齐），`groups_ports.go` 持有 `GroupHost`（RequireAdmin/AppendAudit）和 30 秒进程内快照缓存（`groups_read.go:107-150`），与“never touches storage”冲突。`group` 管理写入 + 访问策略 + account principal 三件事被塞进一个包。
- ❓ “Consumers migrate to it later”说明这是重构过渡包：旧 `app/user_groups.go`（legacy-main 存在）逻辑被抽到这里，但迁移未完成（只有 `canvas/events.go` 用 `AccountFacts`，`service/aliases_types.go` 仅别名类型）。

## 3. 连接（谁用它 / 它用什么）
- 上游：`cmd/server/bootstrap/access_groups.go`（构造 `GroupService`）、`foundation_bootstrap.go:30-44`（`NewAccessProjector`）、`canvas/events.go:36`（`AccountFacts`）、`service/aliases_types.go:350-352`（类型别名）；`handler/admin_user_group_routes.go` 经旧 service/Host 调用分组管理。
- 下游：`logicalmodel.Access`、`billing.GroupPricing`、`identity/authz`、`model.UserGroup`、`kernel`。
- 跨域边：绿地把“账号→principal”还给 `identity`；“分组可见性/倍率/币种”归 `logicalmodel/group`；“价格计算”归 `billing`。不再有单独 `access/modelaccess` 包。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：把“账号角色/状态到权限事实”“分组可见性/倍率/币种策略”从 handler/app 中抽出来的方向正确；`AccountFacts` 的 fail-closed（无账号/非法角色报错、status 透传）应保留到 identity。
- 反面 1：注释说纯策略，实际包含管理 CRUD、存储端口、Host、缓存，属“过渡包名不副实”；绿地按能力域归位，不建 `access/` 层。
- 反面 2：消费方极少（只有 `AccountFacts` 与类型别名），说明抽取未收口；大部分逻辑仍通过 `Runtime` 注入的 `Access` 闭包运行（`bootstrap/foundation_bootstrap.go:35-39`）。
- 反面 3：`modelaccess` 依赖 `logicalmodel`（`model_access.go:6`）并构造其 `Access`，而 `logicalmodel` 又通过 `Access` 调分组策略 → 双向耦合的旧包布局。

## 5. 绿地重写落点（What if rewriting）
- 落点：
  - `capability/logicalmodel/group/`：分组 CRUD/校验、`GroupPolicy`、可见性与倍率/币种（与 `billing` 定价协作）；
  - `capability/identity/`：账号事实→`authz.UserFacts` / principal（`account.go`）；
  - `billing`：`GroupPricing`/`CombineMultiplierBPS` 唯一实现。
- 要保留的语义：管理员只绕过可见性不绕过价格；默认分组不可删；非法分组/账号失败关闭。
- 必须改变的做法：不建 `access/modelaccess` 包；不把 Host、缓存、存储管理塞进“策略包”；不使用 `logicalmodel.Access` 闭包。
- 最小测试点：包依赖图无 `access/` 层；group 的可见性/倍率测试；identity 的 account facts fail-closed 测试。

## 6. 证据
- `backend/internal/access/modelaccess/doc.go:1-8` — 包声明与“纯策略”说法。
- `backend/internal/access/modelaccess/groups_read.go:107-150` — 实际进程内快照缓存与存储读取。
- `backend/internal/access/modelaccess/groups_ports.go:31-39` — `GroupHost` 与 `GroupService`。
- `backend/internal/access/modelaccess/model_access.go:6` — 对 `logicalmodel` 的依赖。
- `backend/internal/canvas/events.go:36` — `AccountFacts` 唯一跨包消费者。
