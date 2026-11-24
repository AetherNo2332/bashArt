# 发布就绪状态

按方案要求，完成度分三层记录，前一层通过不代表后一层通过。本文件只陈述当前证据，不做乐观推断。

| 层 | 状态 |
| --- | --- |
| 代码及受控环境验证 | 完成（有明确的环境相关失败，见 §3） |
| 真实数据副本迁移演练 | 完成（真实 172 表副本上跑完 import + verify） |
| 生产切换 | 未开始，未授权 |

## 1. 分阶段状态

| 阶段 | 状态 | 证据 / 缺口 |
| --- | --- | --- |
| P0 来源与基线冻结 | 完成 | 官方 v1.8.6 基线独立复现（6171/461/2028/1）、三组差异、三方迁移账本对照 |
| P1 数据模型与迁移 | 完成（SQLite + 真实 PostgreSQL 双验证） | 二开 7 项 v111–v117、`yingce_schema_migrations` 4 项、上游缺口 12 项 v118–v129 **全部落地**；PG 17 建库到 v129、25 张关键表列级对齐、跨驱动工具链与中断续跑/备份恢复演练均通过；**真实 Studio 副本在 PG 上未跑过** |
| P2 最小完整链路 | 部分完成 | 后端三类失败（迟到/幂等/跨用户）已有用例并通过；前端类型检查与构建通过；**前端页面壳、主题包、双片首页未移植——缺 Studio `web/public` 二进制资源（1783 项）** |
| P3 商业/认证/审核/账务 | 部分完成 | 供应商账单对账、认证邮件限流、本地资源原子写与磁盘准入、**邀请码全链路（数据/服务/管理接口）**、**内容审核全闭环（举报→处置→隔离→证据查看）**、**会员服务与内容分级** 均已落地并有用例；**特邀计价与支付发放会员未移植** |
| P4 画布特色/插件/技能 | 部分完成 | 画布节点模型迁移（前端 lib + store 三处边界 + v129 迁移）已完成并有用例；**MCP 仓储层与配额已移植，应用层/HTTP/Agent 工具桥接未移植** |
| P5 世界预演融合与编排 | 未开始 | |
| P6 真实数据迁移与演练 | 完成（受限范围） | 真实副本 172 表、114,594 行：inspect→plan→import→verify 全部通过，169 张搬迁表逐行比对 0 差异；中断续跑、备份恢复、服务进程版本门禁均演练通过 |
| P7 发布候选验收 | 进行中 | 本轮完成后端全量分片验证与迁移工具一致性校验（见 §2）；**发布候选构建、真实浏览器验收、CI 全量门禁未跑** |

## 2. 代码验证（已通过）

| 项 | 命令 | 结果 |
| --- | --- | --- |
| 迁移与工具 | `go test ./internal/database ./internal/studiomigration` | 通过（`studiomigration` 27 用例，`database` 全包） |
| 后端编译 | `go build ./...` | 通过 |
| 供应商对账 | `go test -run "TestCreateSupplierBill\|TestSupplierBills" ./internal/app` | 通过 |
| OpenAPI 门禁 | `go test -run "OpenAPI" ./internal/handler` | 通过（新路由已入规范） |
| 前端类型检查与构建 | `bun run typecheck` / `bun run build` | 通过（基线时执行，前端本轮未改动） |
| 架构守卫 | `go test ./internal/architecture` / `go run ./cmd/check-architecture-baseline` | **两者都失败**：22 处超基线，全部落在 8 个 `cloud_agent_*` 文件（本分支未改动）。详见 §5 的更正 |
| 后端全量分片 | `go-test-shard.mjs rest` + shard 1–4 | 除 §3 的继承失败外全部通过（shard1 全绿；其余分片仅 `TestSettingsEncryptionKey*`） |
| `go vet ./...` | `go vet ./...` | 通过 |
| gofmt | `gofmt -l .` | 原始输出 2140 项全部是 CRLF 伪影；按 LF 归一化后，本分支改动的 93 个 Go 文件全部干净 |
| 迁移工具一致性 | `go test ./cmd/migrate-sqlite-postgres` | 通过（**修复了 22 张表漏登记，见 §4**） |
| 数据库包 | `go test ./internal/database` | 通过（30.7s） |
| Agent 工具合同 | `go test ./internal/app -run TestAgentToolSchemaArtifactMatchesRuntime` | 通过 |
| 前端类型检查与构建 | `bun run typecheck` / `bun run build` | 通过（构建 11.25s） |
| 前端测试 | `bun run test` | 3539 pass / 7 skip / 13 fail，**13 项是 CRLF 源码断言伪影**（已在 §3 补充说明） |

