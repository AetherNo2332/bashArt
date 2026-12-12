# 验证与推送执行手册

> 本文件是 AGENTS.md §8「验证纪律」与「推送前验证」的完整口径：全部命令、脚本行为、执行顺序与交付记录要求。
> 规范以 AGENTS.md §8 的摘要为准；需要细节、命令或失败处置时读本文件。
> 迁移自 AGENTS.md（2026-12-11），原 §8 保留摘要与指针。

---

## 8. 验证纪律

项目当前默认不自动运行语法检查、类型检查、测试或构建（推送前例外，见下方「推送前验证」）。用户明确要求验证，或改动风险需要验证时，按范围选择最小充分命令，并在交付中如实记录：

- 前端：`cd web && bun run build`；专项测试用 `bun test ...`。UI 退场规则用 `bun run lint`（只禁 antd Empty 和静态 `Modal.confirm`，不是风格检查）。
- 后端：`cd backend && go test ./...`；涉及 PostgreSQL、资源、任务或权限时补对应集成/冒烟路径。
- 后端架构守卫：`cd backend && go test -count=1 ./internal/architecture`；拆分或简化后端代码后按失败信息下调或删除 `baseline.json` 对应条目，不新增条目。
- Agent Worker：`cd agent && npm ci --ignore-scripts && npm test`；改工具合同时补 `go test ./cmd/server/bootstrap -run 'TestAgentToolSchemaArtifactMatchesRuntime' -count=1`（原文写 `./internal/app`，该目录已删除，测试现位于 `backend/cmd/server/bootstrap`）。CI 的 backend-rest 分区也构建同版本 Worker，Wake Event 的 SQLite、真实 PostgreSQL 默认通知、单 listener 和 poll/notify 恢复测试必须实际通过，不得以缺 DSN 或 Worker 构建产物跳过。
- 部署脚本：`python -B -m unittest scripts.test_production_deployment scripts.test_agent_parity_container_commands scripts.test_production_agent_smoke scripts.test_install_agent_worker_id` 只检查隔离命令、配置和身份边界；真实跨进程入口是 `scripts/verify-production-agent-smoke.py`。运行容器前检查项目、挂载、端口和数据范围，不能把静态检查当成生产验收。
- 云端 Agent：前端事件流和审批路径依赖后端 `/api/agent` 与 `/internal-agent`；改动后补充后端冒烟、Worker 运行和 SSE 断线重连验证。
- 版本与更新日志：`node scripts/changelog.mjs --check`（与 CI 的 `Changelog entry` 任务同款）；打 tag 前确认根 `VERSION` 与 `CHANGELOG.md` 里的 `## <VERSION>` 行完全一致。
- 文档站：`cd docs && bun run types:check` 或 `bun run build`。
- UI 变更能浏览器验证时，检查关键路由、明暗主题、滚动、弹窗、空态和核心交互；不能验证时说明替代依据，不把静态阅读或 `git diff` 写成运行验证。
- 重构搬迁实现、改写公共契约或收窄门面时，覆盖被搬走或被改代码的测试属于同一次交付，必须同批迁移或改写并跑通对应专项（见 §10.11）；不以“测试不在此次范围”“留给后续维护者”为口径，也不留下继续断言新契约的旧测试。
- 验证必须针对真实实现：优先专项测试、类型检查、项目 build 或真实路由浏览器验收。独立 HTML、静态仿制页面和脱离应用状态的截图不能作为真实页面通过的证据。

同类失败连续三次时停止盲试，记录现象、已排除项和新假设，再切换路径或请求用户决策。

### 推送前验证（必须）

