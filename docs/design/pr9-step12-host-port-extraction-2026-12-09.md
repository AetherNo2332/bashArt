# PR #9 Step 12：宿主依赖模块抽取记录

> **现状校正（2026-12-11）**：本文是 Step 12 的施工记录，正文中的 `backend/internal/app/*` 坐标属于搬迁前状态。
> `internal/app` 已于 step 18（`9aada8da2`）删除；该批搬出的宿主/仓储适配现留在 `cmd/server/bootstrap/`（受 G5–G8 棘轮：文件清单与总行数只减不增，终态 20 文件 / 2,500 行）。
> 「宿主依赖归 app」的叙述已失效：唯一组合根是 `backend/cmd/server`，`internal/service` 直接别名到域包与能力包门面（16 个 `aliases_*.go`）。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> **口径更新（2026-12-11）**：本文是已完成批次的施工记录；其中“业务测试延后/统一验收”属当时的用户要求，不再作为现行口径。现行规则见 `AGENTS.md` §10.11：重构必须同批迁移或改写搬迁、改契约触及的测试，可以另派测试子 agent。

基点：`d3abd56a080cc9638aeaaea64ce1e623041d6483`，工作树 `codex/composition-guard-wiring`。施工参考为 `.local/ref-docs/service-extraction-host-port-playbook-2026-12-09.md`；参考材料的旧快照行号不作为当前代码证据。

## 职责与接线

| 消费面 | 规则与状态归属 | 窄端口及组合根 |
| --- | --- | --- |
| Ark 素材、认证、维护与路由 | `internal/ark` | `ark.Store`、资源/策略/审计接口；`cmd/server/ark_store.go`、`ark_runtime.go` |
| 财务、积分、退款与消费报告 | `internal/billing` | 账本原子操作、退款、消费查询与邮件端口；`cmd/server/finance_runtime.go`、`finance_http.go` |
| 支付订单、插件与回调 | `internal/payment` | `StoreTxPort`、原子入账与提交后回调；`cmd/server/payment_runtime.go` |
| 公告、反馈与推荐 | `internal/announcement`、`feedback`、`referral` | 各域 Store、上传与审计端口；`cmd/server/product_support_runtime.go` |
| 短剧、诊断、响应拦截 | `internal/shortplay`、`observability`、`policysettings/responseinterception` | 语义化任务事务 effect、作用域 Store/Canvas、诊断查询与配置端口；`cmd/server/support_runtime.go`、`response_runtime.go` |
| Agent admission 重放 | `internal/agent/queue` | `TaskLookupPort`，校验账号、任务与 run 身份 |

域包不接收 Service、repository、GORM 或 Redis 句柄。组合根一次构造域实例并注入现存消费者；`internal/service` 类型/函数别名同步翻指所属包。app 保留任务授权、存储锁、任务创建事务和共享 Worker 生命周期；删去 Ark、支付、退款等旧初始化与直接 worker 启动。域 worker 在同一生命周期启动后注册，跟随同一 drain。

短剧绑定 effect 在任务创建事务中写入 control binding、job CAS 与媒体状态。Agent 写路径同时重绑 checkpoint Store 与 Canvas，失败沿现有事务回滚。原始 JSON 跨边界恢复本域整数，任务 NormalizeInput 保留不能精确表示的整数，避免资源大小舍入。域错误映射保留原错误文本、哨兵匹配和 unwrap 链。缺依赖和 typed nil 返回配置错误。

## 收紧结果

- app 生产文件：320 → 293，迁出 27；没有新增 app 生产文件。
- handler 具体 Service 参数：82 → 53，移除 29。
- app 桥接：保持 0；不新增协议 map 或 O3 豁免，不弱化守卫。
- 架构 baseline 仅移除已消解条目或按实际值下调；本批不登记新增额度。
- `app/service.go` 同步移除域私有字段及初始化；任务查询/取消等宿主方法归入既有 task_lifecycle.go。

迁出原文件：

