# PR3 资源基础能力候选报告

> **现状校正（2026-12-11）**：本文是 2026-12-06 的只读侦察快照。资源生命周期现落在 `backend/internal/assets/**`（含 `adminstorage`、`eagle`、`library`、`resource`）与 `backend/internal/storage/**`；文中 `app/*.go` 证据路径已随 `internal/app` 删除（step 18，`9aada8da2`）。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

- 日期：2026-12-06
- 工作树：`F:\Trae projects\open-ai-canvas-pr3`
- 分支：`codex/pr3-takeover`
- 侦察基线：`827416222`
- 范围：资源引用、资源删除、媒体 representation、角色素材选择、分片上传等基础能力；只读侦察，不修改生产代码。

## 方法与证据边界

本报告采用只读源码侦察：先用 `rg` 查找资源、任务、画布、短剧、电商、媒体变体和删除 worker 的调用点，再读取相邻实现、模型、迁移、测试与设计文档核对语义。候选按“基础能力缺口的影响面、误删/数据完整性风险、跨消费者复用程度”排序，不把单个页面的样式问题或纯历史兼容代码当作候选。

证据边界如下：

- 文件路径相对工作树根目录，行号对应侦察基线 `827416222`；代码变动后行号可能漂移，落地前需重新核对。
- 只做了静态源码和文档核对，没有连接真实数据库、对象存储或运行浏览器；候选的“已发生数据风险”仍需按真实数据验证。
- 没有运行全量或专项测试、构建、类型检查、格式化或浏览器验收，因此本报告不宣称任何检查通过。
- 工作树已有他人未提交修改（`AGENTS.md`、`docs/design/pr189-d2-independent-review.md`、`docs/index.md` 及若干 `web/src`/测试文件，另有 untracked `.codegraph/` 和设计文档）；本报告没有修改、格式化、删除或提交这些内容。
- 文档只读相关章节，用于排除已有计划和避免重复主题；不把历史设计中的目标状态当作当前实现。
- 行号引用只指向单个位置，不把区间或推测当作证据；缺失类结论由“模型/写入点存在”与“引用扫描/清理列表缺失”两侧共同支撑。

## 候选表