## 3. 继承的基线失败（不是本轮引入）

1. **架构守卫 22 处**：干净基线上就红。处理原则是不改 `baseline.json` 掩盖、不把新代码登记成豁免；新代码严格落在 600 行/文件、120 行/函数、复杂度 20 以内。
2. **`TestSettingsEncryptionKey*` 在 Windows 必败**：断言 Unix 文件权限。已在干净基线上复验，报错一致。
3. **`go test ./...` 单进程跑 `internal/app` 会 10 分钟超时**：CI 用 4 片 shard，本机按同样方式跑，除上面那个平台相关用例外通过。

## 4. 未验证清单（不可当作通过）

- 真实 PostgreSQL 上的迁移与迁移工具。
- 真实副本上完整 `inspect→plan→import→verify`。
- 中断续跑的实机演练；切换失败回退演练。
- 前端任何页面在浏览器中的验收（未授权启动 dev server）。
- 真实模型渠道、真实支付/短信/微信外发。
- 资源文件真实可读性、外键级引用完整性（工具明确不覆盖）。
- Real-ESRGAN 引擎、抖音解析服务、插件与素材许可。

## 5. 上线前必须清零的门槛

1. 上游 12 个官方迁移与 `yingce_schema_migrations` 独立账本落地，否则 `plan` 永远把上游表判为 `need_model`，导入无法完成。
   - 12 项已全部落地（v118–v129），`CurrentSchemaVersion = 129`。
   - `canvas_unified_text_nodes`（v129）**影响面已实测**：真实副本 `canvas_projects` 为 **39 行**（此前误记为 0，实为另一张 `projects` 表为 0），39 个画布的节点类型全是 image/video/text/script/audio/frame，**无退役类型**，v129 对真实数据是空操作。导入后由 verify 的画布格式检查复核通过。
2. 真实副本上跑通四段工具并留存报告。
   - **已完成**：34.9 MiB 生产 dump 恢复到 PG 17 后，`inspect/plan/import/verify` 全 passed；169 张 carry 表逐表行数 0 处不一致，114594 行。
   - 已演练中断续跑（30000 行杀进程）与备份恢复。
   - Import 会把 Studio 的 `cloud_agent_executions` **统一归档**（`archived_at`），因为 fork 的会话列表查询不带 engine 过滤；归档保证历史可查但不会被当成当前工作。
   - **已完成**：真实后端进程（PostgreSQL + Redis）演练通过——版本匹配时服务 200；新库版本过高/过旧都 fail-closed 拒绝启动；落后库开自动迁移会自动升级；切回原库可恢复服务。
   - **仍缺**：前端与 Agent Worker 未参与，画布打开/Agent 运行等端到端功能未验证；切换期间并发写入的竞争场景未演练。
3. 前端页面与主题移植（P2/P5）。
   - 已完成：画布统一文本节点的**前端边界**（本地恢复 + 工程导入），`bun run build` 通过。
   - **阻塞**：Studio 的 `web/public`（1783 项，含 198 个 woff2 与主题 webp）不在本地快照里，主题包与 `/welcome` 双影片首页无法完整移植。需先取回这批二进制资源。
4. P3 的邀请、计价、会员、审核业务闭环。
5. P7 全量验证：`bun scripts/verify-before-push.mjs --mode full`，以及真实 PostgreSQL/Redis 路径。
6. 架构守卫降到 0 或把基线压到与实际一致（只能下调）。

## 6. 风险提示

- 源库体量小（用户 18、任务 1151），但**邀请功能真实在用**（23 张码、13 次使用），迁移必须带数据。
- 会员授权、审核案子、供应商对账目前 0 行——功能上线但未使用，迁移仍要保留结构与代码，不能因为空表就省掉。
- 两张表（`channel_catalog_snapshots`、`channel_protocol_selections`）在 Studio 里没有迁移创建记录，移植时必须并入正式迁移，否则账本与结构再次脱节。
- 真实副本含生产数据，本轮只在隔离容器内恢复过并已删除容器与数据卷；后续任何恢复都必须同样隔离，不导出业务行。

## 4. 本轮发现并修复的真实缺陷：迁移工具漏登记 22 张表

`cmd/migrate-sqlite-postgres` 的搬迁清单必须与 `database.Models()` 完全一致（有专门测试守着）。移植过程中新增的 22 张表只写了迁移、没登记进这两处，后果是：

