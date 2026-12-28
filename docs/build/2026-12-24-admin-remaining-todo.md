# 管理员面剩余待办 — 裁定与派工交接（2026-12-24）

> 用途：本文只登记「还剩什么 + 需要先裁定什么 + 派工约束 + 可读材料」，供裁定 agent 讨论拍板后按包派工。**不复制已完成批次明细**（明细见 `docs/build/2026-12-23-admin-settings-handoff.md` §10–§13）。
> 基线：HEAD `74f94b07c`，工作区干净（仅未跟踪 `.codegraph/`、`.mcode-src-probe/`）。文中行号以该基线实读为准，漂移即失效需重核。
> **状态基准（2026-12-24 二次回填）**：后端波次 1 共 13 包已落盘·已提交（含迁移 `00082/83/84/85/87/88`、assembly 接线、`G5-AUDIT-VOCAB`；施工笔次见 handoff H-INTEG-04）；前端波次 2 七面控并行施工中（框架 / 守卫与声明 / 用户与分组 / 交易 / 营销 / 日志与反馈 / 站点设置公告资源）；channel 专项（channeladmin / logicalmodel / provider / model-defaults / 概览与分析日志整面）待交接；PG DSN 与 push 属外部环境，待用户提供 / 触发。**channel 口径对齐（2026-12-24）**：U9–U12 分组管理前端归我方用户与分组面（等 channel 后端合同接线，不改 `logicalmodel` 后端）；Operation 词表三件套落点归集成面；其余 channel 后端与面板前端仍移交专项。**2026-12-25 收口**：gateway requestmeta 读取点已落地，`DEBT-ADMIN-REQID-01` 已销（pg_live harness 断言已按新口径更新）；feedback 附件闭环侦察后裁定不改代码——上传链已存在，缺前端入口接线，存在性/归属/类型门禁推迟；dev 路由家族已按方案 A 收口（后端用户轴挂 `/feedback`，前端零改动）。移交专项明细与状态见 `docs/design/gen2/admin-handoff-2026-12-24.md`（H-CHANNEL / H-ACCOUNT / H-GATEWAY / H-USER / H-EXCL / H-INTEG）。
>
> **2026-12-26 后置状态注记**：H-CHANNEL-20/21/22 已由 channel 专项落地并提交（`ab848e55c` logicalmodel、`963063b41` channeladmin、`3453fc265` providercatalog、`e154d5554` 前端契约、`d3b32ad89` assembly、`aec1a4ae4` web-admin）；R4 的 `capability/providercatalog` 四端点 + 三步向导已落并挂载 `channels-workspace`。下文「无向导 / 新建 providercatalog / 待交接」为 2026-12-24 记录，现状以 handoff H-CHANNEL 为准。
>
> **2026-12-28 路由口径修订**：系统性能从 `/admin/settings` 的 `SettingsCenter` 迁出，定为 admin 下**单独路由 `/admin/system-performance`**（`group: 'H'` 分析看板，对应老仓「运营监控」，非设置子项）。下文 §0「已接通 system-performance」指 12-24 旧挂载，§1 R1「清除运行时缓存不迁」与 A9/A10 裁定继续有效、不重开；对齐边界、前后端缺口与子 agent 分包施工安排见 `docs/design/gen2/admin-system-performance-alignment-2026-12-28.md`。agent 整族排除不施工。

---

## 0. 已完成基线（先看，避免重复做功）

| 层 | 现状 | 证据 |
| --- | --- | --- |
| 策略归属 | 五条裁定已落地：设定留各能力包、policysettings 只做通用持久化与只读目录、`runtime_policy` 聚合键已退场 | gen2 主文档 §2、§3 |
| 策略管理面 | task / identity / assets / storage-quota / provider 五套 `GET+PUT+reset` 已挂载 | `backend/assembly/workbench.go:375-376`（provider）、`backend/capability/provider/surface/http/handler.go:30,34` |
| 新增能力包 | `observability`（只读性能快照）、`feedback`（提交/列表/处置/答复/删除） | `backend/capability/observability/**`、`backend/capability/feedback/**` |
| 前端管理员面 | gap 占位 **12 → 6**；已接通 model-defaults、system-performance、feedback 收件箱、响应拦截规则表 | `web/src/features/admin/model/configs/registry.ts`（剩余 6 条见 §1.3） |
| 守卫/流水线 | `G5-PS-CONSUMER-INDEX`、`G5-DECL-STALE`（`--decl`）、GitHub Actions `guards.yml` | `backend/scripts/arch/{g5_policysettings.go,declaration_stale.go}`、`.github/workflows/guards.yml` |

