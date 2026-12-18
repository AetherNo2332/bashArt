# canvas 后端代码地图（只读侦察，2026-12-15）

> 侦察对象：老仓库 `F:\Trae projects\open-ai-canvas-pr3` canvas 域后端。证据口径：每条结论带 `file:line`；查不到写"未验证"。数字（文件数/行数）只作观测，不作结构判据。
> 新合同基线：`docs/gen2/canvas2/` 与 `AGENTS.md` §3/§4/§5/§8。冲突以 gen2 原文为准。

## 1. 范围与边界

**本次读取**

- `backend/internal/canvas/**`（根包 50 个非测试 Go 文件 + 18 个一级子目录，含 `application/`、`agentadapter/`、`capability/`、`commands/`、`materializer/`、`mediaversions/`、`snapshots/`、`references/`、`previs/`、`storyboard/` 等）。
- `backend/internal/canvascommand/**`（`ports.go` + `plan/`、`gate/`、`facade/`、`execute/` 四个子包，12 个非测试文件）。
- `backend/internal/handler/`：`canvas_events.go`、`canvas_history.go`、`canvas_ports.go`、`canvas_realtime.go`、`canvas_share.go`、`canvas_storyboard.go`、`user_data_canvas.go`、`user_submap_preset.go`、`agent_cli.go`，以及 `api.go` 路由注册。
- canvas 相关 model 定义：`internal/model/models_canvas_*.go`、`models_project.go`、`canvas_extensions.go`。
- 存储：老库为 GORM `AutoMigrate` 按 model 结构建表，**未发现 SQL 迁移目录或 `canvas_` 前缀迁移文件**（`backend/cmd/internal/modelmigration/` 内无 canvas 表项，已 grep 确认）。

**不读 / 不测绘**

- drama、shortplay、billing/payment、generation 实现、ecommerce、workbench、agent 内核、admin 后台的内部实现。
- 外部域只记 canvas 一侧依赖的合同（端口/字段/事件名），不展开对方实现。
- 以下路由虽挂在 `handler/`，但属于 ecommerce 域自带的旧画布路由，**不在本次 canvas 边界内**：`POST /canvas/:projectId`、`POST /canvas/save`、`POST /canvas/placeholder`（`handler/ecommerce_agent_canvas_routes.go:14,41,63`）。
- 前端代码不在本文范围。

## 2. 入口清单（HTTP / WS）

路由统一挂在 `/api` 分组下（`handler/api.go:12` `RegisterCanvasAPI`）。下表按读面 / 写面 / 历史 / 订阅 / 分享 / 管理分组。

| # | 分组 | 方法 | 路径 | 用途 | 老代码落点 file:line |
| --- | --- | --- | --- | --- | --- |
| 1 | 读面 | GET | `/canvas-projects` | 当前用户画布摘要列表；带分页参数时返回分页页 | `handler/user_data_canvas.go:18` |
| 2 | 读面 | GET | `/canvas-projects/:id` | 画布元数据 + 装配后的整份文档 JSON（ETag/No-Cache） | `handler/user_data_canvas.go:45` |
| 3 | 读面 | GET | `/canvas-projects/:id/sync-status` | 版本号、服务端时间、编辑租约、Agent 活动 | `handler/user_data_canvas.go:71`；`canvas/edit_leases.go:26` |
| 4 | 读面 | GET | `/canvas-projects/:id/events` | 命令事件分页：权威水位 + 事件页 + 追赶分类 + 可选 reset | `handler/canvas_events.go:17`；`canvas/commands/events_public.go:101` |
| 5 | 历史 | GET | `/canvas-projects/:id/history` | 历史快照列表 + 当前 revision | `handler/canvas_history.go:13`；`canvas/canvas_history.go:95` |
| 6 | 历史 | GET | `/canvas-projects/:id/history/:snapshotId` | 单个快照：基线投影 + 锚点后事件回放得到 `project` | `handler/canvas_history.go:28`；`canvas/canvas_history.go:104,123` |
| 7 | 历史 | POST | `/canvas-projects/:id/history/:snapshotId/restore` | 把快照内容恢复为当前画布（带 revision CAS + 限流 + 体上限 2KB） | `handler/canvas_history.go:50`；`canvas/canvas_history.go:158` |
| 8 | 订阅 | GET | `/canvas-projects/:id/realtime` | WebSocket：上线 peer、光标/拖拽 presence、`canvas_changed` 广播、心跳 | `handler/canvas_realtime.go:14`；`canvas/realtime.go:96` |
| 9 | 分享 | GET | `/canvas-projects/:id/share` | 分享状态（启用/令牌/过期时间） | `handler/canvas_share.go:14`；`canvas/canvas_share.go:66` |
| 10 | 分享 | POST | `/canvas-projects/:id/share` | 创建或轮换分享令牌（体上限 8KB） | `handler/canvas_share.go:28`；`canvas/canvas_share.go:80` |
| 11 | 分享 | DELETE | `/canvas-projects/:id/share` | 关闭分享 | `handler/canvas_share.go:48`；`canvas/canvas_share.go:116` |
| 12 | 分享 | GET | `/public/canvas-shares/:token` | 公开分享投影（字段白名单脱敏，no-store） | `handler/canvas_share.go:61`；`canvas/canvas_share.go:123` |
| 13 | 分享 | GET | `/public/canvas-shares/:token/resources/:resourceId/file` | 分享资源流式下发（Range，限流，CSP sandbox） | `handler/canvas_share.go:76`；`canvas/canvas_share.go:155` |
| 14 | 写面 | POST | `/canvas-projects/:id/edit-lease` | 节点编辑租约 acquire/renew/release（体上限 2KB，限流） | `handler/user_data_canvas.go:88`；`canvas/edit_leases.go:43` |
| 15 | 写面 | PATCH | `/canvas-projects/:id/operations` | 操作批次写入（MutationID 幂等；体上限 5MB；限流） | `handler/user_data_canvas.go:111`；`canvas/operations_apply.go:72` |
| 16 | 写面 | DELETE | `/canvas-projects/:id` | 删除画布 | `handler/user_data_canvas.go:134`；`canvas/user_data.go:367` |
| 17 | 写面 | POST | `/canvas-projects/:id/storyboard/split` | 分镜拆镜：服务端组装提示词并提交任务（体上限 256KB，限流） | `handler/canvas_storyboard.go:14`；`canvas/application/storyboard_task.go:34` |
| 18 | 写面 | POST | `/canvas-projects/:id/import/libtv` | 从 libtv 导入画布 | `handler/libtv.go:64` |
| 19 | 写面 | POST | `/canvas-projects/:id/import/tapnow` | 从 tapnow 导入画布 | `handler/tapnow.go:14` |
| 20 | 管理 | POST | `/agent/canvas-cli/execute` | Agent CLI 直执行（命令串 ≤16000 字符，体上限 128KB） | `handler/agent_cli.go:19`；`canvas/cli.go:4` |
| 21 | 管理 | GET | `/user-submap-presets` | 用户私有子图预制列表 | `handler/user_submap_preset.go:20` |
| 22 | 管理 | POST | `/user-submap-presets` | 创建子图预制（体上限 2MB） | `handler/user_submap_preset.go:34` |
| 23 | 管理 | PATCH | `/user-submap-presets/:id` | 更新子图预制 | `handler/user_submap_preset.go:54` |
| 24 | 管理 | DELETE | `/user-submap-presets/:id` | 删除子图预制 | `handler/user_submap_preset.go:74` |

**路由注册落点**：`handler/api.go:23`（CLI）、`:69`（UserData 内含 #1–#3、#14–#16）、`:70`（realtime）、`:71`（history）、`:72`（events）、`:73`（submap preset）、`:92`（share）。

> 未在 `canvas_*.go` 内注册但出现在 `openapi.yaml` 的旧路径（`/canvas/{projectId}`、`/canvas/save`、`/canvas/placeholder`），代码落点在 ecommerce 路由（见 §1），本文不展开。

## 3. 代码地图

### 3.1 子层地图（目录 → 职责 → 依赖 → 越界判断）