- `internal/app/agent_task_admission.go`
- `internal/app/announcement.go`
- `internal/app/ark_portrait_admin.go`
- `internal/app/ark_portrait_admin_review.go`
- `internal/app/ark_portrait_groups.go`
- `internal/app/ark_portrait_sessions.go`
- `internal/app/ark_portrait_worker.go`
- `internal/app/ark_portraits.go`
- `internal/app/billing_auto_refund.go`
- `internal/app/billing_review.go`
- `internal/app/consumption_report.go`
- `internal/app/credit_policy.go`
- `internal/app/diagnostics.go`
- `internal/app/feedback.go`
- `internal/app/finance.go`
- `internal/app/finance_estimates.go`
- `internal/app/payment.go`
- `internal/app/payment_export.go`
- `internal/app/payment_order_create.go`
- `internal/app/payment_products.go`
- `internal/app/payment_providers.go`
- `internal/app/payment_reconciliation.go`
- `internal/app/payment_settings.go`
- `internal/app/payment_worker.go`
- `internal/app/referral.go`
- `internal/app/response_interception.go`
- `internal/app/shortplay_assets.go`

## 验证边界

在本批本地提交后，仅在 VM3 对最终提交执行改动 Go 格式检查、architecture/check-architecture-baseline 测试、`--base origin/main` 基线比较、`go vet -p 4 ./...` 和 `go build -p 4 ./...`。实测日志与提交标识由本批 Agent HUD 完成回执记录。

依用户当前要求，没有执行 handler/server/agent/canvas/app 业务测试、PostgreSQL 或 SIGTERM 验收。迁移的原断言与新增 nil、错误链、整数精度、短剧事务回滚测试均保留，待全部迁移清零后统一执行；本批快速检查不代表业务验收完成。runninghub.go/plugin.go 在当前 app 中无对应生产源，本批没有构造替代文件。


## Step 13：电商与资源存储领域续批

基点 `64c646e9615282d12061878ecee297cd436c6106`，沿用原工作树；禁止 push。

| 消费面 | 规则与状态归属 | 注入边界 |
| --- | --- | --- |
| 电商目录、知识与技能、轮次与项目 | `ecommercecatalog/application`、`ecommerceknowledge` | StoreTxPort、Host；组合根映射事务仓库与错误 sentinel |
| 电商分析生成、任务绑定与结果物化 | `ecommerceagent/application` | StoreTxPort、模型/计费/控制面端口；任务 hook 使用调用方事务 |
| 电商创意与编排设置、工作台 | `ecommerceagent.CreativeApplication` | CreativeStore、CreativeDeps，动态协议使用 RawMessage |
| 资源写入、删除、转存、媒体探测与交付 | `assets/resource` 与 `assets` | Store、QuotaPort、PolicyReader、SettingsPort；共享配额锁、签名密钥与 Worker 由组合根注入 |
| 存储策略、位置、配额、连接与容量状态 | `storage.Application` | ApplicationDeps、共享宿主锁与 pending bytes 状态；迁移编排归 `assets.LegacyStorageMigrator` |

六步闭环：先定义消费面和窄端口，再在 `cmd/server` 写适配器和实例注入，迁移规则与状态，最后翻指 `internal/service` 别名、删除 app 实现并收紧基线。端口拒绝 nil/typed nil，域签名不接受 Service、Repository、GORM 或 Redis。O3 与协议 map 守卫强度不变。

资源写入的任务完成路径通过 `ResourceWriterForStore` 把资源 Store 重新绑定到原事务；电商 task hook 通过组合根适配器在同一事务写 binding、费用和任务。资产文档修复使用强类型 patch 与原 CAS，保留未知 JSON 整数、原错误文本和 unwrap 链。媒体结果同时输出 descriptor 与既有平台资源 locator；不把上游临时 URL 填入 dataUrl。支付存储授予回调延迟读取领域实例，避免注入前捕获空 receiver。

app 清单 293 → 253，handler service 棘轮 53 → 32，bridge 保持 0。`service.go` 删除存储容量/连接测试的锁、缓存与旧 worker 启动，领域 worker 加入现有 Worker 生命周期。宿主原有 quota 锁与 pending map 继续共享；typed task wrapper 留在既有任务宿主文件，删除 ecommerce 独立文件。架构 baseline 仅下调或删除已改善条目，不新增迁移额度。

本批迁出清单：