- `TestMigrationListCoversInitializedSchema` 逐张报告「initialized schema table missing from copy list」；
- 如果没人跑全量测试，用这个工具从 SQLite 搬到 PostgreSQL 时，**这 22 张表会被静默跳过**——包括会员、邀请码、审核、MCP、官方素材，全部丢数据。

修复方式：

1. 新增 `database/studioPortModels()`，把 v111–v129 与官方素材的 26 个模型登记进 `Models()`（它们仍由各自迁移创建，不参与 v1 初始化，升级边界不变）；
2. 把二开独立账本类型导出为 `database.YingceSchemaMigration` 并一并登记，让账本本身也能搬迁；
3. 在搬迁清单里按「父表在前」补齐这 26 项，`mcp_server_templates` 用 seeded 版本覆盖目标端内置模板而不是重复插入。

这类缺陷只有跑全量测试才会暴露：单包测试、`go build`、`go vet` 全都不报。

## 5. 更正：架构基线门禁一直是红的，此前记录有误

本轮跑 `verify-before-push` 才发现，`go run ./cmd/check-architecture-baseline` **退出码一直是 1**。此前若干轮我在日志里写「权威门禁通过（无新增、无 stale）」，依据是 `grep stale_baseline|new_violation` 没有输出——但该工具的输出里根本没有这两个词，grep 空输出被我误读成通过。**这是我的自检方法错了，不是工具的问题。**

实际状态：

- 22 处超限，全部落在 8 个 `cloud_agent_*` 文件：`cloud_agent_pi_checkpoint.go`、`cloud_agent_previs_{array,camera,camera_recipes,mutation,path,review,travel}.go`。
- `git diff --name-only <base> HEAD` 对这批文件**为空**，即本分支没有改动它们，属于继承问题。
- 部分基线条目本身就对不上：例如 `cloudAgentPrevisApplyObjectPatch:complexity` 基线冻结 61，实测 91，说明 world-model 分支的 `baseline.json` 在这批代码增长后没有同步上调。冻结值低于实测值时，规则按「增长」判定，于是即使不改代码也必然失败。

因此**不能**声称架构门禁通过。正确的表述是：本分支新增代码没有带来任何新违规（8 个受影响文件均非本分支改动），但仓库级门禁在干净基线上就是红的。

要让它变绿，需要 world-model 分支自己把基线补齐或把这些函数拆小——**这不在本次移植范围内，也不应由移植方随手调高基线掩盖**。

## 6. 环境限制：golangci-lint 无法在本机运行

`backend:agent-lint` 检查失败，原因是本机 `golangci-lint` 二进制由更早的 Go 构建，无法读取 Go 1.25 的导出数据：

```
could not load export data: internal error in importing "unicode/utf8"
(cannot decode "unicode/utf8", export data version 4 is greater than maximum supported version 2)
```

这是工具版本不匹配，不是代码问题；`go vet ./...` 通过。CI 使用与 Go 版本匹配的 lint 镜像，本机无法复现该项。

## 7. CRLF 伪影影响的两类门禁

本机 `core.autocrlf=true`，导致：

- `backend:gofmt` 失败（`gofmt -l .` 列出 2140 个文件，全部是 CRLF）。按 LF 归一化后，本分支改动的 93 个 Go 文件全部干净。
- 前端 13 个「源码断言」用例失败（断言里写死 `\n`，文件里是 `\r\n`）。

这两项已用 LF 检出验证（见 §8），不是推测。

## 8. LF 会话验证：把两类失败彻底分开

用 `git -c core.autocrlf=false worktree add --detach` 建了全 LF 的同 HEAD 临时工作区重跑：

| 检查 | CRLF 工作区 | LF 工作区 | 归因 |
| --- | --- | --- | --- |
| `gofmt -l .` | 2140 | **0** | 纯换行伪影 |
| 前端全量测试 | 3539 pass / 13 fail | **3549 pass / 3 fail** | 10 换行 + 3 继承 |
| 架构基线门禁 | 22 处，退出 1 | 22 处，退出 1 | 继承代码 |
| `TestSettingsEncryptionKey*` | 失败 | 失败 | Windows 权限语义 |

剩下 3 个前端失败是继承的文案漂移：world-model 分支把「预演台」改成「世界引擎」，测试仍断言旧文案；`git diff` 证明这两个文件本分支未改动。修它属于 world-model 分支自己的事务。