`canvas/` 根包是一个胖服务：`Service`（`canvas/host.go:55`）同时持有 `repo *repository.Repository`、`host Host`、`commands *commands.Service`。下面按一级子目录逐个判定。"新框架是否允许"依据 AGENTS.md §2/§4 与 R1–R6/S1–S6。

| 一级目录/文件 | 职责（证据） | 主要依赖 | 越界 / 问题 | 新框架落点判断 |
| --- | --- | --- | --- | --- |
| `canvas/` 根包（operations.go、operations_apply.go、user_data.go、events.go、realtime.go、canvas_history.go、canvas_share.go、edit_leases.go、host.go、platform_submission.go、canvas_asset_guard.go、document_format.go、user_asset_document.go、user_asset_client_payload.go、user_data_page.go、user_submap_preset.go、agent_authorization.go、agent_history.go、repair_*.go、eventsync_adapter.go、realtime_api.go、realtime_devices.go） | 门面服务 + 写核操作 + 历史/分享/实时/资产校验/修复；`Service` 一个结构承载读、写、租约、分享、实时、资产多条能力轴（`host.go:55-66`） | `repository`、`commands`、`assets`、`identity`、`model`、`kernel`、`eventsync`、`eventbus/contract`、`authz`、`modelaccess`、`taskadapters/canvas` | ①门面内含多条能力轴与业务规则（非单行转发）；②在写核内联构造 `identity.Principal`（`operations_apply.go:122`、`user_data.go:291`，注释自标 ID-08 债务）；③分享 URL 在域内拼接（`canvas_share.go:367`）；④域内直接读资产/渠道/任务账本 | 拆入 `modules/canvas` 不变量子包（`node`/`slot`/`view`/`write`/`read`/`submission`/`refs`/`store`/`surface/http`）；身份铸造、URL 签发、渠道/账本读取归对应能力包；**根包不允许保留胖 Service** |
| `canvas/application/` | 画布任务提交与分镜编排：`TaskSubmitter`（准备/绑定/提交/唤醒）、`StoryboardApplication` 纯编排（`application/task_submission.go:79`、`application/storyboard_task.go:21`） | 端口：`creationplatform/application`、`identity`、`model`、`task`、`task/canvasbinding`、`platform`；`application/adapters/`（`task.go`、`storyboard.go`）把端口绑到 repo | ①应用层直接读 `ModelChannel`/`ChannelModel`、价格签名、账单订单、渠道启用状态并在域内做选择校验（`task_submission.go:151,167,202-218,225`）；②配额校验调用 `ValidateTaskQuota`（`task_submission.go:185`）；③存在 `application/adapters/` 嵌套分层 | 编排本身保留为域内"顺序与补偿"；渠道/模型目录归 `logicalmodel`/`generation`，计价账单归 `billing`，配额归 `policysettings`，任务账本归 `task`，经 `api/deps.go` 端口注入；**`application/` 与 `application/adapters/` 两层目录在新框架禁止存在** |
| `canvas/agentadapter/`（348 文件，6 个子目录） | Agent 运行态到画布的适配器：`canvasruntime/`（命令、读写投影、媒体绑定、节点目录、工具 schema/回执）、`mediaflow/`（批次/生成/结算/视觉观察）、`previs/`（场景/摄影机/灯光/镜头变更分派）、`readprojection/`、`runops/`（CLI/会话/审批/ director 执行宿主）、`storyboard/`（拆镜宿主与适配）；根文件 `approval.go`、`arrange.go`、`authz.go`、`field_codec.go`、`mutation_preview.go`、`ports.go`、`projection.go`、`sessionpresence.go`、`shell_*.go` | 根包只声明窄端口与 DTO（`agentadapter/ports.go:16,22,30,37`）；宿主由组合根注入；内部大量直连 `commands`、`repository`、`assets`、`task` | ①一个适配器目录混装工具契约、shell 解析、读写分发、审批状态机、previs、storyboard、视觉账本，能力轴高度耦合；②Agent 运行态与画布域双向引用（`runops/` 内 canvas 宿主）；③shell 命令面、previs/director、行表节点属于 gen2 已裁决不做的形态 | Agent 运行态归 `agent` 域；canvas 只经 `surface/agent/` 暴露窄工具合同；**整包不按目录迁移**；shell 命令面、previs、director、行表/分镜行形态在新框架禁止重建 |
| `canvas/capability/` | 节点/字段注册表：`Descriptor`、`Fields`、`MergePolicy`、冲突策略、manifest、投影、行表、submap、分镜列；声明版本 `canvas-capabilities/v7`（`capability/registry.go:11`） | 纯值/纯函数，不 import 仓储 | 声明与代码混在同一包；字段白名单、可写面、合并策略、任务围栏路径均由此包提供 | 对应 `modules/canvas/node` 的字段声明表（唯一真源）；声明经 `api/dto`/节点装配派生；注册表式多实现应退化为声明 |
| `canvas/commands/`（92 文件） | 命令服务与写核：合同（`contracts.go`）、文档提交（`document_commit.go`）、命令计划/纯规划（`planner.go`）、字段合并/持久化、事件公共读面、历史投影、原生连线/绘图/previs/版本、分镜拆镜、媒体版本、时间线、效果、结构化投影、动作意图、批次文档、设置、编辑器特性 | `repository`、`model`、`identity`、`assets`、`snapshots`、`capability`、`eventsync`、`identity` | ①子包内混入大量节点类型规则（绘图、previs、分镜行表、时间线、批次表）；②`Plan` 同时产出 Document/Changes/ReadSet/WriteSet/Inverse/ResourceIDs/Summary（`contracts.go:270`），是"整份文档规划 + 读写集"形态；③事件/回执/演员历史/资源保护多套落库结构 | 写核规则入 `write/`；读面装配入 `read/`+`view/`；事件链入 `task`/`eventbus` 能力包；previs、行表、时间线、绘图等节点类型规则随首批节点裁决保留或删除；**`commands/` 目录名与"计划/读写集"形态不保留** |
| `canvas/connection/` | 连线编辑策略特征表（内嵌 `builtin.json`，`connection/policy.go:1`） | 纯规则 + embed | 与 `references/`、`relation/` 三处分别管连线/输入/投影，职责重叠 | 连线是投影，归 `refs`/`edge`；策略表随节点声明收敛 |
| `canvas/contract/` | 生成合同、TypeScript 类型派生、代码生成入口（`contract/generation.go`、`contract/typescript.go`、`contract/generate/main.go`） | 纯声明 + 代码生成 | 跨域直接 import 本包：`creationplatform/references.go`、`generation/capability_catalog_test.go`（grep 命中）；按 R1/R2 跨域只应走 `api/` | 声明类内容归节点/字段合同；跨域合同经 `api/dto` 别名出；内部包不得被别域 import |
| `canvas/document/` | 外部 node-json v1 文档渲染/解析/归一化（`document/document.go:1`），字段名/约束来自 `capability` 声明 | `capability` | 文档对象模型独立成层 | 新框架无 Document 对象；序列化/协议转换归 `store` 适配与 `lib` 纯函数 |
| `canvas/fieldsource/` | 字段行装配/编解码：从 `CanvasField` 行重建实体值（`fieldsource/assemble.go:1`） | `model` | 装配逻辑在仓储之上另起一层 | 并入 `store/` 读装配或 `view/` 投影 |
| `canvas/layout/` | 画布节点投影与排布的确定性纯规则（整理/归类/落位避让），与前端同算法（`layout/layout.go:1`） | 纯函数，无仓储/权限/任务编排 | 规则同时服务云端 Agent 工具与前端，后端副本需与前端黄金用例同步 | 纯布局算法可入 `lib`；其"为 Agent 提供整理工具"的编排归域内编排 |
| `canvas/materializer/`（10 文件） | 任务结果物化：持久 outputs、媒体版本结算、previs 场景落地、不确定性确认；作业表 + 重试/去重（`materializer/service.go:29`、`materializer/materializer.go:35`） | `commands`、`repository`、`model` | 物化层把"资产注册、版本结算、结果回写"捆在一条服务内；作业状态机与账本自管 | gen2 裁决：`materializer` 不保留；结果落节点 `outputs[]` + `currentOutputId` 字段 CAS；资产注册归 `assets`；任务状态机归 `task` |
| `canvas/mediaversions/`（3 文件） | 媒体版本谱系：节点化身守卫（纪元 + generation）、归属、服务（`mediaversions/service.go:6`） | `repository`、`model` | 版本谱系自成一套表与状态 | gen2 裁决：`mediaversions` 不保留；版本退化为节点 `outputs[]` + `currentOutputId` 字段 + 一条 CAS 规则 |
| `canvas/previs/`（10 文件） | previs 场景/摄影机/灯光/镜头上限校验与变更分派（`previs/scene.go:6`） | 纯校验 + 分派 | previs/director 系节点 | gen2 已裁决不做：**禁止在新框架重建** |
| `canvas/references/`（6 文件） | 声明式输入与视觉连线：作用域解析、依赖节点、边意图、循环检测、受控边重算（`references/reconcile.go:50`、`types.go:9,11`） | `capability`、`contract` | 连线既参与循环检测又持久化进文档；`inputBindings`/`referenceBindings` 两套绑定位置 | 引用归一归 `refs`：槽位/`@`/资产绑定 → `ref1..N`；连线只做投影不落库；槽位四字段（Kind/Label/Role/Source），不支持槽位级覆盖 |
| `canvas/relation/`（1 文件） | 字段到边的单条投影规则；注释明示"持久化连线是渲染缓存，不是第二真源"（`relation/projection.go:1`） | `capability` | 与 `connection/`、`references/` 投影规则分散 | 并入 `refs`/`edge` 投影规则 |
| `canvas/snapshots/`（1 文件） | 历史快照：基线字段行投影、整份兼容副本、资源保护、节流/强制捕获（`snapshots/history.go:22,192,242,305`） | `assets`、`fieldsource`、`kernel`、`model`、`repository` | 快照同时存整份文档副本 `PayloadJSON` 与字段行基线 `BaselineJSON`；历史读 = 基线 + 动作事件回放 | 新框架历史/回退经 `Read.History` 与命令事件链；不保留整份文档快照副本；基线投影若需要，归 `store`/`view` |
| `canvas/storyboard/`（7 文件） | 分镜纯规则：行身份/状态、资产绑定、变更回执、任务控制值（`storyboard/doc.go:1`） | 纯规则 | 分镜行表节点 | gen2 已裁决不做行表节点（`script`/`batch-table`/storyboard rows）：**禁止重建** |
| `canvas/submappreset/`（1 文件） | 用户私有子图预制的持久形状与通用校验（`submappreset/snapshot.go:1`） | `capability` | 预制是节点局部快照 | 视 gen2 子图/预制裁决；若保留，归 `store` + 域内编排 |
| `canvas/submapworkflow/`（2 文件） | submap 创建模板：copy-on-create 固定子树声明（`submapworkflow/manifest.go:1`） | go:embed 声明 | 模板与实例无活链接 | 与 `submap` 节点声明一并处理；模板制品可入技能/声明目录 |
| `canvascommand/`（ports + plan/gate/facade/execute） | Agent CLI 命令的计划/编排/门面：分类、编译成 Plan、审批预览、逐 op 决策、执行恢复游标；端口全部注入，不自造命令表/词法（`canvascommand/ports.go:113,118,127,135,139,144,149,162,170,177,183,189`；`facade/facade.go:21`；`plan/plan.go:14`；`execute/runner.go:49`） | 注入端口（Compiler/Catalog/Freshness/WriteValidation/Read/Write/Preview/Filter/Generate/NodeRef/Footprint/ReadLedger） | ①`PlanState` 随运行检查点落盘；②CLI 命令面、逐 op 审批状态机与 4AI 既有单卡片审批并行 | 新框架 Agent 工具合同走 Agent SDK 2.0：业务侧只注册工具与上下文提供器；命令计划/审批状态机不进 canvas 域；**`canvascommand/` 包形态不保留** |

