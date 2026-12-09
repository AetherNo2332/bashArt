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
