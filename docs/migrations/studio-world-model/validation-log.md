# 验证日志

按阶段记录实际执行的命令、退出状态和结论。未执行的项单独列出原因，不写成通过。机读日志在 `.local/studio-world-model-evidence/logs/`（Git 忽略）。本文件随阶段推进追加，不覆盖历史结论。

## 阶段状态

| 阶段 | 状态 | 说明 |
| --- | --- | --- |
| P0 来源与基线冻结 | 完成（含 2 项继承失败登记） | 见下 |
| P1 数据模型与迁移 | 进行中 | 见「P1」小节 |
| P2 最小完整链路 | 未开始 | |
| P3 商业/认证/审核/账务 | 未开始 | |
| P4 画布特色/插件/技能 | 未开始 | |
| P5 世界预演融合与编排 | 未开始 | |
| P6 真实数据迁移与演练 | 阻塞（无数据副本） | |
| P7 发布候选验收 | 未开始 | |

## P0

工作区：`previs-world-4ai/.local/worktrees/studio-world-model-port`，分支 `codex/studio-world-model-port`，基线 `0fa00589e412964f0d67a8dc9e585f453d56f51f`。工作区创建时无已跟踪修改。

| # | 检查 | 命令 | 退出码 | 结果 |
| --- | --- | --- | --- | --- |
| P0-1 | 远端 refs 核对 | `git ls-remote canvas4ai world-model main` | 0 | `world-model` = `0fa00589e`（与交接一致），`main` = `036b9190e` |
| P0-2 | 隔离工作区创建 | `git worktree add ... -b codex/studio-world-model-port 0fa00589e` | 0 | 新分支指向固定 SHA，未触碰主工作区 |
| P0-3 | 官方基线复现（v1.8.6） | `zip_vs_tag.py --tree v1.8.6` | 0 | 6171 相同 / 461 修改 / 2028 新增 / 1 删除，与交付方自述完全一致 |
| P0-4 | 基线反向校验（v1.8.7） | `zip_vs_tag.py --tree v1.8.7` | 0 | 5865 / 767 / 2028 / 80，与自述「767 改 / 80 缺失」一致 → 基线确为 v1.8.6 |
| P0-5 | 三组差异分类 | `three_way.py` | 0 | 11 965 条路径分类完成，见 `source-baseline.md` §5.3 |
| P0-6 | 迁移账本三方对照 | `migrations.py` | 0 | 官方 103/v105 + yingce 4；Studio 108/v110 + yingce 4；目标 94/v110、无 yingce |
| P0-7 | OpenAPI 差异 | `openapi_paths.py` ×2 | 0 | 官方↔Studio 218/218 全同；官方↔目标 140 共享 / 78 仅官方 / 127 仅目标 |
| P0-8 | 路由片段差异 | `route_diff.py` ×2 | 0 | 官方↔Studio 682/710，仅 Studio 28；官方↔目标 593 共享 / 89 仅官方 / 67 仅目标 |
| P0-9 | 功能矩阵生成与路径校验 | `feature_matrix.py` | 0 | 53 行，全部 source/target 路径按真实文件系统校验通过 |
| P0-10 | 后端编译 | `cd backend && go build ./...` | 0 | 通过 |
| P0-11 | 前端依赖 | `cd web && bun install --frozen-lockfile` | 0 | 1450 包，139s |
| P0-12 | 前端类型检查 | `cd web && bun run typecheck` | 0 | 通过 |
| P0-13 | 前端构建 | `cd web && bun run build` | 0 | 通过 |
| P0-14 | 架构守卫 | `cd backend && go test -count=1 ./internal/architecture` | **1** | **继承失败**：22 处超基线，见下 |
| P0-15 | gofmt | `cd backend && gofmt -l .` | 0 | 报 2164 个文件，**经抽样确认为 CRLF 检出产物，非分支缺陷**，见下 |
| P0-16 | 后端全量测试 | `cd backend && go test ./...` | 见下 | 见下 |
| P0-17 | 验证计划 | `bun scripts/verify-before-push.mjs --base 0fa00589e --mode full --plan-only` | 0 | 计划含 web/后端四片/gofmt/vet/架构基线/工具合同/agent/docs/部署命令/真实 smoke |

### P0-14 架构守卫：继承失败（22 处）

在**没有任何本地改动**的工作区上执行即失败。失败分布：`complexity>20` 12 处、`func>120 行` 8 处、`file>600 行` 2 处，全部位于 `backend/internal/app/cloud_agent_previs_*.go`、`cloud_agent_pi_checkpoint.go`。

典型：`cloud_agent_previs_mutation.go:cloudAgentPrevisApplyObjectPatch:complexity` 实测 91，`baseline.json` 冻结值 61；`...:cloudAgentPrevisApplyPatchOperation:lines` 实测 502，冻结 405；`cloud_agent_previs_mutation.go` 文件 2134 行，冻结 1701。

结论：**这是 world-model 分支自身已经红的门禁**，不是本次改动引起。本轮不通过修改 `baseline.json` 掩盖，也不会把新代码的违规登记为基线；新增代码必须落在上限内（600 行/文件、120 行/函数、复杂度 20）。完整输出：`logs/architecture.log`。

### P0-15 gofmt：CRLF 检出产物

`gofmt -l .` 在 `core.autocrlf=true` 的工作区报告 2164 个文件。抽样 60 个文件做 CRLF→LF 归一后用 `gofmt -l` 复检：**60/60 干净**。同时 `git status` 干净、`git hash-object` 与 HEAD blob 一致，说明只是检出表示差异，CI（Linux/LF）不受影响。

结论：本地不能把 `gofmt -l` 直接当作格式化证据。后续改动的格式化结论以「归一后 gofmt 干净」为准，并在推送前由 `verify-before-push.mjs` 在干净检出上复验。

### P0-16 后端全量测试

见「P1」前的补充记录（本轮执行时间较长，结果写在本节末尾的「后端全量测试结果」）。

### P0 未执行项

| 项 | 原因 |
| --- | --- |
| 真实 Studio UI 截图基线（首页/创作台/画布/Agent/作品查看器/后台/移动端） | 需要运行 Studio 全栈（数据库、渠道、账号）与真实浏览器会话；本轮无启动授权，也没有可用账号/渠道。不伪造截图 |
| Chrome E2E（`test:previs:e2e`） | 需要安装浏览器与预演台依赖；留到 P5 |
| `agent/` Worker 测试（`npm ci --ignore-scripts && npm test`） | 留到 P2（Agent 链路阶段） |
| 真实模型渠道验收 | 无渠道凭据，未授权外发 |
| 真实支付/短信/支付宝/微信外发 | 未授权外发 |
| 真实 Studio 数据库副本 | 无可访问副本；P6 阻塞 |
| `docs/` 站点构建 | 本轮未改文档站内容，留到文档同步时执行 |

## P1

（推进中，结论在下一次追加时写入）

## 后端全量测试结果

（`go test ./...` 完成时追加）
