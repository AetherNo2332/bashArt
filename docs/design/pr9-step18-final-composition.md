# PR #9 Step 18：最终组合根与验收

> **现状校正（2026-12-11）**：本文正是删除 `internal/app` 的收尾记录，结论仍然成立；文中「bootstrap 198 个生产文件 / 35,344 行」是 step 18 当时的快照。
> 现状态：`app_shrink_baseline.json` 为 `{"version":2,"target":0,"files":[]}`；`cmd/server/bootstrap` 现有 199 个非测试 `.go` 文件，由 `cmd_bootstrap_shrink_baseline.json` 冻结，只减不增。
> `internal/service` 已直接别名到域包/能力包门面（16 个 `aliases_*.go`），不再经 `app` 转发。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

起点为 `51b98a9aba60af9221dde4731e90fc56b663e5a8`，沿用原工作树，禁止 push。本文件记录施工事实；退出条件必须由最终提交在 VM3 的实际结果确认。

## 目标与责任

- 删除最后 34 个 cloud Agent app 实现以及 `service.go`、`service_exports.go`，生产文件清单由 36 收紧为 0。
- `internal/service` 保留直接 owner 别名，清除所有 app 依赖；handler Service 棘轮保持 0。
- 通用 Pi、上下文、预算、运行生命周期和恢复规则由 `internal/agent` 承担，业务授权及媒体投影由所属领域承担。通用 Agent 不导入业务域。
- `cmd/server/bootstrap` 负责真实宿主适配、仓储事务、配置及生命周期装配；HTTP 接线留在 server 主包。

## 装配与协议

生产入口和 handler 集成 fixture 共用 `bootstrap.Prepare`。该入口核对配置后的仓储与 dataDir，同一宿主可重复准备；缺失依赖拒绝执行。事务 factory 使用传入的事务仓储，不回退根仓储。

公开运行、事件、技能、审批与 canonical 边界使用强类型 DTO 或 Raw JSON；宿主保留唯一完整 checkpoint codec，局部视图只写其拥有字段。保留租约、revision CAS、计费与资源写入的事务关系，以及 sentinel 身份和 unwrap 链。

工具目录由 `bootstrap.ToolCatalog` 显式编译成不可变快照。离线 schema 导出不启动服务器、不打开仓储；HTTP 注入目录计数与工具名称，不依赖进程全局注册。

## 测试迁移

旧 app 测试迁至组合根测试包，保留断言。历史 fixture 中带有额外失败注入钩子的适配器保留并重命名，以免与生产适配器冲突；真实组合根与 handler 集成测试另行验证生产接线。Step 15 记录的裸构造 fixture 补齐实际领域准备，刻意构造缺失端口的测试保留原条件。

## 验收门禁

所有 Go 格式化、编译、vet 和测试仅在 VM3 隔离目录执行，包并发上限 4。不增加、迁移或放宽普通架构、协议 map、O3 和媒体边界额度。

最终本地提交后验证：改动文件 gofmt、architecture 与 check-architecture-baseline、跨版本基线、全仓 vet/build、handler/server/bootstrap/agent/canvas 与迁出核心域的业务回归。PostgreSQL、Redis、SIGTERM、真实 Provider 或浏览器验收按实际环境执行，未具备的外部条件明确登记，不能计为通过。

## 最终提交与本地验收记录（2026-12-10）

Step 18 实现提交 `9aada8da2`，已由 merge `6ee3a1fce` 合入本地 `codex/local-changes-bundle-pr9`。本轮在 `9aada8da2` 之后的 HEAD 上做迁移归属审计与本地门禁复核：