### 3.2 数据结构（表 → 谁写/谁读 → 索引 → 事务/版本机制）

老库无独立迁移文件，下表来自 `internal/model/` 的 GORM 结构定义。表名按 GORM 命名策略由结构名推导。

| 表（model 结构，文件:行） | 关键字段 | 谁写 / 谁读 | 索引/约束 | 事务与版本落点 |
| --- | --- | --- | --- | --- |
| `canvas_projects`（`model/models_project.go:411`） | `ID` PK、`UserID`、`ProjectID`、`Title`、`Revision int64`、`CreatedAt`、`UpdatedAt` | 写：命令提交、历史恢复、删除；读：所有画布读面、事件水位、分享投影 | `UserID+UpdatedAt`、`UserID+ProjectID+UpdatedAt` 复合索引 | 整次提交在一个 `CommandTransaction` 内（`commands/document_commit.go:70`）；`Revision` 每更新 +1（`:319,436`）；写行 CAS 以 `prior.Revision` 为基线（`repository` 侧 `SaveCanvasCommandRow`，调用点 `document_commit.go:333`） |
| `canvas_document_epochs`（`model/models_canvas_commands.go:5`） | PK `CanvasID`、`OwnerID`、`Epoch`、`EventSeq int64`、`Deleted`、`UpdatedAt` | 写：创建/更新/reset；读：事件链续传、快照锚点、实体版本归属 | `OwnerID` 索引 | 换代旋转 `Epoch`；`EventSeq` 纪元内单调递增（`document_commit.go:372-381,436-439`）；跨纪元游标比较被拒绝（`events_public.go:158`） |
| `canvas_entities`（`model/models_canvas_commands.go:23`） | PK `CanvasID+Epoch+EntityKey`、`Version`、`Generation`、`Deleted`、`CommitRevision`、`UpdatedAt` | 写：字段源持久化计划；读：装配文档、版本基线 | 复合可见索引 `idx_canvas_entities_visible(CanvasID,Epoch,CommitRevision)` | 实体 `Version`/`Generation` 随提交推进；删除置 `Deleted`，不物理删 |
| `canvas_fields`（`model/models_canvas_commands.go:35`） | PK `CanvasID+Epoch+EntityKey+Path`、`ValueJSON`、`Deleted`、`CommitRevision`、`OperationID` | 写：字段源计划；读：`AssembleEntity` 装配 | `idx_canvas_fields_visible`、`idx_canvas_fields_entity` 复合索引 | 单字段叶子值一行；`unset` 置 `Deleted`；提交回填 `CommitRevision` |
| `canvas_entity_versions`（`model/models_canvas_commands.go:13`） | PK `CanvasID+Epoch+EntityKey`、`Version`、`Generation`、`Deleted` | 写：版本同步；读：命令基线校验 | PK | 与 `canvas_entities` 双写（`repository/canvas_commands.go` `syncEntityVersionsToEntities`，证据见 `commands/document_commit.go` 引用） |
| `canvas_command_events`（`model/models_canvas_commands.go:56`） | PK `CanvasID+Sequence`、`OwnerID`、`Epoch`、`OperationID`、`EventJSON`（Receipt 编码）、`ActionJSON`、`CreatedAt` | 写：每次提交一条；读：events 读面、历史回放、eventsync 适配 | `OwnerID`、`Epoch` 索引 | 事件是变更权威；回执 `changes[]` 仅作 ACK/水位（`commands/events_public.go:90-96`）；`Sequence` 纪元内单调 |
| `canvas_command_receipts`（`model/models_canvas_commands.go:45`） | PK `OwnerID+CanvasID+Epoch+ActorID+ClientID+OperationID`、`CanonicalJSON`、`ReceiptJSON`、`CreatedAt` | 写：命令提交；读：命令重放/回执取回 | PK | 按主体+客户端+操作 ID 幂等记账 |
| `canvas_actor_histories`（`model/models_canvas_commands.go:66`） | `ID` PK、`CanvasID`、`Epoch`、`OwnerID`、`ActorID`、`ClientID`、`OperationID`、`Sequence`、`State`、`ForwardJSON`、`InverseJSON`、`ExpectedVersionsJSON` | 写：Actor 命令历史；读：撤销/历史回溯 | 五段复合索引 `idx_canvas_actor_history` | 正向/反向变更 + 期望版本一并落库；`State` 含 undone/abandoned 等 |
| `canvas_command_resources`（`model/models_canvas_commands.go:83`） | `OwnerID` 索引、PK `CanvasID+Epoch+OperationID+Kind`（current/history）、`ResourceID` | 写：提交时登记当前与历史引用资源；读：资源保护/清理 | `ResourceID` 索引 | 提交事务内 diff 现存/历史资源（`repository/canvas_commands.go` `diffCurrentCommandResources`） |
| `canvas_create_receipts`（`model/models_canvas_commands.go:91`） | PK `OwnerID+ActorID+ClientID+OperationID`、`CanonicalJSON`、`CanvasID`、`SnapshotJSON`、`CreatedAt` | 写：创建画布命令；读：创建重放 | PK | 创建命令幂等记账 |
| `canvas_snapshots`（`model/models_canvas_history.go:7`） | `ID` PK、`CanvasID`、`UserID`、`Revision`、`Title`、`NodeCount`、`ConnectionCount`、`PayloadBytes`、`PayloadJSON`（整份兼容副本）、`BaselineJSON`（字段行基线投影）、`Reason`、`ContentUpdatedAt`、`CreatedAt` | 写：节流/强制历史捕获；读：历史列表与快照回放 | 唯一索引 `idx_canvas_snapshot_revision(CanvasID,Revision)`；`idx_canvas_snapshot_created` | 5 分钟节流、上限 20 条；`before_restore`/`before_resource_repair` 强制绕过（`snapshots/history.go:22,27,305`）；历史读 = 基线 + 锚点后事件回放（`canvas_history.go:123-156`） |
| `canvas_snapshot_resources`（`model/models_canvas_history.go:25`） | PK `SnapshotID+ResourceID`、`Resource` 外键 `RESTRICT` | 写：快照保护资源；读：历史资源校验 | `ResourceID` 索引 | 与快照同事务保护；RESTRICT 阻止被保护资源被清理 |
| `canvas_edit_leases`（`model/models_canvas_sync.go:12`） | PK `UserID+CanvasID+NodeID`、`SessionID`、`Token`、`ExpiresAt` | 写：租约 acquire/renew/release；读：sync-status、提交前校验 | `ExpiresAt` 索引 | 租约表一行一节点，持父画布行锁期间替换（`edit_leases.go:53-67`）；提交前 `CheckCanvasEditLeasesDocs`（`document_commit.go:308`） |
| `canvas_mutation_receipts`（`model/models_canvas_sync.go:25`） | `ID` PK、`UserID`、`CanvasID`、`MutationID`、`PayloadDigest`、`ResultJSON`、`Revision`、`CreatedAt` | 写：浏览器操作批次；读：重试幂等 | 唯一索引 `idx_canvas_mutation_receipt_identity(UserID,CanvasID,MutationID)` | 同 `MutationID` + 同摘要 → 原回执；同 ID 不同摘要 → `canvas_mutation_id_reused`（`operations_apply.go:138-152`） |
| `canvas_task_bindings`（`model/models_canvas_task_binding.go:7`） | PK `TaskID`、`OwnerID`、`CanvasID`、`Epoch`、`ActorID`、`ClientID`、`OperationID`、`TargetNodeID`、`Mode`、`ConsumerJSON`、`ResultContextJSON`、`OriginalContent`、`MediaVersionJSON`、`ResolutionVersion`、`CreatedAt` | 写：任务提交绑定；读：结果物化、回放、归属校验 | 六段复合唯一索引 `idx_canvas_task_operation` | 绑定把画布操作与任务/控制面关联；结果回写按 `ResolutionVersion` 围栏（`materializer/materializer.go:152-155`） |
| `canvas_materialization_jobs`（`model/models_canvas_task_binding.go:25`） | PK `TaskID`、`OwnerID`、`State`、`Outcome`、`Attempts`、`LastError`、`NextAttemptAt` | 写：物化作业；读：待处理队列、去重完成 | `OwnerID`、`State`、`NextAttemptAt` 索引 | 作业状态机 + 重试退避；崩溃后只重试命令，不重放 provider 请求（`materializer/materializer.go:30-34,66`） |
| `canvas_media_versions`（`model/models_canvas_media_version.go:7`） | `ID` PK、`OwnerID`、`CanvasID`、`Epoch`、`NodeID`、`Generation`、`Sequence`、`TaskID`、`SourceTaskID/SourceNodeID/SourceVersionID/ParentVersionID`、`Mode`、`Status`、`SelectionRevision`、`RequestJSON`、`MediaJSON`、`OutputsJSON`、`ResourceID`、`Adoption`、`Error`、`CreatedAt`、`UpdatedAt` | 写：媒体版本谱系；读：版本选择/回退/归属 | 六段复合唯一索引 `idx_canvas_media_sequence`；`TaskID` 唯一；`ResourceID` 索引 | 谱系不可变；改当前版本不 mutate 历史行（模型注释 `models_canvas_media_version.go:5`） |
| `canvas_task_outputs`（`model/models_canvas_task_binding.go:36`） | PK `TaskID+OutputIndex`、`OwnerID` 索引、`AssetID`、`ResourceID`、`Kind`、`PayloadJSON`、`CreatedAt` | 写：任务结果产出登记；读：物化输出装配 | `OwnerID` 索引 | 与绑定同事务落库；结果以任务产出登记而非节点字段行 |
| `canvas_task_resources`（`model/models_canvas_task_binding.go:48`） | PK `TaskID+ResourceID`、`OwnerID` 索引、`ResourceID` 索引 | 写：冻结输入资源围栏；读：源节点删除/重启后资源保护 | 复合主键 | 围栏资源不随源节点删除被清理 |
| `canvas_unit_links`（`model/models_project.go:282`） | `ID` PK、`ProjectID`、`CanvasID`、`UnitID`、`Role`、`CreatedAt` | 写：project/unit ↔ canvas 关联；读：跨域定位画布 | 三段复合唯一索引 `idx_canvas_unit_links_unique`；`project+unit` 索引 | 跨域关联表；新框架 R6 禁止跨域建外键/共享表，关联经 DTO 与事件收敛 |
| `canvas_extensions.go` 旧模型（`canvas_extensions.go:10,21,36,42,57,64`） | `Canvas`、`CanvasNode`、`CanvasPosition`、`CanvasSize`、`CanvasRelationship`、`Approval` | 未验证当前写入方；形态为早期节点/关系/审批表 | jsonb 元数据字段 | 属历史遗留形状；新框架不沿用 |