- `internal/app/ecommerce.go`
- `internal/app/ecommerce_agent.go`
- `internal/app/ecommerce_agent_analysis.go`
- `internal/app/ecommerce_agent_generate.go`
- `internal/app/ecommerce_agent_page_generation.go`
- `internal/app/ecommerce_agent_provider.go`
- `internal/app/ecommerce_agent_setting.go`
- `internal/app/ecommerce_agent_workbench.go`
- `internal/app/ecommerce_creative_context.go`
- `internal/app/ecommerce_knowledge.go`
- `internal/app/ecommerce_knowledge_bootstrap.go`
- `internal/app/ecommerce_managed_skills.go`
- `internal/app/ecommerce_orchestration_setting.go`
- `internal/app/ecommerce_project_validation.go`
- `internal/app/ecommerce_reference.go`
- `internal/app/ecommerce_rounds.go`
- `internal/app/ecommerce_skill_context.go`
- `internal/app/ecommerce_skill_install.go`
- `internal/app/ecommerce_style_choice.go`
- `internal/app/ecommerce_task_admission.go`
- `internal/app/ecommerce_task_runtime.go`
- `internal/app/ecommerce_workbench_result.go`
- `internal/app/ecommerce_workbench_task.go`
- `internal/app/media_dimension_repair.go`
- `internal/app/media_probe.go`
- `internal/app/media_transport.go`
- `internal/app/resource.go`
- `internal/app/resource_access.go`
- `internal/app/resource_delete.go`
- `internal/app/resource_deletion_worker.go`
- `internal/app/resource_generated.go`
- `internal/app/resource_offload_worker.go`
- `internal/app/resource_oss.go`
- `internal/app/resource_store.go`
- `internal/app/storage_adapters.go`
- `internal/app/storage_capacity.go`
- `internal/app/storage_location.go`
- `internal/app/storage_migration.go`
- `internal/app/storage_quota.go`
- `internal/app/upload_quota.go`

验证按用户调整后的政策：最终本地提交在 VM3 执行改动 Go 文件 gofmt、架构与基线包测试、`check-architecture-baseline --base origin/main`、`go vet -p 4 ./...`、`go build -p 4 ./...`。handler/server/agent/canvas/app 业务与 PostgreSQL/SIGTERM 验收统一延后；快速必检不替代业务验收。日志和最终 commit 记录于本批 HUD 回执。

## Step 14：后台管理、模型路由与设置领域续批

基点 `d8b5824ed`，版本 `v1.8.3(d8b5824)`，沿用共享工作树。2026-12-09 静态复核 43 个目标生产源均已不存在，实际 app 生产 Go 文件为 210；不是按目标数直接裁剪清单。

| 消费面 | 规则与状态归属 | 组合根与端口 |
| --- | --- | --- |
| 用户与渠道管理、模型配置、排序、导入和测试 | `channeladmin`、`channeladmin/accounts`、`channeladmin/auditview`、`channeladmin/health` | `step14_admin_runtime.go`、`step14_channel_runtime.go`；仓储事务、身份、模型测试和目录失效回调 |
| 逻辑模型管理、目录、报价、路由选择、重试与缓存 | `logicalmodel.Runtime` | `step14_model_runtime.go`；Raw/强类型仓储事实、协调器和宿主回调；路由缓存由同一实例持有 |
| 任务能力校验与公开目录投影 | `generation`、`providercatalog` | 调用方传入能力事实，接纳原校验写回；目录 DTO 由所属包提供 |
| 统计、调用与登录日志、资源管理、技能默认值和系统维护 | `analytics`、`analytics/recording`、`auth/loginadmin`、`assets/adminstorage`、`skills/defaults`、`systeminfo`、`hostupdate/admin` | `step14_bootstrap.go`、`step14_analytics_runtime.go` 等组合根适配；保留鉴权、审计和 Worker 生命周期 |
| 协议快照、出站策略、设置加密、存储与搜索设置 | `protocol`、`plugincenter`、`outbound`、`policysettings/secret`、`storage/settingsapp`、`policysettings/websearch`；Ark 设置复用 Ark | `step14_settings_runtime.go`；协议快照按调用读取，密钥、设置存储与更新能力显式注入 |
| 上述后台与公开 HTTP 入口 | handler 自有 17 个消费接口 | `step14_http_ports.go`；20 处 Service 参数改为窄端口，动态数据以 `json.RawMessage` 跨边界 |

沿用六步抽取：先定义消费面及窄端口，组合根注入适配器和共享实例，再迁规则/状态、翻别名、删除旧源并同批收紧清单。HTTP 适配保留原认证、功能门禁、错误信封及请求绑定错误链。nil/typed nil 依赖拒绝操作，原读展示降级语义不作为写入兜底。

### 本次收紧