剩余 6 条 gap 占位全部属于**挂起类**（见 §2），不代表欠账。

---

## 1. 需要先裁定再派工的 4 项

> 每项都给「现状证据 / 选项 / 建议 / 影响面」。裁定结果请填 §4 的裁定记录表。

### R1 · 系统性能「清除运行时缓存」写面
- 现状：`capability/observability` 刻意只读（无 ticker、无缓存清理），`backend/capability/observability/surface/http/handler.go` 仅两条 GET；老站有 `POST /admin/system-performance/cache/clear`。
- 关键事实：**本仓当前没有可清理的运行时缓存层**（策略读取无缓存、模型目录走 DB）。此时补一个 clear 端点只会是「假动作」。
- 选项：
  - **A（建议）** 不做，并在 gen2 §7.1 显式登记「该运维动作不迁移」，理由写入文档；
  - B 做，但前置是引入真实缓存层 + 审计端口，属独立能力包工作量，不应与本批混做。
- 影响面：A 零代码；B 跨 `observability` + `audit` 两包 + assembly。

### R2 · `appearance.logoFrameEnabled`（Logo 外框开关）
- 现状：`web/src/capabilities/policysettings/policy.ts` 的 `SITE_APPEARANCE_SHAPE` 无该字段；后端 `policysettings/api/contract.go` 的 `SiteAppearance` 无该字段；gen2 §4 GAP 表未登记。老站有独立开关。同族 `brandSlug` 已按「零消费」裁定删除（有测试钉住）。
- 未证实：本仓前端是否存在「Logo 外框」的渲染点（决定它是真需求还是死开关）。
- 选项：
  - A 补字段：policysettings 拥有 `site_appearance`，单包后端（DTO/默认/校验）+ 前端字段元数据，工作量小；
  - B 明确不迁（若前端无渲染点）。
- 建议：先让裁定 agent 用 `grep` 确认前端是否有外框样式驱动点，再定 A/B；**不要先加字段后找消费方**。

### R3 · 登录日志「详情抽屉」
- 现状：列表页已接通（`web/src/features/admin/model/configs/registry.ts` 中 `login-logs` 条目），老站有单条详情抽屉；本仓 `audit` 是否已提供单条读取端点**未核实**（需实读 `backend/capability/audit/surface/http/handler.go`）。
- 选项：
  - A 纯前端抽屉（前提：列表 payload 已含详情字段）；
  - B audit 补 `GET /admin/audit/{id}` 或登录日志详情投影（跨包：audit + 前端）。
- 建议：先实读列表响应字段；只有字段不足才走 B。

### R4 · 渠道「服务商目录向导」（pick / connect / pricing 三步）— **已裁定：迁（B）**
- 现状：老站 `provider-catalog-wizard`，依赖上游服务商目录 + 试连 + 报价；本仓 `channeladmin` 已有渠道增删改/排序/导入导出/并发上限，**无向导**。
- 选项：
  - A 不迁（渠道表单手填已能满足当前运维）；
  - B 新合同：新建 `capability/providercatalog` 提供目录浏览/刷新/Key 校验/一键安装四端点，前端复刻三步向导。