**命令日志与版本号机制汇总**

- 写入口的幂等键：浏览器批次用 `MutationID`（`operations.go:21`）；命令提交用 `OperationID`（`contracts.go:223`）；创建命令另存 `canvas_create_receipts`。
- 版本三层：画布 `Revision`（整行单调）、纪元 `Epoch`（换代围栏）+ `EventSeq`（纪元内事件序号）、实体 `Version/Generation`（节点化身）；媒体版本另有 `Sequence/Generation`。
- 摘要：`CanvasOperationsDigest` 对请求体做 SHA-256（`operations.go:46-55`），剔除编辑凭据与客户端能力后计算，保证重试同体。
- 快照机制：存在（见上表 `canvas_snapshots`）；整份文档副本 + 字段行基线双存，历史读基线加事件回放。

### 3.3 两条主链路

#### 3.3.1 一次写入：`PATCH /canvas-projects/:id/operations`

```text
HTTP  handler/user_data_canvas.go:111
  1. 取当前用户（identity 读取）；限流 canvas-write 配额；体上限 5MB；绑定 CanvasOperationsRequest（:112-126）
  2. 进 Service.ApplyUserCanvasOperations（operations_apply.go:72）：canvasID 长度校验、请求校验（MutationID 非空/≤160、操作 1..500、BaseRevision 域、凭据/能力清单）（:73-78, :46-67）
  3. 主机配额检查 CanvasQuotaCheck（:79）；计算请求摘要 digest（:83）
  4. 全局存储锁 host.WithStorageLock（:86）——事务边界外层锁
  5. commandService().CommitDocument(DocumentCommitRequest)（:88 → commands/document_commit.go:63）
     5a. Service 互斥锁；已在事务内则复用，否则开 CommandTransaction（document_commit.go:64-78）
     5b. 提交主体定 ownerID（document_commit.go:89-128）；挂编辑凭据（:93）
     5c. 行锁 tx.LockCanvasWrite(ownerID, canvasID)（document_commit.go:94）——写锁落点
     5d. BeforeMutate 钩子（operations_apply.go:134）：
         - tx.LockCanvasMutation(userID, canvasID)（:135）——变更行锁落点
         - TryCreateCanvasMutationReceipt（:138）：创建成功即幂等短路
         - 已存在则按 MutationID 取回回执；摘要不一致 → canvas_mutation_id_reused（:145-151）；一致 → 解码原 ResultJSON 并标记 handled（:152）
     5e. loadCommitTarget：读现有画布；ExpectedRevision CAS 基线校验（document_commit.go:100,137-164；CAS 判据 :166-177）
     5f. Mutate 回调（operations_apply.go:154）：
         - 准备文档载荷；既有文档做格式校验；应用 applyCanvasOperations（document_commit.go:213 → operations.go:448）
         - 操作类型：create_node / patch_node / remove_node / create_connection / update_connection / remove_connection / set_field（operations.go:453,467,517,539,557,581,596）
         - 字段门：未在 capability 声明为可写的路径拒绝（operations.go:273-285）；任务围栏内时间戳走单调 LWW 合并（operations.go:295-304,382-406）
         - 字段基线 CAS：Before 期望值逐路径比对；任务结果在围栏内可跳过基线；已相等幂等收敛（operations.go:481-503）
         - 引用归一：Reconcile 重算受控边、循环检测（document_commit.go:193-206 → references/reconcile.go:50,121）
         - 修复被清理媒体引用、校验媒体资产归属（operations_apply.go:238-249）
     5g. 配额字节差校验（document_commit.go:109,210-229）
     5h. 新建路径：CreateCanvasCommandRow + 持久化创建制品（epoch/实体版本/字段行/资源/事件）+ RecordCanvasChange（document_commit.go:231-282）
     5i. 更新路径：CheckCanvasEditLeasesDocs；持久化更新制品（epoch 旋转、实体/字段计划、媒体输出版权围栏、资源保护、事件）；SaveCanvasCommandRow 按 prior.Revision 写行 CAS（document_commit.go:285-340）
     5j. PreserveHistory 时 CaptureDocumentHistory 节流快照（document_commit.go:342-350 → snapshots/history.go:305）
     5k. AfterWrite：回填回执 ResultJSON、Revision，FinalizeCanvasMutationReceipt（operations_apply.go:177-188）
  6. 提交成功：occurredAt 取行 UpdatedAt；publicCanvasWriteReceipt 投影公共事件（operations_apply.go:91-97,38-44）
  7. 错误分类映射（operations_apply.go:99-112）：
     canvas_object_missing / canvas_field_conflict / canvas_concurrent_write（Retryable）/ canvas_edit_lease_conflict / canvas_mutation_id_reused
  8. 响应 {project, mutationId, receipt}（handler/user_data_canvas.go:132）
```