> **2026-12-11 已知缺陷（修复前以 `go test ./...` 为后端全量证据）**
>
> 1. `scripts/go-test-shard.mjs:23,35` 仍对已删除的 `./internal/app` 取测试列表，实测 `Go package/test discovery failed`（exit 1）；CI 的 `backend-app-1..4` 四个分区**每次都失败（job 红，非静默跳过）**。
> 2. **覆盖缺口为 0**：`rest` 分支执行 `go list ./...`（实测 229 个包），已含 `cmd/server/bootstrap`；四个分片是纯重复执行，不贡献任何测试。
> 3. `scripts/verification-plan.mjs:260` 的 `pkg === policy.module + "/internal/app"` 特判永不命中，导致 `backend:app:<group>` 定向检查**全部消失**，反向闭包改为生成 `backend:package:yingce/backend/cmd/server/bootstrap`（整包 2343 个测试）。实测改一个 `production` 包文件时 `backend:app:` 计数为 0，每个后端 PR 因此整包重跑一次 bootstrap。
> 4. `.github/scripts/check-dependency-tests.py:11` 以包名 `app` 登记 `TestClearAdminRuntimeCacheUsesRedisWhitelist`，该测试实际在 `cmd/server/bootstrap`（包名 `bootstrap`）；`fullBackend` 时该门禁 `sys.exit`，**汇总 job 亦恒红，与分片无关**。
> 5. `bootstrap` 包内两个用例在 HEAD 上即 panic（夹具漏注入）：`legacy_step16_provider_runtime_test.go:446` 写 `ExecuteCachedAgent: nil` 而 `provider/text/task_declarative_agent.go:52` 无条件调用；`legacy_project_delete_test.go:50` 只注入 `repo`，`host_1.go:176` 的 `s.canvas` 为零值。共同根因是 `Host` 有 143 个字段、bootstrap 内 116 处 `&Host{...}` 字面量只填少数几项，`Host` 为 struct 故编译期不报错。

验证计划由本地和 CI 共用并实际执行：`bun scripts/verify-before-push.mjs --base <ref> --mode full|affected|fast --plan-only` 只输出 JSON，不启动检查。默认 `affected`，`--all` / `--mode full` 运行完整回归；`fast` 仅开发反馈。未知代码、共享核心、workflow 和选择器变化扩大检查。CI 的 PR 使用 affected，push、手动与被调用工作流使用 full；缺失/全零事件基准仅在可取得可信第一父提交时执行 full，否则失败。执行结果与计划保存在 `.local/cache/verify/`，CI 汇总精确核对计划任务与成功结果集合，缺失、跳过、重复或失败均拒绝；选中完整后端时强制依赖服务用例实际通过。后端跨版本基线仍与源码扫描共同阻断新增/扩额，迁移声明须审查。

Web 完整测试的唯一调度入口是 `bun run test`（`web/scripts/run-tests.mjs`）。原 pretest 的八文件组与 canvas-grid 独立进程保持，普通集合排除这九个文件；不再设置 pretest。专项仍可直接 `bun test <文件>`。

推送到 `main` 或任何会触发 CI 的分支前，必须在本地通过 CI「Quality checks」中与改动相关的检查；未通过不得推送，也不要推送后再看 CI 修。

1. `git fetch` 后把本地提交 rebase 到最新的远端分支，再验证要推送的那组提交；工作区应干净（未提交改动会混进验证结果）。
2. 在仓库根目录运行 `bun scripts/verify-before-push.mjs`，默认基准 `origin/main`，其他目标显式传 `--base`。脚本执行统一计划：
   - Web：改动文件格式、typecheck、lint、唯一调度入口 `bun run test`；预演、共享依赖或 full 计划选中 Chrome E2E。
   - 后端：格式、vet、适用静态检查和架构基线；完整范围由 `rest` 单分区承载（`go-test-shard.mjs rest` = `go list ./...` 全包，实测 229 个包，**已含 `cmd/server/bootstrap`**）。四个 `backend-app-1..4` 分片当前恒红且覆盖贡献为 0，详见上文已知缺陷第 1–2 条；修复前后端全量证据以 `go test ./...` 为准。已审核的新包局部变化选中反向闭包及对应包专项。选中的工具缺失或命令失败均不能记作通过。
   - Agent、docs、支付双架构、部署命令及真实 Agent smoke 按共享计划选取；full 包含全部。每项输出与结果写入 `.local/cache/verify/`，失败时打印末尾。`--jobs <n>` 默认 4；`--only web|backend` / `--skip-e2e` 仅用于迭代，不能作为完整交付证明。
3. 新增或修改的 `web/` 文件按 Prettier 格式化（`cd web && ./node_modules/.bin/prettier --write <文件>`）。只格式化本次改动的文件，不要对整个目录运行 `bun run format`。
4. 交付说明列出脚本总结、实际结果及本地未覆盖项。被计划选中的任务失败、缺失或依赖用例 skip 时不得推送；未选中的任务应说明范围原因，不宣称它们已通过。推送后确认真实 CI 结果。

迭代修改期间不必每次跑全量：只跑受影响的专项测试，最后推送前跑一次脚本。多个 Agent 同时工作时，各自在独立工作区或互不重叠的路径上验证，不要在同一工作区同时运行两份脚本。

