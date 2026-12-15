# `model_access.go`

> 域：modelaccess · 角色：GroupService → logicalmodel.Access 的闭包投影器 · 迁移判断：仅作反例 · 代码量：约 53 行

## 1. 角色（承担什么）
`SelectionResolver` 函数类型；`AccessProjector{groups *GroupService, selection SelectionResolver}`；`NewAccessProjector`（两者必填，否则 `ErrGroupsUnavailable`）；`access(snapshot)` 把 `GroupAccess` 投影成 `logicalmodel.Access`（`UserID/AllowsChannel/Pricing` + `ResolveSelection` 闭包）；`ModelUserAccess(userID)` / `ModelSystemAccess()` 两个入口。它是旧 `access/modelaccess` 到 `logicalmodel` 的唯一适配器（注释自称）。

## 2. 业务逻辑（可验证的事实）
- ✅ 构造（`model_access.go:23-28`）：`groups==nil || selection==nil` → `ErrGroupsUnavailable`。
- ✅ 投影（`:30-39`）：`h==nil || snapshot==nil` → nil；`logicalmodel.Access{UserID: snapshot.UserID(), AllowsChannel: snapshot.AllowsChannel, Pricing: snapshot.Pricing}`；`ResolveSelection` 闭包调用 `h.selection(access, raw, kind, operation)`——**把新构造的 `access` 回传给 task 的 selection 回调**（用于系统渠道模型选择解析）。
- ✅ 入口（`:41-61`）：`ModelUserAccess`：nil 检查 → `groups.UserAccess(userID)` → `access(snapshot)`；`ModelSystemAccess`：`groups.SystemAccess()` → `access`（默认分组、绕过可见性）。
- 没有任何新的可见性/定价规则；规则在 `groups_read.go`，投影只是把方法转成函数字段（闭包）交给 `logicalmodel`。

## 3. 连接（谁用它 / 它用什么）
- 上游：`bootstrap/foundation_bootstrap.go:35-44`（`NewAccessProjector(groups, TaskApplication.SystemChannelSelectionRaw 回调)` 赋给 `svc.ModelAccessPort`）；旧 `logicalmodel` 运行时通过 `deps.UserAccess/SystemAccess` 拿到 `Access`。
- 下游：`GroupService`（`UserAccess/SystemAccess`）、`logicalmodel.Access`、`json.RawMessage`、task 的 selection 回调（经 bootstrap）。
- 跨域边：这条边是旧架构里 `modelaccess` → `logicalmodel` → `task`（回调）的桥；绿地把 group 输出成 typed `GroupPolicy` 值/窄接口，routing 接收；selection 不入组域。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可取：`Access` 只暴露可见性/定价/选择解析三类最小行为；`ModelSystemAccess` 与用户访问分开；nil 失败关闭。
- 反面 1：**闭包投影**：`AllowsChannel`/`Pricing` 是函数字段（`logicalmodel.Access`），`ResolveSelection` 又闭包回调 task；依赖关系不可从接口看出来，测试要构造闭包；绿地改为传 `GroupGrant` 值 + 窄接口。
- 反面 2：`AccessProjector` 是“唯一适配器”却同时把分组、定价与 task selection 绑在一起；`SelectionResolver` 回调本质是在分组访问里做 task 的渠道选择，跨了三层。
- 反面 3：`h.access(snapshot)` 构造的 `Access` 被 `ResolveSelection` 捕获并回传——如果回调保留该指针，可能引用已过期的快照（数据竞争/陈旧权限）；绿地传值快照。
- 反面 4：`ModelSystemAccess` 只取默认分组（定价按默认组），用于目录展示可以，若被误用于计费会少收/错收；绿地按用途拆 `SystemCatalogAccess` 与计费 `GroupPolicy`，并加类型区分。
- 删除测试：分组可见性/定价规则不丢，删除本文件只去掉桥。

## 5. 绿地重写落点（What if rewriting）
- 落点：**不迁移**。`capability/logicalmodel/group` 提供 `Policy(ctx, code) (api.GroupPolicy, error)` 与 `ResolveGrant(ctx, userID)`；`routing` 内部接收 `GroupPolicy`（值）做可见性；`billing.Quoter` 接收 `GroupPolicy` 做倍率/币种；`assembly` 把 `identity` 的用户事实传给 group；system 读路径显式用 `GroupPolicy{Code:"default", AllChannels:true}` 且只用于目录。
- 要保留的语义：按用户/系统两种访问上下文；系统上下文绕过可见性但价格按 default；nil 失败关闭；可见性/定价/选择解析三类能力的边界。
- 必须改变的做法：不用函数字段闭包、不用 `ResolveSelection` 回调、不把 task 选择接进 group；不导出适配器。
- 最小测试点：用户 grant 与系统 grant 的可见性/倍率；无权限渠道错误；组装层把 group 值注入 routing/billing（contracttest）。

## 6. 证据
- `backend/internal/access/modelaccess/model_access.go:12-61` — 投影器全貌与 `ResolveSelection` 闭包。
- `backend/cmd/server/bootstrap/foundation_bootstrap.go:30-44` — 装配与 task 回调节点。
- `backend/internal/access/modelaccess/groups_read.go:257-275` — 被投影的定价实现。
- `backend/internal/logicalmodel/runtime_ports.go:93-116` — 被投影到的 `Access` 闭包形状。