**事务/锁/CAS/幂等落点小结**

- 事务边界：`CommandTransaction` 包住读目标、校验、写行、事件、资源保护、快照（`document_commit.go:70`）；全局存储锁在事务外（`operations_apply.go:86`）。
- 锁：`LockCanvasWrite`（画布行写锁）、`LockCanvasMutation`（变更锁）、编辑租约表；Service 进程内互斥锁（`document_commit.go:64`）。
- CAS：`ExpectedRevision` 整行版本基线；字段 `Before` 期望值基线；任务结果围栏 + 时间戳 LWW；实体 `ExpectedVersions`。
- 幂等：`MutationID` 唯一索引 + 摘要比对；同体重放返回原回执；同体节点已存在则跳过（`operations.go:460-463`）；任务结果 `OperationID` 带 resolution 围栏（`materializer/materializer.go:152-155`）。

#### 3.3.2 一次读取：`GET /canvas-projects/:id`

```text
HTTP  handler/user_data_canvas.go:45
  1. currentUser 读取当前用户身份（:46；未绑定身份 → 401 由 identity 中间件承担）
  2. 元数据查询 UserCanvasProjectMetadata（:51 → canvas/user_data.go:237 → repository CanvasProjectForUser）：按 ownerID + canvasID 定位，归属不符即记录缺失
  3. 未找到 → 404（:53）；计算 ETag（revision/updatedAt 派生）、Cache-Control private/no-cache、Vary（:56-59）；If-None-Match 命中 → 304（:60-63）
  4. UserCanvasProject 取文档（:64 → user_data.go:241）：repo.CanvasProjectForUser 二次取行（user_data.go:242）
  5. repo.CanvasDocumentJSON 装配（user_data.go:246 → repository/canvas_field_source_reads.go:75）
  6. CanvasDocumentForProject 判表：epoch 表/实体表/字段表是否存在（canvas_field_source_reads.go:18-19）；有 epoch 则 CommandEpoch 取活跃世代（:21）
  7. 有 epoch 且字段非空：CanvasEntities 读实体行（:30）、ActiveCanvasFields 读活跃字段行（:34）、AssembleCanvasDocument 按实体/字段装配文档（:39）；无字段表则返回空文档 {nodes:[], connections:[]}（:43）
  8. AssembleCanvasDocumentWithRow 叠权威行元数据 id/title/projectId/revision/createdAt/updatedAt（canvas_field_source_reads.go:60-72），序列化为 JSON
  9. 未找到 → 404（:66）；okCanvasProject 返回整份文档 JSON（:69）
```

**对照事件读面**：`GET /events`（`canvas_events.go:17` → `commands/events_public.go:101`）步骤为：①参数校验（after/limit/epoch，`events_public.go:126-138`）；②`CommandTransaction` 开事务（:112）；③`authorize("canvas.read")` 授权 + 画布行锁（:113 → `service.go:42-48`）；④`CanvasEventsWatermark` 取权威水位（:142）；⑤纪元不符/缺行 → 组装权威 reset 参照（:158-181）；⑥`CommandEvents` 取事件页并投影白名单 DTO（:168,183-188）；⑦未达水位 → 十进制 seq 不透明游标（:189-193）。`Head` 只回水位；`Snapshot` 能力在 eventsync 适配层明确不暴露（`eventsync_adapter.go:241-242`）。

### 3.4 整份保存 / 文档 diff / planner / materializer / 字段并发 / 越权读

**整份文档保存：存在（服务层方法，非当前公开路由）**

- `UpsertUserCanvasProject`（`canvas/user_data.go:249`）：接收整份文档 payload，强制要求客户端带 `revision`（缺 → 428 PreconditionRequired，`:260-262`），校验版本域后整体 `CommitDocument`（`:286-334`）；`Mutate` 把整份 payload 拷入 nextDoc（`:303-307`）。
- 调用方：修复路径 `RepairUserCanvasProject`（`canvas/canvas_history.go:71`）→ `repair_resources.go:117`；其余命中均为测试文件。**未验证有公开 HTTP 路由直接调它**。
- 整份资产同步另有 `UpsertUserAsset`/`ReplaceUserAssets`（`canvas/user_data.go:92,170`）。

**文档 diff：存在**

- `DiffCanvasDocuments(before, after)`：整份文档 → 对象级操作集（建/补/删节点、连线、set_field），叶子路径补丁以便并发合并不相关字段（`canvas/operations.go:60-89`）。
- 提交内 `Diff(before, after)` 生成 ChangeSet 与 Inverse（`commands/document_commit.go:320-321`）；事件链记录 `Changes`。

**Planner：存在（两套）**

