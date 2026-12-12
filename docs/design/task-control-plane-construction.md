# Task 控制面与身份/授权基础能力施工方案

> **现状校正（2026-12-11）**：本文是 task 控制面的施工合同（2026-12-06），核心裁决（task 是全局唯一任务控制面、授权由 `identity + authz` 承担、业务包不自行拼 owner 权限）已全部落地。
> 文中「删除 `app/task_*`」「旧 `canvas/tasks` 退役」「`service` 别名改指」等退出条件已完成：`internal/app` 于 step 18 删除，`canvas/tasks` 归位到 `internal/task/canvasbinding`，`internal/service` 现直接别名到域包门面（16 个文件）。
> 文中路径坐标（`app/task_creation.go`、`canvas/tasks/*`）为 2026-12-06 快照，不再对应当前代码。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 状态：施工合同（2026-12-06，已合并身份/访问盘点、重构纲领与 D2 接管口径；实施轮次见 §8）。
> 关系：承接 `task-module-independence-assessment.md` 的 task 独立方向，并修正其“先迁 `canvas/tasks`、先做查询门面”的顺序；task、身份/授权与消费者迁移以本文为准。原独立盘点 `identity-access-inventory.md` 的证据与风险已并入本文，不再保留双文档。重构方法论以 `AGENTS.md` 第 10 节为准；本文只保留施工合同、现状证据、轮次、门禁和技术债。
> 盘点口径：本文的身份/访问事实来自当前工作树的静态代码复核（`rg` + 定向源码读取），不是漏洞复现。P0/P1/P2 表示目标不变量风险，不等于已可利用漏洞。
> 核心裁决：
> - task 是全局唯一任务控制面；canvas、ecommerce、drama、shortplay、cloud agent 都是消费者。
> - 认证复用 `internal/auth`，不新造账号/登录系统。
> - 授权补一个薄的 `identity + authz` 基础能力，业务包不得自行拼 owner 权限。
> - 先建通用控制面和基础包，再迁消费者；不在 canvas/ecommerce 当前实现里逐点修根因不在本模块的问题。
> - 快速迭代期允许红测进入下一阶段，但必须登记技术债；安全、归属和数据完整性不变量是硬门禁。

## 0. 结论先行

| 结论 | 落地口径 |
| --- | --- |
| 认证已经存在，直接复用 | `internal/auth` 负责登录、Session、OAuth、注册、找回密码、邮箱验证、登录日志和账号状态；`auth.Service.CurrentUser` 已校验 Session、Token、过期时间和 active 用户。不要重写。 |
| 授权还没有独立基础能力 | `identity.Principal` 只是薄 DTO，`OwnerScopes()` 是硬编码 owner 全权，资源归属散落在各业务 `repository.*ForUser`。需要补 `identity + authz`，不是补第二个 `auth`。 |
| task 当前不是单一控制面 | 写入口仍是 `app.Service.CreateTask(userID, req)`；查询门面 `task.Service` 吃裸 `userID`；worker、终态和 canvas 写回仍在 app/task 混合区。 |
| task 必须通用化 | task 核心不 import canvas/ecommerce；消费者通过 `TargetAuthorizer` 和 `ResultSink` 注册适配器。`task/canvasbinding` 不应留在 task 核心里。 |
| 先底座、后控制面、最后迁消费者 | 先做 `identity/authz` 与 task 公共契约，再建 task 核心，然后迁 canvas、cloud agent、ecommerce、drama/shortplay。 |
| 测试策略分硬门禁和软门禁 | 基础契约、归属/安全不变量、编译和架构守卫是硬门禁；现有消费者测试可同步修改后暂时红，登记技术债继续下一阶段，汇总阶段再统一转绿。 |
| scope 查询不留在 task | `authz` 负责 scope 解析、扩权和 `ResolvedScopeSet`；task 只按 `Principal.Owner` 查询任务；canvas/ecommerce/drama 等业务查询留在各域。 |

## 1. 现状与根因

### 1.1 当前事实

- 实际任务写入口是 `backend/internal/app/task_creation.go:34` 的 `CreateTask(userID string, req)`。canvas 提交适配器也直接传 `p.OwnerID`（`backend/internal/app/canvas_task_submitter.go:63`）。
- task 查询门面是 `backend/internal/task/service.go:31` 的 `Query(ctx, userID, taskID)` 和 `:53` 的 `List(ctx, userID, filter)`，没有强制 `identity.Principal`。
- canvas 结果物化会从 binding 行重建 owner 全权主体：`backend/internal/task/canvasbinding/materializer.go:69` 构造 `identity.Principal{ID: binding.OwnerID, OwnerID: binding.OwnerID, Role: "owner", Scopes: identity.OwnerScopes()}`。
- `Task.ProjectID` 仍然一字段多义：`taskCanvasScope` 继续把 canvas ID 双写进 `ProjectID`（`backend/internal/task/canvasbinding/service.go:55`、`:198`）；cloud agent 的 `agentTaskProjectID` 又写业务 scope ID（`backend/internal/app/cloud_agent_sdk.go:96`），随后 `cloud_agent.go:212` 把 `task.ProjectID` 当 `CanvasID` 读。
- 资源关联和授权被混在一起：`ensureTaskProjectActive` 对找不到的 canvas/project 返回 `nil`（`backend/internal/app/project.go:626`），非空但不属于当前用户的目标 ID 仍可落成 `task.ProjectID`。
- `task/canvasbinding` 位于 task 包内，却 import `canvas/commands`、`canvas/mediaversions`、`assets`、`repository`；task 核心仍然是一个 canvas 特例实现。
- `internal/auth` 已经完整承担认证和账户生命周期；`internal/identity` 只有 `Principal` 和 worker grant；`internal/assets/access.go` 只做资源投递策略，注释明确要求调用方先完成归属授权。

### 1.2 根因

1. **owner 是普通字符串参数，不是能力。** 每个调用方都有机会传错、传空、传别人。
2. **授权可以从数据行反推。** binding 行有 `OwnerID`，worker 就能造一个 owner principal。
3. **资源引用没有类型。** `ProjectID` 同时表示 canvas、平台账号、ecommerce 项目，消费者只能靠约定判断。
4. **task 没有通用控制面。** 提交、查询、worker、终态、结果投递分散在 app、task 和 canvasbinding，消费者只能各自实现特殊路径。
5. **认证和授权没有分层。** `auth` 解决“你是谁”，但没有独立的“你能对哪个 owner 的哪个资源做什么”的基础能力。

### 1.3 canvas/task 案例

canvas 任务提交和结果写回暴露出的跨账号风险，不是 canvas 模块单独写错了一次 owner 判断。真正的问题是：

- task 写入口接受裸 `userID`；
- task 目标没有统一授权器；
- worker/materializer 可以从绑定行重建 owner 全权；
- canvas 作为消费者，只能自己在命令层补校验。

如果只在 canvas 当前实现里补判断，下一个 ecommerce、drama、shortplay 或 cloud agent 消费者仍会重复同类问题。因此本次必须修基础能力，不在 canvas 当前模块里做表面修补。

### 1.4 身份与访问现状（证据索引）

下表是本文目标设计的现状依据。它回答“当前谁在辨别身份、依据是什么、断裂在哪里”，不把认证、归属授权、资源投递、模型可见性和计费策略混成一类。

| 身份层 | 当前事实 | 关键证据 | 施工结论 |
| --- | --- | --- | --- |
| 浏览器会话 | 唯一浏览器凭证是 `open_ai_canvas_session` Cookie；`auth.CurrentUser` 校验 Token hash、过期时间和用户 active 状态；Handler 只负责从 Cookie 调用该入口 | `backend/internal/auth/auth.go:417-445`、`backend/internal/handler/auth.go:468-505` | 认证完整，`internal/auth` 原样复用；不要新造登录/账号系统 |
| 前端账号 scope | 以 `yingce:active-user-scope` 为命名空间；localforage key 按 scope 分区；切号会 flush canvas/asset、清 React Query 和内存状态 | `web/src/lib/user-scope.ts:1-29`、`web/src/lib/user-session.ts:24-81`、`web/src/services/user-data-sync.ts:55-91`、`:903-934` | 已有隔离方向，但 scope 只是字符串，缺少不可重读的 `SessionScope` 和统一 flush 合同 |
| 服务端 Principal | `identity.Principal` 是薄 DTO（`ID/OwnerID/ClientID/Role/Scopes`）；`OwnerScopes()` 硬编码 owner 全权 | `backend/internal/identity/principal.go:3-23` | `identity` 只应保留纯类型；主体铸造和 capability 裁剪必须迁到 `authz` |
| Owner 全权构造 | 生产代码仍有 7 处直接构造 `identity.Principal{...Scopes: identity.OwnerScopes()}`，包括 materializer、canvas storyboard、cloud agent 媒体/读取/分镜 | `backend/internal/task/canvasbinding/materializer.go:69`、`backend/internal/app/canvas_storyboard_split.go:114`、`:254`、`backend/internal/app/cloud_agent_media_preparation.go:128`、`cloud_agent_read_tool.go:182`、`cloud_agent_storyboard_generation.go:166`、`:235` | 这是 ID-08 的直接证据；“主体只能由认证/授权边界铸造”尚未落地 |
| 管理员 | `RequireAdmin` 只判断 `User.Role == admin`；宿主为 nil 时 `authHost/platformHost/promptAdminGate` 返回 nil | `backend/internal/app/admin_users.go:17-25`、`auth_bridge.go:53-58`、`platform_bridge.go:46-51`、`prompts_bridge.go:35-40`、`backend/internal/auth/host.go:30-32` | 需要显式 `admin.*` capability 和 host 缺失 fail-closed；不能把 admin 当普通 owner |
| Worker / run grant | `identity/worker.Grant` 绑定 Worker、owner、user、run、epoch、expiry；校验 HMAC 后还会查 Worker 撤销状态和数据库 live lease | `backend/internal/identity/worker/grants.go:14-90`、`backend/internal/repository/agent_worker.go:67-74`、`backend/internal/app/cloud_agent_pi_bridge.go:251-270` | Worker 链相对完整，但 grant 只覆盖 Worker 协议，不是 canvas/task 的通用 target grant（ID-12） |
| Canvas 命令 | `ServiceOptions.Authorize` 是可选函数；主服务只注入 `Validation`，bridge 还以空 options 新建服务；默认分支只证明主体自洽，真正的跨账号隔离靠 `CanvasProjectForUser` 的 owner 过滤 | `backend/internal/canvas/commands/service.go:20-60`、`backend/internal/canvas/commands/field_persist.go:14-17`、`backend/internal/app/canvas_command_runtime.go:16`、`backend/internal/app/canvas_bridge.go:324` | `Authorize` 必须变为显式依赖；缺授权器不能静默回退（ID-05） |
| Task | 写入口 `CreateTask(userID string, req)`；查询 `Query/List(ctx, userID, ...)`；`ProjectID` 同时表示 canvas、业务 scope、ecommerce；`ensureTaskProjectActive` 查不到仍返回 nil；materializer 从 binding 行重建 owner 全权 | `backend/internal/app/task_creation.go:34`、`backend/internal/task/service.go:24`、`:55`、`backend/internal/task/canvasbinding/service.go:55`、`:198`、`backend/internal/app/project.go:625-657`、`backend/internal/task/canvasbinding/materializer.go:42-76` | Task 是最大身份断裂面；先补 target 类型/授权/lease，再迁消费者 |
| Cloud Agent 写画布 | 至少 12 条路径用 `CanvasAtomicWrite + saveCloudAgentDocument` 直写，最终以 owner principal + Agent actor 记录；未消费 run grant 或 target grant | `backend/internal/app/cloud_agent_canvas_command_write.go:219-225`、`cloud_agent_asset_binding.go:211-217`、`cloud_agent_batch_table.go:452-458`、`cloud_agent_board.go:531-553`、`cloud_agent_storyboard.go:401-428`、`backend/internal/app/canvas_bridge.go:318-418` | 写入不是裸 SQL，但授权原语缺失；归 canvas adapter + cloud agent adapter（ID-04） |
| 资源与分享 | `assets.ResolveAccess` 只做变体/CDN/源站/代理投递策略，注释要求调用方先完成归属授权；单资源访问先查 `ResourceForUser`；公开分享按 token hash、enabled、expiry 和 share owner 读取 | `backend/internal/assets/access.go:107-125`、`backend/internal/app/resource_access.go:30-60`、`:151-165`、`backend/internal/canvas/canvas_share.go:189-202` | `assets/access` 不并入账号 authz；分享 token、签名 URL、支付 webhook 是不同 subject 的凭证 |
| 模型、插件与计费 | 用户分组是模型/渠道/价格可见性；插件有平台可用性和用户激活状态；计费授权只检查订单扣费上限 | `backend/internal/app/user_groups.go:1-4`、`:233-267`、`backend/internal/app/plugin_management.go:364-376`、`backend/internal/repository/billing_authorization.go:5-13` | 抽共享 model access policy；插件、billing、支付验签留在各自领域 |
| D2 前端同步 | 当前工作树已加锁内 scope 守卫、实体数组按 id 合并、降级镜像续追和排队 dispose 防护；D2 复审仍保留 P1-D2-06、P2-D2-08/09 等技术债 | `docs/design/pr189-d2-independent-review.md` §16、`web/src/services/canvas-event-consumer.ts` 当前未提交改动、`web/src/pages/canvas/install-canvas-projection-event.ts` 当前未提交改动 | D2 过渡防线保留；通用锁/存储/恢复归同步基础设施，事件通知最终归 task 事件（ID-07 与 D2-01/05/07） |

### 1.5 风险登记（迁移前必须可证明）

评级针对“目标不变量是否可证明”，不是漏洞利用成功率。P0 在 task 控制面迁移前必须关闭；P1 可短期依赖现有 owner 查询/审批补偿，但必须进入施工切片；P2 是部署、纵深或防御性债务。以下结论均为静态代码判断，未做漏洞复现。