- `app_shrink_baseline.json`：253 → 210，仅删除已消失的 43 个路径，与磁盘清单对齐。
- `handler_service_ratchet.json`：32 → 12，删除本批已端口化的 20 个声明记录。剩余项为 API、appearance 三处、creation、drama、libtv、project unit/workflow、runninghub、tapnow、user data。
- `baseline.json`：324 → 292，累计删除 32 条：三个 handler 长函数额度、随 43 源删除而失效的 28 条旧 app 额度，以及 `provider_video.go:file_lines` 602 额度。`cloud_agent_vision.go:file_lines` 从 1039 下调至 1028；权重选择算法按职责拆至 `logicalmodel/runtime_weighted_route.go`，没有新增额度。
- `capability_dependency_baseline.json`：65 → 64，仅删除 `internal/systeminfo/types.go` 对 repository 的已消解导入条目。
- `baseline-moves.json` 与 `media_ingest_baseline.json` 本批未改；没有迁移额度或新增 map/O3 豁免。attempts/availability 新复杂度由模型负责人修源码；`user_groups.go` 拆出 Access 后的行数由主线程统一格式化复核。

迁出原文件（共 43）：

- 管理 12：`admin.go`、`admin_agent_skill_defaults.go`、`admin_api_call_log.go`、`admin_audit.go`、`admin_channels.go`、`admin_channel_model_health.go`、`admin_login_logs.go`、`admin_storage.go`、`admin_storage_delete.go`、`admin_system_performance.go`、`admin_update.go`、`admin_users.go`。
- 统计 4：`analytics.go`、`analytics_api_logs.go`、`analytics_enrich.go`、`analytics_finance.go`。
- 渠道 12：`channel_models.go`、`channel_models_catalog.go`、`channel_models_pricing.go`、`channel_models_test_call.go`、`channel_model_catalog.go`、`channel_model_catalog_plugin.go`、`channel_model_pricing.go`、`channel_model_protocol_batch.go`、`channel_order.go`、`channel_outbound.go`、`channel_presentation.go`、`channel_transfer.go`。
- 模型 10：`logical_models.go`、`logical_models_catalog.go`、`logical_model_quote.go`、`logical_model_source.go`、`model_availability.go`、`model_capability_validate.go`、`model_catalog.go`、`model_router.go`、`model_router_attempts.go`、`model_router_pinned.go`。
- 协议与设置 5：`protocol_registry.go`、`settings.go`、`settings_agent_web_search.go`、`settings_ark_assets.go`、`settings_oss_public.go`。

上述文件原位于 `backend/internal/app/`；测试保留原断言并随领域构造点适配，不按迁出数量认定语义已验收。

### 实测与待验

VM3 已统一格式化改动 Go 文件；提交前 `step14-vet-pre6.log` 与 `step14-build-pre4.log` 均 exit 0。`guard6` 的提交前 HEAD 清单差异须提交后消除；其余两项行数问题已通过拆分路由权重选择、删除 vision 未使用常量并收紧额度修复。最终提交上的五项快速必检结果由同批回执记录，日志位于 `/dev/shm/pr9-composition-guard-20261209/logs/step14-final-*`。

只读复核发现并修复两项提前捕获 nil receiver：组合根改为先注入模型 Runtime 再构造电商，资源补传的日志回调改为调用时解析日志实例；渠道 Runtime 构造拒绝缺少密钥、策略、配额、备注回调的依赖。渠道专用目录直接读取原 channel-only 投影，不额外查询历史可用性。旧测试按真实领域实例、仓储与 Raw API 适配，未降低断言。

禁止 push。handler/server/agent/canvas/app 业务测试、PostgreSQL/SIGTERM 继续按要求延后；管理员权限、CAS/事务回滚、错误 identity、JSON 数字精度、路由缓存与重试、设置迁移及后台生命周期仍待最终统一验收。app 测试包曾因内存限制在编译阶段被系统终止，之后使用 `GOMEMLIMIT=1300MiB GOGC=40` 完成全仓 vet；不将编译检查视作业务验收。

## Step 15：画布、创作、短剧、项目与外观媒体领域续批

2026-12-10，基点 `3bb84aa6e`，沿用共享工作树。本次文档记录源文件和端口迁移及基线静态同步；主线程仍在编译集成，未据此宣布最终架构检查或构建通过。