| # | 缺口/现象 | 源码证据 | 受影响消费者 | 为什么是基础能力 | 风险 | 置信度 | 与现有计划关系 |
|---|---|---|---|---|---|---|---|
| 1 | 资源引用登记不完整：shortplay 图片/音频表直接持有 `ResourceID`；电商归档轮次只在 `EcommerceRound.PlanJSON` 中保存引用。孤儿清理和素材彻底删除的固定表列表止于 drama，没有覆盖这两类。 | `backend/internal/model/models_shortplay.go:108`；`backend/internal/repository/repository_shortplay_media.go:92`；`backend/internal/model/models_ecommerce.go:39`；`backend/internal/repository/resource_reference.go:327` | 短剧参考图/音色、电商历史轮次、24 小时孤儿清理、素材彻底删除、存储配额 | 资源引用生命周期和删除仲裁必须是单一真相，不能靠每个业务域手工补表 | 高：可能删除仍被业务表或归档 JSON 引用的媒体 | 高：shortplay 已确认；中高：ecommerce round | 扩展 `docs/content/docs/backend/backend-database.mdx` 已有的 drama 直接表引用规则；现有 task/identity 计划未覆盖此资源登记 |
| 2 | 播放副本脱离资源删除和配额：转码副本写入独立 `playback/` 目录，但删除 job 只冻结原始 `ObjectKey`，容量也只按 `resources.size` 统计原始对象。 | `backend/internal/model/models_project.go:52`；`backend/internal/app/resource_delete.go:308`；`backend/internal/app/video_transcode.go:311`；`backend/internal/repository/repository_storage_resources.go:133` | 本地视频播放、删除 worker、账号存储用量、配额判断 | 资源物理对象生命周期和容量计量应覆盖原件及其派生对象 | 高：本地转码副本可能永久孤儿化，容量少计 | 高 | 扩展 `docs/design/browser-first-media-delivery-design.md` 的 `stored_bytes`/删除 job 设计；不是新一轮本地优先媒体方案 |
| 3 | `thumbnail` 变体是未落地的合同：访问层暴露 `thumbnail`，但 `ResolveAccess` 无条件回落原件；全仓只有更新函数，没有生产端或调用者；画布和素材卡却在请求该变体。 | `backend/internal/assets/access.go:139`；`backend/internal/repository/repository_storage_resources.go:158`；`backend/internal/database/migrations.go:144`；`web/src/components/canvas/canvas-node-media-content.tsx:521` | 画布图片节点、素材库封面、电商/工作台预览、资源缓存 | 资源 representation/变体需要生产者、状态和回退合同，不只是字段 | 高：缩略图请求实际拉原件，带宽和缓存语义失真，字段会变成死状态 | 高 | `docs/content/docs/progress/pending-test.mdx` 已记录“后端未生成、回退原图”的症状；本条补的是生产/生命周期合同，不是重复投递策略 |
| 4 | 引用角色词表分叉：画布合同使用 `first-frame`/`last-frame`，workbench 和 protocol 使用 `first_frame`/`last_frame`；归一化只存在于 app 的一个局部 helper。 | `backend/internal/canvas/contract/generation.go:162`；`backend/internal/workbench/tasks.go:314`；`backend/internal/protocol/request_values.go:151`；`backend/internal/app/creation_platform_references.go:137` | 画布生成、workbench、creation platform、视频协议适配、分享、Agent | 参考角色是跨域的任务输入类型，应该有统一词表和边界归一化 | 中高：角色漏识别会让首尾帧/遮罩语义丢失，或同一资源在不同入口表现不同 | 高：词表分叉明确；运行时影响面待收敛 | 扩展 `docs/design/partial-consolidation-bypass-audit.md` A6；A6 只覆盖 app/protocol 的同规则副本，本条覆盖跨域词表 |
| 5 | 角色 representation 的选择顺序和可用性判定多份实现：素材库、Cloud Agent、前端弹窗各自重复 `turnaround_sheet → primary → front`，而 `AssetRepresentation` 没有统一 readiness 状态；Cloud Agent 另外检查资源 ready/MIME，其他读面没有同一保证。 | `backend/internal/model/models_project.go:179`；`backend/internal/app/asset_library.go:117`；`backend/internal/app/cloud_agent_character.go:150`；`web/src/components/canvas/canvas-character-reference-modal.tsx:36` | 角色卡、项目素材库、画布角色引用弹窗、Agent 剧本/角色参考、项目页 | representation 的身份、选择优先级和可用性属于资源域合同，不是页面展示规则 | 中高：不同入口可能选到不同版本，UI 显示可用而 Agent 拒绝，或显示失效资源 | 高 | 新发现；邻接 A4/A6，但不属于画布素材角色或视频首尾帧重复 |
| 6 | 引用 JSON 提取有两个薄弱点：解析失败时 `DocumentReferencedIDs` 返回空集合而不报错；字段识别依赖硬编码白名单，新增 locator 字段或仅在 `resourceId` 中出现的损坏文档可能漏计。删除事务的第二道检查只匹配 `resource:<id>"` 和 `/api/resources/<id>/`。 | `backend/internal/assets/references.go:30`；`backend/internal/assets/references.go:175`；`backend/internal/assets/references.go:184`；`backend/internal/repository/resource_cleanup.go:82` | 孤儿清理、资源彻底删除、画布历史恢复、素材删除 | 引用提取/清理是数据完整性边界，必须 fail closed 或至少显式报错 | 中高：损坏文档或未来新增字段可能绕过保护，导致误删 | 高：静态路径明确；中：实际损坏数据概率需验证 | 扩展 `docs/design/browser-first-media-delivery-design.md` 的媒体字段盘点；不是 assets access/delivery 拆分 |
| 7 | `CanvasMediaVersion` 旧表仍是第二数据源：迁移只把 `ready` 行搬进节点 `metadata.mediaVersions`，旧表保留为只读，但运行时引用扫描只读节点 metadata；迁移后仍可能残留带 `ResourceID` 的行。 | `backend/internal/database/migrations_media_versions.go:20`；`backend/internal/database/migrations_media_versions.go:61`；`backend/internal/repository/canvas_media_versions.go:34`；`backend/internal/database/migrations_agent.go:39` | 旧画布媒体历史、资源删除/GC、SQLite→PostgreSQL 搬迁 | 媒体版本 lineage 和资源引用生命周期需要单一来源，避免迁移后双真相 | 中：取决于旧表是否仍有残留；最坏是删除仍被旧版本行引用的资源 | 中：迁移后有残留的结论需按实际库确认 | 与 task-module/media version 迁移相邻；建议清理或登记旧行，不建议恢复旧表为运行时真相 |

## 反例

- `backend/internal/handler/resource_upload_session.go:50` 的分片会话确实在进程内 map，但 `docs/content/docs/backend/backend-database.mdx:365` 已明确要求粘性路由、90 分钟 TTL 和残片部署清理；这是已登记约束，不作为新候选。
- shortplay 的 `current_image_id`/`current_audio_id` 指针、媒体行和 CAS（`backend/internal/repository/repository_shortplay_media.go:103`）是域内合理状态机；只需补资源引用登记，不应抽成通用资产版本模型。
- `backend/internal/assets/access.go:109` 的 `ResolveAccess` 投递策略已有 `docs/design/resource-delivery-architecture.md` 和浏览器优先媒体计划覆盖；不重复提出“统一投递门面”。

## 已读文档

- 计划/边界：`docs/design/task-control-plane-construction.md`、`docs/design/task-module-independence-assessment.md`、`docs/design/partial-consolidation-bypass-audit.md`
- 媒体/投递：`docs/design/browser-first-media-delivery-design.md`、`docs/design/resource-delivery-architecture.md`、`docs/design/universal-event-bus-module-proposal.md`
- 数据/回归：`docs/content/docs/backend/backend-database.mdx`、`docs/content/docs/backend/http-api.mdx`、`docs/content/docs/progress/pending-test.mdx`、`docs/design/pr189-d2-independent-review.md`

## 待确认

- 第 1 条需要按真实数据库确认 `EcommerceRound` 是否仍有资源引用、shortplay 直接媒体行是否处于 24 小时孤儿清理候选范围；当前只确认代码路径。
- 第 3 条需要确认是否已有外部缩略图生产服务或离线任务未在本仓库注册；当前 `rg` 只找到模型字段、更新函数和访问回退，没有生产调用点。
- 第 7 条需要检查真实数据库的 `canvas_media_versions` 行数和迁移状态；如果旧表已为空，应降级为 schema/迁移清理项，而不是数据安全缺口。