| ID | 级别 | 风险 | 关键证据 | 退出门槛 |
| --- | --- | --- | --- | --- |
| ID-01 | P0 | Task 非空 target 对未知资源 fail open | `ensureTaskProjectActive` 找不到 canvas/project 时返回 nil（`backend/internal/app/project.go:625-657`）；Task 仍保存请求中的 `ProjectID`（`task_creation.go:55-56`、`:198-200`） | 非空 `TargetRef` 在提交事务内由注册的 `TargetAuthorizer` 解析；未知/非本人/已归档统一拒绝；A 用 B 的 canvas/project 提交无 task/billing/binding |
| ID-02 | P0 | `Task.ProjectID` 同时表示 canvas、业务 scope、project/ecommerce | canvas 双写 `ProjectID=CanvasID`（`task/canvasbinding/service.go:55-59`、`:198`、`previs.go:55-63`）；Agent 写业务 scope ID（`app/cloud_agent_sdk.go:96-98`）；旧 run 把 `ProjectID` 当 `CanvasID`（`app/cloud_agent.go:206-213`）；执行、媒体和生成各自解释（`task_execution.go:27-36`、`provider.go:35-42`、`media_assets.go:24-47`） | 新增 `TargetKind/TargetID`；`ProjectID` 只表示真实项目；停止 canvas 双写并完成回填/双读；消费者按 kind 注册，不再猜 ID |
| ID-03 | P0 | Canvas 结果物化从 binding 行铸造 owner 全权 Principal | `materializer.go` 先要求 `task.UserID == binding.OwnerID`，再用 `binding.OwnerID + OwnerScopes()` 建 principal（`task/canvasbinding/materializer.go:42-44`、`:69-76`）；命令 `Authorize` 又是可选（`canvas/commands/service.go:20-60`） | materializer 只接受 `ExecutionLease`/Grant；target、owner、epoch、resolution 在事务内复核；坏 binding/过期 lease 的负例必须拒绝且不写画布 |
| ID-04 | P1 | Cloud Agent 画布写入绕过统一命令授权 | 至少 12 条 `CanvasAtomicWrite + saveCloudAgentDocument` 路径（`app/cloud_agent_canvas_command_write.go:219-225`、`asset_binding.go:211-217`、`batch_table.go:452-458`、`board.go:531-553`、`character_create.go:261-296`、`director_tool.go:448-455`、`drawing.go:175-181`、`history_tools.go:81-86`、`layout.go:278-309`、`storyboard.go:401-428`、`tools.go:381-387`、`undo.go:70-76`）；最终以 owner principal + Agent actor 写入（`canvas_bridge.go:318-418`） | Agent 写画布统一走 canvas `Mutate`/命令内核 + agent grant；principal 为 `agent:<runID>`，owner 为 `run.UserID`；审批/grant 在事务内复核 |
| ID-05 | P1 | Canvas command `Authorize` 可选，主链未注入 | options 为可选（`canvas/commands/service.go:20-24`）；默认只查 self-owner（`:43-60`）；主服务只注入 `Validation`（`app/canvas_command_runtime.go:16`）；bridge 用空 options 新建服务（`app/canvas_bridge.go:324`）；测试锁定默认语义（`canvas/commands/events_gate6_scenarios_test.go:497-501`） | `Authorize` 必选；构造期校验非 nil；未知 target/授权器缺失 fail closed；旧兼容入口必须显式标记并限制调用方 |
| ID-06 | P1 | Task 查询/取消/重试仍是裸 `userID`，运行租约未类型化 | `CreateTask(userID,...)`（`app/task_creation.go:34`）；`task.Service` 的 Query/List（`task/service.go:24`、`:55`）；App 门面（`app/service.go:313-370`）；任务 lease 是字符串字段（`model/models_task.go:55-56`、`repository/repository_tasks.go:61-108`） | `ControlPlane.Submit/Get/List/Cancel/Retry/Subscribe(ctx, p, ...)`；`ClaimNext -> ExecutionLease`；`TaskForExecution(lease)` 取代裸 ID；负例覆盖跨账号和旧 lease |
| ID-07 | P1 | 前端没有显式 `SessionScope`，切换/卸载 flush 不完整 | active scope 是字符串（`web/src/lib/user-scope.ts:18-29`）；切换只显式 flush canvas/asset（`web/src/lib/user-session.ts:24-34`）；同步单独维护 `sessionEpoch` 并直接清空 pending map（`web/src/services/user-data-sync.ts:55-91`、`:903-934`）；只有 `beforeunload` 提示，没有全局 journal flush（`web/src/stores/use-sync-progress-store.ts:85-95`） | `SessionScope{userID,generation}` 一处捕获；锁/key/journal/pairing 全部派生自它；切号与 pagehide 统一 flush 并 fail closed；旧 scope 迟到写回测试 |
| ID-08 | P1 | 生产路径仍直接构造 `OwnerScopes()` owner | `app/canvas_storyboard_split.go:114`、`:254`；`task/canvasbinding/materializer.go:69`；`app/cloud_agent_media_preparation.go:128`；`app/cloud_agent_read_tool.go:182`；`app/cloud_agent_storyboard_generation.go:166`、`:235` | 生产代码零直接 `OwnerScopes()` 构造；只保留显式旧路径兼容并登记；新增架构守卫禁止业务包新造 owner 全权 |
| ID-09 | P2 | CORS wildcard 与 CSRF 纵深未闭合 | `CANVAS_CORS_ORIGINS=*` 设 `allowAny`（`backend/cmd/server/main.go:264-273`）；任意合法 HTTP(S) Origin 通过（`main.go:299-326`）；响应回显 Origin 且 `Allow-Credentials: true`（`main.go:233-243`）；仓库未发现统一 CSRF token；Cookie 为 `SameSite=Lax`（`handler/auth.go:482-505`） | 生产显式 `CANVAS_CORS_ORIGINS` 白名单；启动期拒绝生产 wildcard；评估并补齐请求级 CSRF/Origin 校验；安全测试覆盖 credentials/Cookie |
| ID-10 | P2 | 管理员只有单一 role，宿主空实现放行 | `RequireAdmin` 只判 role（`app/admin_users.go:17-25`）；`authHost/platformHost/promptAdminGate` 在 svc nil 时返回 nil（`auth_bridge.go:53-58`、`platform_bridge.go:46-51`、`prompts_bridge.go:35-40`）；`auth.nopHost` 也放行（`auth/host.go:30-32`） | admin capability 拆分；host 缺失必须 fail closed；组合根测试覆盖 nil/错误注入 |
| ID-11 | P2 | 插件检查不重查账号 active | `RequirePluginForUser` 用 `&model.User{ID:userID}` 构造最小主体（`app/plugin_management.go:364-376`） | 插件检查接收已认证 `model.User` 或重新查 active；补禁用账号负例 |
| ID-12 | P2 | Worker run grant 尚未成为通用资源 grant | `identity/worker.Grant` 只绑定 Worker/owner/user/run/epoch/expiry（`identity/worker/grants.go:14-21`）；Canvas/Task/资源各用各的 owner 查询 | `ResourceRef`/`Capability`/`Grant` 共享类型；Worker grant 可换取限定 target 的内部 grant；所有 sink 复核 target/epoch/expiry |

## 2. 目标架构

### 2.1 分层

```text
handler
  -> auth.CurrentUser
  -> authz.UserPrincipal
  -> business module（canvas / ecommerce / drama / shortplay / cloud agent）
       -> task.ControlPlane（公共门面）
            -> authz（Principal / OwnerScope / Capability / Grant）
            -> generation / billing / assets / provider（窄端口）
            -> task runtime / worker / outbox
       -> canvas.Read / Mutate / Subscribe（仅 canvas 业务需要时）

cmd/server 组合根
  -> 注册 task consumer adapters
       canvas adapter / ecommerce adapter / drama adapter / shortplay adapter
```

`app` 的目标是拆空：只保留尚未迁移的业务实现，不再承担装配。`cmd/server` 是唯一组合根，负责构造并注入域包；`service` 是 handler 的稳定导入面，迁移完成后只做域包符号的纯别名。域包必须可以直接 import，不依赖 `app` 或 `service`。

依赖方向必须保持无环：

- `internal/task` 核心不 import canvas、ecommerce、drama、shortplay、cloud agent。
- `internal/taskadapters/canvas` 等适配器 import task 公共 API 和对应业务公共 API。
- `canvas` 核心不 import task 核心；canvas 任务适配器可以 import 两者。
- 业务包不 import `internal/auth`；认证只在 handler/cmd 边界完成。
- `identity` / `authz` 不 import repository、database、业务域包。

### 2.2 包布局

```text
internal/auth                    现有认证和账户生命周期
internal/identity                主体/owner/capability/grant 纯类型
internal/authz                   授权内核、授权器注册表、主体铸造入口
internal/task                    task 公共契约和 ControlPlane 门面
internal/task/internal/...       task 实现细节，仅 task 包可 import
internal/taskadapters/canvas     canvas TargetAuthorizer + ResultSink
internal/taskadapters/ecommerce  ecommerce TargetAuthorizer + ResultSink
internal/taskadapters/drama
internal/taskadapters/shortplay
```

`taskadapters` 是适配器层，不是第二个 app，也不是业务编排层。每个适配器只做两件事：验证目标资源归属并签发 grant；把 task 结果投递到本域。

### 2.3 task 的定位

task 不是 `generation` 这种单调基础能力，也不是 canvas/ecommerce 的私有子模块。它是有状态机、队列、租约、终态和事件的控制面域包：

- 拥有任务表、租约、状态机、终态、计费交接、输出登记和任务事件。
- 不拥有 canvas 节点、ecommerce 项目、drama 分集等业务状态。
- 对消费者暴露规范化门面，不暴露 GORM model、binding 表和原始输入 JSON。

### 2.4 与基础能力侦察组的边界

并发会话正在盘点 task/身份之外的建包机会（错误/重试、关联/审计/脱敏、durable job、资源生命周期、配置/策略、Agent 运行时、前端平台等），其文档组以 `foundational-capability-prerequisites.md` 为准。本文只负责 F0：`identity + authz + task`，不修改那组侦察报告的技术判断。

边界固定为：

- 其他基础能力包可以消费 `authz` 的 Principal/Grant 和 task 的 ExecutionLease，但不得另造身份、owner 判定或第二套任务控制面。
- 本文不把错误/重试、durable job、资源引用、配置策略或 Agent 运行时塞进 `identity/authz/task`；这些由对应基础包拥有。
- 如果侦察组发现某个能力需要身份/归属输入，应在自己的合同里声明“消费 authz”，而不是在消费端临时拼 owner 或 capability。

## 3. 身份与授权基础能力

### 3.0 身份层唯一性（硬规则）

身份/授权不是可以让消费者各自实现的“公共工具”，而是全局唯一基础层：

- `auth` 只回答“当前请求是谁”：Session、Token、过期、账号 active 和账户生命周期。
- `identity` 只提供纯类型：`Principal`、`ActorRef`、`OwnerScope`、`ResourceRef`、`Capability`、`Grant`；不读数据库、不铸造主体。
- `authz` 是唯一主体铸造和授权裁决入口：用户/管理员/Agent/Task Worker 的 Principal，`TargetAuthorizer`、capability 裁剪和 fail-closed 规则都在这里。
- `task` 只消费 `authz` 铸造的 Principal/Grant，并为 worker 生成带 owner、target、epoch、capability 的 `ExecutionLease`。

以下行为是硬门禁违规，不允许用“快速迭代”“过渡期”“先能跑”豁免：

- 消费者从 `userID`、`ownerID`、binding 行、请求正文、metadata、cookie 或持久化记录自行拼 `identity.Principal`。
- 消费者在本地定义自己的 owner/capability/grant 结构，或复制一套 `OwnerScopes()` 语义。
- 消费者以“空 host 放行”“默认 authorizer”“查不到就当作没有归属”“先跳过 target 校验”等方式兜底。
- 在文档或注释里把“消费端临时构造身份”写成可接受方案；这类口径必须改为“由 authz 铸造/由 task lease 派生，缺失 fail closed”。

过渡期只允许一个方向：旧字段和旧调用留在 `identity` 内做显式兼容，消费者只接收已经铸造好的类型；新增消费点不得再写旧形态。其他基础能力包可以消费 `authz` 的 Principal/Grant，但不得另造第二套身份或授权内核。

### 3.1 认证继续使用 `internal/auth`

复用范围：

- `auth.Service.CurrentUser`：解析 Session、校验 Token、过期时间和用户 active 状态。
- 登录、注册、OAuth、密码、邮箱验证、登录日志、用户禁用。
- `model.User` 的 `Role`、`Status`、`UserGroup` 作为账户事实。

不把权限判断继续塞进 `auth`。`auth` 只回答“当前请求是谁”，不回答“他能对哪个资源做什么”。

### 3.2 `identity` 纯类型

```go
type OwnerKind string

const OwnerUser OwnerKind = "user"

type OwnerScope struct {
    Kind OwnerKind
    ID   string
}

type ActorKind string

const (
    ActorUser   ActorKind = "user"
    ActorAgent  ActorKind = "agent"
    ActorWorker ActorKind = "worker"
    ActorSystem ActorKind = "system"
)

type ActorRef struct {
    Kind ActorKind
    ID   string
}

type Principal struct {
    Actor        ActorRef
    Owner        OwnerScope
    Role         Role
    Capabilities CapabilitySet
    ClientID     string
}

type ResourceKind string

type ResourceRef struct {
    Kind ResourceKind
    ID   string
}

type Grant struct {
    ID           string
    Subject      string
    Owner        OwnerScope
    Target       ResourceRef
    Capabilities CapabilitySet
    Epoch        int64
    ExpiresAt    time.Time
}
```

规则：

- `OwnerScope.Kind` 当前只用 `user`，但不要继续把“owner 就是 user ID 字符串”写死；未来 workspace/team 可以复用同一组索引和 Grant。
- `Principal` 是最小身份，不携带 `model.User`、密码、邮箱、手机号等账户正文。
- `Grant` 可以有两种实现：task 内部用 DB 行 + lease 约束；外部 Agent Worker 继续复用 `identity/worker` 的 HMAC 签名模式。两者的校验语义一致：owner、target、capability、epoch、expiry 全部匹配。
- 迁移期保留现有 `Principal.ID/OwnerID/Scopes` 供未迁移消费者编译；新代码只写 `Actor/Owner/Capabilities`，并在 P9 删除旧字段。禁止新增 `OwnerScopes()` 直接构造。

### 3.3 `authz` 授权内核

```go
type PrincipalFactory interface {
    User(*model.User) (identity.Principal, error)
    Agent(worker.Grant) (identity.Principal, error)
    Task(task.ExecutionLease) (identity.Principal, error)
}

type Authorizer interface {
    Authorize(ctx context.Context, p identity.Principal, action Action, target identity.ResourceRef) (identity.Grant, error)
}

type TargetAuthorizer interface {
    Authorize(ctx context.Context, p identity.Principal, action identity.Capability, target identity.ResourceRef) (identity.Grant, error)
}

type TargetRegistry interface {
    RegisterTarget(kind identity.ResourceKind, authorizer TargetAuthorizer) error
}
```

铸造规则：

- 用户 Principal 只能由 handler 边界的 `auth.CurrentUser` + `authz.UserPrincipal` 产生。
- 管理员 Principal 必须走显式 `admin` capability，不能把 admin 身份塞进普通用户 owner 路径。
- Agent Principal 只能由校验通过的 worker grant 产生。
- Task Worker Principal 只能由 `ExecutionLease` 产生。
- 业务包不能构造 `identity.Principal{Role:"owner", Scopes:OwnerScopes()}`。
- `PrincipalFactory`、`Authorizer`、`TargetAuthorizer` 或注册表为空、未注册、返回错误时一律 deny；不允许“空 host 放行”或“默认 authorizer”作为生产缺省。
- target 授权器注册表属于 `authz`；结果投递 `ResultSink` 注册表属于 task 公共契约，消费已经铸造的 Grant/ExecutionLease，不反向 import `authz` 内部实现。

能力快照与实时复核：

- 请求开始时生成 Principal/Capability 快照，用于提交和读权限判断。
- 强校验写路径在事务内重新验证 owner、target、用户 active 状态、配额和关键功能开关。
- 任务执行时 worker 重新读取运行时策略；账号禁用、功能撤销、配额变化不能让旧 lease 继续无限执行。

#### 3.3.1 Scope 查询归属（硬边界）

“scope 查询”必须拆成四层，不能集中到 task 或任一消费者：

| 能力 | 唯一归属 | 约束 |
| --- | --- | --- |
| `OwnerScope`/`ActorRef`/`ResourceRef`/`Capability`/`Grant` 类型 | `identity` | 纯类型，不依赖 repository/model/业务域 |
| 成员、租户、workspace、target 的 scope 解析与扩权 | `authz` | 只有这里可以把 Principal 解析成有界 `ResolvedScope` 或 `Grant`；未注册、为空、超时、异常一律 deny |
| task 自身按 owner/consumer/kind/status/target 分页查询 | `task` | owner 只来自 `Principal.Owner`；Filter 不得出现 `OwnerID`、`ScopeIDs`、`TenantIDs` 等调用方可控扩权字段 |
| canvas/ecommerce/drama/shortplay 的项目、订单、剧集查询 | 各业务域 | task 不 join 消费者表，不解释消费者私有 scope |
| 前端 user-scope 存储与 Query key | `web/src/lib`、`web/src/services` | 只消费 `SessionScope`，不是后端授权边界 |

- `authz` 解析结果必须有界、可过期、可枚举；task 只消费解析后的 `OwnerScope`/`Grant`，不接受裸字符串列表。
- `task.Filter.Target` 只是任务过滤条件，不是授权依据；target 授权仍由提交/重试时的 `authz.TargetAuthorizer` 完成。
- Agent 的 `ScopeType/ScopeID` 是业务上下文，不是 owner scope；两者不得混用。
- 历史任务固化提交时的 owner/target；成员关系变化不得让旧任务漂移到新 owner，读取和重试必须重新授权。
- 迁移期 `tasks.user_id` 兼作 user-kind owner ID 是已登记债务；新增 workspace/team owner 前必须增加真正的 owner 列，不能继续复用 `user_id`。

#### 3.3.2 scope 查询能力的落点（裁决）

结论：**scope 的解析、扩权和跨域查询能力归 `authz`，不归 task。** task 只做“已经解析出的 owner scope 内的任务查询”。这样 task 不需要知道 workspace、team、ecommerce 项目或 canvas 私有分组如何展开，也不会因为新增一种 scope 就要改 task 核心。

| 问题 | 错误做法 | 正确落点 |
| --- | --- | --- |
| “我属于哪些 workspace/team” | task 里加 `ScopeIDs` 过滤或 join 成员表 | `authz.ScopeResolver.ResolveSet`，有界返回 `ResolvedScopeSet` |
| “这个 target 属于哪个 owner” | 消费者自己查表再拼 `Principal` | `authz.TargetAuthorizer` 在提交/写入事务内裁决 |
| “任务中心按 scope 列表查任务” | `task.List(scopeIDs...)` 或 handler 直接拼 repository | 先 `authz` 解析成 `[]OwnerScope`，再对每个 owner 调 `task.List`；跨 owner 聚合放查询侧（任务中心适配器），不进入 task 核心 |
| “任务中心列表/详情/事件” | handler 直接调 `svc.TasksWithOptions` 或 repository | `internal/taskadapters/taskcenter` 消费 `task.ControlPlane` + `authz.ScopeRegistry`；单 owner 直接 `task.List/Get`，多 owner 先解析再有界聚合 |
| “画布/电商项目列表” | task 返回业务项目 | 各业务域自己的查询；task 只返回 `TargetRef` |

约束：

