# PR #9 Step 12：宿主依赖模块抽取记录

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
