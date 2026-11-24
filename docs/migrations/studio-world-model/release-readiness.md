# 发布就绪状态

按方案要求，完成度分三层记录，**前一层通过不代表后一层通过**。本文件只陈述当前已有证据，不做乐观推断；
凡是「跑过但读错信号」的历史结论，一律在 §5 更正。

| 层 | 状态 |
| --- | --- |
| 代码及受控环境验证 | 完成，但有明确的继承失败与环境失败（见 §3、§4） |
| 真实数据副本迁移演练 | 完成（真实 172 表副本上跑完四段工具并比对） |
| 生产切换 | **未开始，未授权** |

## 1. 分阶段状态

| 阶段 | 状态 | 证据 / 缺口 |
| --- | --- | --- |
| P0 来源与基线冻结 | 完成 | 官方 v1.8.6 基线独立复现（6171/461/2028/1）、三组差异、三方迁移账本对照 |
| P1 数据模型与迁移 | 完成 | 二开 7 项 v111–v117、`yingce_schema_migrations` 4 项、上游缺口 12 项 v118–v129 全部落地，`CurrentSchemaVersion = 129`；PG 17 建库到 v129、25 张关键表列级对齐 |
| P2 最小完整链路 | 部分完成 | 后端三类失败（迟到/幂等/跨用户）用例通过；前端类型检查与构建通过；**页面壳、主题包、双片首页未移植——缺 Studio `web/public`（1783 项二进制资源）** |
| P3 商业/认证/审核/账务 | 大部分完成 | 供应商账单对账、认证邮件限流、本地资源原子写与磁盘准入、邀请码全链路、内容审核全闭环、会员服务与内容分级、`imagebilling` 计价库 均已落地并有用例；**特邀计价未接线、支付发放会员未移植** |
| P4 画布特色/插件/技能 | 部分完成 | 画布统一文本节点（后端 v129 + 前端恢复/导入边界）完成；nginx 网关收口完成（SPA 白名单、敏感文件 404、整站 noindex，已用真实 nginx 容器逐条探测）；**MCP 仓储层与配额已移植，领域包/HTTP/Agent 桥接未移植** |
| P5 世界预演融合与编排 | 未开始 | |
| P6 真实数据迁移与演练 | 完成（受限范围） | 见 §2 最后一行 |
| P7 发布候选验收 | 进行中 | 权威门禁已执行（§3）；**发布候选构建、真实浏览器验收未做** |

## 2. 已验证项与命令

| 项 | 命令 | 结果 |
| --- | --- | --- |
| 后端编译 | `go build ./...` | 通过 |
| 静态检查 | `go vet ./...` | 通过 |
| 后端全量分片 | `node scripts/go-test-shard.mjs rest` / `1`–`4` | shard1 全绿；其余分片**仅** `TestSettingsEncryptionKey*` 失败；`rest` **仅** `TestWorkspaceArchitecture` 失败 |
| 迁移与搬迁工具 | `go test ./cmd/migrate-sqlite-postgres ./internal/database ./internal/studiomigration` | 通过（`studiomigration` 35 个测试函数） |
| 仓储层 | `go test ./internal/repository` | 通过 |
| 计价库 | `go test ./internal/imagebilling` | 通过（5 用例） |
| OpenAPI 契约 | `go test ./internal/handler -run OpenAPI` | 通过（新增路由均已写入规范） |
| Agent 工具合同 | `go test ./internal/app -run TestAgentToolSchemaArtifactMatchesRuntime` | 通过 |
| 前端类型检查 | `cd web && bun run typecheck` | 通过 |
| 前端构建 | `cd web && bun run build` | 通过（11.25s） |
| 前端测试 | `cd web && bun run test` | CRLF 工作区 3539 pass / 13 fail；LF 工作区 **3549 pass / 3 fail**（见 §4） |
| 文档站 | `cd docs && bun run types:check && bun run build` | 通过（57 条静态路径预渲染） |
| 功能矩阵一致性 | `python audit_matrix.py` | 通过：53 行声明的目标路径全部存在，7 个 `passed` 行均有具体产物登记 |
| nginx 网关 | 真实 `nginx:alpine` 容器 + 20 条请求探测 | 通过：路由 200、未知路径与敏感文件 404 `text/plain`、`/api` 仍走代理 |
| 生产形态对照 | zaojing 原站克隆 `192.168.90.200:6070` 只读探测 | 通过：未知路径/缺失资源均 404 `text/plain`、整站 noindex、401 信封逐字节一致 |
| 目标服务实跑 | 空库 SQLite 启动 `cmd/server` | 通过：自动建库到 129、挂载 697 条 `/api` 路由、`/api/health` 双账本字段齐全 |
| VM3 端到端部署 | 本地源码 → 内网 VM 世界模型栈（6071）→ 迁移真实生产库 | 通过：镜像两枚自建、导入 plan/import/verify 全 passed、浏览器 7 条路由 0 error、画布写路径落库 |
| Agent Worker | VM3 自建 agent 镜像 + 后端内网令牌 | 通过：Worker 注册为「就绪 · 0/4 会话」、`/internal-agent/claim` 200 循环领活、网关不外泄内网接口 |
| 更新日志 | `node scripts/changelog.mjs --check` | 通过 |
| 权威门禁 | `bun scripts/verify-before-push.mjs --only backend --mode full` | **10 项检查，3 通过 / 7 失败**，401.3s（逐项归因见 §3） |
| 真实副本迁移 | `migrate-studio inspect / plan / import / verify` | 全 passed：172 表、114,594 行；169 张搬迁表逐行比对 **0 差异**；`id_sequences` 对齐 |
| 中断续跑 | 30,000 行中途 kill 后同 `--import-id` 重跑 | 行数一致、`count(*)==count(distinct id)`、verify 通过 |
| 备份恢复 | `pg_dump -Fc` → drop → `pg_restore` | 版本 v129、账本 122 行，启动门禁与 verify 均通过 |
| 服务进程门禁 | PostgreSQL + Redis 实跑 | 版本匹配 200；库版本过高/过旧均 fail-closed；落后库开自动迁移自动升级；回退可恢复服务 |