- `ScopeResolver` 结果必须有界（`MaxResolvedOwners`）、可过期，并且 capability 不得超过 Principal 快照；未注册的 kind 直接 deny。
- 多 owner 查询不允许退化成“无 owner 过滤的全局查询”。任务中心若需要聚合多个 owner，必须先拿到解析结果，再按 owner 分批查询并显式标记来源，不能把空列表当成“查全部”。
- 单 owner（`user`）路径可以走 task 的常规 `Principal` 查询；只有确实需要 workspace/team 这类多 owner 时，才引入 `ResolveSet` 和聚合查询，且必须先有真实 resolver 和成员存储，不能靠请求参数推断。
- task 的 `Filter` 永远不出现 `OwnerID`、`ScopeIDs`、`TenantIDs`；scope 选择是控制面入参，不是可被调用方任意扩张的过滤字段。
- `authz` 先提供纯 `PrincipalScopeResolver` 解析 `ScopeUser`，不读库；workspace/team resolver 必须与成员存储一起引入，不能先造一个“看起来能扩权”的空实现。
- `taskadapters/taskcenter` 是查询侧唯一聚合点；它不得把 scope 列表塞进 `task.Filter`，也不得绕过 `task.ControlPlane` 直查 repository。
- 前端 `SessionScope` 只是浏览器存储/请求隔离，不是后端授权；后端不信任前端传来的 scope 列表。

### 3.4 现有 access 类模块的归位

项目里叫 access 的模块至少分四类，不能全部并入一个包：

| 现有模块 | 当前职责 | 目标归属 | 是否并入授权内核 |
| --- | --- | --- | --- |
| `internal/identity/worker/grants.go` | 外部 Agent Worker 的签名运行租约 | 提升为 `identity.Grant` / `authz` 的 Grant 语义；worker 身份注册保留在 `identity/worker` | 是，复用其 owner/user/run/epoch/expiry 校验模式 |
| `internal/identity/principal.go` | 薄 Principal 和 `OwnerScopes()` | 扩展为 identity 纯类型，`OwnerScopes()` 只留旧路径兼容 | 是 |
| `internal/auth` 的 OAuth access token、验证码、Session | 认证和账户生命周期 | 保持在 `auth` | 否 |
| `internal/assets/access.go` | 资源 URL、CDN/源站/本地/代理投递策略 | 归 `assets` 的资源投递能力，建议后续改名 `assets/delivery` | 否，注释已明确要求调用方先完成归属授权 |
| `app/resource_access.go` | 资源归属查询 + 投递解析 | 拆分：归属检查走 authz，投递继续走 assets delivery | 部分 |
| `userGroupAccess`、`cloud_agent_selection_access` | 用户组/管理员对模型、渠道、价格的可见性 | 抽成共享的 model access policy（如 `internal/access/modelaccess` 或 `internal/modelcatalog/access`），消费 Principal/Capability | 是上移到基础策略，但不是账号归属授权内核 |
| `cloud_agent_permission.go`、`cloud_agent_write_policy.go` | Agent 运行中 `request_approval` / `auto` 权限、写审批 | 留在 cloud agent 领域，消费 authz capability | 否，领域运行策略 |
| `workbench.ResourceAccessIssuer` | Workbench 资源访问 URL 签发 | 留在 workbench/assets 投递边界 | 否 |
| `repository/billing_authorization.go` | 订单扣费上限校验 | 留在 billing/repository | 否 |
| `canvas/commands` 的 `authorize` | canvas 命令级 owner/role/scope 校验 | 通用 capability 检查走 authz；canvas 命令语义校验留在 canvas | 部分 |
| `handler/security.go` 等脱敏逻辑 | HTTP 安全与密钥脱敏 | 留在安全/日志能力 | 否 |

结论：

- 应该并入新能力包的是 **主体、OwnerScope、Capability、Grant、授权器注册表和归属授权**。
- 不应并入的是 **资源投递、模型可见性、Agent 权限模式、计费上限、认证和脱敏**。
- 新包建议命名为 `internal/authz`，避免与 `assets/access`、`userGroupAccess` 混淆；`identity` 只放纯类型。
- `userGroupAccess` 是真正跨 model/finance/drama/ecommerce/cloud agent 复用的访问策略，适合从 app 上移，但应作为 **model access policy**，不是账号归属授权。

### 3.5 架构守卫

新增或调整守卫：

- `internal/auth` 只允许 handler/cmd 及明确登记的边界包 import；业务域包禁止 import。
- `internal/identity`、`internal/authz` 不得 import repository/database/业务域包。
- 业务域包不得 import `internal/task/internal/...`。
- 只有 `internal/task` 可以写 task/task-grant/task-outbox 等控制面表。
- 只有 `internal/canvas/commands` 可以写 canvas 命令、epoch、回执和实体版本表。
- 新顶层包必须先登记 `architecture/package_roles.go`，`taskadapters` 作为显式适配器角色登记。

## 4. Task 公共门面

### 4.1 对外接口

```go
package task

type ControlPlane interface {
    Submit(ctx context.Context, p identity.Principal, sub Submission) (Handle, error)
    Get(ctx context.Context, p identity.Principal, id TaskID) (View, error)
    List(ctx context.Context, p identity.Principal, f Filter) (Page, error)
    Cancel(ctx context.Context, p identity.Principal, id TaskID) error
    Retry(ctx context.Context, p identity.Principal, id TaskID) error
    Subscribe(ctx context.Context, p identity.Principal, f Filter) (<-chan Event, error)
}
```

消费者只 import 这个门面和公开 DTO，不 import `model.Task`、`repository` 或 task 内部实现。

#### 4.1.1 查询作用域

- `ControlPlane` 的每个方法只接收 `identity.Principal`；没有 `ListForUser(userID)`、`ListForScope(scopeIDs)` 一类旁路。
- owner 由 `Principal.Owner` 派生，target 授权由 `authz.TargetAuthorizer` 在提交/重试事务内完成。
- `Filter` 只承载任务语义过滤（consumer、kind、status、target、游标、limit），不得承载 owner、tenant 或 capability。
- 跨 owner 读取统一返回 not-found，不泄漏任务存在性；管理员查询必须走独立 admin 门面和显式 capability。
- 仓储的 `TasksForControlOwner(ownerKind, ownerID, ...)` 是控制面内部端口，不是消费者 API；不得从 handler 直接调用。

### 4.2 规范化 DTO

```go
type TaskKind string
type Status string
type TargetKind string
type ConsumerKind string

type TargetRef struct {
    Kind TargetKind
    ID   string
}

type Submission struct {
    Kind        TaskKind
    Target      TargetRef
    Consumer    ConsumerKind
    Spec        Spec
    Idempotency IdempotencyKey
}

type Handle struct {
    TaskID  TaskID
    Status  Status
    Receipt Receipt
}

type View struct {
    ID        TaskID
    Kind      TaskKind
    Status    Status
    Stage     string
    Progress  int
    Target    TargetRef
    Consumer  ConsumerKind
    Result    *ResultRef
    Error     *ErrorView
    CreatedAt time.Time
    UpdatedAt time.Time
}

type Event struct {
    TaskID   TaskID
    Sequence int64
    Type     EventType
    Status   Status
    Progress int
    Result   *ResultRef
    Error    *ErrorView
}
```

要求：

- `Submit` 不接收 `userID`/`ownerID`。owner 由 task 从 Principal 和 Grant 派生。
- 非空 `TargetRef` 必须有注册的 `TargetAuthorizer`；未知 kind、未注册、非本人资源 fail closed。
- `View` 不返回原始 `InputJSON`、binding 表、密钥、上游请求正文。
- `Event` 使用规范任务事件，任务中心和 Agent 通知共用；不把 canvas 业务字段塞进通用事件。
- 错误使用稳定的 code/reason/retryable，不把 SQL、上游地址、密钥写进公开错误。

## 5. Task 内部控制面

### 5.1 提交流水线

```text
Principal
  -> capability 检查
  -> TargetAuthorizer 在事务内验证目标并返回 Grant
  -> idempotency 解析/冲突检查
  -> 计费/配额预留
  -> 同一事务写 task + grant + generic binding + outbox
  -> wake worker
```

约束：

- target 授权必须在 task 提交事务内完成，不能先创建任务再异步补校验。
- 消费者不提供 `Commit(tx *repository.Repository)` 这种宽事务接口；task 提供受控事务端口，消费者只能做本域必要的预留/绑定。
- canvas 提交必须保持“画布命令 + 任务 + 绑定”同一事务；不能为了通用化拆成两个事务。
- task 只写自己的表；canvas pending marker 由 canvas adapter 在同一事务内通过 canvas 公共写入缝完成。

### 5.2 执行流水线

```text
ClaimNext -> ExecutionLease
  -> 重新校验账号/功能/配额
  -> generation / provider
  -> 终态 + 计费结算 + 输出登记
  -> task event/outbox
  -> ResultSink 投递
```

约束：

- `ClaimNext` 可以跨 owner 领取，但只能返回带 owner、grant、lease token 的 `ExecutionLease`。
- worker 不允许按裸 task ID 重新读取任意任务；执行期读取使用 `TaskForExecution(lease)`。
- 终态、计费和 outbox 在同一事务；结果 sink 使用 `(taskID, resolutionVersion)` 幂等。
- 账号禁用、功能撤销、配额不足在领取后重新检查，不能只依赖提交时的能力快照。

### 5.3 数据模型

task 控制面表建议：

- `tasks`：owner scope、task kind、target kind/id、consumer、status、stage、progress、lease、billing、result/error、时间戳。
- `task_grants` 或 `task_bindings`：task ID、owner、target、consumer、grant ID、epoch、idempotency key、resolution version。
- `task_outbox` / `task_events`：任务事件、投递状态、重试、幂等游标。
- `task_logs`：按 owner 范围记录，不把敏感正文写进公开日志。

字段迁移：

1. 保留 `tasks.user_id` 作为当前 `OwnerScope.Kind=user` 的快速索引；新增 `owner_kind` 时默认 `user`。
2. 新增 `target_kind` / `target_id`；从 `canvas_task_bindings`、ecommerce metadata 和旧 `project_id=canvasId` 回填。
3. `tasks.canvas_id` 继续作为可空索引，不再作为授权依据。
4. `tasks.project_id` 只表示真实项目归属；停止 `project_id=canvas_id` 双写。
5. 回填和双读验证完成后，清理旧语义；v117 的 `canvas_id` 迁移纳入本阶段完成。

### 5.4 幂等键

唯一键至少包含：

```text
owner_scope + consumer + target_kind + target_id + epoch + actor_id + client_id + operation_id
```

不能只用全局 `operation_id`，也不能让不同账号的相同 operation ID 冲突或互相覆盖。已有 canvas 任务唯一索引语义保留，但由 task 统一拥有。

### 5.5 计费与能力端口

- billing 只接收订单级单调动作，不知道 task ID。
- task runtime 持有 task 级计费策略，通过消费侧 `BillingLifecycle` 端口调用 billing。
- generation 只出生成能力和错误分类，不 import task。
- assets 只出媒体能力，不拥有 task/canvas 语义。

## 6. 消费者适配器

### 6.1 Canvas

适配器建议放在 `internal/taskadapters/canvas`，或 `internal/canvas/taskbinding`，但必须保证 canvas 核心不 import task 内部。

职责：

- `TargetAuthorizer`：验证 Principal 对 canvas、节点、epoch、命令权限的归属；返回 canvas target grant。
- `ResultSink`：在 task 终态后通过 canvas `Mutate`/命令内核写回结果；保持现有 CAS、回执、幂等和锁顺序。
- 不构造 owner 全权 principal；使用 task grant 或显式系统写入 grant。
- 不在 canvas 当前模块里修 task 根因问题；canvas 只提供本域授权和结果投递能力。

### 6.2 Ecommerce

- target 使用 `TargetRef{Kind:"ecommerce_project", ID: ...}`。
- ecommerce adapter 自己校验项目归属，不再让通用 task 准入检查 `metadata.ecommerceProjectId`。
- 结果 sink 更新 ecommerce 项目/plan；task 核心不 import ecommerce。

### 6.3 Cloud Agent

- Agent run 的 Principal 来自校验通过的 run grant，owner 是 run.UserID，actor 是 `agent:<runID>`。
- Agent 任务通过 `task.Submit(agentPrincipal, ...)` 提交，不再 `app.CreateTask(run.UserID, ...)`。
- Agent 写 canvas 使用 canvas `Mutate` + agent grant，不构造 owner 全权 principal。

### 6.4 Drama / Shortplay

- 各自注册 target authorizer 和 result sink。
- task 只保存 target/consumer 和通用结果引用；业务状态留在本域。

### 6.5 任务中心与前端

- 任务中心统一走 `task.List/Get` 和 task 事件流，不再拼 app/repository 查询。
- 普通 Agent 内容通知走 task 事件追赶，不再让 canvas 自己 full GET。
- 前端同步层使用显式 `SessionScope{userID, generation}`；锁、存储键、journal、pairing key 全部由该 scope 派生，异步回调不得重新读取“当前账号”。

### 6.6 D2 接管口径

D2 不再作为所有细节必须逐项清零的瀑布阶段，但会直接造成跨 scope 写入、覆盖用户未确认编辑、首次恢复跳过安装、远端新增被遮蔽或普通 Agent 通知仍全量读的路径保留过渡防线。归属按以下方式进入本轮施工，不继续在 canvas 业务层加深：

| D2 finding | 当前处置 | 最终归属 | 本轮处理 |
| --- | --- | --- | --- |
| P1-D2-01 锁/存储 scope 不一致 | 已加锁内固定 scope、提交前会话守卫、排队任务 dispose 后不复活 | 通用同步运行时/锁与持久化基础设施 | R1 建 `SessionScope`；R4 接入同步层 |
| P1-D2-02 数组保护遮蔽远端新增 | 已按 id 保留本地 delta，同时安装不相交远端变化 | canvas 投影适配层 | 当前提交保留；R4 canvas adapter 验收 |
| P1-D2-03 旧 previous 覆盖新编辑 | 已加验收缝与接线层安装前重读 | canvas 适配器 + 同步运行时 | R4 保留并补专项 |
| P1-D2-04 首次引导跳过安装 | 无有效配对的首次恢复即使零事件也强制安装一次 | canvas 恢复边界 | R4 验收 |
| P1-D2-05 降级镜像不参与续追 | 已读取同会话降级镜像续追；跨片长历史延期 | 通用同步运行时 | R1/R4；跨片证据登记 D2-05 |
| P1-D2-06 status 临时失败阻断恢复 | 暂不继续修 | platform/sync status | 登记 D2-06，随状态/租约能力关闭 |
| P1-D2-07 Agent 内容通知仍走旧链 | 普通 Agent 内容通知改走事件追赶；显式 restore/undo 保留 | 事件传输层 + task 通知 | R4/R6 接 task 事件 |
| P2-D2-08 文本正文恢复未对齐 | 登记债务 | assets/内容能力 | 登记 D2-08，不在本 PR 扩展 |
| P2-D2-09 证据映射超过执行范围 | 不追旧矩阵，跑受影响专项并记录真实结果 | 测试策略 | 登记 D2-09，汇总阶段重算 |
| P2-D2-10 规范正文存储键冲突 | 已完成 | — | 保持 |

当前工作树已提交的 D2 过渡修复是基线，不回滚。后续 agent 只在自己的文件范围内继续，不把 D2 的锁/镜像/状态容错继续做成 canvas 私有机制。

## 7. 跨账号与数据安全不变量

以下不变量是硬门禁，不允许用“快速迭代”豁免：

1. `Task.UserID`/`Owner` 只能由 task 从 Principal 和 Grant 派生，消费者不能传。
2. 非空 target 必须在提交事务内解析为当前 principal 拥有的资源；未知/非本人资源拒绝，禁止“查不到就当没有”。
3. 业务包不得构造 `OwnerScopes()`、owner 全权 Principal，或任何本地 owner/capability/grant 结构；worker/materializer 只用 `ExecutionLease`/Grant。
4. task 查询、列表、取消、重试、事件订阅全部按 owner scope 过滤；管理员走显式 admin 路径。
5. worker 可以跨 owner 领取，但 lease 绑定 owner、target、epoch、capability；不能用裸 task ID 越界读写。
6. 幂等键包含 owner、consumer、target、epoch、actor、client、operation；跨账号相同 operation ID 不冲突。
7. `ProjectID` 不再承载 canvas ID；`TargetKind/TargetID` 是唯一资源语义。
8. 任务结果 sink 必须重新验证 grant 和 resolution，不能信任绑定行里的裸 owner ID。
9. 公开任务 View/Event/日志不包含密钥、上游地址、Cookie、原始敏感输入。
10. 前端 SessionScope 一旦捕获不可重读；切账号后旧 scope 的锁和存储写入必须 fail closed。

契约测试至少覆盖：

- A 用 B 的 canvas/ecommerce 目标提交任务失败，且不产生 task/billing/binding。
- A 查询/取消/重试 B 的任务失败。
- B 的 task 结果不能写 A 的 canvas。
- 两账号使用相同 operation ID 不冲突、不串数据。
- worker 领取 B 的任务只能写 B 的 canvas。
- 损坏/篡改 binding owner、target、epoch 时写回在命令执行前失败。

