# Wave C 收口与 ABC 第一波总验收（2026-12-07）

> **现状校正（2026-12-11）**：本文件是历史施工快照，保留当时的批次、数字与证据，不再作为现状依据。
> 「`internal/app` 是迁移债务容器 / 待清零 / 现有 624 个生产文件」已被 step 18（提交 `9aada8da2`）推翻：`backend/internal/app` 目录已删除，`app_shrink_baseline.json` 现为 `{"version":2,"target":0,"files":[]}`，语义是「不得再出现该目录的生产文件」。
> 「service 是 app 的别名层」同样失效：`internal/service` 现直接别名到域包与能力包门面（`aliases_*.go` 共 16 个文件）。
> 角色划分改由 `backend/internal/architecture/package_roles.go` 登记：foundation 13 包 / 115 文件、capability 43 / 700、business_domain 11 / 730、agent 5 / 247；未登记的新顶层包直接失败。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 仓库：`AetherNo2332/bashArt`
> PR：`#4`
> Wave B 代码基线：`0ae95267f7b63cf696956fccb60bf431ec027410`（`<WAVEB_HEAD>`）
> Wave C 集成分支：`codex/wave0-baseline`
> 状态：C1a/C1b/C2/C3 门面、DTO/Port 已落地；默认不 push，消费者迁移、真实依赖集成与浏览器/模型验收未宣称完成。
> 相关记录：`docs/design/wave-a-completion-2026-12-07.md`、`docs/design/wave-b-completion-2026-12-07.md`、`docs/design/wave0-baseline-red-2026-12-07.md`。

## 1. 交付结果

| 子波次 | 分支 | 提交 | 扩包/新建 | `app` 收窄 |
| --- | --- | --- | --- | --- |
| C3 | `codex/wave-c3-analytics` | `5fc2ffedd`、`71dedc504` | 新建 `internal/analytics`：`doc/types/builder/api_logs` + 测试 | `analytics*.go`（5） |
| C2 | `codex/wave-c2-payment` | `da3d62fb1` | 扩展 `internal/payment`：`doc/errors/ports/money/service/notifications/providers/products/reconciliation/export` + 测试 | `payment*.go`（9） |
| C1b | `codex/wave-c1b-provider-text` | `8d0dc1f86` | 新建 `internal/provider/text`：`wire*/stream/agent*/replay` 13 文件 | `provider_text*.go`、`text_*.go`、`provider_agent_*`（14） |
| C1a | `codex/wave-c1a-provider` | `f3c325e7a` | 扩展 `internal/provider`（协议/错误/URL/请求/媒体/规则/取消）与 `internal/providercatalog/view.go` | `provider*.go`（13） |

- 合并顺序：C3 → C2 → C1b → C1a；四路均以 `<WAVEB_HEAD>` 为起点，写域零重叠。
- `internal/app` 生产文件数保持 **624**（历史值；该目录已于 step 18 删除），未新增/删除文件；`app_shrink_baseline.json` 保持 624 条。
- 未触碰 `provider_ark_private_assets.go`（`provider` 不 import `ark`）、`billing*`/`finance*`、`task_*`、`admin_api_call_log.go`、Wave D/E 文件。

## 2. 包边界

### C1a `internal/provider` + `internal/providercatalog`

- 根包承接协议 DTO、错误类型/映射、URL/版本前缀、鉴权与请求分类、媒体输入重写、价格档/提交键、取消动作映射；`providercatalog` 承接 catalog 视图与纯映射。
- `provider` 不 import `ark`、`billing`；`provider_task_recovery.go`、媒体 payload 构建与 catalog 拉取编排仍在 app（债务见 §5）。
- HTTP 客户端拆分后 `provider_http_client.go` 600 行，`doBinaryWithConsumer`/`recordProviderRequest` 已降到阈值内。

### C1b `internal/provider/text`

- 承接文本 wire/thinking 档位、stream usage、SSE 帧解析、canonical agent 请求体、@mention、文本模型图片压缩与回放规则。
- 经 `ReplayStore` Port 隔离任务状态，不 import `task`；app 保留 transport/Service 编排与兼容包装。

### C2 `internal/payment`

- 承接订单创建/关单、回调验签与幂等入账、商品/配置归一化、对账比较、CSV 导出与领域错误。
- 持久化、钱包入账、通知存储、设置存储、导出查询均经 Port 注入；不 import `app`/`handler`/`service`/`repository`/`billing`。
- 用户可见错误状态码/文案、CSV 表头与行序、通知去重与补发返佣语义保持不变。

### C3 `internal/analytics`

- 只读统计概览、KPI/趋势、财务报表、API 调用日志脱敏/增强与 CSV 投影。
- 不 import `task`/`repository`/`billing`；积分成本函数与供应商错误语义由 app 注入，缺失时 fail-closed（`ErrCreditCostPortMissing`）。

## 3. 共享文件变更

- `package_roles.go`：新增 `"analytics": "domain"`。
- `baseline.json`：
  - C3：删除 `analytics_api_logs.go:Service.decorateAPICallLogs:complexity`、`analytics_enrich.go:Service.enrichAPICallLogPayload:complexity`。
  - C2：删除 `payment.go:file_lines`、`closePaymentOrder:complexity`、`topupProductFromRequest:complexity`、`UpdatePaymentProviderConfig:complexity`、`comparePaymentReconciliation:complexity`。
  - C1b：删除 `provider_agent_protocol.go:canonicalAgentContent:complexity`、`expandCanonicalAgentRequest:complexity`。
  - C1a：删除 `provider_http_client.go:file_lines`、`doBinaryWithConsumer:complexity/lines`、`recordProviderRequest:complexity`。
  - 本波新增 0 条；`baseline-moves.json` 无变更。