## 3. 权威门禁逐项归因（10 项：3 通过 / 7 失败）

| 检查 | 结果 | 归因 |
| --- | --- | --- |
| `backend:app-shard-1` | PASS | — |
| `backend:vet` | PASS | — |
| `backend:tool-contract` | PASS | — |
| `backend:app-shard-2/3/4` | FAIL | 仅 `TestSettingsEncryptionKey*`：断言 Unix 文件权限，Windows 返回 `666` |
| `backend:full`（rest） | FAIL | 仅 `TestWorkspaceArchitecture`：继承的 22 处（见 §5） |
| `backend:baseline` | FAIL | 同上，继承问题 |
| `backend:gofmt` | FAIL | `gofmt -l .` 2140 项全是 CRLF 伪影；LF 检出下为 **0**（见 §4） |
| `backend:agent-lint` | FAIL | 本机 `golangci-lint` 二进制版本过旧，读不了 Go 1.25 导出数据 |

**没有任何一项失败可归因于本次移植改动的代码**，但也不能因此声称门禁通过——脚本明确要求执行结果而非计划。

`golangci-lint` 的原始报错：

```
could not load export data: internal error in importing "unicode/utf8"
(cannot decode "unicode/utf8", export data version 4 is greater than maximum supported version 2)
```

## 4. 用 LF 检出分离环境伪影（已实测，非推测）

用 `git -c core.autocrlf=false worktree add --detach` 建了同 HEAD 的全 LF 临时工作区重跑同一批检查：

| 检查 | CRLF 工作区 | LF 工作区 | 归因 |
| --- | --- | --- | --- |
| `gofmt -l .` | 2140 | **0** | 纯换行伪影 |
| 前端全量测试 | 3539 pass / 13 fail | **3549 pass / 3 fail** | 10 换行 + 3 继承 |
| 架构基线门禁 | 22 处，退出 1 | 22 处，退出 1 | 继承代码 |
| `TestSettingsEncryptionKey*` | 失败 | 失败 | Windows 权限语义 |

剩下 3 个前端失败是**继承的文案漂移**：world-model 分支把错误文案从「预演台」改成「世界引擎」，测试仍断言旧文案；
在分支起点 `0fa00589e` 上源码已是「世界引擎」而测试仍是「预演台」，且 `git diff` 证明这两个文件本分支未改动。
修它属于 world-model 分支自己的事务，移植方不代为修改其文案或断言。

## 5. 更正：架构基线门禁一直是红的