- `commands/planner.go:15` `Plan(doc, req, ctx)`：纯规划，无 I/O；校验主体/协议/标识/批次大小/文档体积，做字段基线检查，产出 `PlanResult{Document, Changes, ReadSet, WriteSet, Inverse, ResourceIDs, Summary}`（`contracts.go:270-281`）。
- `canvascommand/plan/plan.go`：CLI 命令编译出的 `Plan/Op/PlanState`，带恢复游标与逐 op 决策（`plan.go:14,45,63`）。

**Materializer：存在**

- `canvas/materializer/`：任务结果物化服务（`service.go:29`），`Materialize(taskID)` 加载作业/任务/绑定/消费者/输出，经 `ExecuteHostPolicy` 把结果以 `task-result:<taskID>[:resolution:<n>]` OperationID 回写（`materializer.go:35,150-157`）；媒体版本结算、previs 落地、不确定性确认；作业表去重重试（`materializer.go:66,71-91`）。

**字段级并发如何表达**

- 基线 CAS：`patch_node` 带 `Before` 字段基线，逐路径期望值比对（`operations.go:481-503`）；`remove_node`/连线更新/删除带 `Expected` 对象基线（`operations.go:521-530,565-579,585-594`）。
- 任务结果豁免：任务围栏（`taskId` 前后一致）内时间戳/结果可跳过字段基线，时间戳单调合并、不回退（`operations.go:334-367,382-406`）。
- 冲突失败语义：字段被改 → `canvas_field_conflict`；节点迟到更新 → `canvas_object_missing`；整行版本不匹配 → `canvas_concurrent_write`（可重试）；租约冲突 → `canvas_edit_lease_conflict`；同 ID 不同体 → `canvas_mutation_id_reused`。
- 未做 OT/CRDT、未做光标/presence 合并；presence 纯内存 + Redis 广播（`realtime.go:68,234`）。

**版本号怎么表达**

- `Revision` 整行 int64；`Epoch` 换代字符串 + `EventSeq` 纪元内序号；实体 `Version/Generation`；媒体版本 `Sequence/Generation`；回执水位四要素 `canvasId/documentEpoch/revision/eventSeq`（`commands/contracts.go:28-33`）。

**越权读返回什么**

- 权限不足：`permission_denied` → **403**（`commands/events_public.go:64-67`；`canvas/events.go:56-59` 映射为 `kernel.Forbidden`）。
- 不存在/已删：`entity_deleted` → **404**（`commands/events_public.go:67`；`canvas/events.go:66`）。
- 注意：老实现权限拒绝与不存在分用 403/404；gen2 裁决越权读统一 **404 + `reason=entity_deleted`**（避免存在性侧信道）。

## 4. 不变量与可测断言

| # | 不变量（必须成立） | 失败语义 / 机器可读 reason | 可测断言 |
| --- | --- | --- | --- |
| I-1 | 画布持久化只指向同用户已上传的 Resource；Asset/Resource 配对完整，不留 ghost 容量 | `canvas_media_assets_pending` / 媒体引用校验错误（`canvas_asset_guard.go:26-47`） | 写入携带未归属资产 → 拒绝；同用户资产引用放行 |
| I-2 | 操作 ID 幂等：同 `MutationID` 同体 → 原回执；同体节点已存在 → 不覆盖；同 ID 不同体 → 拒绝 | `canvas_mutation_id_reused`（`operations_apply.go:149-151`） | 重放同请求回执/Revision 不变；换体被拒 |
| I-3 | 字段写入必须在 capability 声明的可写面内；未声明路径不裁剪、不忽略 | `canvas_field_conflict`（`operations.go:281-283`） | 写未声明字段 → 拒绝 |
| I-4 | 跨纪元续传必须确认纪元；纪元不一致不续传，给权威 reset | `epochMismatch` / `canvas_events_epoch_required`（`events_public.go:158,133-136`） | after>0 缺 epoch → 拒绝；epoch 不符 → 不回半页 |
| I-5 | 零事件 ≠ 追平：必须核对权威水位；缺行/超窗只给 reset，不给半页投影 | `missingOrStale`（`events_public.go:172-181`） | 水位已越过游标但无行 → reset 信号 |
| I-6 | 历史快照保护的资源被 RESTRICT 引用；历史前像不阻断当前写 | 资源缺失错误（`snapshots/history.go:166-187`；`canvas_history.go:63-67`） | 受保护资源不能被清理；旧引用资源缺失不阻断新写 |
| I-7 | 分享投影剥离密钥/任务/内部引用字段；令牌过期/失效不可读 | 分享链接无效或已失效 → 404（`canvas_share.go:60-64,198-200`） | 公开投影不含 apiKey/storageKey/taskId/references |
| I-8 | 编辑租约一行一节点，持画布行锁替换；提交前校验租约文档 | `canvas_edit_lease_conflict`（`edit_leases.go:70`；`document_commit.go:308`） | 无租约/租约过期的节点写入被拒 |
| I-9 | 任务结果回写按 resolution 围栏；更新的attempt 不复用旧回执 | 作业去重/围栏（`materializer/materializer.go:152-155,63-66`） | 重复投递不产生空 Revision；旧结果不覆盖新结果 |
| I-10 | 主体身份只能由 authz 铸造或任务租约派生；消费端不得从请求体/metadata/cookie/记录反推 owner | 缺失权威 fail-closed（`operations_apply.go:118-121` 注释自标 ID-08 债务；`agentadapter/ports.go:12`） | 直调点内联 Principal 属待解除债务；无权威主体 → 拒绝 |

## 5. 与 canvas2 / 新框架的对应关系

新框架落点依据 `modules/canvas` 现状（`02-new-repo-current-state.md` §2）：`api/`（合同/端口/DTO/错误）、`node/`、`write/`、`read/`、`view/`；`store/`、`surface/http/`、`surface/agent/`、`slot/`、`refs/`、`edge/`、`submission/` 未落地。能力包端口：`Store`、`Authorizer`、`ChangeSink`；外部能力归 `authz`/`billing`/`assets`/`storage`/`task`/`generation`/`eventbus`/`logicalmodel`/`provider`/`policysettings`/`skills`/`tools`。

| 老能力 / 老结构 | 新落点 | 理由 | 越界或冲突 |
| --- | --- | --- | --- |
| `Service` 胖门面（读写/租约/分享/实时/资产校验一结构） | 拆入 `read/`、`view/`、`write/`、`submission/`、`store/`、`surface/http/` | 一条能力轴一个子包；门面只做窄导出 | 胖 Service 不允许；门面内分支/业务规则不允许 |
| `application/` 任务提交与分镜编排 | 域内编排子包（顺序与补偿）；外部能力经 `api/deps.go` 端口注入 | 编排是本分；计价/配额/渠道/账本是越界 | 渠道模型读取、价格签名、账单订单、配额校验必须移出域内；`application/` 目录名禁止 |
| `commands/` 命令服务与写核规则 | `write/`（声明校验、幂等、LWW、冲突分类）+ `read/`+`view/` | 字段是真源、节点是装配视图；写核规则按不变量收敛 | `commands/` 包名与整份 Plan/读写集形态不保留 |
| `commands/planner.go` 的 Plan/ReadSet/WriteSet/Inverse | 不保留等价规划层；写入以 `Command`=一个 op=一次 `Write.Apply` 表达 | gen2：无 Document 对象、无快照差分、无 planner | 整份文档规划、读写集记账、Inverse 账本禁止重建 |
| `operations.go` 整份文档 diff `DiffCanvasDocuments` | 不保留；字段动作只有 `set`/`unset` | 画布存意图，两层分离；diff 整份文档是旧形态 | 文档级差分禁止 |
| `operations.go` 连线操作（create/update/remove_connection）与文档内 `connections` 载荷 | `refs/` 归一 + `edge/` 投影；连线不落库 | 连线只是投影，写入时物化成槽位，`refs` 不读 `edge` | 连线持久化进文档禁止；写面不接受 edges |
| `references/` 输入绑定/受控边/循环检测 | `refs/`：槽位 / `@` / 资产绑定 → `ref1..N`；槽位四字段 | 引用归一只有一个模块 | 槽位级覆盖、`inputBindings`/`referenceBindings` 双位置不保留 |
| `canvascommand/` CLI 计划/审批/执行/恢复游标 | Agent SDK 2.0 工具注册；canvas 只经 `surface/agent/` 暴露窄合同 | 业务侧只注册工具与上下文提供器，Agent 内核/Worker 不改 | CLI 命令面、逐 op 审批状态机、PlanState 落盘不进 canvas 域 |
| `materializer/` 结果物化服务 | 不保留；结果落节点 `outputs[]` + `currentOutputId` 字段 CAS；资产注册归 `assets`；任务状态机归 `task` | gen2 裁决 materializer 不保留 | 物化作业表、媒体版本结算、不确定性确认流程禁止重建 |
| `mediaversions/` 版本谱系表与服务 | 不保留；退化为节点 outputs 数组 + 当前版本指针 + 一条 CAS 规则 | gen2 裁决 mediaversions 不保留 | 独立版本谱系表/ lineage 状态禁止 |
| `snapshots/` 整份文档快照副本 + 字段行基线 + 事件回放 | `Read.History` + 命令事件链；基线投影若需要归 `store`/`view` | 历史/回退经读门面与事件链 | 整份文档快照副本禁止；双份真源禁止 |
| `canvas_snapshots` / `canvas_snapshot_resources` 表 | 新表由 `store/` 按字段行与事件链设计；资源保护归 `assets` | schema 归所有权域，跨域不建外键 | 老表结构不迁移；RESTRICT 跨域外键不保留 |
| `canvas_edit_leases` 节点编辑租约 | 不保留等价租约表；并发按 LWW + 冲突分类表达 | gen2：同 `(nodeId,path)` 到达顺序 LWW，不拒绝不合并 | 节点级编辑租约/租约令牌机制禁止重建 |