## 8. 迁移阶段

### 8.0 施工轮次、文件所有权与提交规则

同一个文件在同一轮只能有一个 owner；跨轮共享契约必须等上一轮提交后再开工。每个 agent 只暂存自己声明范围内的路径，使用 `git add -- <paths>`，不用 `git add -A`。即使专项测试暂时红，完成一个可评审切片后也要提交；提交说明必须记录真实测试结果、未跑项和新增技术债。D2 过渡修复已作为基线提交 `8b3da349b`，不得回滚或重写。

| 轮次 | 任务 / agent | 独占写入范围 | 前置 | 退出条件 |
| --- | --- | --- | --- | --- |
| R1 | `identity_authz_foundation` | `backend/internal/identity/**`、新增 `backend/internal/authz/**`、`backend/internal/architecture/package_roles.go` | 无 | identity/authz 可编译；OwnerScope、ActorRef、Capability、Grant、TargetAuthorizer/Registry 和 fail-closed 负例存在；不接 app/task，不迁移消费者 |
| R1 | `web_session_scope_foundation` | 新增 `web/src/lib/session-scope.ts`、新增 `web/test/session-scope.test.ts` | 无 | `SessionScope{userId,generation}` 及捕获/比较 helper 可独立测试；不改现有 D2 文件和页面 |
| R2 | `task_contract_skeleton` | 新增 `backend/internal/task/contract*.go`、`backend/internal/task/contract*_test.go` | R1 identity | 公共 DTO/ControlPlane/ExecutionLease/TargetRef 不依赖 repository/model；任务核心不 import 消费者；契约负例覆盖空 principal、未注册 target、越权查询 |
| R3 | `task_core_submission` | 现有 `backend/internal/task/*.go`、`backend/internal/task/runtime/**`、`backend/internal/model/models_task.go`、`backend/internal/repository/repository_tasks.go`、相关迁移 | R2 | Principal 提交、target fail-closed、owner 派生、幂等和 lease fencing 成立；旧消费者可暂时红并登记 |
| R4 | `canvas_adapter` | 新增 `backend/internal/taskadapters/canvas/**`、`backend/internal/task/canvasbinding/**`、`backend/internal/app/canvas_task_submitter.go`、canvas command 构造点 | R3 | canvas TargetAuthorizer/ResultSink 契约与适配器骨架；materializer 目标形态不再造 `OwnerScopes()`；`Authorize` 构造期必选；跨账号坏 binding 负例拒绝。组合根接线另拆 `canvas_adapter_wiring` |
| R4b | `canvas_adapter_wiring` | `backend/internal/app/canvas_command_runtime.go`、`backend/internal/app/canvas_bridge.go`、`backend/internal/app/service.go`、`cmd/server/main.go`、canvas 组合根测试 | R4 canvas_adapter | authorizer/sink 在组合根真实注册；命令服务构造缺 authorizer 即失败；旧 app 路径保留但登记退出阶段；组合根负例覆盖 nil/未注册/坏 binding |
| R4 | `web_session_scope_integration` | `web/src/lib/user-session.ts`、`web/src/lib/user-scope.ts`、`web/src/services/user-data-sync.ts`、对应测试 | R1 web | 同步锁/journal/配对键由 `SessionScope` 派生；切号/pagehide flush；旧 scope 迟到写回负例 |
| R4 | `authz_scope_resolver` | 新增 `backend/internal/authz/scope*.go`、对应测试 | R1 identity/authz | `ScopeRef`/`ResolvedScope`/`ScopeResolver` 纯契约；按 scope kind 注册；未注册、空 scope、越权扩权 fail-closed；不接 repository |
| R5 | `cloud_agent_identity` | `backend/internal/app/cloud_agent_*.go`、cloud agent 专用测试 | R4 canvas/R4b | Agent principal 来自 run grant；actor=`agent:<runID>`；画布写入走 canvas adapter/Mutate；移除 owner 全权构造和 `ProjectID` 当 canvas 身份 |
| R5 | `ecommerce_adapter_skeleton` | 新增 `backend/internal/taskadapters/ecommerce/**` | R3 | ecommerce target authorizer/sink 纯适配器与负例；不接组合根 |
| R5b | `ecommerce_adapter_wiring` | ecommerce 组合根/测试 | R5 ecommerce | ecommerce target authorizer/sink 真实注册；通用 task 不再特判 ecommerce metadata；跨账号项目负例 |
| R6a | `taskcenter_query_adapter` | 新增 `backend/internal/taskadapters/taskcenter/**`、`backend/internal/authz/principal_scope*.go`、对应测试 | R4 scope / R3 task | 任务中心查询适配器只消费 `task.ControlPlane`；`ScopeUser` 由纯 resolver 解析，多 owner 有界聚合；`task.Filter` 不新增 scope 字段；不接 handler、不迁 web |
| R6b | `drama_shortplay_adapter` | 新增 `backend/internal/taskadapters/drama/**`、`shortplay/**`，必要的适配器测试 | R4/R5 | drama/shortplay 的 target authorizer/sink 只消费 task 公共契约；旧 `CreateTask`/`DramaJob` 直写点登记退出，不在旧 app 旁路加深 |
| R6c-backend | `taskcenter_handler` | `backend/internal/handler/routes.go` 任务查询段、新增 `backend/internal/app/taskcenter_runtime.go`、`backend/internal/model/models_task.go` 的 owner_kind 默认写点、`backend/internal/repository/repository_task_controlplane.go` 的 owner-fenced 批量摘要读、对应测试 | R6a | 先补齐新任务 `owner_kind` 写入；app 构造生产 `taskcenter.QueryAdapter`；handler 用已铸造 Principal 查询；`TaskSummary` 摘要桥登记 `TASKCENTER-04`；`projectId` 过滤暂在 app 摘要桥内完成并登记 `TASKCENTER-05` |
| R6c-web | `taskcenter_client` | `web/src/services/api/task-center.ts`、`web/src/pages/tasks/**`、对应测试 | R6a | 列表/详情/轮询按 `SessionScope` 捕获；旧 scope 响应丢弃；不把 scope 传给后端作授权依据 |
| R6 | `cleanup_and_guard` | `backend/internal/architecture/**`、`backend/internal/service/**`、`cmd/server` 组合根、旧 `canvas/tasks`、baseline、文档收口 | 全部 | 统一 SinkRouter、注册 drama/shortplay、删除旧直写；架构守卫落地；`TaskForUser` 旁路、`OwnerScopes()` 新用法、`project_id=canvas_id` 双写和旧生命周期清零或登记；baseline 只减不增 |
| R6f | `app_cutover_guard` | `backend/internal/architecture/**`（app-shrink 守卫）、`backend/cmd/server/**`、`backend/internal/service/**`、相关测试 | R6 | `internal/app` 无新增生产文件（守卫只看文件清单）；`cmd/server` 成为唯一装配点；`service` 别名直接指向域包；`app` 仅剩未迁移实现且文件数持续下降 |

每轮提交后由主 agent 只做两件事：检查 `git show --stat` 与该轮声明路径是否一致；把新发现写入本文技术债表。下一轮在新提交之上开工，不等待全量测试。

### P0：契约与门禁冻结

- 新增本文和实施清单。
- 在 `architecture` 增加 task/authz 边界规则和跨账号契约测试骨架。
- 建立技术债登记表，把 §1.5 的 ID-01–ID-12 和 D2 遗留登记为施工输入，不在本阶段修消费者。
- 冻结 P0 目标不变量：未知/非本人 target 必须拒绝、`ProjectID` 不得承载 canvas 身份、materializer 不得从 binding 造 owner 全权；后续阶段逐项关闭。
- 退出条件：契约编译、边界测试负例可运行；ID-01/ID-02/ID-03 有明确归属和退出门槛；不要求现有全量测试绿。

### P1：`identity` + `authz`

- 扩展 identity 纯类型：OwnerScope、Actor、Capability、Grant。
- 新增 authz：PrincipalFactory、Authorizer、TargetAuthorizer、Registry。
- 复用 `identity/worker` 的 grant 校验模式；把 worker 身份注册与通用 grant 分离。
- 登录/账号继续用 `auth`；handler 边界只新增 principal 转换，不重写全部 handler。
- 退出条件：基础契约测试和越权负例通过；业务包没有新增 `OwnerScopes()` 构造。

### P2：task 公共契约与模型

- 建立 task 公共 DTO/接口、ControlPlane 骨架。
- 新增 target/consumer/grant/outbox 模型和迁移；回填旧数据。
- 停止新增 `project_id=canvas_id` 双写；`canvas_id` 作为索引保留。
- 退出条件：task 包可独立编译；公共契约不包含 `model.Task`/repository 类型；迁移回填测试通过。

### P3：task 提交流水线

- 实现 Principal -> TargetAuthorizer -> Grant -> task/billing/binding/outbox。
- 实现幂等、owner-scoped 查询、取消、重试。
- 提供受控事务端口，供 canvas 等需要同事务预留的适配器使用。
- 退出条件：跨账号提交/查询负例通过；task 是唯一 task 表写入口。

### P4：worker、终态、事件

- 实现 ExecutionLease、领取/续租、终态协调、计费交接、输出登记、outbox。
- 保留现有 billing 幂等、租约 fencing、迟到结果和取消语义。
- 退出条件：租约越界、终态重放、计费/退款幂等测试通过。

### P5：canvas 适配器与迁移

- 把 `task/canvasbinding` 的业务适配逻辑移出 task 核心。
- 实现 canvas TargetAuthorizer + ResultSink；保持 commands 单事务/CAS/回执。
- canvas 提交改走 task.ControlPlane；不再 `app.CreateTask(p.OwnerID, ...)`。
- materializer 不再构造 `OwnerScopes()` owner principal。
- 退出条件：canvas 提交、结果写回、幂等、跨账号负例通过；canvas 核心不 import task 内部。

### P6：cloud agent

- Agent run Principal 使用 run grant；任务提交走 task；canvas 写入走 grant。
- 移除 cloud agent 对 `task.ProjectID` 作为 canvas 身份的依赖。
- 退出条件：Agent 任务、审批、媒体写回、跨账号负例通过。

### P7：ecommerce

- ecommerce 注册 target authorizer/sink；任务提交走 task。
- 移除通用 task 准入里的 ecommerce metadata 特判。
- 退出条件：ecommerce 项目归属、结果投影、跨账号负例通过。

### P8：drama / shortplay / 任务中心

- drama、shortplay 注册各自适配器。
- 任务中心和前端 SSE 改用 task 公共查询/事件。
- 退出条件：任务中心、SSE、Agent 通知、断线重连专项通过。

### P9：清理

- 删除 `app/task_*` 旧生命周期、旧 `canvas/tasks`、零逻辑别名（已完成：`internal/app` 于 step 18 删除，`canvas/tasks` 归位到 `task/canvasbinding`）。
- 清理 `TaskForUser` 业务旁路、`OwnerScopes()` 新用法、旧 `ProjectID=CanvasID` 语义。
- 下调架构 baseline；汇总阶段恢复全量测试绿。

## 9. 验证与测试策略

### 9.1 硬门禁

以下必须真实通过，不能用“快速迭代”豁免：

- 改动包的编译/类型检查。
- `identity`/`authz`/task 公共契约测试。
- 归属、跨账号、幂等、租约、计费/退款、安全脱敏不变量测试。
- 架构守卫：禁止业务包 import auth/task internals，禁止绕过 task/canvas 写入口。
- 不新增密钥、Cookie、真实账号或敏感数据泄漏。

### 9.2 软门禁

快速迭代期允许以下失败进入下一阶段，但必须同步改测试并登记技术债：

- 当前消费者模块的既有测试因契约变化暂时失败。
- 与本次基础能力无关的 app/web 测试。
- 尚未迁完的旧路径测试。

规则：

- 不允许把失败说成通过；交付说明必须列出真实失败和未覆盖项。
- 测试修改与代码修改同一阶段提交，不能留下“旧测试断言旧实现”的假绿。
- 全量测试、全量构建和跨包 sweep 放在汇总阶段，不作为每个阶段的入口门禁。
- 失败连续三次时停止盲试，记录现象、已排除项和新假设，再切换路径或请求裁决。

### 9.3 技术债登记格式

| 字段 | 说明 |
| --- | --- |
| ID | `TASK-xx` / `AUTHZ-xx` / `D2-xx` / `TEST-xx` |
| 现象 | 哪个测试、路径或行为暂时不绿/不完整 |
| 根因 | 缺失的基础能力、其他模块问题或尚未迁移的消费者 |
| 归属 | 应由哪个基础包/适配器/业务模块最终修复 |
| 当前阶段 | 允许暂时存在的阶段 |
| 退出条件 | 哪个迁移阶段必须关闭 |

## 10. 技术债种子

