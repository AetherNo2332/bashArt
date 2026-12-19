# admin + settings 缺口开发 · 各 lane 共同施工简报（2026-12-19）

> 本文件由集成者写给 8 个领域 lane 的协调 agent 与实现子 agent。所有 lane 共用本简报；各 lane 的具体范围另见任务派发。
> 工作语言：中文。基线：`742cee216`（分支 `feat/canvas-greenfield-capability-wiring`）。

## 1. 硬约束（违反即返工）

1. **只在各自 worktree 内改文件并提交**：`F:\Trae projects\bashArt-greenfield-wt-<lane>`，分支 `feat/admin-<lane>`，从 `742cee216` 拉出。
   - 严禁在主 worktree（`F:\Trae projects\bashArt-greenfield`）或其他 lane 的 worktree 里改文件 / commit / checkout / merge / rebase / reset。
   - 严禁 `git push`，严禁合并主分支 `feat/canvas-greenfield-capability-wiring`。
   - 不要提交 `web/dist/`、`.codegraph/`、`node_modules/`。
   - 不要用 `git add -A`；按文件/目录显式 `git add`，确认 `git status --short` 无意外文件。
   - 提交信息：`<type>(<scope>): <业务模块> - <变更摘要>`（type ∈ feat|fix|refactor|perf|docs|test|build|ci|chore|revert），逻辑小提交。
2. **开始前必读**（每个协调 agent 与其子 agent 至少读与其相关工作相关的部分）：
   - `<wt>\AGENTS.md`（全文；§3 域包 R1–R6、§4 子包 S1–S6、§5 三种边、§6 守卫、§7 前端纪律、§10 施工与验证纪律）
   - `<wt>\backend\ARCHITECTURE.md`（G1–G8、store 模板、SQLite+PostgreSQL 双目标）
   - `<wt>\docs\build\2026-12-19-admin-settings-gap-landing.md`
   - 本 lane 对应的侦察报告：`<wt>\docs\build\recon\2026-12-19-admin-settings-gap\<nn>-*.md`（以及 `L0-索引.md` 相关章节）
   - 如有专门设计文档（见各 lane 派发说明）必读。
   - 参考实现范例：先读现有同类代码（如 `backend/capability/assets`、`backend/capability/mail`、`backend/capability/policysettings`、`backend/capability/holdings` 等现存 capability 的 api/facade/module/子包/store/surface 形态，`backend/assembly/slice1.go` 的装配与 HTTP 挂载，`web/src/capabilities/policysettings` 与 `web/src/features/admin` 的端口/注册表/adapter 形态）。
   - 旧仓 `F:\Trae projects\open-ai-canvas` **只读**用来回答"旧功能是什么行为"；**严禁照搬**其耦合/混合/硬编码写法、GORM 模型、目录结构或"顺手搬过来"。

## 2. 架构硬要求（AGENTS.md 摘要，原文优先）