| `canvas_mutation_receipts` 浏览器批次回执 | 命令幂等账本归 `task`/写核；按 `OpID` 幂等 | 幂等键是能力包不变量，域内不自造 | 域内第二份幂等记账禁止 |
| `canvas_task_bindings` / `canvas_materialization_jobs` | 绑定/状态机归 `task` 能力包；canvas 侧只认 `foundation/submission.Submission` | task 泛化合同不认识 node/slot/edge/坐标/revision | 画布语义不出域；任务绑定表结构不迁移 |
| `canvas_unit_links` project/unit ↔ canvas 跨域关联表 | 跨域引用经归一模块收敛成标准 ID/DTO；不建共享表与外键 | R6：schema 归所有权域，跨域不建外键 | 跨域关联表不迁移；老的 `ProjectID/UnitID/CanvasID` 直连不沿用 |
| `previs/`、`storyboard/`、行表/分镜行节点、`timeline/`、`native_drawing/` 规则 | 不做；首批节点仅 text/draw/image/video/audio/convert/frame/submap | gen2 已裁决排除 previs/director 系与行表节点 | 禁止按老目录复刻 |
| `connection/`、`relation/`、`contract/`、`document/`、`layout/`、`fieldsource/`、`submapworkflow/`、`submappreset/` | 纯规则/协议转换归 `lib` 与节点声明；排布算法可入 `lib`；模板制品入声明目录 | 无业务语义的纯函数放通用层 | 规则副本需与前端/声明单一真源对齐 |
| 分享面（`canvas_share.go` + public 路由 + 资源下发） | 不做；gen2 裁决不保留分享与协同编辑 | 范围外 | 分享令牌/公开投影/分享资源 URL 签发整套禁止重建 |
| `realtime.go` 自研房间 + Redis pub/sub presence 广播 | 订阅归 `eventbus` 能力包；画布只经 `Subscribe.Changes` 出变更 | 帧/游标/发布订阅归能力包 | 手搓 SSE/帧、自维护 presence 状态、第二套总线禁止 |
| `eventsync_adapter.go` 事件链只读适配 | `ChangeSink`/事件链适配；canvas 事件经 `eventbus` 合同 | 事件门面统一 | 适配器两套读面（HTTP events + eventsync）不保留 |
| 内联构造 `identity.Principal`（`operations_apply.go:122`、`user_data.go:291`） | `Authorizer` 单一授权轴 `Authorize(action,target)`，主体由 authz 铸造 | 身份铸造归 authz 能力包 | 域内反推/内联 Principal 禁止；ID-08 债务必须解除 |
| 分享资源 URL 域内拼接（`canvas_share.go:367-369`） | 资源 URL 签发归 `assets` 能力包 | 资源 URL 是 assets 不变量 | 域内自拼 URL 禁止 |
| `canvas_extensions.go` 旧 Canvas/CanvasNode/Relationship/Approval 模型 | 不沿用 | 历史遗留形状 | 禁止作为新表设计参照 |

## 6. 反推待办（按正确形态写，不写"迁移"）

1. **写面合同落地**：`Write.Apply(Command)` 一条命令一个 op；字段动作 `set`/`unset`；`OpID` 幂等（同体原回执、异体 `operation_id_reused`）；`Surface` user/program/agent 同级，写核无 `if surface` 分支。
2. **读面与视图装配**：`Read.Canvas` 由字段行装配节点视图；`Read.History` 经事件链取历史；回执 `changes[]` 仅 ACK/水位，订阅事件是变更权威。
3. **声明单一真源**：节点/字段表、可写面、槽位声明集中在 `node` 子包；前端枚举、工具 schema、校验规则从声明派生，不写第二份镜像。
4. **引用归一**：槽位/`@`/资产绑定统一 `ref1..N`；槽位只含 Kind/Label/Role/Source；连线退化为投影，不落库、不进命令合同。
5. **提交路径分层**：画布不进提交写路径；`task` 只认 `foundation/submission.Submission`；画布回写状态走 `Write.Apply(Surface=program)`。
6. **持久适配**：`Store` 端口实现字段行/事件链/历史；模型表按字段与事件设计，不沿用老快照/租约/版本谱系/物化作业表。
7. **授权与外部能力端口**：`Authorizer` 单轴鉴权；assets URL 签发、task 账本、配额/策略、渠道模型目录分别由对应能力包经 `api/deps.go` 注入。
8. **订阅接入**：`Subscribe.Changes` 经 `eventbus` 能力包出帧；游标不透明；零事件核对权威 head；缺失/超窗 reset。
9. **节点类型批次**：按 gen2 首批清单逐个补字段声明；frame/submap 互斥不嵌套；previs、director、行表、分镜行、时间线、旧绘图形态不进入施工范围。
10. **资产归属校验**：写入校验引用资源归属同用户；校验规则与资源注册表一致，不留 ghost 容量。

## 7. 老实现反模式台账

