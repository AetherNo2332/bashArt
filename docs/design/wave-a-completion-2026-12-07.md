# Wave A 收口记录（2026-12-07）

> **现状校正（2026-12-11）**：本文件是历史施工快照，保留当时的批次、数字与证据，不再作为现状依据。
> 「`internal/app` 是迁移债务容器 / 待清零 / 现有 624 个生产文件」已被 step 18（提交 `9aada8da2`）推翻：`backend/internal/app` 目录已删除，`app_shrink_baseline.json` 现为 `{"version":2,"target":0,"files":[]}`，语义是「不得再出现该目录的生产文件」。
> 「service 是 app 的别名层」同样失效：`internal/service` 现直接别名到域包与能力包门面（`aliases_*.go` 共 16 个文件）。
> 角色划分改由 `backend/internal/architecture/package_roles.go` 登记：foundation 13 包 / 115 文件、capability 43 / 700、business_domain 11 / 730、agent 5 / 247；未登记的新顶层包直接失败。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 仓库：`AetherNo2332/bashArt`
> PR：`#4`
> 原始基线：`319d401dcc24e4978523deda850f1d3398dbb2c6`
> Wave 0 基线：`f1a335ef838e216729cac5de960e12d4c5c128e3`
> 集成分支：`codex/wave0-baseline`
> 状态：Wave A 包、门面、DTO/Port 已落地；默认不 push，消费者迁移和全量验收未宣称完成。

## 1. 交付结果

| 子波次 | 分支 | 提交 | 新包/扩包 | `app` 收窄 |
| --- | --- | --- | --- | --- |
| A2 | `codex/wave-a2-transcode` | `19b0be3eb` | 新建 `internal/transcode` | `media_probe.go`、`media_dimension_repair.go`、`video_transcode.go` |
| A1 | `codex/wave-a1-logicalmodel` | `42c035b10` | 新建 `internal/logicalmodel` | `logical_model_billing.go`、`logical_model_quote.go`、`logical_model_source.go`、`logical_models.go`、`logical_models_catalog.go`、`logical_models_coverage.go` |
| A3 | `codex/wave-a3-billing` | `6ba763409` | 扩展 `internal/billing`，新增 `credit/`、`order/` 与 `facade.go` | `billing_auto_refund.go`、`billing_review.go`、`credit_cost.go`、`credit_policy.go`、`finance.go`、`finance_estimates.go` |

- 合并顺序：A2 → A1 → A3，均以 Wave 0 `f1a335ef8` 为起点。
- `internal/app` 未新增生产 `.go` 文件；`app_shrink_baseline.json` 保持 `624` 条（历史值；该目录已于 step 18 删除）。
- 未触碰 `media_transport.go`、`video_processing.go`、`consumption_report.go`、`payment*.go`，也未触碰 Wave D/E 文件。
- 门面签名未引入 `taskID` / `canvasID` / `dramaID`；新包未 import `internal/app`、`handler`、`service`、`repository`。

## 2. 包边界

### A1 `internal/logicalmodel`

- Owner：逻辑模型目录、数据源排序与映射、覆盖校验、路由模拟、报价与价格档纯规则。
- Non-goals：HTTP、事务扣款/建单、直连数据库、provider 调用、task/canvas/drama 编排。
- `logicalModelBundle` 复杂度 67 已拆为请求准备、来源映射、规格、价格、条目、版本、路由、图片规格协调和启用校验等小函数。
- `optionConstraintCovered` 复杂度 24 已拆为值、范围、离散、连续覆盖函数。
- 仓储通过窄 `Store`，能力处理通过 `CapabilityPort` 注入。

### A2 `internal/transcode`

- Owner：ffprobe 容器探测、旋转宽高换算、`maxDimension=16384` 保护、ffmpeg 播放副本、尺寸修复决策。
- Non-goals：OSS 鉴权、HTTP Range、DB 事务、计费。
- 远端读取通过 `SourceOpener`；尺寸写回通过 `DimensionStore`。
- app 侧保留原有导出、错误兼容和 DB/HTTP 薄编排。

### A3 `internal/billing`

- 维持 `internal/billing` 单一公共入口，新增 `facade.go` 统一再导出 video、credit、order。
- `credit/` 承载积分政策、钱包/兑换 DTO、幂等奖励、积分算术和成本快照。
- `order/` 承载 Token 估算、Quote/Draft、参考视频计费数量、自动退款规则、失败事实、`LedgerStore` 生命周期与状态机。
- `newLogicalModelBillingOrder` 复杂度 21 已消除；`finance.go` 文件行数额度由 877 下调到 717。
- 自动退款 worker 与巡检循环仍留 app；`billing/video` 逻辑未改。

## 3. 架构共享文件

- `package_roles.go`：新增 `"logicalmodel": "domain"`、`"transcode": "domain"`。
- `baseline.json`：
  - 删除 A1 的 6 条已解决额度；
  - `finance.go:file_lines` 由 877 下调到 717；
  - 删除 `newLogicalModelBillingOrder:complexity`。
- `baseline-moves.json`：无新增。
- `app_shrink_baseline.json`：624 条保持不变（历史值；现为 target 0 / files []）。

## 4. 验证结果

在合并后的 `codex/wave0-baseline` 工作树执行：

- `go build -p 1 ./...`：通过。
- `go vet ./...`：通过。
- `go test -count=1 ./internal/architecture`：通过。
- `go test -count=1 ./internal/logicalmodel/...`：通过。
- `go test -count=1 ./internal/transcode/...`：通过。
- `go test -count=1 ./internal/billing/...`：根门面、`credit`、`order` 全部通过；`billing/video` 无测试文件。
- 新包 `go list` 导入闭包：无 `app` / `handler` / `service` / `repository`。
- `git diff --check`：通过。

Wave 0 已登记的既有红灯仍保持原状，详见 `docs/design/wave0-baseline-red-2026-12-07.md`。

## 5. 已知边界与后续债务

- 本波只交付包、门面、DTO/Port；消费者迁移、路由改接和端到端验收留给后续波次。
- `go test ./internal/app` 未全量完成；A1 一次运行 601 秒后终止，A2/A3 只跑目标 `app` 用例，不能据此宣称 app 全量通过。
- A3 在 Linux 快照复现了既有测试 `TestCreditCostSnapshotPersistsWithoutChangingSalesOrPublicResponses` 的“请选择有效的模型请求协议”失败；不属于本波回归。
- 插件相关 app 测试在只复制 `backend/`、不含 `plugin-packages/` 的快照中失败，属于环境缺件；不属于本波回归。
- `internal/transcode` 未做真实 ffmpeg/ffprobe 端到端转码验收；单测不依赖本机工具。
- `finance.go` 仍保留仓储感知的管理端查询/装配编排；完全零逻辑转发需要后续服务端口迁移。
- `check-architecture-baseline` 的 4 条既有迁移证据红灯仍在；Wave A 未扩大该问题。

## 6. 收口纪律

- 所有提交均在本地分支，未 push。
- 共享文件仅由主控在合并阶段修改；A1/A2/A3 子 agent 未修改共享文件。
- 本波不修改 Wave D（`drama` / `shortplay` / `ecommerce` / `project` / `creation`）与 Wave E（`cloud_*` / `agent_*`）文件。