| ID | 现象 | 根因 | 归属 | 退出阶段 |
| --- | --- | --- | --- | --- |
| ID-01 | 非空 target 未知资源放行 | 存在/active 检查被当成授权 | authz TargetAuthorizer + task submission | R3 |
| ID-02 | `ProjectID` 一字段多义 | 资源引用无类型 | task target model | R3 |
| ID-03 | materializer 从 binding 造 owner 全权 | 缺少 Grant/ExecutionLease | task worker + canvas sink | R4 |
| ID-04 | Cloud Agent 直写画布绕过命令授权 | 写入原语不知道 run/target grant | canvas adapter + cloud agent | R5 |
| ID-05 | Canvas `Authorize` 可缺省 | 构造期没有强依赖 | canvas/commands + composition root | R4 |
| ID-06 | Task 公共合同裸 `userID` + 字符串 lease | 查询门面未收口，lease 未类型化 | task ControlPlane | R2/R3 |
| ID-07 | 前端 scope 不是类型，flush 不完整 | 缺少 `SessionScope` 合同 | web session/sync runtime | R1/R4 |
| ID-08 | 业务包可自造 `OwnerScopes()` | 主体铸造边界未落地 | identity + authz + guard | R1/R4/R6 |
| ID-09 | CORS wildcard/CSRF 纵深未闭合 | 部署配置与请求级校验 | server middleware + deployment | P9 后安全专项 |
| ID-10 | admin 单 role，nil host 放行 | 缺少 capability 和 fail-closed 装配 | identity + authz + host wiring | R1/R6 |
| ID-11 | 插件检查不重查 active | 最小 User 构造绕过账号状态 | plugin domain | P7/P9 |
| ID-12 | Worker grant 不是通用 target grant | 各域各用 owner 查询 | identity/worker + authz | R2/R5 |
| AUTHZ-01 | `userGroupAccess` 分散在 app（17 文件 / 53 处）；`authz.UserFacts{}` 有 3 处手写映射 | 缺少共享 model access policy | `internal/access/modelaccess` | 契约段已交付（`e5a4c2266`：`AccountFacts` + `Policy`/`View` DTO）；调用点迁移转 PR 后维护者 |
| AUTHZ-02 | `assets/access` 与账号授权同名但职责是投递 | 命名混淆 | assets/delivery | R6 |
| D2-01 | 锁/存储 scope 在异步边界重读 | 缺少显式 SessionScope | sync runtime | R4 |
| D2-02 | 数组保护可能遮蔽远端新增 | 投影合并策略不完整 | canvas projection adapter | R4 |
| D2-03 | 旧 previous 覆盖等待期间新编辑 | 验收缝/安装顺序不完整 | canvas adapter + sync runtime | R4 |
| D2-04 | 首次引导可能跳过安装 | 恢复边界只按事件推进 | canvas recovery | R4 |
| D2-05 | 降级镜像不参与下一工作片加载 | 同会话读取路径不统一 | sync runtime | R4 |
| D2-06 | status 临时失败阻断低频内容恢复 | 状态轮询与内容恢复耦合 | platform/sync status | R6 |
| D2-07 | 普通 Agent 内容通知仍走旧全量链 | 事件通知未统一到 task | task event + canvas consumer | R5/R6 |
| D2-08 | 文本正文恢复未对齐既有路径 | 内容恢复归属未收口 | assets/content capability | P9 |
| D2-09 | 证据映射超过实际执行范围 | 测试证据规模策略未收敛 | test strategy | R6 |
| WEB-SCOPE-01 | `generation` 不进入 journal/确认基线持久化键 | 刷新/同账号重登必须能恢复未提交草稿；把 generation 编进键会直接丢数据 | web session/sync runtime | 长期：如引入跨标签页会话注册表再评估，当前不作为待修项 |
| CONTROL-02 | `Subscribe` 仍返回 `ErrSubscribeUnavailable` | 事件表/outbox 尚未落地 | task event + outbox | R6 |
| ADAPTER-01 | canvas 适配器已在组合根严格接线，但旧空 options 命令服务调用点仍在 | R4b 只收口生产 `CanvasCommandServices`；`canvas_bridge`、`canvas_storyboard_split`、`canvas/user_data`、`creation_canvas` 等直调点尚未迁移 | canvas 组合根 + 各旧调用点 | R6 |
| ECOMMERCE-ADAPTER-01 | 已关闭（R5b/R6d-1）：`ecommerce_project` authorizer 与 `ecommerce` consumer sink 已严格注册；R6d-1 起在 `cmd/server` 的唯一 registry/router 中装配 | 保留为审计记录；失败态缓存、不允许半装配；app 内的旧构造器只作 sink 访问器桥，R6f 删除 | ecommerce 组合根（`cmd/server`） | 已关闭 |
| ECOMMERCE-ADAPTER-02 | 已关闭（R5b）：task 核心不再读取 `metadata.ecommerceProjectId`，归属由 app 用显式 `ProjectID` 判定 | metadata 仅能收紧（`source=ecommerce-agent` 未绑定即拒绝），不能授权 | task 准入 + ecommerce adapter | 已关闭 |
| ECOMMERCE-MATERIALIZER-01 | ecommerce materializer 仍返回 `ErrEcommerceMaterializerPending` | 工作台结果持久化尚未迁到 `ExecutionLease` 之后；R5b 只接 sink，不伪造成功 | ecommerce 结果写入 | R6 |
| CLOUD-AGENT-IDENTITY-01 | cloud agent 旧路径缺少可用的 run grant 事实时必须 fail closed | run grant 的 worker/epoch/expiry 尚未传到所有画布读取/写回调用点 | cloud agent + identity/worker | R5/R6 |
| CANVAS-AUTHZ-01 | `CommitDocument` 绕过 `commands.Service.authorize` | `commitOwnerID` 只取 `Principal.OwnerID/ID`，直接按 owner 读画布；他人画布与不存在画布在投影前不可区分 | canvas/commands 授权 + create-aware authorizer | R6 |
| CANVAS-SUBMIT-01 | canvas 提交适配器仍裸调 `CreateTask(p.OwnerID, ...)` | `canvas_task_submitter.Prepare` 把 owner 字符串直接传给 app 任务创建，未走 `task.ControlPlane` | canvas adapter + task control plane | R6 |
| TASKCENTER-01 | 任务中心 handler 仍走 `svc.TasksWithOptions(userID, ...)` | handler 只传裸 userID，查询侧没有统一 Principal/scope 解析 | taskadapters/taskcenter + handler | R6c-backend 关闭 handler 段 |
| SCOPE-01 | 只有 `user` scope 的纯 resolver 契约 | workspace/team 的 resolver 与成员存储尚未实现 | authz + 成员存储 | R6a 后按真实需求引入 |
| SCOPE-02 | 已关闭（R6a）：`taskadapters/taskcenter` 已是 `ScopeRegistry` 的查询侧消费者；handler/web 仍走旧路径 | 只有纯契约和测试，没有查询侧消费者 | taskadapters/taskcenter | 已关闭；消费侧接入转 R6c |
| SCOPE-03 | `tasks.user_id` 仍兼作 user-kind owner ID | 新增非 user owner 前没有独立 owner 列 | task model + 迁移 | R6c 后 |
| TEST-01 | 迁移期旧消费者测试红 | 契约变化、消费者未迁完 | 各迁移轮次 | R6 |
| TASK-CONTROL-WIRING-01 | 公共协议已交付：`task.NewControlBinding` + `ControlService.GrantForTarget` + `repository.CreateTaskControlBinding`；但生产提交仍走 `app.CreateTask`，不写 binding | 消费者接线不在本 PR 范围（§0 交付边界）；控制面未接 `POST /tasks` 与 canvas 提交适配器 | `cmd/server` 组合根 + app submission | PR 后由主仓库维护者接 canvas，随后 T1b |
| TASK-CONTROL-WIRING-02 | 四个消费者（canvas/cloud agent/ecommerce/shortplay）的 `CreateTask` 调用仍不带 `control`，继续 legacy 无 binding | 各自 target 来源不同（画布 ID/run/project/job），需由维护者按域逐个接 | app 四个消费者 + task control plane | PR 后，按域串行 |
| TASK-DELIVERY-01 | 生产 `Route` 调用仍未闭环：W0b 断点（`codex/w0b-task-worker` @ `59bf9dbf0`，收尾 `ade4126ad`）已加 `WorkerDelivery`/`FenceClaimed`/`FinishClaimed`，`app/task_worker.go` 终态改走 `FinishClaimed`，`cmd/server/main.go` 也已注入 `SetTaskWorkerDelivery`；但生产提交仍走 `app.CreateTask`，不生成 `TaskControlBinding`，`FenceClaimed` 读不到 binding 时按兼容路径返回 `fenced=false`，投递实际不触发 | 根因是提交侧未接控制面（`TASK-CONTROL-WIRING-01`），不是注入缺失；consumer 还硬编码 `canvas`，drama/shortplay/ecommerce 不投递；`ProcessNextTask` 删除后的测试引用未全量复核 | app task worker + cmd/server + 四个 consumer | task 专项会话接手，见 `app-dismantling-waves-2026-12-07.md` §8 |
| TASK-DELIVERY-02 | W0b 断点把 `FinishClaimed` 的允许 consumer 硬编码为 `canvas` | 投递路由没有从 `TaskControlBinding.ConsumerKind` 读取并逐 consumer 校验，非 canvas 终态不会投递 | task worker + cmd/server | task 专项会话接手 |
| TASK-WORKER-03 | W0b 断点删除了 `app.Service.ProcessNextTask`，调用方与测试未全量复核 | 断点只验证 `go build ./...`，未跑 `go test ./internal/task ./internal/app` | app worker + cmd/server | task 专项会话接手 |
| TASK-W0B-HANDOFF-01 | W0b 切片范围过大，一个子 agent 无法在单轮闭环 | 契约、app worker、组合根注入、四 consumer 路由、worker 身份耦合在一个切片 | task 专项并行会话 | 已按用户裁决停在断点；见 `app-dismantling-waves-2026-12-07.md` §8 |
| TASK-QUERY-01 | 生产代码仍有 62 处 `TaskForUser(userID, ...)` 旧查询旁路 | 查询面未统一到 Principal/lease | app/canvas/cloud agent -> task | R6 |
| TASK-TARGET-01 | canvas 仍双写 `ProjectID=CanvasID`；drama billing 按 `tasks.project_id` join 画布 | target 迁移未完成 | task target model + canvas/drama | R6 |
| TASK-WORKER-01 | `ClaimNext(workerID)` 只收裸字符串，未绑定 worker grant | worker 身份未接 authz | task worker + identity/worker | R6 |
| TASK-WORKER-02 | `ClaimNextControlTask` 不按 consumer/worker 能力过滤 | 领取面没有 consumer 路由 | task worker | R6 |
| DRAMA-ADAPTER-01 | 组合根部分已关闭（R6d-1）：drama target authorizer 与 sink 已在 `cmd/server` 注册；旧 `CreateTask`/DramaJob 直写仍在 | 结果写入仍是 `PendingMaterializer` fail closed；旧直写由 DRAMA-ADAPTER-02 承接 | drama composition root | 组合根已关闭；直写迁移转 R6d-4/R6e |
| SHORTPLAY-ADAPTER-01 | 组合根部分已关闭（R6d-1）：shortplay target authorizer 与 sink 已在 `cmd/server` 注册；旧直写仍在 | 结果写入仍是 `PendingMaterializer` fail closed；旧直写由 SHORTPLAY-ADAPTER-02 承接 | shortplay composition root | 组合根已关闭；直写迁移转 R6d-4/R6e |
| DRAMA-ADAPTER-02 | 旧 drama 提交仍走 `CreateTask(userID, ...)` 并直写 `DramaJob`，本包不得加深该旁路 | 组合根单 writer，R6b 只登记退出点 | drama composition root + app submission | R6 cleanup |
| SHORTPLAY-ADAPTER-02 | 旧 shortplay 提交仍走 `CreateTask(userID, ...)` 并直连 `ShortplayJob`，本包不得加深该旁路 | 组合根单 writer，R6b 只登记退出点 | shortplay composition root + app submission | R6 cleanup |
| DRAMA-MATERIALIZER-01 | drama sink 已复核 lease；`PendingMaterializer` fail closed，尚无生产 `MaterializeLeased` | 旧 drama 写回仍走 app 旁路 | drama adapter | R6 cleanup |
| SHORTPLAY-MATERIALIZER-01 | shortplay sink 已复核 lease；`PendingMaterializer` fail closed，尚无生产 `MaterializeLeased` | 旧 shortplay 写回仍走 app 旁路 | shortplay adapter | R6 cleanup |
| TASKCENTER-02 | ~~web 任务中心列表/轮询未按 `SessionScope` 捕获请求~~ 已关闭（`6f6739676`） | 切号后旧响应曾可能覆盖新账号视图；列表/详情/日志/轮询已复核 scope | web task center | 已完成 |
| TASKCENTER-03 | app 尚未构造生产 `taskcenter.QueryAdapter` | task 控制面与 scope registry 只在测试中组装 | `cmd/server` 组合根 | R6c-backend |
| TASKCENTER-04 | HTTP 任务查询响应暂保留 `TaskSummary` 形状 | web 仍消费旧 DTO，直接切 `task.View` 会扩大 R6c 范围 | app runtime + web task center | R6 cleanup |
| TASK-OWNERKIND-01 | 旧 `CreateTask` 写出的任务 `owner_kind` 为空 | 迁移只回填历史行，旧写入口未同步 stamp owner kind | app task creation + task model | R6c-backend 关闭新写入点 |
| TASK-OWNERKIND-02 | v118 之后、R6c-backend 之前产生的空 `owner_kind` 行不在迁移回填范围内 | 迁移是一次性回填，部署窗口内仍可能写入空值 | task model + 数据修复脚本 | R6 cleanup 复核/回填 |
| TASKCENTER-05 | `projectId` 过滤暂由 app 摘要桥执行 | canvas target 尚未在所有写入口写入，控制面 `task.Filter.Target` 不能直接接收 `projectId` | app runtime + canvas target 写入 | R6 cleanup |
| TASKCENTER-07 | handler 只注册 `ScopeUser`，workspace/team 多 owner 查询未接 | 成员存储与 resolver 尚未实现 | authz + handler | R6 cleanup 后按真实需求 |
| TASKCENTER-08 | web 切号只做了专项单测，未跑真实浏览器登录切换与轮询停启验收 | 页面 effect 重建和旧响应到达需要浏览器证据 | web task center | 汇总阶段 |
| TASK-TARGET-WRITE-01 | 旧 `CreateTask` 不写 `target_kind/target_id` | 控制面只能按 owner 查询，target 过滤依赖旧 `ProjectID`/`CanvasID` | app task creation + canvas/drama/ecommerce 写点 | R6 cleanup |
| TASK-COMPOSEROOT-01 | 已关闭（R6d-1）：`cmd/server` 构造唯一 `authz.Registry` 与唯一 `task.SinkRouter`，canvas/ecommerce/drama/shortplay 四个 target authorizer 和 sink 全部注册；app 访问器内部私有 router 仅作 sink 自检，不再是生产路由面 | 任何 authorizer/sink 构造或注册失败都会中止启动，不降级为空 registry/router | `cmd/server` 组合根 + task | 已关闭；app 私有 router 残留转 TASK-COMPOSEROOT-02 |
| TASK-COMPOSEROOT-02 | app 的 `CanvasTaskResultSink` / `EcommerceTaskResultSink` 访问器内部仍创建私有 `SinkRouter` | R6d-1 按要求不改 app 内部实现；这些 router 只用于 sink 注册自检，生产投递已走 `taskRuntime.Router` | app 组合根访问器 | R6e/R6f 删除私有 router 与对应字段 |
| CLOUD-AGENT-PREWARM-01 | prewarm 使用创建者用户 principal，不是 agent 运行身份 | 没有 run/lease 事实 | cloud agent | R6 |
| CLOUD-AGENT-CLI-01 | canvas-cli/legacy 非 Pi 运行仍使用用户 principal | 旧运行协议没有 agent grant | cloud agent | R6 |
| ECOMMERCE-MATERIALIZER-02 | ecommerce sink 只把 taskID 传给 materializer，写回时无法复核 lease | materializer 端口不是 lease-aware | ecommerce adapter | ecommerce 专项/R6 |
| ECOMMERCE-DELIVERY-01 | ecommerce sink router 私有且无生产 `Route` 调用 | 结果投递未接 worker | ecommerce 专项/R6 |
| ECOMMERCE-SCOPE-01 | ecommerce 工作台仍从 metadata/ProjectID 解析项目 scope | 项目 scope 未统一到 authz target | ecommerce 专项 | ecommerce 专项 |
| TASK-APP-CUTOVER-01 | task 控制面接线不得再往 `app` 新增业务实现 | 现状是 handler 走窄端口、实现留域包、装配在 `cmd/server`；迁移期 handler 仍经 `service` 进入任务中心，`app` 仍承载未迁移实现 | `cmd/server` 组合根 + task/canvas 等域包 | R6f：handler 只走窄端口、实现留在域包、接线只在 `cmd/server`；`app` 文件数只减不增，行数增长仅作提醒 |
| TASK-APP-CUTOVER-02 | handler 的任务中心端口仍是全局注入（`ConfigureTaskCenter`；当前等价入口为 `ConfigureRuntime` + `svc.TaskCenter*`） | 任务中心适配器未作为 `RegisterCanvasAPI` 的显式依赖传入 | handler 装配 + `cmd/server` 组合根 | R6f：改为 `RegisterCanvasAPI` 显式依赖，删除全局注入与 nil 回退 |

### 10.1 债务状态快照（2026-12-06）

**已关闭或已收口**

- `ID-05` 生产组合根部分：`d6c9898b1` + `b751cd1ba` 已用 `NewServiceStrict` 强制注入 canvas authorizer；旧空 options 调用点转 `ADAPTER-01`。
- `ID-06` 公共契约部分：`02d593c8a` + `91c22d89d` 已用 `identity.Principal`、类型化 `ExecutionLease` 和 `ControlPlane` 取代裸 `userID`/字符串 lease；旧查询旁路转 `TASK-QUERY-01`。
- `ID-07`：`d26481df3` + `0284e0edb` 已完成前端 `SessionScope`、迟到写回 fail-closed 和 `pagehide` flush；`WEB-SCOPE-01` 作为长期边界保留。
- `ECOMMERCE-ADAPTER-01`、`ECOMMERCE-ADAPTER-02`：`a5dcd452b` 已接组合根并移除 task 核心 metadata 特判。
- `SCOPE-02`：`45d34e7f0` 已让 `taskadapters/taskcenter` 成为查询侧消费者；handler/web 接入转 R6c。

**部分收口，仍需后续施工**

- `ID-01`、`ID-02`：task 控制面已对非空 target 做事务内授权并新增 `TargetKind/TargetID`；旧 `TaskForUser`、canvas 双写和 drama billing join 仍可绕过，分别由 `TASK-QUERY-01`、`TASK-TARGET-01` 承接。
- `ID-03`：新结果路径已只走 `MaterializeLeased`；`Materialize(ctx, taskID)` 直调桥仍在，供 materialization worker 和 cloud agent 旧路径使用，退出 R6。
- `ID-04`、`CLOUD-AGENT-IDENTITY-01`：Pi 运行路径已关闭；prewarm、canvas-cli/legacy 非 Pi 运行仍用用户 principal，分别由 `CLOUD-AGENT-PREWARM-01`、`CLOUD-AGENT-CLI-01` 承接。
- `ID-08`：生产代码只剩 3 处 `identity.OwnerScopes()` 自建（`task/canvasbinding/materializer_lease.go`、`app/canvas_storyboard_split.go` 两处）；旧 `commands.NewService` 空 options 调用点由 `ADAPTER-01` 承接。
- `ID-12`：Pi 运行已改用 `authz.Factory.Agent`；Worker 签名 grant 尚未统一成通用 target grant，`TASK-WORKER-01` 承接 worker 领取身份。
- `ADAPTER-01`：生产 `CanvasCommandServices` 已严格接线；`canvas_bridge.go`、`canvas_storyboard_split.go`、`canvas/host.go`、`creation_canvas.go` 仍有空 options `NewService` 调用点，退出 R6。
- `CONTROL-02`：`Subscribe` 仍返回 `ErrSubscribeUnavailable`；事件表/outbox 未落地，退出 R6。

**移交 ecommerce 专项重构**

- `ECOMMERCE-MATERIALIZER-01`、`ECOMMERCE-MATERIALIZER-02`、`ECOMMERCE-DELIVERY-01`、`ECOMMERCE-SCOPE-01` 由后续 ecommerce 专项负责，退出条件由该专项定义。
- task 控制面只保留两条底线：ecommerce 结果未真正持久化时必须 fail closed，不得伪造成功；ecommerce target 授权必须继续走 `authz.TargetAuthorizer`，不得在消费端按 metadata 或 `ProjectID` 自行扩权。

## 11. 风险与回退