| 检查项 | 实测结果 | 证据 |
| --- | --- | --- |
| `internal/app` 清零 | 通过：目录无 Go 文件；`app_shrink_baseline.json` 为 `{"version":2,"target":0,"files":[]}` | `git ls-tree HEAD backend/internal/app`、守卫基线文件 |
| 生产代码零 app 导入 | 通过：全仓生产 Go 文件无 `yingce/backend/internal/app` 导入 | `grep` 生产文件（排除 `_test.go`） |
| `internal/service` 别名闭环 | 通过：`aliases_*.go` 不再指向 `internal/app` | `grep -rn internal/app internal/service/` |
| 架构守卫测试 | 通过：`go test ./internal/architecture/... ./cmd/check-architecture-baseline/...` exit 0 | 本地实测 9.044s / 5.568s |
| 跨版本基线 `--base origin/main` | 未执行成功：本地 `origin/main` ref 不可用，报 `base baseline unavailable` | 本地实测；非代码回归，需在具备该 ref 的 CI/VM3 补跑 |
| `go vet` / `go build` 全仓 | 本轮未重跑；merge `6ee3a1fce` 当时 `go build ./...` 0 error | 工作日志 2026-12-10 |
| 真实 Provider / PG / SIGTERM | 未验收，按既定口径登记为未具备外部条件 | 本文件验收门禁第 28 行 |

### 迁移归属审计：并非全部是领域归类

按 `git show --find-renames --find-copies` 对 step 14–18 逐个核对，结论是**分层处理，不是统一归类**：

| Step | 迁出对象 | 落点 | 判定 |
| --- | --- | --- | --- |
| 14 | 后台模型渠道、宿主设置 | `channeladmin/runtime_*`、`logicalmodel/runtime_*`、`storage/settingsapp`、`policysettings/secret|websearch`、`assets/adminstorage`、`hostupdate/admin`、`skills/defaults` | 真归类：语义 owns 明确，重命名相似度 51–98%，配套 handler 窄端口测试 |
| 15 | 电商、资源存储、内容生产 | `ecommerceagent/application`、`ecommercecatalog/application`、`assets/resource`、`drama/application_*`、`project/application`、`transcode` | 真归类：40+ 短剧文件按领域归位，新增 ports/contracts |
| 16 | task、provider 执行 | `task/application/*`、`provider/transport/*`、`tools/workflow/application`、`provider/text/geminicache` | 真归类：任务与渠道执行 owner 分离，VM3 五项门禁全绿 |
| 17 | agent runtime、canvas runtime | `agent/capabilitiesview|message|wake`、`canvas/agentadapter/{runops,mediaflow,canvasruntime}` | 真归类：83 个原文件按通用能力 / 画布适配拆分 |
| 18 | 最后 34 个 cloud agent 生产文件 + 597 个测试 | **双轨**：89 个新 owner 文件进 `internal/agent/{pi,context,budget,runlife}`；34 个 `cloud_agent_*.go` 与 `service.go` 以 R051–R090 相似度 rename 到 `cmd/server/bootstrap/`，测试统一改 `legacy_*_test.go` | **部分机械搬运**：`internal/app` 债务容器改名为 `cmd/server/bootstrap`，未逐项归入业务域 |

Step 18 的量化事实：删除 app 文件 635 个（生产 38 + 测试 597），其中 624 个被识别为 rename 且目标为 `cmd/server/bootstrap`。`bootstrap` 现有 198 个生产文件 / 35,344 行、599 个 `legacy_*_test.go`（step 18 当时快照；2026-12-11 实测 199 个非测试文件）。`app_shrink` 守卫只核对 `internal/app` 文件清单，**不校验迁入包是否语义归属正确**，因此"app=0"不能单独证明"逻辑已分门别类"。

另需注意：提交 `aba98d41e` 删除了 `fileLineLimit = 600` 与 `baseline.json` 中 15 条 `file_lines` 条目（含 step 18 搬入的两个 601 行文件），且同步改写 `AGENTS.md` 为"文件按功能职责组织、不设物理行数上限"。该改动消除了对搬运文件的硬性拆分压力，但使函数 120 行 / 复杂度 20 成为唯一残余代码体量门禁。

### 遗留风险

1. `cmd/server/bootstrap` 承接 35,344 行生产代码，其中 `cloud_agent_business.go`（572 行）、`cloud_agent_output_recovery.go`（574 行）、`cloud_agent_runtime.go`（601 行）等仍含业务规则而非纯装配；组合根与业务规则的边界尚未彻底收口。
2. 599 个测试集中到 `bootstrap` 包（前缀 `legacy_`），测试归属没有随业务域迁移。
3. 跨版本基线、真实 Provider / PG / SIGTERM 门禁尚未在具备条件的环境完成，Step 18 的完整退出条件仍未关闭。