- 后端 `api/` 只导出接口 / DTO 值类型 / 常量 / 错误分类；禁导出函数（`contracttest` 除外）、禁 GORM/repository/`*gorm.DB`；`deps.go` 端口接口只允许 `assembly/` 引用。
- 跨域只 import 对方 `api/`；禁 import 别域实现；禁直读对方表。schema 归所有权域，迁移按域前缀（`NNNNN_<capability>.sql`），跨域无外键；新表必须在 `backend/migrations/ownership.txt` 登记（owner 与迁移文件前缀一致）。
- 子包平铺：域根只允许 `api/`、`facade.go`、`module.go`、不变量子包、`store/`、`surface/`；禁 `domain/`、`application/`、`adapters/`、`ports/`、`shared/`、`common/`、`pkg/`、`utils/`、`internal/shared`。
- 每个不变量子包：唯一 `<sub>.go`（1 个 `New` + 本不变量操作集 + 必要值类型；非 `<sub>.go` 只允许导出 const 与 `Err*`），必须有 `<sub>_test.go`；内脏放 `<sub>/internal/**`；`<sub>.go` 零兄弟 import；结构体字段不得持有兄弟具名类型；`internal/` 只允许标准库 + `foundation/` + `migrations/` + 本域 `api/` + 自身子树 + `dag.txt` 登记的同域门面边；`internal/` 禁 `database/sql`、禁 `net/http`（连类型都不能用）、禁 `log.`/`fmt.Print*`；capability 非 store/surface 禁 `os.Getenv`/`os.ReadFile`/`flag.`/`viper.`；子包测试禁 `database/sql`、`net/http`、`httptest`、`net`、`t.Skip*`。
- `New(deps Deps) (*Module, error)` 唯一构造；禁 `init`、禁包级可变 var（只允许 `Err* = errors.New(...)`）、禁 `sync.Once`、禁后置注入；`facade.go` 只允许别名/常量/单行转发。
- G8 禁轮询：`capability/`、`modules/` 非测试代码禁 `time.NewTicker/Tick/After/NewTimer/AfterFunc`（定时同步放 `assembly/` 维护调度或事件驱动）。
- store：本 store 自己实现 `tx.DB` 的 `sqlDB`/`sqlTx` + `WrapSQL(conn *sql.DB) tx.DB` 固定模板；多语句写只用 `s.db.Atomic(ctx, func(tx tx.Tx) error {...})`；SQL 用 `?` 占位并经 `foundation/sqltext.Rebind`（按 dialect）；部分唯一索引 `WHERE col <> ''`；PG 专用语句按 `Dialect` 门控；布尔参数按方言传；不得写 SQLite-only 捷径。**每个 store 必须有真实 SQLite 实库测试**（`migrations.Apply` 后 round-trip、幂等、事务回滚等适用项）。
- 新增同域门面边必须写进 `backend/scripts/arch/dag.txt`（`<domain> <from-sub> <to-sub>`）；确保 `go run ./scripts/arch --quiet` 0 findings。可为本域写逻辑性架构守卫测试（放本域 `*_test.go`，不抢改共享 `scripts/arch` 脚本）。
- 错误分类化：`Err*` sentinel + `fmt.Errorf("%w: ...", ErrX)`；写操作返回可分类结果，不解析字符串；HTTP 层统一错误 JSON 形状（跟随现有 handler 约定）。
- 新增 HTTP 路由要挂进 `backend/assembly`（`slice1.go` 或本域现有 wire 函数 + `NewServer`/路由聚合点，按现有形态），鉴权门禁跟随现有 admin 路由写法。
- 不建 `capability/storage`（storage 归 `capability/assets`，驱动留 `cmd/server/infra/`）；不在 `assembly/` 造翻译/投影/缓存层；不把能力包 DTO 下沉 `foundation/`。
- 能力包规则不复制：业务域/前端不重算计费、权限、幂等键、URL 签发、模型能力事实。
- 不做 legacy 兼容层、不双读、不留 `deprecated` 再导出、不写"以后会重构"式债务。
- 代码/测试命名不得带 `W0`–`W5` 波次标签；文件按域 + 行为/不变量命名。

## 3. 前端硬要求（AGENTS.md §7 摘要）

- 新能力包放 `web/src/capabilities/<name>/`（与后端 capability 同名同边界）：含 contracts/DTO、按能力轴的端口接口、真实适配器、窄测；不含页面 JSX、不含业务域语义；只依赖 `foundation/*`，不互相 import 能力包实现。
- `features/admin`（及 account 等）端口声明在 `features/<域>/model/ports.ts`（按能力轴一条轴一个端口接口，参数/返回值只用本域自有类型或纯类型）；适配器只落 `web/src/app/adapters/`（`admin-capability-ports.ts` 接真实能力包，`unavailable-ports.ts` 仅留真正未接项）；写操作返回可分类结果（机器可读 reason / typed error），不得用 boolean/null 含糊表达。
- 六层：`ui/ hooks/ model/ api/ messages/ index.ts`；一层一文件；`model/` 纯（不 import React）；`ui/` 不直接 import `services/api`；跨 feature 只走 `@/features/x` 门面或端口边；`features/admin` 注册表 `registry.ts` 为新配置对象补全字段/`policyKey`/动作，不写 key→文案 映射表。
- UI：Radix + shadcn（`web/src/shared` 现有组件）、TanStack Table（现有 admin 表格写法）、react-hook-form + zod（若现有表单如此）、lucide-react 图标、Tailwind 4 + CSS token（`web/src/styles.css` 单一 token 源；不新增第二套主题/变量）；不引 AntD。
- 禁轮询：前端生产代码禁 `setInterval` / `refetchInterval` / 自递归 `setTimeout`；服务端态用 TanStack Query，写后 invalidate。
- 单一 `http` 门面（`services/api` 现有封装）；响应信封统一解包；失败按 reason 分支。
- i18n：文案放 `features/<域>/messages/<locale>.ts`（或 capabilities 对应 messages 位置，按现有结构），**禁止硬编码中文**（包括 JSX 文本、toast、占位符、aria-label）；禁止模块级 `translate()`；改文案后跑 `bun run i18n:gen` 再 `bun run i18n:check`（生成物在各自分支可改，集成阶段会重新生成）。
- 严格 TypeScript（`bun run typecheck` 零错）；测试用 `bun test --isolate <窄路径>`，不跑全量。

## 4. 必跑验证（按本 lane 实际改动取舍，全部把命令与结果记入 lane 报告）