| 风险 | 处置 |
| --- | --- |
| canvas 提交事务被拆开 | 保持 commands 单事务/CAS/回执；task 只提供受控事务端口，不做跨事务拆分 |
| 幂等/回执回归 | 保留既有 canonical input、operation/receipt 语义；task 统一 key 但逐字段兼容 |
| 计费/退款不确定 | 保留现有终态状态机、订单级 billing 端口和 fail-closed 语义 |
| worker 租约越界 | ExecutionLease + owner/target/epoch/capability 绑定；旧 lease 写入被 fencing |
| Agent 外部进程协议 | 复用 `identity/worker` 签名 grant；先兼容协议，再替换内部实现 |
| 旧数据迁移损坏 | 先回填、双读验证，再停写、再清理；不做不可逆删除 |
| 测试长期红 | 技术债登记 + 汇总阶段统一转绿；硬门禁不放行 |

回退原则：

- 适配器切换前旧路径保留，但只能作为迁移期回退，不作为长期兼容层。
- 不破坏已有数据；迁移先 additive，再验证，再清理。
- 任何跨账号、数据损坏、密钥泄露问题立即停止迁移，优先修复基础能力。

## 12. Definition of Done

task 重构完成必须同时满足：

- task ControlPlane 是唯一任务提交/查询/取消/重试/订阅入口。
- task 核心不 import canvas/ecommerce/drama/shortplay/cloud agent。
- 所有消费者使用 `TargetAuthorizer` 和 `ResultSink` 注册制，未注册目标 fail closed。
- 业务包不再构造 `OwnerScopes()` owner 全权，不再按裸 task ID 越界读写。
- 跨账号、幂等、租约、计费/退款、事件订阅负例全绿。
- `TaskForUser` 业务旁路清零，`project_id=canvas_id` 双写清零，旧 app task 生命周期和 `canvas/tasks` 退役。
- 架构守卫生效，baseline 只减不增。
- 汇总阶段全量测试、构建和必要集成验证真实通过。

## 13. 第一轮施工切片（R1）

> 历史记录注记（2026-12-06）：以下提交记录保留当时的实际接线位置（当时落在 `app`）；按 2026-12-06 裁决，接线改为 `cmd/server` + 域包，`app` 只减不增。

R1 只做基础契约和前端 scope 底座，不迁消费者，不改 `app/task` 现有生命周期。两个 agent 的写入范围互不重叠，完成即提交，测试红也提交但必须记录。

### 13.1 `identity_authz_foundation`

写入范围：

- `backend/internal/identity/**`
- 新增 `backend/internal/authz/**`
- `backend/internal/architecture/package_roles.go`

交付：

1. `identity` 增加纯类型 `OwnerScope`、`ActorRef`、`Capability`/`CapabilitySet`、`ResourceRef`、`Grant`；保留旧 `Principal` 字段供未迁移代码编译。
2. 新增 `authz` 的 `PrincipalFactory`、`Authorizer`、`TargetAuthorizer`、`Registry` 和稳定错误；空 host、空 principal、未注册 target、空 owner 一律 fail closed。
3. `authz` 不 import repository/database/app/task/canvas 等；`package_roles.go` 登记 `authz`。
4. 增加纯单元测试：owner scope 校验、capability 包含、未注册 target 拒绝、空 principal 拒绝、Grant 过期/epoch 不匹配拒绝。
5. 更新 `identity` 包注释与 `OwnerScopes()` deprecation 口径：主体只能由 authz 铸造，消费端不得临时构造；不修改 `app`、`task`、`handler`、`canvas` 的现有调用，不新增生产构造点。

提交：只暂存上述路径，提交说明记录测试命令和结果；若 `architecture` 全量测试尚未覆盖新包，明确写出。

### 13.2 `web_session_scope_foundation`

写入范围：

- 新增 `web/src/lib/session-scope.ts`
- 新增 `web/test/session-scope.test.ts`

交付：

1. 定义不可变 `SessionScope{userId, generation}` 和捕获/比较 helper；scope 一旦捕获，异步回调不得重新读取当前账号。
2. 提供由 scope 派生锁名、存储 key、journal key、pairing key 的纯函数；不修改现有 D2 文件、不接页面。
3. 测试覆盖：不同 generation 不相等、切换账号后旧 scope 失效、key 派生稳定、空 userId 拒绝。
4. 不改 `user-data-sync.ts`、`canvas-event-consumer.ts` 等已提交 D2 文件；R4 再接线。

提交：只暂存新增文件，提交说明记录 `bun test test/session-scope.test.ts` 与 `typecheck` 的真实结果；未跑全量必须写明。

### 13.3 R1 完成后的门

- 两个提交的 `git show --stat` 只包含各自声明路径。
- identity/authz 专项与 session-scope 专项有真实命令和结果；红项进入 §10 债务表。
- 不宣称 task 控制面已迁移；R2 在 R1 提交之上开始 task 公共契约。
- 本轮不修 canvas/ecommerce 当前模块的表面问题，不把 D2 的锁/镜像逻辑继续复制到 canvas 业务层。

R1 通过后，按 §8.0 进入 R2：task 公共契约骨架。消费者迁移面对的是已提交的稳定契约，而不是另一套临时接口。

### 13.4 R1 实际结果（2026-12-06）

| 提交 | 内容 | 验证 |
| --- | --- | --- |
| `0eb18aa57` | `identity` 纯类型与 additive Principal、`authz` PrincipalFactory/TargetAuthorizer/TargetRegistry/Grant 校验、`authz` 架构角色 | `go test -count=1 ./internal/identity ./internal/authz` 通过；首次 `go test ./internal/architecture` 因既有物化函数被注释推到 288 行而失败 |
| `1079dee58` | 12 个生产文件的身份口径注释，标记消费端直接构造为 ID-08 迁移债务 | `gofmt -l` 无输出；`go test ./internal/app ./internal/canvas ./internal/canvas/commands ./internal/task/canvasbinding -run '^$'` 通过 |
| `d26481df3` | 前端 `SessionScope` 类型、校验、比较和 key/lock/journal/pairing 派生 | `bun test test/session-scope.test.ts` 8 pass / 0 fail |
| `e98c4df5f` | 将 `materializer` 迁移债务注释移出函数体，恢复架构行数门禁 | `go test -count=1 ./internal/architecture` 通过 |

R1 未关闭：ID-01/ID-02/ID-03/ID-06/ID-08/ID-12 仍需 R2–R5 的 task target/lease、canvas adapter、cloud agent 和 cleanup 处理；ID-07/D2-01 仍需 R4 接同步层。R2 只增加 task 公共契约，不改旧 `app/task` 生命周期。

### 13.5 R2 实际结果（2026-12-06）

| 提交 | 内容 | 验证 |
| --- | --- | --- |
| `02d593c8a` | 新增 `task` 公共契约：类型化 `Spec`、`Submission/View/Event/Filter/Page`、Principal 驱动的 `ControlPlane`、`ExecutionLease.Validate`、`ExecutionControl`、`ResultEnvelope/ResultSink/SinkRouter` | `go test -count=1 ./internal/task -run 'TestContract'` 通过；`go test -count=1 ./internal/task ./internal/architecture` 通过 |

R2 只定义契约，不实现生命周期；`SinkRouter` 已 fail-closed，但尚未被生产路径使用。ID-01/ID-02/ID-03/ID-06/ID-12 仍开放，由 R3 提交/租约和 R4/R5 适配器关闭。

### 13.6 R3 实际结果（2026-12-06）

| 提交 | 内容 | 验证 |
| --- | --- | --- |
| `91c22d89d` | `task.ControlService` 最小闭环：Principal 提交、target 事务内授权、owner 派生、幂等指纹、跨 owner 拒绝、lease 领取与 fencing；additive `TaskControlBinding`/`TaskIdempotency` 和迁移 v118 | `go test -count=1 ./internal/task ./internal/repository ./internal/database ./internal/architecture` 通过 |
| `ed5ca7c8c` | 关闭迁移测试的 SQLite 连接，修复 Windows 下临时目录清理失败 | 同上定向用例通过 |
| `8dfeb8481` | D1 基线用例的过期编辑租约改用 UTC 写入；原 fixture 在 UTC+8 下把“过期”写成未来，误触活跃锁 | `go test -count=1 ./internal/repository ./internal/task ./internal/database` 通过 |

R3 关闭 ID-06 的公共查询/lease 部分，并在控制面内落实 ID-01/ID-02 的 target 授权与类型化引用；但 canvas/ecommerce 尚未注册 target authorizer 与 sink，`TaskForUser`、`OwnerScopes()` 旧路径仍在，ID-03/ID-08 留待 R4/R5。

- v118 仅 additive：新增 `TaskControlBinding`、`TaskIdempotency`，回填既有 canvas binding 的 target，不以 `project_id = canvas_id` 作为新真相。
- `Subscribe` 目前返回 `ErrSubscribeUnavailable`（技术债 `CONTROL-01`），不伪造事件表或 outbox。
- `TestBaseline_DeleteCanvasProjectZeroCleanup` 首跑失败已定位为 fixture 时区错误（`time.Now()` 与仓储 UTC 比较不一致），修正后定向回归通过；生产删除语义未改。

### 13.7 R4 实际结果（2026-12-06）

| 提交 | 内容 | 验证 |
| --- | --- | --- |
| `97977721d` | `authz` scope 解析：`ScopeRef`/`ResolvedScope`/`ScopeResolver`/`ScopeSetResolver`、有界 owner 上限、fail-closed `ScopeRegistry` 与负例 | `go test -count=1 ./internal/authz ./internal/architecture` 通过 |
| `0284e0edb` | web 会话隔离：`beginUserSession` 捕获 `SessionScope`，journal/确认基线写前 fail-closed；`pagehide` 统一 flush；旧 scope 迟到写回负例 | `bun test test/session-scope.test.ts test/session-scope-integration.test.ts` 12 pass / 0 fail；`bun run typecheck` 通过 |
| `e3318a76b` | `taskadapters/canvas` 适配器骨架：`TargetAuthorizer`、`ResultSink`、窄 repository 端口和 fail-closed 错误 | 仅新增三个文件；适配器未接组合根 |
| `49a3c9e81` | 登记 `taskadapters` 包角色；拆分 `ResultSink.Deliver` 校验，圈复杂度回到门禁内 | `go test -count=1 ./internal/architecture ./internal/taskadapters/...` 通过 |

R4 已完成 scope 解析基础契约、前端会话隔离和 canvas 适配器骨架；组合根接线拆为 R4b，避免与前端切片和其他并行改动冲突。`ADAPTER-01` 保持开放：适配器尚未在生产组合根注册，旧空 options 命令服务仍是实际写路径。

- scope 查询裁决已写入 §3.3.2：解析和扩权归 `authz`，task 只查询已解析 owner 范围内的任务，业务项目查询留在各业务域。
- `WEB-SCOPE-01`：`SessionScope.generation` 只做内存迟到写回判定，不进入持久化键；否则刷新或同账号重登会读不到上一会话未提交 journal。
- 前端 `installUserSessionFlush` 在应用入口注册一次，仅尽力落盘本地状态，不宣称服务端已保存。

### 13.8 下一轮派发边界（2026-12-06）

本轮三条施工线并行，文件范围互不重叠；每个 agent 只暂存自己声明的路径，完成一个可评审切片即提交。

| 施工线 | 独占写入范围 | 本轮目标 | 明确不做 |
| --- | --- | --- | --- |
| R4b `canvas_adapter_wiring` | `backend/internal/app/canvas_command_runtime.go`、`canvas_bridge.go`、`canvas_events_bridge.go`、`canvas_storyboard_split.go`、`canvas_task_submitter.go`、`service.go`、新增 canvas 接线测试；必要时 `backend/internal/canvas/commands/service.go` 及其测试 | canvas authorizer/sink 在组合根真实接线；新增严格构造入口或组合根校验，缺授权器 fail closed；旧空 options 调用点登记退出条件 | 不强制一次性改完所有旧 `commands.NewService` 调用点；不改 cloud agent、ecommerce、handler、authz 契约 |
| R5 `ecommerce_adapter_skeleton` | 新增 `backend/internal/taskadapters/ecommerce/**` | ecommerce target authorizer/result sink 纯适配器、有界 grant、跨账号负例 | 不接组合根，不改 app/service.go |
| R5 `cloud_agent_identity` | `backend/internal/app/cloud_agent_*.go`、新增 app 级身份适配 helper、cloud agent 专项测试 | cloud agent 不再本地构造 owner 全权；统一从 `authz` 铸造 Principal，缺失/禁用 fail closed | 不改 canvas 接线文件、service.go、ecommerce、handler |

R4b 由已持有 canvas 适配器上下文的 `r4_canvas_adapter` 续做，不再新起同域 agent；其未提交文件与新 agent 的写域不得重叠。R5 两条线可并行开工，但都不得修改 canvas 接线文件或 `service.go`。

施工纪律：

- 只跑本切片编译/类型检查和专项测试；不跑全量套件，不跨包 sweep。
- 测试可暂时红，但必须提交并写清真实输出、未跑项和债务 ID；硬门禁（跨账号、空 principal、过期 grant）不得跳过。
- 不碰其他并发会话未提交的 `handler/response*.go`、`app/errors*.go`、`apierr/**`、`retrypolicy/**`、`openapi.yaml` 等文件。

本轮债务与退出条件：

| 施工线 | 本轮关闭 | 本轮新增/保持 | 退出条件 |
| --- | --- | --- | --- |
| R4b `canvas_adapter_wiring` | `ADAPTER-01`、`ID-05` 的生产组合根部分 | 旧 `commands.NewService` 调用点若保留，逐个登记删除阶段 | 生产 canvas 命令服务缺 authorizer 即构造失败；跨账号/坏 binding 负例通过；sink 注册不伪造投递路径 |
| R5 `ecommerce_adapter_skeleton` | 无（纯适配器） | `ECOMMERCE-ADAPTER-01`（未接组合根）、`ECOMMERCE-ADAPTER-02`（task 准入仍特判 ecommerce metadata） | 适配器可被组合根消费；跨账号项目负例通过；R5b 完成真实注册 |
| R5 `cloud_agent_identity` | `ID-08` 的 cloud agent 生产构造点 | `CLOUD-AGENT-IDENTITY-01`（run grant 尚不可用的路径必须 fail closed） | cloud agent 零 `OwnerScopes()` 构造；principal 来自 `authz.Factory.Agent`；缺失/禁用/过期 fail closed |

已提交的 canvas 适配器骨架（`e3318a76b`、`49a3c9e81`）只证明契约和负例结构，不代表生产路径已接线；在 R4b 提交前不得宣称 `ADAPTER-01` 已关闭。

本轮窄检查命令：

| 施工线 | 必须执行 |
| --- | --- |
| R4b `canvas_adapter_wiring` | `cd backend; go test -count=1 ./internal/taskadapters/... ./internal/canvas/commands ./internal/architecture`；新增 app 接线用例用 `go test -count=1 ./internal/app -run '<新增用例名>'` |
| R5 `ecommerce_adapter_skeleton` | `cd backend; go test -count=1 ./internal/taskadapters/ecommerce ./internal/architecture` |
| R5 `cloud_agent_identity` | `cd backend; go test -count=1 ./internal/app -run '<cloud agent 专项>'`；涉及 `authz.Factory.Agent` 时补 `go test -count=1 ./internal/authz` |

若新增用例首次运行失败，先记录失败输出再修；连续三次失败按 AGENTS.md 停止盲试并报告现象、已排除项和新假设。

### 13.9 R5 实际结果、统一身份口径与 R5b/R5c/R6 派发边界（2026-12-06）

#### 13.9.1 R4b 实际结果

| 提交 | 内容 | 验证 |
| --- | --- | --- |
| `d6c9898b1` | 组合根 `CanvasCommandServices` 改走 `CanvasCommandServicesStrict`：注入 canvas `TargetAuthorizer`，用 `commands.NewServiceStrict` 构造，缺仓储/缺授权器直接失败；失败时返回 deny-all 命令服务而不是回退 self-owner；`ResultSink` 改为消费 `ExecutionLease`，`MaterializeLeased` 先复核控制绑定、canvas 绑定与任务归属再写画布 | `go test -count=1 ./internal/taskadapters/canvas ./internal/canvas/commands ./internal/task/canvasbinding` 通过；`go test -count=1 ./internal/app -run TestCanvasCommandServices` 通过；`go test -count=1 ./internal/architecture` 通过；`go build ./internal/app/...` 通过 |
| `b751cd1ba` | 收紧严格构造的失败态：只有命令服务、任务服务和结果 sink 全部就绪才算构造成功；中途失败不再留下半成品服务被后续 `CanvasCommandServices` 直接返回，错误缓存后统一返回 deny-all。canvas `ResultSink` 复核 `TaskControlBinding.ConsumerKind`，其他消费者的绑定不能被画布路径接受 | `go test -count=1 ./internal/taskadapters/canvas ./internal/canvas/commands ./internal/task/canvasbinding` 通过；`go test -count=1 ./internal/app -run TestCanvasCommandServices` 通过；`go test -count=1 ./internal/architecture` 通过 |

