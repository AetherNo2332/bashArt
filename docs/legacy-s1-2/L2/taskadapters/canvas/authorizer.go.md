# `canvas/authorizer.go`

> 域：taskadapters · 角色：canvas 目标的 TargetAuthorizer（授权→铸 Grant） · 迁移判断：保留并重写 · 代码量：约 186 行

## 1. 角色（承担什么）

把 canvas 域的归属事实翻译成 task 控制面可消费的 `identity.Grant`：`Authorizer` 实现 `authz.TargetAuthorizer`；`CommandAuthorizer` 把它适配到 canvas 命令服务的 `Authorize(ctx, *repository.Repository, principal, canvasID, scope)` 回调。它只做“谁能对哪个 canvas 做什么”的判定与授权形状转换，不创建任务、不写业务表。

## 2. 业务逻辑（可验证的事实）

- ✅ 构造 fail-closed：`NewAuthorizer` 在 `Repository==nil` 时返回 `ErrUnavailable`；`Now` 缺省 `time.Now`，`TTL<=0` 缺省 `24h`（`backend/internal/taskadapters/canvas/authorizer.go:51-63`）。
- ✅ 判定顺序：ctx 为空/已取消→`ErrTargetForbidden`；`principal.Subject()` 空或 owner 无效→`ErrPrincipalRequired`；owner 必须是 `user`；capability 非空；target 必须 `Kind==canvas` 且 ID 非空；`CanvasProjectForUser(owner.ID, target.ID)` 必须存在且 `UserID==owner.ID`；`User(owner.ID)` 必须 `Status==active`；capability 必须命中（`:86-114`）。
- ✅ 能力集合只允许 `read`/`write`；若 Principal 自带的 `Capabilities` 非空则与 `{read,write}` 取交集；为空才回退读取 `canvas.read`/`canvas.write` scope（迁移债 ID-08，`:174-190`）。
- ✅ `Epoch = project.Revision`，`Revision<=0` 时钳到 `1`；`ExpiresAt = now(UTC)+TTL`；Grant 携带 `Subject/Owner/Target/Capabilities`（`:115-128`）。epoch 是后续绑定/租约围栏的版本锚。
- ✅ `CommandAuthorizer` 的 scope 白名单只有 `canvas.read`→read、`canvas.write`→write；`canvasID` 为空表示“创建新画布”，此时只校验 principal/owner/capability + owner 账户 active，不做项目归属查询；非空则走 `AuthorizeRepository` 在调用方事务内查归属（`:134-168`）。
- ✅ `effectiveOwner` 在 `Owner` 无效时把旧式 `OwnerID` 当作 `user` owner（迁移债 ID-08，`:194-201`）。
- ❓ 仓库错误被统一折叠为 `ErrTargetForbidden`/`ErrAccountInactive`（`:103-110`），真实 DB 故障会被当成 403；绿地应保留 fail-closed 但区分“无权限”与“判定不可用”。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server` 的 target registry 装配（grep 见 `cmd/server/bootstrap/*` 对 `taskadapters/canvas` 的引用）；`canvas/agentadapter/runops/canvas_command_host.go:78-86` 直接 `NewAuthorizer` + `CommandAuthorizer` 供命令服务使用；`canvas/agentadapter/runops/canvas_document_host.go:20` 也引用本包。
- 下游：`identity.Principal/Grant/CapabilitySet/OwnerScope`、`kernel.NewID`、`model.CanvasProject/User`、`repository.Repository`（经本文件自定义的 `Repository` 窄接口，实际由 `*repository.Repository` 满足）。
- 跨域边：`canvas → taskadapters/canvas → identity/authz + canvas 归属读`；反过来 `canvas/events.go:15,56-57` 又 import 本包错误值（不是干净的单向边，见 L1 反例）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：先验 principal/owner/capability，再查归属，再查账户 active，最后钳 epoch 与 TTL——顺序与 fail-closed 值得保留。
- 病灶：所谓“窄接口”只是本文件声明了两个方法，接口值由 `*repository.Repository` 直接传入，适配器仍依赖旧 repository 实现；同一语义在 drama/ecommerce/shortplay 各复制一份，`canvas` 独有 scope 回退与 `OwnerID` 回退，导致四个消费者的能力来源不一致（本项目 `doc.go` 声称“canvas 核心不 import 本包”也被 `canvas/events.go:15` 证伪）。
- `Epoch` 用业务 projection `Revision` 当版本锚；绿地是否继续把 canvas revision 当 task 授权 epoch，需要与 `task` 的 epoch 语义对齐（❓）。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/taskadapters`（身份端口→task Authorizer 的通用适配）或在 `modules/canvas` 的消费侧适配；适配器内不再承载 canvas 业务规则。
- 保留：fail-closed 顺序、owner=user、capability `read/write` 白名单、target 归属校验、epoch 下限 1、24h 默认 TTL。
- 必须改变：经 `api/deps` 注入 identity 的 `TargetAuthorizer`/`WorkerGrantManager`；删掉 `OwnerID`/scope 回退（该迁移窗口已过）；错误区分 `denied` 与 `unavailable`；不再返回 `model`/`repository` 类型。
- 最小测试：跨账户目标拒绝、inactive owner 拒绝、缺 capability 拒绝、空 canvasID 创建路径只允许 active owner、TTL 边界 24h、epoch=1 下限。

## 6. 证据

- `backend/internal/taskadapters/canvas/authorizer.go:15-16` — `KindCanvas` 常量。
- `backend/internal/taskadapters/canvas/authorizer.go:67-128` — `Authorize` 判定与 Grant 铸造。
- `backend/internal/taskadapters/canvas/authorizer.go:134-157` — `CommandAuthorizer` 与创建路径。
- `backend/internal/canvas/agentadapter/runops/canvas_command_host.go:78-86` — 调用方。
- `backend/internal/taskadapters/canvas/authorizer_test.go` — 4 个测试（Grant、跨账户/停用、缺能力、创建路径）。
- 反例边：`backend/internal/canvas/events.go:15,56-57`。