| 消费面 | 规则与状态归属 | 组合根与宿主边界 |
| --- | --- | --- |
| 画布命令、实时输出、分镜拆分与任务提交 | `canvas/application` | `step15_canvas_*`；显式注入命令、任务、输出与实时运行实例，保留原授权、保存与事务回调 |
| 创作平台提交、结果处理与工作台 | `creationplatform/application` | `step15_creation_*`；订单、计费记录、任务和短剧绑定在宿主原事务提交，敏感输入保护沿用所属 generation 链路 |
| 短剧模型与脚本、角色、片段、媒体编排、导出与尾帧 | `drama` application/runtime | `step15_drama_*`；窄 Store、任务提交和事务端口，共享原 Worker 与控制绑定权威 |
| 项目、素材图片、角色与工作台/工作流 | `project/application` | `step15_project_*`；权限、资源与配额事实由窄端口提供，组合根绑定仓储事务 |
| 外观、头像、Live2D、更新资源与绘图 | `appearance` runtime/drawing | `step15_appearance_runtime.go`；能力包通过资源与配置事实工作，后台引用 DTO 在组合根转换 |
| 视频播放转码、处理与媒体计费 | `transcode` playback、`provider/videoprocessing`、`billing` media | `step15_media_runtime.go`；探测、模型、存储及计费事实显式注入，动态输入使用 Raw/UseNumber 边界 |
| 最后 12 处具体 Service 的 HTTP 声明 | handler 自有消费端口 | `step15_http_ports.go` 及 creation/project/drama HTTP 适配；请求绑定与响应 JSON 在边界转换 |

### 源删除与基线同步

静态盘点 `backend/internal/app/` 的非测试 Go 文件：原清单 210，当前磁盘 168，恰好删除 42 个旧路径，没有清单外新增生产源。按所属组列出删除源：

- 外观与媒体 8：`appearance.go`、`appearance_avatar_bundle.go`、`appearance_live2d.go`、`appearance_updates.go`、`drawing_engine.go`、`video_processing.go`、`video_reference_billing.go`、`video_transcode.go`。
- 画布 6：`canvas_command_runtime.go`、`canvas_emotion_output.go`、`canvas_mutation_receipt_cleanup.go`、`canvas_realtime.go`、`canvas_storyboard_split.go`、`canvas_task_submitter.go`。
- 创作 4：`creation.go`、`creation_canvas.go`、`creation_platform.go`、`creation_platform_billing.go`。
- 短剧 18：`drama_actions.go`、`drama_canvas.go`、`drama_cast_actions.go`、`drama_editing.go`、`drama_export.go`、`drama_export_jianying.go`、`drama_media_actions.go`、`drama_model_image.go`、`drama_models.go`、`drama_orchestrator.go`、`drama_read.go`、`drama_reference_controls.go`、`drama_segment_video.go`、`drama_segments.go`、`drama_service.go`、`drama_tail_worker.go`、`drama_task_persistence.go`、`drama_video_resources.go`。
- 项目 6：`project.go`、`project_asset.go`、`project_asset_image.go`、`project_character.go`、`project_workbench_read.go`、`project_workflow.go`。

本批 JSON 仅作以下收紧：

- `app_shrink_baseline.json`：210 → 168，仅删除上述 42 个已不存在路径，与磁盘清单逐项相等。
- `handler_service_ratchet.json`：12 → 0。按 handler 生产源实际导入别名进行语法树静态检查，未检出 `internal/service` 的具体 `Service` 类型引用；该结果不能替代 VM3 架构守卫。
- `baseline.json`：292 → 262。删除 27 条所属旧 app 源已消失的额度，以及 `RegisterAppearanceRoutes`、`registerProjectUnitRoutes`、`registerProjectWorkflowRoutes` 的 3 条旧 lines 额度；现入口函数体分别为 8、6、6 行，子注册组均低于 120 行（当前静态最大 103 行，最终以 VM3 格式化及扫描计数为准）。保留项的 id、max、reason 原值不变。
- `capability_dependency_baseline.json` 64 条、`media_ingest_baseline.json` 8 条及 `baseline-moves.json` 18 条保持原样。未新增/迁移额度，未改守卫；未凭旧源删除推断历史迁移映射失效。其余改善项待下一轮真实 guard 日志逐项核对。

### guard-pre2 日志核对

已逐条核对主线程拉回的 `.local/step15-guard-pre2.log`：该快照报告 46 个阻断 finding（30 条普通 stale、12 条 handler ratchet stale、4 条新 complexity），另有 app 清单中 42 个旧路径的 stale advisory；原扫描 exit status 1。30 条普通 stale 与本批已删除额度集合完全相等，12 条 handler stale 也与已清零集合完全相等，当前清单仍逐项匹配磁盘 168 个生产源，因此本轮没有额外可删除条目。日志未出现新的 O3 finding。