后端（在 `<wt>\backend`）：
- 本域窄 Go 测试：`go test -race -count=1 ./capability/<x>/...`（逐涉及包；**禁止 `go test ./...` 当证据**）；装配/迁移涉及的窄测：`go test -count=1 ./migrations/...` 或本域 `assembly` 相关测试（若存在）。
- 独立域构建：`go build ./capability/<x>/...`（及涉及模块）。
- 守卫：`go run ./scripts/arch --quiet` 必须 `arch: OK (0 findings...)`；若改 `assembly` 后跨域问题也须过。
- SQLite 实库测试：由上述包测试覆盖。**PostgreSQL**：本机 `BASHART_TEST_PG_DSN` 未设置；**不要伪造 PG 通过**；如仓库有 `pg_live` build tag 测试，写了要能编译（`go vet -tags pg_live ./...` 或 `go test -tags pg_live -run xxx -count=1 ./capability/<x>/store/` 仅编译/跳过运行亦可，但报告须如实写"PG 实库未验证，登记债务"）。除非你确认环境有真实 PG DSN，否则一律登记 PG 未验证债务。

前端（在 `<wt>\web`；依赖已 `bun install --frozen-lockfile` 装好）：
- `bun run typecheck`
- 相关窄测：`bun test --isolate src/capabilities/<x> ...`（新增能力的 adapter/contract 窄测 + 涉及 features 的现有窄测）
- `bun run lint`（= `node scripts/guard.mjs`，必须零错）
- `bun run i18n:check`（先 `bun run i18n:gen` 生成）
- `bun run build`（若改了前端；会产出 `dist/`，**不要提交**）

## 5. 共享文件与集成口径

- 共享文件（`backend/assembly/**`、`backend/migrations/ownership.txt`、`backend/scripts/arch/dag.txt`、`web/src/features/admin/model/configs/registry.ts`、`web/src/app/adapters/admin-capability-ports.ts`、`web/src/app/adapters/unavailable-ports.ts`、i18n generated、`docs/API.md`、守卫脚本等）**各 lane 可在自己分支改**，但集成阶段由集成者统一解冲突、重生成 i18n、更新 `docs/API.md` 与债务/完成记录。lane 报告须单列"共享文件改动清单与冲突风险"。
- 不要为了避冲突而跳过必要的共享文件接线（例如新 HTTP 路由必须真的挂上 assembly；新能力包必须真的接进 adapter/registry）。
- 迁移号段已按 lane 分配（见派发说明）；如需超过分配号段，在报告"遗留/待裁决"中说明，不要抢别的号段。

## 6. 范围与排除（全局）

- **不做**：agent / skill 相关（08 的 agent 设置/调度/Workers/Web 搜索/默认技能、09 全部、`prompt`/`agentmemory`、`prompts`、prompt 偏好）；`workbench`/`ecommerce`/`drama` 消费业务包重做；ecommerce 后台配置页；02 ARK 私域素材；07 灵感上新（可后置）；10 analytics 大看板与 diagnostics（可后置）。
- 每个 lane 只做自己报告里本轮指定范围的闭环：**宁可窄而完整，不铺半成品假接线**（不要留"按钮/路由存在但永远 fallback"的假接线；未做项在 registry/adapter 保持明确未接或不在本轮范围，并在报告登记）。
- 报告标"待裁决"的点：选**架构保守方案**并在 lane 报告记录理由，不要停下来等用户。
- 保持克制：不顺手改无关模块/格式/依赖；每次提交前 `git status --short` 自查；单个子 agent 写域互不重叠（协调 agent 负责给每个子 agent 分配互不重叠的写域）。

## 7. 交付物（每个 lane）

1. 分支 `feat/admin-<lane>` 上一组逻辑小提交（不合并主分支）。
2. lane 报告写入 `<wt>\docs\build\impl\2026-12-19-admin-settings-gap\<lane>.md`（随分支提交），至少包含：
   - 状态（完成 / 部分完成 / 失败）与一句话结论
   - 改动文件清单（按包/模块/feature）
   - 新增/扩展的 capability、子包、HTTP 端点、迁移（号段）、ownership 登记、dag 白名单边
   - 前端 capabilities / features / adapter / registry / i18n 变更
   - 待裁决点的保守选择与理由
   - 测试证据：实际执行的命令与关键输出（窄 Go 测试名、arch 结果、typecheck/lint/i18n:check/build、前端窄测名）；SQLite 测试名；PG 状态（未验证需登记）
   - 遗留债务（ID/证据/根因/归属/影响/临时方案/退出条件）与未做项
   - 共享文件改动清单与冲突风险
   - 提交哈希列表
3. 最终回复（返回给集成者的消息文本）：状态、提交哈希、改动摘要、测试结果、遗留/待裁决、共享文件冲突点。简明但完整。