- `app_shrink_baseline.json`：624 条不变（历史值；现为 target 0 / files []）。
- `internal/service/**`、`cmd/server/**`、`go.mod`：无变更。
- `VERSION` / `CHANGELOG.md`：ABC 总收口统一 bump。

## 4. 验证结果

在合并后的 `codex/wave0-baseline` 工作树执行：

| 命令 | 结果 |
| --- | --- |
| `cd backend && go build -p 1 ./...` | 通过，`exit=0` |
| `cd backend && go vet ./...` | 通过，`exit=0` |
| `go test -count=1 ./internal/architecture` | 通过（8.9s，无 stale） |
| `go test -count=1 ./internal/provider/... ./internal/providercatalog/... ./internal/payment/... ./internal/analytics/...` | 全部 `ok` |
| `go list -f`（直接 import） | 四个包无 `app`/`handler`/`service`/`repository`；`provider` 无 `ark`/`billing`；`payment` 无 `billing`；`analytics` 无 `task`/`billing` |
| 变更文件 gofmt（84 文件，LF 归一临时副本） | 全部 clean |
| CI 同款 app 四片 `node scripts/go-test-shard.mjs 1..4` | 4/4 `exit=0`（每片 `-timeout=20m`） |
| `git diff --check` | 通过 |

## 5. 技术债

| ID | 内容 | 退出条件 |
| --- | --- | --- |
| `C1A-PROTOCOL-01` | `provider_protocol*.go` 仍是 app 到 `generation` 的转发 | 协议运行时所有权收口后删除 shim |
| `C1A-CATALOG-01` | catalog Source 拉取/缓存与安装渠道构建仍在 app | 抽出 CatalogStore/Source Port 后迁编排 |
| `C1A-DISPATCH-01` | attempt 持久化、workflow 校验、媒体水合决策仍在 app | 任务控制面提供窄 Port 后迁提交/恢复编排 |
| `C1A-HTTP-01` | 熔断/并发槽仍经 app/platform 注入，缺 circuit-open 负例 | Coordinator 收成 Port 后补负例 |
| `C1A-MEDIA-01` | image/video/audio/gemini/jimeng/style 的 payload 构建仍与 Service 耦合 | 渠道能力解码与资源读取收成 Port 后逐适配器迁移 |
| `C1A-RECOVERY-01` | `provider_task_recovery.go` 未迁，仍直接依赖 repo/audit | 定义 `RecoveryStore` Port 后迁移 |
| `PROVIDER-TEXT-01` | `text` 尚未被 app 之外消费者直接调用 | 消费者直接 import 后删除 app 包装 |
| `PROVIDER-TEXT-02` | `generation → platform → repository` 存量传递依赖 | platform 拆分或 generation 收敛为纯 DTO |
| `PROVIDER-TEXT-05` | 回放在 `model.TaskTextDelta` 与 `text.ReplayDelta` 间复制 | 共享中性回放 DTO |
| `C2-DEBT-02` | app 保留仅供测试使用的薄委托 | 测试迁入 `internal/payment` 后删除 |
| `C2-DEBT-03` | 域包用 `gorm.ErrRecordNotFound` 判断记录不存在 | 适配器映射 `payment.ErrNotFound` |
| `C2-DEBT-04` | 支付域测试为内存 fake，未覆盖真实 DB 去重/对账回放 | 补 repository 集成测试 |
| `ANALYTICS-DEBT-01` | app 财务兼容壳（测试直接调用 `finance.add`） | 测试改用 `analytics.AddFinancialRecord` |
| `ANALYTICS-DEBT-02` | `contentModerationErrorCode` 镜像常量 | 常量迁移到中性共享包 |
| `ANALYTICS-DEBT-03` | 供应商错误语义由 app 注入 | generation 错误语义拆到无 repository 依赖的包 |
| `B2a-debt-1/2` | `AgentDefinition` payload 与工具目录校验仍在 app | Wave E 收口 |
| `WORKFLOW-RUNNER-POLL-01` | RunningHub HTTP 轮询/账单写回/重试下载仍在 app | 引入 `WorkflowHost`/`Storage` Port |
| `D-B1-01..06` | 见 `wave-b-completion-2026-12-07.md` §6 | 同左 |

## 6. ABC 第一波结论

- 四个横切/基础域门面已可被后续消费者直接 import：`assets`、`storage`、`agentprofiles`、`tools`、`provider`、`provider/text`、`providercatalog`、`payment`、`analytics`。
- 依赖方向满足守卫：新包 0 `app`/`handler`/`service`/`repository` 直接依赖；`storage` 不反向依赖 `assets`/`task`；`provider` 不依赖 `ark`/`billing`；`payment` 不依赖 `billing`；`analytics` 不依赖 `task`/`repository`。
- `internal/app` 只减不增：Wave B 相关 21 文件 `+475 / -2872`，Wave C 相关 41 文件 `+877 / -4953`；ABC 合计 **62 文件、+1352 / -7825（净减 6473 行）**，文件清单保持 624（历史值；该目录已于 step 18 删除）。
- 新包合计 **77 文件、+14085 行**（含单测与契约测试）。
- 移交专题 D（`drama`/`shortplay`/`ecommerce`/`project`/`creation`）与专题 E（`cloud_*`/剩余 `agent_*`）的前置门面已就位；消费迁移与端口适配器仍属后续阶段。

## 7. 收口纪律

- 所有提交均在本地分支，未 push。
- 共享文件仅由主控在合并阶段修改；四个子 agent 未修改共享文件。
- 未修改 Wave 0 既有红灯对照，未通过放宽断言、跳过测试或删除测试“撞绿”。