| ID | 反模式 | 证据 file:line | 会出什么事 | 正确形态 |
| --- | --- | --- | --- | --- |
| AP-01 | 胖门面多能力轴混用 | `canvas/host.go:55-66`；根包 50 个非测试文件直挂 Service | 读写/租约/分享/实时/资产规则互相拉动，拆分与测试都困难 | 按不变量子包切分；门面只别名/常量/单行转发 |
| AP-02 | 域内直读渠道/模型/账单/配额并做选择校验 | `canvas/application/task_submission.go:151,167,185-197,202-218,225` | 第二份渠道清单与计价口径；域随能力包规则膨胀 | 渠道/模型目录归 logicalmodel/generation；计价归 billing；配额归 policysettings；经端口注入 |
| AP-03 | 域内自造 Principal | `canvas/operations_apply.go:118-122`；`canvas/user_data.go:287-291` | 归属可从请求体重构，授权口径漂移；注释自标 ID-08 债务 | 主体只由 authz 铸造或任务租约派生；缺权威 fail-closed |
| AP-04 | 整份文档保存入口残留 | `canvas/user_data.go:249-351`；修复路径 `canvas/canvas_history.go:71`、`repair_resources.go:117` | 客户端可整份覆盖草稿，字段级并发/回退语义被绕过 | 无整份保存；只收字段级命令；草稿本地投影不入库 |
| AP-05 | 连线持久化进文档并参与循环检测/回写 | `canvas/operations.go:531-538,631-632`；`references/reconcile.go:128-163` | 投影与真源双写；连线变更拉动画布 revision；旧边清理规则分散 | 连线只是前端投影；写入物化槽位；`refs` 不读 `edge` |
| AP-06 | 双份历史制品（整份副本 + 字段行基线 + 事件回放） | `model/models_canvas_history.go:16-17`；`snapshots/history.go:276-291`；`canvas_history.go:123-156` | 第二份真源风险；副本体积随历史膨胀；降级路径复杂 | 历史经事件链与字段基线；不保留整份文档快照副本 |
| AP-07 | 物化层捆资产注册/版本结算/结果回写/作业状态机 | `canvas/materializer/service.go:29-34`；`materializer/materializer.go:35-67` | 账本与归属规则在域内自管；崩溃重试语义复杂 | 资产归 assets、任务归 task；节点只存 outputs 与当前版本指针 CAS |
| AP-08 | 媒体版本谱系自成一套表/状态/服务 | `canvas/mediaversions/service.go:6`；`model/models_canvas_media_version.go:7-32` | 版本选择/回退/归属规则与节点字段脱节 | 版本退化为 outputs 数组 + 指针 + CAS 规则 |
| AP-09 | 节点编辑租约表 + 令牌 + 提交前校验 | `model/models_canvas_sync.go:12-19`；`edit_leases.go:43-80`；`document_commit.go:308` | 并发模型是锁/租约而非 LWW；令牌生命周期成为新故障面 | LWW 到达顺序；冲突只报 superseded 与结构冲突 |
| AP-10 | 自研实时房间与 Redis 广播 presence | `canvas/realtime.go:69-94,234-248` | 第二套总线/帧协议；presence 状态需在多实例间同步 | 订阅归 eventbus 能力包；画布只出变更事件 |
| AP-11 | Agent 适配器目录混装工具契约/shell/读写分发/审批/previs/故事板/视觉账本 | `canvas/agentadapter/` 六子目录 + 根文件清单（§3.1） | 能力轴耦合，Agent 内核与画布域双向依赖 | Agent 运行态归 agent 域；canvas 经 surface/agent 出窄工具合同 |
| AP-12 | CLI 命令计划/审批/执行状态机落盘在画布域内 | `canvascommand/plan/plan.go:63-69`；`canvascommand/facade/facade.go:21-29` | 命令面与画布命令合同并行；恢复游标侵入领域层 | 工具注册走 Agent SDK 2.0；画布不持有 CLI 词法/命令表/审批机 |
| AP-13 | 分享整套面在画布域内（令牌/脱敏/资源 URL 签发） | `canvas/canvas_share.go:66-164,367-369` | 资源 URL 与脱敏规则归属越界；公开面成为持久化承诺 | gen2 不做分享；资源交付归 assets；公开面不在范围 |
| AP-14 | 旧遗留模型残留 | `canvas_extensions.go:10-74` | 早期节点/关系/审批形状被误当现状参照 | 不沿用；新表只按 gen2 合同设计 |
| AP-15 | 权限拒绝 403 与不存在 404 分开返回 | `commands/events_public.go:64-67`；`canvas/events.go:56-59` | 存在性侧信道 | 越权读统一 404 + `reason=entity_deleted` |

## 8. 证据索引

**入口与注册**

1. `handler/api.go:12` — `RegisterCanvasAPI` 路由总装。
2. `handler/api.go:69,70,71,72,73,92` — UserData/realtime/history/events/submap preset/share 注册落点。
3. `handler/user_data_canvas.go:18,45,71,88,111,134` — 画布列表/文档/同步状态/租约/操作/删除路由。
4. `handler/canvas_events.go:17,32` — 事件分页路由与 `CanvasEventPage` 调用。
5. `handler/canvas_history.go:13,28,50` — 历史列表/快照/恢复路由。
6. `handler/canvas_realtime.go:14,22,45,78` — WS 打开、会话、welcome、事件循环。
7. `handler/canvas_share.go:14,28,48,61,76` — 分享状态/创建/关闭/公开/资源文件路由。
8. `handler/canvas_storyboard.go:14` — 分镜拆镜路由。
9. `handler/agent_cli.go:19` — Agent CLI 执行路由。
10. `handler/user_submap_preset.go:20,34,54,74` — 子图预制 CRUD 路由。

**写核与提交链路**

11. `canvas/operations.go:20-44` — `CanvasOperationsRequest`/`CanvasOperation` 形状。
12. `canvas/operations.go:46-55` — 请求摘要 SHA-256 计算口径。
13. `canvas/operations.go:60-89` — 整份文档 diff 为对象操作集。
14. `canvas/operations.go:273-304` — 字段门与任务时间戳合并落点。
15. `canvas/operations.go:448-633` — 七类操作在文档载荷上的应用。
16. `canvas/operations_apply.go:72-113` — 写入服务入口、配额、锁、错误分类。
17. `canvas/operations_apply.go:115-153` — 提交请求、内联 Principal、幂等回执钩子。
18. `canvas/operations_apply.go:154-191` — Mutate/AfterWrite 与回执回填。
19. `commands/document_commit.go:63-117` — 事务、行锁、钩子、目标加载、提交路径分流。
20. `commands/document_commit.go:166-177` — ExpectedRevision CAS 基线校验。
21. `commands/document_commit.go:231-282` — 新建画布落库与变更记录。
22. `commands/document_commit.go:285-350` — 更新画布、租约校验、制品持久化、快照捕获。
23. `commands/document_commit.go:423-498` — 更新制品：epoch 旋转、字段计划、媒体围栏、资源保护、事件。

**读面、历史与实时**

24. `commands/events_public.go:65-96` — 公共事件 DTO 与水位四要素。
25. `commands/events_public.go:101-124` — 事件分页事务内授权与读取。
26. `commands/events_public.go:158-181` — 纪元不符/缺行 reset 语义。
27. `canvas/canvas_history.go:95-118` — 历史列表与快照读取。
28. `canvas/canvas_history.go:123-156` — 基线投影 + 锚点后事件回放。
29. `canvas/canvas_history.go:158-195` — 历史恢复流程与整份回填。
30. `canvas/realtime.go:69-94` — 实时房间与 Redis 订阅键。
31. `canvas/realtime.go:161-194` — 变更广播事件字段（revision/surface/seq/changes）。
32. `canvas/events.go:35-51` — 事件读面主体铸造与授权。
33. `repository/canvas_field_source_reads.go:13-44,60-81` — 字段行装配文档与行元数据叠合。

**数据模型与外部合同**

34. `model/models_project.go:411-431` — `CanvasProject`、`CanvasShare` 表结构与索引。
35. `model/models_canvas_commands.go:5-100` — epoch/实体/字段/回执/事件/演员历史/资源/创建回执结构。
36. `model/models_canvas_history.go:7-29` — 快照与快照资源结构、唯一索引。
37. `model/models_canvas_sync.go:5-34` — 编辑凭据、编辑租约、变更回执结构。
38. `model/models_canvas_task_binding.go:7-52` — 任务绑定、物化作业、任务产出与输入资源围栏结构。
39. `model/models_canvas_media_version.go:7-32` — 媒体版本谱系结构。
40. `canvas/application/task_submission.go:22-84` — 任务提交窄端口集合（准备/主体/密钥/渠道/策略/绑定/账本/事务）。
41. `canvas/platform_submission.go:15-28` — 平台任务登记：幂等键 `canvas-task:<taskID>`、指纹、业务引用。
42. `canvas/canvas_asset_guard.go:26-47` — 资产引用归属校验不变量。
43. `canvas/snapshots/history.go:22,242,305` — 快照节流上限、构建与捕获入口。
44. `canvas/materializer/materializer.go:35,150-175` — 结果物化入口、围栏 OperationID、结算事务。
45. `canvascommand/ports.go:113-191` — CLI 编译/目录/新鲜度/校验/读写/预览/生成/引用/过滤/足迹/账本端口。
46. `canvas/agentadapter/ports.go:16-50` — Agent 适配器窄 DTO 与主体约束。
