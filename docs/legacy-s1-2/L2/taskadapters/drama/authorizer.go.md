# `drama/authorizer.go`

> 域：taskadapters · 角色：drama 项目的 TargetAuthorizer（归属+能力→铸 Grant） · 迁移判断：保留并重写 · 代码量：约 126 行

## 1. 角色（承担什么）

把 `drama_project` 目标的归属与 Principal 能力翻译为 `identity.Grant`，供 task 控制面在提交/绑定时消费。只读 drama 归属与用户状态，不写任何表，不做任务编排。

## 2. 业务逻辑（可验证的事实）

- ✅ 构造：`Repository==nil`→`ErrUnavailable`；`TTL<=0`→`24h`；`Now` 缺省 `time.Now`（`backend/internal/taskadapters/drama/authorizer.go:53-66`）。
- ✅ 判定顺序：ctx 空/取消→`ErrTargetForbidden`；`Subject` 空或 owner 无效→`ErrPrincipalRequired`；owner 必须 `user`；capability 非空；target 必须 `Kind==drama_project` 且 ID 非空；`DramaProduction(target.ID)` 必须存在，且 `ProjectID==target.ID`、`UserID==owner.ID`；`User` 必须 active；`principal.Capabilities ∩ {read,write}` 必须包含请求 capability（`:69-100`）。
- ✅ 与 canvas 不同：**没有** scope 回退与 `OwnerID` 回退，直接用 `principal.Capabilities`；缺失即拒绝（`:97-100,123-125`）。
- ✅ `Epoch = production.Revision`，`<=0`→`1`；Grant 过期时间 `now+TTL`（`:101-113`）。
- ✅ 错误：跨账户/不存在/伪造 owner+target 不匹配→`ErrTargetForbidden`；`ErrAccountInactive`；`ErrCapabilityMissing`；仓库错误被折叠进上述错误（`authorizer_test.go` 共 10 个测试）。
- ❓ 同样把 DB/查询错误折叠成授权拒绝，排障不可区分。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/agent_management.go:24`、`repository/taskstore/runtime.go:16` 的 target registry 装配；`app.persistDramaTask` 通过 `GrantForTarget` 取 Grant（`doc.go:24-38` 的 wiring 说明）。
- 下游：`identity`（Principal/OwnerScope/Grant/CapabilitySet）、`kernel.NewID`、`model.DramaProduction/User`、`authz.TargetAuthorizer` 接口。
- 跨域边：`modules/drama`（Slice 4）提交 → 本 authorizer 授权 → `task` 绑定；`task` 永不 import 本包。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：`ProjectID==target.ID && UserID==owner.ID` 的双重归属校验、能力交集、revision→epoch 钳位、24h 上限 grant。
- 病灶：与 canvas/ecommerce/shortplay 的 authorizer 近乎复制；且只有这里与 ecommerce/shortplay 不兼容旧 scope Principal——说明“迁移窗口回退”是逐域补丁而非统一契约。
- `drama` 包与 `taskadapters/drama` 各自重复声明 `KindDramaProject`/`ConsumerDrama` 字面量，靠双边测试钉死（`target.go` 注释 `:13-19`）；常量所有权没有单一来源。

## 5. 绿地重写落点（What if rewriting）

- 落点：Slice 4 `modules/drama` 的消费侧适配（或 `capability/taskadapters` 的通用 identity 适配）；W1 不落 drama。
- 保留：归属判定、能力 read/write 交集、active 校验、revision floor 1、24h TTL。
- 改变：授权与任务提交统一走 `task.SubmitForPrincipal`（先 `TargetAuthorizer` 再路由/报价）；adapter 只转换形状，不再由调用方自行 `GrantForTarget` 后拼绑定。
- 最小测试：跨账户、伪造 owner/target、空 principal、非 user owner、错 target kind、disabled account、缺 capability、revision 0→epoch 1。

## 6. 证据

- `backend/internal/taskadapters/drama/authorizer.go:69-114` — `Authorize`。
- `backend/internal/taskadapters/drama/authorizer.go:15-18` — kind 常量。
- `backend/internal/taskadapters/drama/authorizer_test.go` — 10 个测试（含 `TestAuthorizerUsesRevisionFloorOfOne`）。
- `backend/cmd/server/agent_management.go:23-24`、`backend/internal/repository/taskstore/runtime.go:16` — 装配引用。