四条新复杂度分别为 `step15CanvasSubmitter.Commit`（21）、`step15CanvasSubmitter.Prepare`（25）、`OutputProcessor.PrepareCanvasTaskOutput`（22）、`StoryboardApplication.PrepareStoryboardSplit`（22），阈值均为 20，由 canvas worker 修源码，不建立额度。源文件仍在变动，不能将本次 stale 消除推算为架构通过，须由主线程对完整最新快照重跑。

### guard-pre3 阶段回执与文档冻结

VM3 `guard-pre3` 的 architecture、baseline、workspace 三项及全仓 `build7` 均 exit 0；canvas/creation/drama 与 cmd/server 的定向 vet 也已 exit 0。此为当前快照的阶段结果，未据此认定最终快检完成。全仓 `vet-pre3` 暴露旧短剧私有测试类型和 Workbench fixture 接线缺口，由对应 owner 修复中。

基线与版本文档写集至此正式冻结并交还 main。当前收紧值仍为 app 168、handler ratchet 0、普通 baseline 262，O3 64、媒体摄取 8、历史迁移映射 18；后续源变更及最终提交须由主线程完成统一快检、版本哈希刷新和回执回填。最终快检待验，业务验收继续按既定安排暂停。

### 版本、验证状态与待验边界

已先运行 `node scripts/changelog.mjs` 预览。它仅包含已提交的 Step14 记录，不能生成当前未提交 Step15 的完整变更说明，因此保留历史并单独写入本批说明。`VERSION` 与最新 CHANGELOG 标题暂记 `v1.8.3(3bb84aa)`，表示当前施工基点；主线程完成本地提交后须按项目流程刷新哈希，并复核最终提交。

本 worker 仅执行静态盘点、语法树检查、JSON 解析、额度单调性/原值比对、文档检查和 Node changelog 检查；不运行 Go、gofmt、SSH、业务测试、commit 或 push。主线程独占 VM3，仍需对最终快照统一格式化并执行 architecture/check-baseline/vet/build。本批不记录未经最终日志确认的通过结论。

业务测试继续暂停。最终统一验收须覆盖 JSON 大整数/空值、HTTP/SSE 与错误 identity、同事务任务/订单/计费/短剧控制绑定及回滚、资源归属与 Range/公开资源交付、nil/typed nil 拒绝，以及共享锁、缓存与 Worker 的启动/停止权威。测试构造与兼容 helper 已随领域迁移适配，是否编译及断言实际成立由后续 VM3 结果确认。

### Step 18 的组合验收前置

部分 handler 集成 fixture 仍以裸 `service.New` 构造，尚未安装迁出域；本批端口类型适配不能证明其业务路径已就绪。最终验收须在首次领域调用及 Worker 启动前补齐生产同型 bootstrap，保留原权限、幂等、资源交付、事务和重启断言。具体消费族及 fixture 函数已列在工作区 `.local/step15-handler-fixture-debt.md`，不得用跳过测试或把缺依赖的拒绝响应改成预期成功来消除此债务。

组合复核另发现 `service.New` 的配置仓储副本与 cmd 原始仓储分离：通知器和结构化额度钩子只在副本上，原始对象被传入新 canvas/content runtime。本批统一使用已配置的宿主仓储；事务适配继续继承调用方原事务，不切换到根仓储。

### 最终提交前集成结果

VM3 全仓 `vet-pre12` exit 0，旧私有类型、Raw DTO 索引、同名项目方法及 workbench 端口缺口均已收口。跨版本扫描 `guard-pre4` exit 0；全仓 `build7` exit 0。357 个改动 Go 文件已在 VM3 统一格式化并拉回，本地 `git diff --check` 与 changelog 检查通过。上述均为提交前证据；提交后仍须按 HEAD 完成完整快速必检。

### Step 15 提交验证

实现提交 `236a314b606416bd9f8a23cc80d0d35ed9bafcb1` 已在 VM3 通过全部快速必检：改动 Go 文件 gofmt 清单为空；architecture 5.003s、check-architecture-baseline 0.315s；`--base origin/main` 5.861s；全仓 `go vet -p 4` 7.545s；全仓 `go build -p 4` 62.964s。日志 `/dev/shm/pr9-composition-guard-20261209/logs/step15-final-236a314b6.log` 末尾为 `ALL_QUICK_CHECKS_PASS`。本批无 push，业务回归与 PostgreSQL/SIGTERM 验收按政策暂停。

VERSION 与 CHANGELOG 最新标题记录实现提交 `236a314`；本次回填记录形成的最终 HEAD 还需重复同套快速必检，最终回执另附精确提交和日志，不将提交前预检代替最终结果。