R4b 关闭 `ADAPTER-01` 的“组合根未接线”部分，但没有关闭 `ID-03`：`Materialize(ctx, taskID)` 仍保留给 materialization worker 与 cloud agent 直调，作为迁移桥。新的 sink 路径已只从 `ExecutionLease` 取权威，旧直调点必须在 R5c/R6 迁完后再删除。

组合根失败态口径：`CanvasCommandServicesStrict` 是可验证的构造入口，任何依赖缺失或 sink 注册失败都返回错误；`CanvasCommandServices` 是给既有调用点的兼容入口，失败时只能返回 deny-all 服务并保留 `canvasCommandErr`。不允许“部分成功”状态，也不允许在失败后回退到空 options 的 legacy 命令服务。

#### 13.9.2 R5 ecommerce 实际结果

| 提交 | 内容 | 验证 |
| --- | --- | --- |
| `642792629` | 新增 `backend/internal/taskadapters/ecommerce/**`：`ecommerce_project` target authorizer、`ResultSink`、窄仓储端口和跨账号负例 | `gofmt -l internal/taskadapters/ecommerce` 无输出；`go test -count=1 ./internal/taskadapters/ecommerce` 通过；`go vet ./internal/taskadapters/ecommerce` 通过 |
| `a5dcd452b` | R5b：app 组合根严格注册 `ecommerce_project` authorizer 与 `ecommerce` consumer sink，失败态缓存且不允许半装配；task 核心移除 `metadata.ecommerceProjectId` 特判，`AdmissionHost` 只剩 `RequireFeature`；电商归属只认显式 `ProjectID` 对当前用户的解析，metadata 仅能收紧；工作台显式 `EcommerceProjectID` 要求已归属；新增 `ecommerce_task_admission.go` 避免超架构行数 | `gofmt -l` 无输出；`go build ./internal/app/...`、`go vet ./internal/app ./internal/task ./internal/taskadapters/ecommerce ./internal/taskadapters/taskcenter` 通过；`go test -count=1 ./internal/taskadapters/ecommerce ./internal/task` 通过；`go test -count=1 ./internal/taskadapters/taskcenter ./internal/authz` 通过；`go test -count=1 ./internal/app -run 'TestEcommerce'` 通过（29.013s） |

`ECOMMERCE-ADAPTER-01` 与 `ECOMMERCE-ADAPTER-02` 已关闭。`ECOMMERCE-MATERIALIZER-01` 保持开放：materializer 仍 fail closed 返回 `ErrEcommerceMaterializerPending`，不伪造成功；真实工作台结果持久化必须迁到 `ExecutionLease` 之后，退出 R6。

`backend/internal/taskadapters/ecommerce/stub_test.go` 是重复施工会话留下的孤儿文件，不属于已提交切片，也没有被任何已提交测试引用；R5b 开工前由 ecommerce owner 删除，不得继续扩展成第二套 fake。

#### 13.9.2a R6a task 中心查询适配器实际结果

| 提交 | 内容 | 验证 |
| --- | --- | --- |
| `45d34e7f0` | 新增 `authz.PrincipalScopeResolver`（只解析 `ScopeUser` 到调用者自己的 owner，不读仓储）与 `authz.NarrowPrincipal`（唯一按已解析 scope 收窄 Principal 的入口）；新增 `internal/taskadapters/taskcenter`：空 scope 只查自己、单 user 快路径、多 owner 经 `ScopeRegistry` 有界解析并去重、结果标注来源、总条数硬上限、聚合截断拒绝、多 owner 拒绝单一 cursor | `gofmt -l` 无输出；`go build ./internal/authz/... ./internal/taskadapters/taskcenter/...` 通过；`go test -count=1 ./internal/authz ./internal/taskadapters/taskcenter ./internal/task` 通过；`go vet ./internal/authz ./internal/taskadapters/taskcenter` 通过 |

`SCOPE-02` 关闭查询侧消费者部分；handler/web 仍未接入，转 R6c-backend / R6c-web。`TASKCENTER-01` 未变，handler 仍走 `TasksWithOptions(userID, ...)`，由 R6c-backend 切换。`SCOPE-01`（workspace/team 真实 resolver 与成员存储）未变。

#### 13.9.3 R5 cloud agent 实际结果

| 提交 | 内容 | 验证 |
| --- | --- | --- |
| `33e28b995` | 新增 `cloud_agent_principal.go` 与专项测试；替换 `cloud_agent_media_preparation.go`、`cloud_agent_read_tool.go`、`cloud_agent_storyboard_generation.go` 两处共四个消费端 owner 全权构造点；生产 `cloud_agent_*.go` 不再出现 `identity.OwnerScopes()` 或 `Role: "owner"` 自建 | `gofmt -l` 无输出；`go build ./internal/app/...`、`go vet ./internal/app` 通过；`go test -count=1 ./internal/app -run 'TestCloudAgentPrincipal|TestCloudAgentRunPrincipal'` 通过；`go test -count=1 ./internal/app -run CloudAgent` 通过 |
| `2a261d081` | Pi 运行改用 `authz.Factory.Agent`：actor 为 run、owner 为账号；WorkerID/Epoch 取自 `run.LeaseOwner` 与 `CloudAgentPiSession`，有效期取运行/会话租约较早者；校验租约存在且未过期、`ActiveRunID` 匹配、会话租约归属与 epoch 一致，能力只允许 `read`/`write`。canvas-cli 与 legacy 非 Pi 运行改为认证用户 principal，prewarm 改为认证创建者 principal。读媒体版本与分镜任务注册改用 strict canvas command service | `go build ./internal/app/...` 通过；`go test -count=1 ./internal/app -run 'TestCloudAgent.*(Principal|Prewarm|NonPi)'` 通过；`go test -count=1 ./internal/app -run 'TestCloudAgentMissingCanvasStillCheckpointsMediaFailure'` 通过；`go test -count=1 ./internal/authz` 通过；`go test -count=1 ./internal/app -run 'CloudAgent'` 通过（182.128s） |

结论：`CLOUD-AGENT-IDENTITY-01` 的 Pi 运行路径关闭。剩余债务：`CLOUD-AGENT-PREWARM-01`（prewarm 使用创建者用户 principal，不是 agent 运行身份）、`CLOUD-AGENT-CLI-01`（canvas-cli/legacy 非 Pi 运行仍用用户 principal）、`ID-08`（canvas legacy scope 别名桥）、`ID-03`（legacy `Materialize` 直调入口）。这些必须在 R6 清理阶段删除或明确长期边界，不得在消费端新增第二套身份判断。

#### 13.9.4 统一身份与授权口径（硬规则）

| 层 | 唯一职责 | 禁止 |
| --- | --- | --- |
| `internal/auth` | 认证、Session、OAuth、验证码、账号状态和登录日志 | 不并入 authz；不在业务域重写登录态 |
| `internal/identity` | 纯类型：`Principal`、`OwnerScope`、`ActorRef`、`Capability`、`Grant`、`ResourceRef` | 不读数据库、不铸造主体、不解释业务权限 |
| `internal/authz` | 唯一 Principal/Grant 铸造入口、target 授权、scope 解析与扩权、fail-closed 注册表 | 不 import repository/database/app/业务域；不内联业务状态机 |
| `internal/task` | 消费 authz 铸造的 Principal/Grant，生成 `ExecutionLease`，按 owner 查询任务 | 不解释 owner 权限；不接受裸 `userID`/`ownerID`/scope 列表 |
| 消费者（canvas、ecommerce、drama、shortplay、cloud agent） | 只消费统一身份层和 task 公共契约 | 禁止从 `userID`、binding 行、metadata、请求体、cookie 或持久化记录临时拼 `Principal`；禁止本地复制 owner/capability/grant 语义 |

执行口径：

- 新增生产路径只能接收已铸造的 `identity.Principal` 或 `task.ExecutionLease`；缺失时 fail closed，不允许“先默认成 owner 再补校验”。
- 注释和文档不得再把“消费端临时构造身份”写成可接受方案；应写成“由 authz 铸造 / 由 task lease 派生，缺失 fail closed”。
- `OwnerScopes()` 只作为未迁移代码的编译兼容，不再新增调用点；R6 架构守卫负责阻止回流。
- 前端 `SessionScope` 只是浏览器存储/请求隔离，不是后端授权；后端不信任前端传来的 owner/scope 列表。

#### 13.9.5 access 类模块最终归位

| 模块 | 最终归属 | 裁决 |
| --- | --- | --- |
| `internal/assets/access.go` | `assets` 的资源投递能力，后续可命名 `assets/delivery` | 不并入 authz；调用方必须先完成归属授权，投递层只处理变体/CDN/源站/代理 |
| `app/resource_access.go` | 拆分：归属检查走 authz，投递解析继续走 assets | 归属与投递不能混成一个“access”概念 |
| `userGroupAccess`、`cloud_agent_selection_access` | 共享 model access policy（如 `internal/access/modelaccess`） | 是模型/渠道/价格可见性，不是账号归属授权内核；消费 Principal/Capability |
| `internal/identity/worker/grants.go` | Worker 注册留 `identity/worker`；租约事实提升为 authz `AgentFacts` 的事实来源 | 签名租约校验复用，不把 Worker 协议塞进 authz 存储 |
| `internal/auth` | 认证 | 不并入 authz |
| `cloud_agent_permission.go`、`cloud_agent_write_policy.go` | cloud agent 领域运行策略 | 消费 authz capability，但不是通用授权内核 |
| `repository/billing_authorization.go` | billing/repository | 扣费上限策略，不并入 authz |

结论：并入新能力包的是主体、OwnerScope、Capability、Grant、target 授权器和归属授权；资源投递、模型可见性、Agent 权限模式、计费上限、认证和脱敏留在各自领域。

#### 13.9.6 scope 查询归属（重申 §3.3.2）

- scope 的解析、扩权、跨域查询归 `authz`；task 只查询“已经解析出的 owner scope 内的任务”。
- canvas/ecommerce/drama/shortplay 的业务项目查询留在各业务域；task 只保存/返回 `TargetRef`。
- `task.Filter` 永远不出现 `OwnerID`、`ScopeIDs`、`TenantIDs`；多 owner 聚合查询放查询侧或任务中心适配器，不进 task 核心。
- 单 user owner 走 task 常规 `Principal` 查询；workspace/team 必须先有真实 resolver 和成员存储，不能靠请求参数推断。

#### 13.9.7 下一阶段派发表

同一文件同一时间只有一个 owner。R5c 与 R5b 可并行，但 R5b 只能改 ecommerce 组合根与 task 准入，不得改 canvas 接线文件；R6 等前两条提交后再开工。

| 施工线 | 独占写入范围 | 目标 | 明确不做 |
| --- | --- | --- | --- |
| R5c `cloud_agent_agent_grant` | `backend/internal/app/cloud_agent_*.go`、新增 app 级身份 helper/test | 改用 `authz.Factory.Agent`；Pi run 从 `CloudAgentPiSession` 取真实 `LeaseEpoch`，校验 run/session 的 `LeaseOwner`、`LeaseExpiresAt`、`ActiveRunID`；prewarm 用已认证创建者 principal 并登记债务；读路径用严格 commands service + `taskadapters/canvas.CommandAuthorizer` | 不碰 `canvas_command_runtime.go`、`canvas/commands/service*.go`、ecommerce、handler |
| R5b `ecommerce_adapter_wiring` | ecommerce 组合根、task 准入、相关测试；删除孤儿 `stub_test.go` | 注册 ecommerce target authorizer/sink；移除 `metadata.ecommerceProjectId` 特判 | 不改 canvas 接线文件、cloud agent、handler |
| R6a `taskcenter_query_adapter` | 新增 `backend/internal/taskadapters/taskcenter/**`、`backend/internal/authz/principal_scope*.go`、对应测试 | 任务中心查询适配器只消费 `task.ControlPlane`；`ScopeUser` 纯 resolver；多 owner 有界聚合；`task.Filter` 不新增 scope 字段 | 不接 handler、不迁 web、不碰 drama/shortplay |
| R6b `drama_shortplay_adapter` | `backend/internal/taskadapters/drama/**`、`shortplay/**`、对应适配器测试 | 补 materializer 适配器、Register 负例、旧直写点退出登记 | 不改组合根、任务中心、web、handler，不实现生产写回 |
| R6c-backend `taskcenter_handler` | `backend/internal/handler/routes.go` 任务查询段、新增 `backend/internal/app/taskcenter_runtime.go`、对应测试 | app 生产构造 `taskcenter.QueryAdapter`；handler 用已铸造 Principal 查询 | 不改 web、task 核心、authz 契约、drama/shortplay |
| R6c-web `taskcenter_client` | `web/src/services/api/task-center.ts`、`web/src/pages/tasks/**`、对应测试 | 列表/详情/轮询按 `SessionScope` 捕获并丢弃旧 scope 响应 | 不改 handler、不改后端 DTO、不新增页面私有查询 |
| R6 `cleanup_and_guard` | `backend/internal/architecture/**`、`internal/service/**`、`cmd/server` 组合根、旧 `canvas/tasks`、baseline、文档收口 | 统一 SinkRouter、注册 drama/shortplay、删除旧直写；架构守卫阻止回流；baseline 只减不增 | 最后执行，不与其他 R6 线并行改同一文件 |

#### 13.9.8 R5c 硬门禁与退出条件

- 合法 lease：`run.LeaseOwner` 非空、`run.LeaseExpiresAt` 未过期、`session.ActiveRunID == run.ID`、`session.LeaseOwner` 与 run 一致、`session.LeaseEpoch > 0`，才允许铸造 agent principal。
- 缺 `LeaseOwner`、缺 `LeaseExpiresAt`、lease 过期、`ActiveRunID` 不匹配、epoch 不一致、账号禁用、跨用户，全部 fail closed，且不产生任何画布写入。
- `Actor.Kind == ActorAgent`、`Actor.ID == run.ID`、`Owner == user:run.UserID`；capability 只能是 `read`/`write`，不得出现 `manage`/`admin`。
- prewarm 阶段没有 run/lease：只能使用已认证创建者的 `Factory.User` principal，并在注释和债务表中明确“prewarm 不是 agent 运行身份”；不得伪造 `agent:<runID>`。
- 退出条件：cloud agent 生产路径零 `OwnerScopes()` 自建、零 `Factory.User + 手改 Actor`；agent 运行身份全部来自 `Factory.Agent`；上述负例专项通过。

#### 13.9.9 R5c/R5b/R6 窄检查命令

| 施工线 | 必须执行 |
| --- | --- |
| R5c `cloud_agent_agent_grant` | `cd backend; go test -count=1 ./internal/app -run 'TestCloudAgent.*(Principal|Lease|Grant)'`；`go test -count=1 ./internal/authz`；`go build ./internal/app/...` |
| R5b `ecommerce_adapter_wiring` | `cd backend; go test -count=1 ./internal/taskadapters/ecommerce ./internal/task`；新增组合根用例用 `go test -count=1 ./internal/app -run '<ecommerce 接线用例>'` |
| R6a `taskcenter_query_adapter` | `cd backend; go test -count=1 ./internal/taskadapters/taskcenter ./internal/authz ./internal/task` |
| R6b `drama_shortplay_adapter` | `cd backend; go test -count=1 ./internal/taskadapters/drama ./internal/taskadapters/shortplay ./internal/task` |
| R6c-backend `taskcenter_handler` | `cd backend; go test -count=1 ./internal/model ./internal/repository -run '<owner_kind|ControlOwner 用例>'`；`go test -count=1 ./internal/handler -run '<任务查询用例>'`；`go test -count=1 ./internal/app -run '<taskcenter 构造用例>'` |
| R6c-web `taskcenter_client` | `cd web; bun test <任务列表/轮询测试文件>`；`bun run typecheck` |
| R6 `cleanup_and_guard` | `cd backend; go test -count=1 ./internal/architecture`；按失败信息只下调/删除 baseline，不新增条目 |

施工纪律不变：只跑本切片编译/类型检查和专项测试；测试可暂时红，但必须提交并写清真实输出、未跑项和债务 ID；硬门禁（跨账号、空 principal、过期 lease、禁用账号）不得跳过；完成可评审切片后立即只暂存自己声明的路径并提交。

#### 13.9.10 R6 派发前裁决（2026-12-06）

**scope 查询最终落点。** scope 的解析、扩权和跨域聚合归 `authz` 与查询侧适配器，不归 task。落地顺序固定为：

