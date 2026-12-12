# PR #9 Step 16：任务与 Provider 执行领域抽取

> **现状校正（2026-12-11）**：本文是 Step 16 的施工记录，「`internal/app` 从 168 收紧至 119」是当时快照。
> `internal/app` 已于 step 18（`9aada8da2`）整体删除；本批迁出的规则现在 `internal/task/{application,runtime,canvasbinding}` 与 `internal/provider/{bailian,legacymedia,text,transport,videoprocessing}`。
> 「task 归 app 编排」已失效：task 是 capability 包，`taskadapters/{canvas,drama,ecommerce,shortplay,taskcenter,workergrant}` 承载各消费域绑定。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

## 范围与目标

沿用 `codex/composition-guard-wiring` 工作树，以 Step 15 提交 `1d81b76cf490b83778cb31e690f827948c6ebbc3` 为起点。迁出 49 个非 Agent / Service 生产文件，使 `internal/app` 从 168 个收紧至 119 个（当时快照；该目录已于 step 18 删除）；handler 具体 Service 依赖继续为 0。本批只做本地提交，不 push。

| 原 app 文件组 | 数量 | 规则与状态归属 |
| --- | ---: | --- |
| task_* | 18 | `internal/task/application`：提交、准入、执行、取消、终态及媒体恢复 |
| provider* | 16 | `internal/provider/transport`、`internal/provider/text/geminicache`、任务恢复与渠道目录能力 |
| workflow_* | 3 | `internal/tools/workflow/application` |
| text_* | 3 | `internal/task/application` 重放、`internal/provider/text` 事件发布与 wire 校验 |
| eagle* | 2 | `internal/assets/library/application` |
| asset_library / auth_profile / generation_engine / plugin_management / runninghub_management / system_proxy_protocol / user_groups | 7 | 资源库、身份、生成、插件、Provider 代理及模型访问所属能力 |

具体迁出文件清单可由 `git diff --diff-filter=D --name-only 1d81b76cf -- backend/internal/app` 获取。剩余 119 个文件为 cloud_agent 97、agent 20、service 2；后续 Step 17/18 继续迁出。

## 组合与边界

`cmd/server` 构造领域实例并提供仓储、事务、生成引擎、媒体摄取、缓存及取消端口。配置好的根仓储保留画布通知与结构化写入配额钩子；事务适配只使用传入的事务仓储，不创建部分 Service 副本。

- 公开任务意图使用强类型字段和 `json.RawMessage`；进程内授权、控制绑定、准备结果和提交回调通过独立端口传递。
- 任务与订单、平台提交、业务绑定同事务写入。终态项目素材登记与恢复输出登记使用保存终态时提供的同一事务；状态及租约 CAS 仍由仓储执行。
- Worker、终态与取消流程共用配置好的计费协调器。取消注册表属于任务 Runtime；任务、媒体恢复与生成执行使用同一套已注入实例。
- 事务模型访问从事务读取用户、分组和渠道，使用独立事务缓存与 normalizer；不回流根 TaskApplication 的选择回调。
- 实际媒体网络读取、鉴权作用域和图片读取属于 `assets.MediaIngestor`；任务媒体层负责暂存、配额、checkpoint 和恢复状态。
- 生成和文本调用保留执行抑制、普通文本发布与 Agent 流式 CAS 路径。构造时缺少依赖或遇到 typed nil 时拒绝执行。
- `internal/service` 对应别名翻指新 owner；`app/service.go` 删除已迁出的状态和初始化，仅保留剩余 Agent 消费所需的兼容入口与宿主状态。

## 守卫与验收纪律

app 文件清单 168 → 119；handler allowances 保持 0；普通架构额度删除 20 条（262 → 242），vision 文件额度 1028 → 990，价格层迁移命令文件额度 675 → 653。未增加或转移额度，未放宽 `untyped_protocol_map`、O3 或媒体边界规则。

本批所有 Go 格式化、类型检查、vet、构建与测试均在 VM3 执行。提交前 server 构建、跨版本架构扫描及全仓 `go vet -p 4 ./...` 均已通过；旧测试构造点及维护命令已完成类型适配，预检不代表最终提交通过。

本地提交后，在该提交执行改动文件 gofmt 核验、architecture/check-architecture-baseline 测试、`check-architecture-baseline --base origin/main`、`go vet -p 4 ./...`、`go build -p 4 ./...`。最终结果及日志随协调回执提供；业务测试与 PostgreSQL/SIGTERM 验收按当前要求统一留到 Step 18。

## VM3 实测记录

实现提交：`7ca34355d265256cc2fe1518d07381ca796a05a7`。VM3 隔离目录 `/dev/shm/pr9-composition-guard-20261209/repo`，全部命令在其 `backend` 中执行，并发限制为 4。

| 检查 | 结果 | 实测耗时 |
| --- | --- | --- |
| 本批改动 Go 文件 `gofmt -l` | exit 0，输出为空 | 0.309s |
| `go test -p 4 -count=1 ./internal/architecture/... ./cmd/check-architecture-baseline/...` | exit 0 | 包内分别 4.833s / 0.276s；命令 5.165s |
| `go run ./cmd/check-architecture-baseline --base origin/main` | exit 0，额度不变或减少 | 6.025s |
| `go vet -p 4 ./...` | exit 0 | 7.552s |
| `go build -p 4 ./...` | exit 0 | 81.018s |

日志位于 VM3 `/dev/shm/pr9-composition-guard-20261209/logs/step16-7ca34355d-*.log`。回填文档的最终提交再执行同套检查，最终 HEAD 与结果由本批协调回执记录。未执行测试二进制的编译排错不计为业务回归通过。