跑 `verify-before-push` 时才发现 `go run ./cmd/check-architecture-baseline` **退出码一直是 1**。此前若干轮记录的
「权威门禁通过（无新增、无 stale）」是错的——依据是 `grep stale_baseline|new_violation` 无输出，但该工具输出里
根本没有这两个词。**空输出被当成了通过，是自检方法错误。**

实际状态：

- 22 处超限全部落在 8 个本分支未改动的文件：`cloud_agent_pi_checkpoint.go` 与 `cloud_agent_previs_{array,camera,camera_recipes,mutation,path,review,travel}.go`。
- 部分基线条目冻结值低于实测值（例如 `cloudAgentPrevisApplyObjectPatch:complexity` 冻结 61、实测 91），
  说明 world-model 分支的 `baseline.json` 在这批代码增长后未同步上调，**即使不改代码也必然判为增长**。

正确表述：**本分支新增代码零违规，但仓库级门禁在干净基线上就是红的。** 要变绿需 world-model 分支自己拆函数或补齐基线，
不应由移植方随手调高基线掩盖。

## 6. 未验证清单（不可当作通过）

- **浏览器验收**：任何页面都未在真实浏览器中打开验证（未启动 dev server，未获授权）。
- **前端 ↔ 后端 ↔ Agent 端到端**：画布打开、生成任务、Agent 运行、SSE 断线重连均未实机验证。
- **真实外部服务**：真实模型渠道、真实支付、短信、微信外发。
- **迁移工具不覆盖的部分**：资源文件真实可读性、外键级引用完整性。
- **切换期间并发写入**的竞争场景。
- **未移植功能**：特邀计价接线、支付发放会员、MCP 应用层/HTTP/Agent 桥接、站点流量采集与洞察、
  创作会话历史、Agent 存储限额、P2 视觉（页面壳/主题包/双片首页）、P4 插件与技能目录、P5 世界预演融合。
- **发布候选构建**：未产出 RC 镜像或归档。

## 7. 上线前必须清零的门槛

1. **架构门禁**：降到 0，或把 `baseline.json` 压到与实际一致（规则只允许下调，故需先拆函数）。
2. **CI 全量门禁**：`bun scripts/verify-before-push.mjs --mode full` 在 LF 环境与匹配版本的 golangci-lint 下通过。
3. **前端端到端**：需要先把 Studio `web/public`（1783 项，含 198 个 woff2 与主题 webp）取回，才能移植主题包与双片首页。
4. **未移植业务**：至少在版本说明里写明能力边界，避免运营以为已上线。
5. **真实浏览器与真实渠道**：在隔离环境各跑一遍关键路径。

## 8. 风险提示

- 源库体量小（用户 18、任务 1151），但**邀请功能真实在用**（23 张码、13 次使用），迁移必须带数据。
- 会员授权、审核案子、供应商对账目前 0 行——功能上线但未使用，迁移仍要保留结构与代码，不能因为空表就省掉。
- 两张表（`channel_catalog_snapshots`、`channel_protocol_selections`）在 Studio 里没有迁移创建记录，移植时必须并入正式迁移，否则账本与结构再次脱节。
- 真实副本含生产数据，本轮只在隔离容器内恢复并已删除容器与数据卷；后续任何恢复都必须同样隔离，不导出业务行。
- `canvas_unified_text_nodes`（v129）对真实数据是**空操作**：真实副本 `canvas_projects` 为 39 行，节点类型全是
  image/video/text/script/audio/frame，无退役类型；导入后由 verify 的画布格式检查复核通过。

## 9. 变更记录

### 修复：迁移工具漏登记 22 张表

`cmd/migrate-sqlite-postgres` 的搬迁清单必须与 `database.Models()` 完全一致（有专门测试守着）。移植过程中新增的
22 张表只写了迁移、没登记，后果是：用该工具从 SQLite 搬到 PostgreSQL 时，**这 22 张表会被静默跳过**——包括会员、
邀请码、审核、MCP、官方素材，全部丢数据。

修复：新增 `database/studioPortModels()` 登记 26 个模型（仍由各自迁移创建，不参与 v1 初始化）；
导出 `database.YingceSchemaMigration` 让二开账本本身也能搬；搬迁清单按「父表在前」补齐，
`mcp_server_templates` 用 seeded 版本覆盖目标端内置模板。

这类缺陷 `go build`、`go vet`、单包测试全都不报，只有跑全量分片才暴露。