1. `authz` 新增纯 `PrincipalScopeResolver`，只解析 `ScopeUser` 到调用者自己的 `OwnerScope`；不读 repository，不提供 workspace/team 空实现。
2. 新增 `internal/taskadapters/taskcenter`，作为任务中心唯一查询聚合点：单 owner 直接 `task.ControlPlane.List/Get`；多 owner 先 `ScopeRegistry.ResolveSet` 得到有界 `[]OwnerScope`，再逐个 owner 查询并在结果上标注来源。
3. `task.Filter` 不新增任何 scope 字段；任务中心适配器不得把 scope 列表转成 `OwnerID`/`ScopeIDs` 塞进 task。
4. handler 只负责把已铸造的 `identity.Principal` 和请求参数交给任务中心适配器；不再用 `TasksWithOptions(userID, ...)` 直查 app。
5. workspace/team 在真实成员存储和 resolver 就绪前不开放；空集合、未注册 kind、超限、重复 owner 全部 deny。

**R6 三段拆线，避免一个 agent 同时改查询核心和消费者。**

| 施工线 | 顺序 | 退出条件 |
| --- | --- | --- |
| R6a `taskcenter_query_adapter` | 先做 | `authz` 纯 resolver + `taskadapters/taskcenter` 可独立测试；跨账号、空 scope、未注册、超限负例通过 |
| R6b `drama_shortplay_adapter` | 与 R6a 并行 | 只新增适配器包和测试，不接 handler、不改 web；旧 `CreateTask`/`DramaJob` 直写点写清退出阶段 |
| R6c-backend `taskcenter_handler` | R6a 提交后 | handler 改走生产 `taskcenter.QueryAdapter`；旧 `TasksWithOptions` HTTP 旁路删除或登记 |
| R6c-web `taskcenter_client` | R6a 提交后，与 backend 并行 | 任务列表/轮询按 `SessionScope` 捕获；旧 scope 响应 fail closed |

**本轮新增债务。** `CANVAS-AUTHZ-01`（`CommitDocument` 绕过 `authorize`，他人画布与不存在画布在投影前不可区分）、`CANVAS-SUBMIT-01`（canvas 提交适配器裸调 `CreateTask(p.OwnerID, ...)`）、`TASKCENTER-01`（handler 直接 `TasksWithOptions(userID, ...)`）全部退出 R6；不得在消费端继续临时拼身份或扩权。

#### 13.9.11 R6 落地裁决（2026-12-06，第二轮派发）

**当前事实。** R6a 查询适配器已提交（`45d34e7f0`）；R6b 只有 drama/shortplay 适配器骨架（`708088685`），未接组合根；R6c 未开工。`task.ControlService`、`taskcenter.QueryAdapter` 仍只在测试中构造，生产提交和查询继续走 `app.CreateTask` / `svc.TasksWithOptions(userID, ...)`。R6 不能按“一个 agent 改全部”派发，否则 `service.go`、`handler/routes.go`、`web/src/pages/tasks/**` 会互相覆盖。

**R6b 裁决：只补适配器，不接组合根。**

- drama/shortplay 适配器已消费 `authz.TargetAuthorizer` + `task.ResultSink`，骨架可保留；本轮只补 materializer 适配器、`Register` 负例和旧直写点退出登记，不实现生产写回。
- `service.go` 与 `newService` 是全局组合根单 writer。drama/shortplay 的 authorizer/sink 注册、统一 `SinkRouter` 和旧 `CreateTask` 直写迁移统一进 R6 cleanup，避免和 R6c-backend 同时改组合根。
- R6b 不允许在 `drama_dispatch*`、`drama_job_submit.go`、`shortplay_asset_image.go` 里新增身份判断或第二套任务状态机；旧 `CreateTask` 调用点只登记，不在本线删除。
- 退出条件：`go test -count=1 ./internal/taskadapters/drama ./internal/taskadapters/shortplay ./internal/task` 通过；适配器 doc 写清 materializer 与组合根接线债务；不要求生产路由已切。

**R6c 拆成 backend / web 两条，禁止同一 agent 同改 handler 与页面。**

| 施工线 | 独占写入范围 | 目标 | 明确不做 |
| --- | --- | --- | --- |
| R6c-backend `taskcenter_handler` | `backend/internal/handler/routes.go` 任务查询段、`backend/internal/app/taskcenter_runtime.go`（新增）、`backend/internal/model/models_task.go` 的 owner_kind 默认写点、`backend/internal/repository/repository_task_controlplane.go` 的 owner-fenced 批量摘要读、必要的 handler/app/model/repository 测试 | 先补齐新任务 `owner_kind` 写入；新增 app 级 `TaskCenterQuery`，用 `authz.Factory.User` 铸造 Principal、`authz.NewScopeRegistry` 注册 `ScopeUser`、构造 `taskcenter.NewQueryAdapter`；`GET /tasks` 与 `GET /tasks/:id` 改走适配器；HTTP 响应暂保留现有 `TaskSummary` 形状；`projectId` 过滤在 app 摘要桥内完成 | 不改 web、不改 task 核心、不改 drama/shortplay、不删旧 app 方法、不在控制面 `task.Filter` 新增 project 字段 |
| R6c-web `taskcenter_client` | `web/src/services/api/task-center.ts`、`web/src/pages/tasks/**`、对应 web 测试 | 列表/详情请求捕获 `SessionScope`，切号后旧响应 fail closed；轮询在 scope 变化时取消；任务中心只消费统一列表/详情合同 | 不改 handler、不改后端 DTO 字段语义、不新增页面私有查询 |

**R6c-backend 硬门禁。**

- `owner_kind` 写点先于查询切换：`model.Task` 在 `OwnerKind` 为空且 `UserID` 非空时默认 `user`，与 v118 回填同口径；普通 `CreateTask`、text replay、canvas prepared task、agent 兼容写入口都必须被覆盖。新增任务必须能被控制面列表查到，不能出现“切换后列表静默变空”。
- handler 不再把 `user.ID` 直接传给 `TasksWithOptions`；必须经 `authz.Factory.User` 铸造 Principal，账号禁用/未知角色 fail closed。
- `GET /tasks` 的空 scope 只能查调用者自己的 owner；请求参数不能携带 owner/scope 列表。
- `GET /tasks/:id` 跨 owner 与不存在都返回 404，不泄漏存在性。
- 适配器未构造、scope registry 为空、Principal 缺失时返回 503/500 稳定错误，不回退旧查询。
- 现有 HTTP 响应形状是迁移桥：控制面先按 owner 授权并返回 `task.View`，app 运行时只对已授权 ID 做 owner-fenced 摘要补充；不得用摘要补充替代控制面查询，也不得把 scope 列表塞进 `task.Filter`。摘要桥必须按控制面已授权 ID 批量读 `model.Task`，再次校验 `owner_kind/user_id`，补 billing 与 providerRequestId；禁止 `repo.Task(id)` 裸读。该桥登记为 `TASKCENTER-04`，R6 cleanup 在 web 迁到统一 DTO 后删除。
- `projectId` 是查询过滤，不是授权输入。控制面先按 owner 授权，app 摘要桥再按 `ProjectID`/`CanvasID` 过滤，并沿用有界分页；不得把 `projectId` 直接当 `TargetRef` 传给控制面。该临时口径登记为 `TASKCENTER-05`，R6 cleanup 在 canvas target 写入/回填完成后改 `task.Filter.Target`。
- 摘要桥只补展示字段，不改变控制面排序与可见集：先按控制面返回顺序取 ID，再批量读同 owner 行；过滤后为空就返回空页，不能回退旧 `TasksWithOptions`。`activeOnly` 在控制面 `task.Filter.Statuses` 内完成，不能依赖摘要桥二次裁剪。

**R6c-web 硬门禁。**

- 列表和详情请求开始时捕获 `SessionScope`，响应回来先比对；不一致直接丢弃，不写 store。
- 轮询 timer 在 scope 变化或组件卸载时取消，不能让旧 scope 的 timer 继续请求。
- 任务详情/日志/操作仍走现有 `task-center.ts` 合同；不把 scope 传给后端作为授权依据。

**R6 cleanup 保留项。** 统一 `SinkRouter`、canvas/ecommerce/drama/shortplay 生产注册、旧 `CreateTask` 直写删除、`TASK-QUERY-01` 批量迁移、`CANVAS-SUBMIT-01`、`CANVAS-AUTHZ-01`、`TASK-COMPOSEROOT-01`、`TASK-TARGET-WRITE-01`、`TASKCENTER-05` 全部在 cleanup 收口；本轮不得为了“先跑通”在消费端补第二套身份或任务状态机。

**本轮新增/变更债务。**

- `TASKCENTER-01` 拆为 handler 段（R6c-backend）与 web 段（R6c-web），handler 段完成即关闭该条目的 handler 部分。
- `DRAMA-ADAPTER-01`、`SHORTPLAY-ADAPTER-01` 的退出阶段改为 R6 cleanup；R6b 只关闭 materializer 端口和负例。
- 新增 `TASKCENTER-02`（web scope 捕获）、`TASKCENTER-03`（app 生产适配器）、`TASKCENTER-04`（TaskSummary 摘要桥）、`TASKCENTER-05`（projectId 摘要桥过滤）、`TASKCENTER-07`（workspace/team 多 owner 未接 handler）、`TASK-OWNERKIND-02`（v118 后空 owner_kind 行）、`TASK-TARGET-WRITE-01`（canvas target 未写）、`TASK-COMPOSEROOT-01`（统一 sink 路由）。

#### 13.9.12 R6c-web 实际结果（2026-12-06）

**提交。** `6f6739676`（API/页面 SessionScope 隔离）、`f19b4b58f`（切号清空页面私有状态）、`4ca04e30e`（动作与提交的会话边界）。

**已落地。**

- `web/src/services/api/task-center.ts`：`listGenerationTasks` 在请求发起时捕获 `SessionScope`，每个分页请求前后与最终返回前复核；`queryGenerationTask`、`listTaskLogs` 同样在响应后复核；失效时抛 `StaleSessionScopeError`。`refreshGenerationTaskStatus` 收口到 `queryGenerationTask`。scope 不进入请求参数。
- `web/src/pages/tasks/index.tsx`：列表、详情、日志、重试/恢复、上游查询、提交和画布回写都在异步写回前复核 scope；切号后静默丢弃旧结果，不弹旧账号错误；轮询 timer 在 scope 失效时停止；页面私有 tasks/detail/logs/loading 与画布同步去重集合随会话清空；会话切换后用 `user.id + hydrated` 重建轮询，新会话不会被旧 effect 永久停掉。
- `web/src/pages/tasks/task-session-scope.ts`：页面级 `isTaskSessionScopeCurrent`，`null` 保持既有行为，捕获后严格比对。
- `web/test/task-center-session-scope.test.ts`：列表迟到响应、分页中途切号、详情迟到响应、正常返回、无会话快照五条用例。

**验证。**

- `cd web; bun test ./test/task-center-session-scope.test.ts ./test/session-scope.test.ts ./test/session-scope-integration.test.ts`：17 pass。
- `cd web; bun run typecheck`：通过。
- `prettier --check`：通过。
- 未运行全量 web 测试和浏览器切号验收；任务页轮询重建只做了类型与逻辑检查，浏览器行为待汇总阶段验证。

**债务状态。**

- `TASKCENTER-02` 关闭：web 列表/详情/日志/轮询已按 `SessionScope` 捕获并丢弃旧响应。
- `TASKCENTER-01` 的 web 段关闭；handler 段仍由 R6c-backend 处理。
- 新增 `TASKCENTER-08`（浏览器切号验收未跑）：页面级 scope 逻辑已有专项单测，但没有真实登录切换、轮询停启和旧响应到达的浏览器证据；由汇总阶段补浏览器验收，不阻塞后续施工。

#### 13.9.13 R6d-1 控制面装配实际结果（2026-12-06）

**提交。** `ffd3db759`（调度方提交本片 `cmd/server` 两个文件；本文件债务表由本片工作树交付，尚未提交）。

**范围。** 只改 `backend/cmd/server/task_runtime.go`、`backend/cmd/server/main.go` 的 `prepareTaskServices` 调用点和本文件债务表；未改 handler、`app/task_worker.go`、app 提交路径、app 内部实现或 web。

**已交付。**

- `task_runtime.go` 构造唯一 `authz.Registry`，注册 `canvas`、`ecommerce_project`、`drama_project`、`shortplay` 四个 target authorizer；任一 `NewAuthorizer` 构造或 `RegisterTarget` 失败直接返回 error。
- 构造唯一 `task.SinkRouter`，注册 `canvas`、`ecommerce`、`drama`、`shortplay` 四个 consumer sink。canvas/ecommerce 复用 `service.Service` 的 `CanvasTaskResultSink` / `EcommerceTaskResultSink`；drama/shortplay 使用 `adapter.NewResultSink` + `adapter.PendingMaterializer`，结果写入恒定 fail closed。
- `taskRuntime` 新增 `Router *task.SinkRouter` 字段和 `Route(ctx, lease, envelope)` 窄方法；空 runtime/router、未注册 consumer、任务 ID 不匹配继续由 `task.SinkRouter.Route` fail closed。
- `prepareTaskServices` 把 `svc` 传给 `newTaskRuntime`；`cmd/server` 仍是唯一装配点，任何 sink 访问器或注册失败都会中止启动。

**未接。**

- `app/task_worker.go` 的终态仍未调用 `taskRuntime.Route`；`taskRuntime` 目前只在 `prepareTaskServices` 内构造，尚未注入 app worker。`TASK-DELIVERY-01` 保持开放，由 R6d-2 关闭。
- app 的 sink 访问器内部仍保留私有 `SinkRouter` 自检；生产路由已不经过它们，清理转 `TASK-COMPOSEROOT-02`。

**验证。**

- `cd backend; go build ./cmd/server`：通过（无输出）。
- `cd backend; go vet ./cmd/server ./internal/taskadapters/... ./internal/task`：通过（无输出）。
- `gofmt -l cmd/server/task_runtime.go cmd/server/main.go`：无输出。
- `cd backend; go test ./internal/task ./internal/taskadapters/... ./internal/architecture`：`internal/task` 与全部 `internal/taskadapters/...` 通过；`internal/architecture` 失败，唯一失败用例 `TestAppShrinkBaselineMatchesHEAD`，原因是既有 app-shrink 基线相对已提交 app 树 stale / 超限（含 `internal/app:file:new` 的 `cloud_agent_observability_test.go` 等），与本片 `cmd/server` 改动无关。未修改基线。

**债务状态。**

- `TASK-COMPOSEROOT-01` 关闭：唯一 registry + 唯一 SinkRouter + 四 consumer 注册已落地。
- 新增 `TASK-COMPOSEROOT-02`：app sink 访问器内部私有 router 残留，R6e/R6f 清理。
- `TASK-DELIVERY-01` 保持开放，退出阶段改为 R6d-2；本片交付 `taskRuntime.Router` 与 `Route(ctx, lease, envelope)`。
- `DRAMA-ADAPTER-01`、`SHORTPLAY-ADAPTER-01` 的组合根部分关闭；materializer 仍 fail closed，旧直写仍由 `DRAMA-ADAPTER-02` / `SHORTPLAY-ADAPTER-02` 承接。

### 13.10 R6d-2/R6d-3 控制面 0→1 收口（2026-12-07）

Stage 1 先把 CI 基线修绿（`<GREEN_HEAD>` `6a9f72d0a`），Stage 2 以 `canvas` 为唯一首个消费者串行完成 S1→S4，合入 `5c5b806c5`。完整记录见 `docs/design/task-control-plane-cutover-closeout-2026-12-07.md`。

| 提交 | 内容 |
| --- | --- |
| `672bbaf77` | canvas 提交接入 `GrantForTarget` + `NewControlBinding`，`tasks` 与 `task_control_bindings` 同事务；`TaskPrincipal(userID)` 统一主体 |
| `2e9432888` | `cmd/server` 注入 `SetTaskControl(taskRuntime.Control)` |
| `71615a587` | `FinishClaimed` 移除 `allow`/`"canvas"` 硬编码，按 binding 的 `ConsumerKind` 经 `SinkRouter.Route` 投递 |
| `aaa4e1421` | `identity/worker` 新增 task-worker 签名 grant；`ClaimNext` 校验 grant/consumer；`ClaimNextControlTask` 用 `EXISTS` 跳过无 binding 遗留行 |
| `036e9f701` | canvas 两处 `OwnerScopes()` 改 `TaskPrincipal`；四处空 `ServiceOptions{}` 改严格构造/deny-all；删除零生产调用的 `processNextTask` |

债务状态：
- 关闭（代码层）：`TASK-DELIVERY-02`、`TASK-WORKER-01`、`TASK-WORKER-02`、`TASK-CONTROL-WIRING-01` 的 canvas 段、`ID-08` 的 app canvas 段、`ADAPTER-01` 列出的 4 个调用点。
- 开放：`TASK-CONTROL-WIRING-01` 的 drama/shortplay/ecommerce/cloud agent 段；`TASK-DELIVERY-01` 的生产领取切换；`TASK-WORKER-GRANT-01`（task grant 生产签发/轮换未装配，`Workers` 为 nil 时 `ClaimNext` fail closed）；`T1B-STORYBOARD-01`；`T1B-PREVIS-01`；`ID-08` 的 materializer；`ADAPTER-01` 的其他宽松取用点；`TASK-COMPOSEROOT-02`。