- **用户裁定（2026-12-24）**：R4 需要迁移；且 **channel 与 model 相关前端一并按老项目复刻**。
- 执行约束：按老仓功能/交互复刻，落到本仓既有能力包与目录规范（不照搬老仓目录结构、不复制老代码、不迁老仓兼容语义）。老仓只读参照 `F:\Trae projects\open-ai-canvas-pr3\web\src\pages\admin\channels\`、`logical-models\`、`components\channel-*.tsx`。

---

## 2. 可直接派工（不需裁定）

| ID | 事项 | 依赖 | 施工面 | 验收 |
| --- | --- | --- | --- | --- |
| T1 | **feedback 前端消费新能力**：`reply` / `replied_at`（用户可见，与内部 `admin_note` 分层展示）、`q` 关键字查询、`DELETE /admin/feedback/{id}` → 204 | 后端已随波次 1 提交（迁移 `00083_feedback.sql`）；前端波次 2 施工中。**附件闭环（2026-12-25 侦察裁定不改代码）**：用户侧 assets 上传链已存在；缺前端入口接线；存在性 / 归属 / 类型门禁属设计推迟项（`AttachmentLookup.ByIDs` 缝未挂 Deps）；dev 路由家族已按方案 A 收口（后端用户轴 `/feedback`） | 波次 2 日志与反馈面（`web/src/capabilities/feedback` + `features/admin` 反馈面板/hook）；前端接线点归集成面；路由家族已收口 | `cd web && bun run i18n:gen && bun run verify && bun test scripts/guard.test.ts` |
| T2 | **feedback 迁移 PG live 验证**（00080 / 00081 / 00083 的 `ALTER TABLE`、关键字 `LIKE ... ESCAPE`） | 需要 `BASHART_TEST_PG_DSN` 环境 | 仅测试环境 | 在有 DSN 的机器上跑 `go test ./capability/feedback/... ./migrations/... -count=1`；移交清单 H-USER-01 |
| T3 | **CI 首次运行确认**：push 后确认 `guards.yml` 的 `arch --decl` 能拿到 node/bun（依赖安装顺序已处理） | 需推到 GitHub 远端 | 无代码 | Actions 首跑绿；若红，按日志调整 workflow；移交清单 H-USER-02 |
| T4（可选） | 守卫前瞻：把 `cmd/**` 纳入 `G5-PS-KEY-SOURCE` 裸键扫描；`policysettings` 自身包（`module.go:34,36` 的 storage 键裸声明）是否纳入；`G5-PS-WIRED-PORT` / `G5-PROJECTION-WIRE` 收口 | 无（当前全仓 0 违规） | 波次 2 守卫与声明面（`backend/scripts/arch/**`、`web/scripts/guard.mjs`） | `go test ./scripts/arch/... -count=1 && go run ./scripts/arch --quiet`；移交清单 H-INTEG-02 |

---

## 3. 挂起 / 禁止派工（用户已裁定）

| 范围 | 状态 | 原因 |
| --- | --- | --- |
| **workbench**（含 workbench-tools 写面：后端 POST/PUT/DELETE 与前端包层写方法均已就绪，只差注册表动作） | 暂缓 | 用户 2026-12-23：「workbench 后续产品形态我会定重新开发」 |
| **drama** | 暂缓 | 同上（重新设计） |
| **ecommerce** | 暂缓 | 同上（重新设计） |
| **agent / skills**（含 `agent`、`skills`、`skill-edit`、`skill-curation`、agent 记忆/教训） | 外部协作者 | 用户：「agent 和 skill 相关的暂时不做，由外部协作者完成」 |
| **ark-private-assets** | 单独立项 | gen2 §4.6：4 表 + 26 端点 + 上游控制面，不塞 assets |
| **六个不迁项**：plugins / pose-library / prompt-templates / system-update / LibTV / inspirations | 已清理，勿复活 | gen2 §4.6；清理提交 `faaf00321` |

> 剩余 6 条 gap 占位即：`skills`、`skill-edit`、`skill-curation`、`agent`（B-05×4，外部协作者）、`ark-private-assets`、`agent-lessons`（B-06×2，单独立项 / 外部协作者）。

---

## 4. 裁定记录表（交裁定 agent 填）

| 项 | 裁定 | 日期 | 备注 / 理由 |
| --- | --- | --- | --- |
| R1 缓存清理 | **A 不迁** | 2026-12-24 | **已裁定（不迁），已落文档**，无代码；`observability` 只读；本仓无可清理运行时缓存层，补端点即假动作；登记 gen2 §7.1 |
| R2 logoFrameEnabled | **B 不迁** | 2026-12-24 | **已裁定（不迁），已落文档**，无字段；全仓 grep `web/src` 无 `logoFrameEnabled` / `brand-logo-frame` / `data-logo-frame-enabled` 等渲染点；同 `brandSlug` 零消费删除 |
| R3 登录日志详情 | **A 纯前端抽屉** | 2026-12-24 | **波次 2 施工中**：`GET /admin/audit` 列表 payload 已含 `summary/reason/metadata(ip,user_agent,session_ref,method,result)/request_id/trace_id`，无需新增后端端点；抽屉随波次 2 日志与反馈面落地 |
| R4 服务商目录向导 | **B 迁** | 2026-12-24 | **移交 channel 专项**：用户裁定需要；channel/model 前端按老项目复刻。新建 `capability/providercatalog`（目录浏览 / 刷新 / Key 校验 / 一键安装）+ 前端三步向导，随 channel/logicalmodel 专项会话落地，本批不派；移交清单 H-CHANNEL 组（providercatalog 向导随专项会话另立条目）。**口径对齐**：providercatalog 向导前后端随 channel 专项；logicalmodel 分组管理前端（U9–U12）不属 R4，归我方用户与分组面（handoff H-CHANNEL-12~14） |
| T1 是否本批派前端 | **派（并入阶段二唯一前端串行 agent）** | 2026-12-24 | **波次 2 施工中**：feedback 后端新能力（`reply`/`replied_at` 用户可见、`q` 关键字、`DELETE /admin/feedback/{id}` → 204、00083 `contact` 列）已随波次 1 提交；前端随波次 2 日志与反馈面落地。**附件闭环（2026-12-25 侦察）**：用户侧上传链已存在（assets reserve/chunk/complete/register/probe，guard 后会话绑定 caller，他人资源 `ErrNotFound`）；缺前端入口接线；存在性 / 归属 / 类型门禁属设计推迟项（`feedback/api/deps.go:44-46 AttachmentLookup.ByIDs` 未挂 Deps）；dev 路由家族已按方案 A 收口（后端用户轴挂 `/feedback`，对齐 identity/assets 根路径家族，前端零改动） |
| T2/T3/T4 是否本批 | **T2 待 PG DSN（环境债不阻塞）；T3 待用户授权；T4 进行中·专项集成 agent** | 2026-12-24 | T2 **待用户提供 `BASHART_TEST_PG_DSN`**（本机检查：未设置环境变量，无本地 PG 服务；保留环境债，不阻塞）：00080/00081/00083 的 `ALTER TABLE` 与 `LIKE ... ESCAPE` 需在有 PG DSN 的机器跑 `go test ./capability/feedback/... ./migrations/... -count=1`（H-USER-01）；T3 **待用户（需本人执行或明确授权）**：随远端 Actions 首跑观察 `guards.yml` 的 `arch --decl`（H-USER-02）；T4 **进行中·专项集成 agent**：`G5-AUDIT-VOCAB` 已随波次 1 落地（`e5b435e7b`）；`G5-PS-KEY-SOURCE` 纳入 `cmd/**` 与 policysettings 自身包裸键扫描 + 夹具已派；`G5-PS-WIRED-PORT`、`G5-PROJECTION-WIRE` 待波次 2 守卫与声明面收口（H-INTEG-02） |
| **阶段一分面裁定总裁定表** | **已收口（9 裁定）** | 2026-12-24 | 见 `docs/design/gen2/admin-rulings-2026-12-24.md`（逐面裁定 / 隐式不变量显式化 / 迁移编号 00082–00089 / 阶段二波次 / 用户拍板 5 项）；gen2 主文档新增 §7.2 指向 |
| **2026-12-24 用户裁定（覆盖默认口径）** | D-1 做（对齐老项目：task 退款重跑 + 管理员手动恢复三端点/批量/媒体恢复，channeladmin 侧移交 channel 专项会话）；D-2 做（注册/签到赠送归营销 `capability/affiliate/bonus/`）；D-5 做（推广本金归营销，经 payment 只读端口投影）；D-3 / D-4 维持默认；**范围硬约束**：agent/skills 系列不碰，model/logicalmodel/channel/provider-catalog/model-defaults 整块不碰，概览与分析日志面整体移交 channel 专项会话 | 2026-12-24 | 详见总裁定表 §3、§5、§6 |

---

## 5. 派工约束（写进每个子 agent 的 prompt）

> **纪律引用**：三层派工（总控 → 面控 agent → 施工子 agent）、集成专项化与复盘教训见 `AGENTS.md`「协作与施工纪律（三层派工）」新节（总控维护）与 `admin-rulings-2026-12-24.md`「派工架构」小节；移交项唯一载体见 `docs/design/gen2/admin-handoff-2026-12-24.md`。

1. **写域以包为界**：一个子 agent 只改一个能力包/模块；共享文件（`backend/assembly/**`、`backend/cmd/**`、`docs/**`、`go.mod`、`AGENTS.md`、`backend/scripts/arch/**`、`web/scripts/**`）只由集成者改，子 agent 需要时只在汇报里写「接线点（文件:行）」。
2. **禁止 git 写操作**：不 `add/commit/rebase/reset/checkout/stash`；提交由集成者按包显式路径分批做。
3. **前端串行**：`registry.ts` / `registry.test.ts` / `admin-capability-ports.ts` / i18n 生成物是共享文件，**同一时间只允许一个前端子 agent**；后端 agent 可并行。
4. **验收口径**：
   - 后端：`cd backend && go build ./... && go test ./<你的包>/... -count=1 && go run ./scripts/arch --quiet`（期望 `arch: OK (0 findings...)`）；不要跑全量 `go test ./...`。
   - 前端：`cd web && bun run i18n:gen && bun run verify && bun test scripts/guard.test.ts`；**裸 `bun test` 有既有跨文件污染，验收以 `--isolate` 口径（`verify`）为准**。
   - 跨包收口（集成者）：`cd backend && go test ./assembly/... -count=1`（60s 级）。
5. **不得新建 `*.md` 文档**；不得动未跟踪目录 `.codegraph/`、`.mcode-src-probe/`。
6. `AGENTS.md:24`：greenfield 未上线，**禁止兼容层 / 双读 / deprecated 再导出 / 过渡开关**。

---

## 6. 可读材料（新会话上手顺序）

1. `AGENTS.md` — 全局判据、边界、能力包纪律。
2. `backend/ARCHITECTURE.md` — 实现契约与 G1–G8 守卫口径（与 AGENTS.md 冲突时守卫口径以它为准）。
3. `docs/design/gen2/admin-settings-capability-policy-2026-12-23.md` — 权威裁定：§2 五条裁定、§3 字段 owner 映射、§4 缺口表、§4.6 B5 归属、§7.1/§7.2 裁定收口与落盘状态、§8 关联提交。
4. `docs/build/2026-12-23-admin-settings-handoff.md` — §0 状态、§10–§13 四轮批次明细与残余风险。
5. `docs/design/gen2/declaration-ledger.md` — DEBT-DECL-01 与跨端清单三件套。
6. `docs/design/gen2/admin-handoff-2026-12-24.md` — 移交专项清单（H-CHANNEL / H-ACCOUNT / H-GATEWAY / H-USER / H-EXCL / H-INTEG，逐条现状 / 证据 / 验收 / 状态）。
7. 本文 — 剩余待办与裁定入口。

---

## 7. 关键事实锚点（实读于 `74f94b07c`）

| 事实 | 位置 |
| --- | --- |
| provider 策略路由常量 | `backend/capability/provider/surface/http/handler.go:30,34` |
| provider 策略挂载 | `backend/assembly/workbench.go:375-376` |
| feedback 路由（用户/管理/单条） | `backend/capability/feedback/surface/http/handler.go:20,22,24` |
| feedback 挂载（用户轴 `/feedback` + 管理轴 `/admin/feedback`） | `backend/assembly/slice1.go:395-397` |
| feedback 附件门禁缝（`AttachmentLookup.ByIDs`，未挂 Deps） | `backend/capability/feedback/api/deps.go:44-46` |
| assets 用户侧上传链（reserve/chunk/complete/register/probe） | `backend/capability/assets/surface/http/handler.go:167-176`；guard 后会话绑定 `UserID=caller` `backend/assembly/slice1.go:515`；他人资源 `ErrNotFound` `backend/capability/assets/api/resourcemanager.go:37-41` |
| feedback 前端接线点（附件按钮占位 / 上传入口 / 路由模块） | `web/src/features/account/model/ports.ts:80`、`web/src/app/adapters/account-capability-ports.ts:250,442-456`、`web/src/app/routes/route-modules.ts:215,218`；dev 代理剥 `/api` `web/vite.config.ts:104-107` |
| pg_live correlation 断言（已按新口径绑定固定 id 并比对落库值） | `backend/assembly/pg_live_governance_test.go:71-100`（`//go:build pg_live`） |
| observability 挂载 | `backend/assembly/slice1.go:399-400` |
| feedback 迁移 | `backend/migrations/00080_feedback.sql`、`00081_feedback.sql` |
| 剩余 gap 占位（6 条） | `web/src/features/admin/model/configs/registry.ts:694,706,722,773,876,984` |
| 声明陈旧检查（`--decl`） | `backend/scripts/arch/declaration_stale.go`、`rule.go` 中 `G5-DECL-STALE` |
| CI | `.github/workflows/guards.yml` |
| 已登记残余风险 | handoff §11 末、§12 末、§13 末（task 限额 TOCTOU、identity `peerIP` 反代共享预算、feedback PG live 未跑）；pg_live correlation 断言已按新口径更新；feedback 用户轴 dev 路由家族已收口（方案 A） |
