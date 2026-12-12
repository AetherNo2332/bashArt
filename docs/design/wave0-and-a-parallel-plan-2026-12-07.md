# Wave 0 & Wave A 并行施工方案（2026-12-07）

> **现状校正（2026-12-11）**：本文件是历史施工快照，保留当时的批次、数字与证据，不再作为现状依据。
> 「`internal/app` 是迁移债务容器 / 待清零 / 现有 624 个生产文件」已被 step 18（提交 `9aada8da2`）推翻：`backend/internal/app` 目录已删除，`app_shrink_baseline.json` 现为 `{"version":2,"target":0,"files":[]}`，语义是「不得再出现该目录的生产文件」。
> 「service 是 app 的别名层」同样失效：`internal/service` 现直接别名到域包与能力包门面（`aliases_*.go` 共 16 个文件）。
> 角色划分改由 `backend/internal/architecture/package_roles.go` 登记：foundation 13 包 / 115 文件、capability 43 / 700、business_domain 11 / 730、agent 5 / 247；未登记的新顶层包直接失败。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 适用阶段：第一波（Wave 0 止血 → Wave A 抽包建包立门面）。
> 参考：`refactor-playbook` `06-write-set-and-parallel.md` 与 `app-dismantling-waves-2026-12-07.md` §7。
> 核心原则：**契约与边界先串行，独立写域进 worktree 并行，共享文件由调度方独占，合并按拓扑序一次收口。**

---

## 1. 角色与权限切分（两级组织，不越界）

| 角色 | 职责 | 严格禁止 |
| --- | --- | --- |
| **调度方（主 agent）** | 1. 串行执行 Wave 0 止血与基线对照<br>2. 锁定 A1/A2/A3 的公共边界（A1 报价 DTO、A3 不碰 `consumption_report.go`、A2 不碰 `media_transport.go`/`video_processing.go`）<br>3. 为各子波次创建独立 worktree（显式传 commit hash）<br>4. 逐个合并子分支、统一修改共享文件、跑架构与构建门禁 | 不在主工作区混写多个子波次；不把共享文件下放给子 agent 修改 |
| **施工子 agent（A1 / A2 / A3 各 1 名）** | 只在各自独占 worktree 内建包/扩包、写 `doc.go` + DTO/Port/实现 + 本包单测、收窄对应的 `app` 文件、跑本包窄测与 `go build -p 1 ./...`、`git diff --check` 后本地提交 | **禁止碰其他子波次文件、禁止改共享文件、禁止 `git add -A`、禁止 push、禁止改动与本波无关的测试或放宽守卫；本波搬迁或改契约触及的测试必须同批改（可另派测试子 agent，`AGENTS.md` §10.11）** |

---

## 2. 共享文件独占表（子 agent 只读，调度方合并时统一写）

子 agent 需要改动以下文件时，**不得直接编辑**，必须在结束报告的「待调度方变更清单」中写出精确路径、期望内容与原因：

| 共享文件 | 为什么不能并行改 | 调度方合并动作 |
| --- | --- | --- |
| `backend/internal/architecture/package_roles.go` | A1（`logicalmodel`）、A2（`transcode`）都要加顶层包 key，并行必冲突 | 合并 A1/A2 时手工并入 `"logicalmodel": "domain"`、`"transcode": "domain"` |
| `backend/internal/architecture/baseline.json` | A1（`logical_models*`）与 A3（`finance.go`）都会下调/删除复杂度额度 | 按各子分支报告，合并时统一校验并下调（或经 `baseline-moves.json` 登记） |
| `backend/internal/architecture/baseline-moves.json` | 记录复杂度迁移映射 | 仅调度方随 `baseline.json` 同步修改 |
| `backend/internal/architecture/app_shrink_baseline.json` | 仅当某 `app` 文件被彻底删空时下调条目 | 仅在合并阶段确认文件已删除后剔除条目；**严禁新增** |
| `backend/internal/service/aliases_types.go`（及 `internal/service/**`） | `handler` 稳定入口；W1/W3 合并时已验证此处是唯一高频冲突点 | 本阶段优先保持 `app` 薄别名不变；确需改指新包时由调度方在合并后统一改一次 |
| `backend/cmd/server/**` | 进程唯一组合根 | Wave A 不强求接线；若需新增注入钩子，仅调度方操作 |
| `VERSION` / `CHANGELOG.md` / `docs/**` / `AGENTS.md` | 全局版本与台账 | Wave A 全部合完、验证收口后统一 bump 与更新台账 |

---

## 3. 写域互斥矩阵（文件级零重叠）

以 Wave 0 收口后的精确 commit `<WAVE0_HEAD>` 作为唯一共同基线：

| 轨道 | 分支 / Worktree 目录 | 独占写域（允许新建与修改） | 明确禁碰 | 可与谁并行 |
| --- | --- | --- | --- | --- |
| **Wave 0** | 主控集成 worktree<br>`codex/wave0-baseline` | 仅限台账/基线审计文档（必要时清理 `stale` 基线） | 业务生产代码、Wave D/E 文件 | **无（先串行完成）** |
| **A1** | `codex/wave-a1-logicalmodel`<br>`../.waves/wave-a1-logicalmodel` | 新增：`backend/internal/logicalmodel/**`<br>收窄：`backend/internal/app/logical_model*.go`（6 文件）及对应 `logical_model*_test.go` | `model_capability*`、`channel_models*`、`finance*`、`billing*`、共享文件 | **A2, A3** |
| **A2** | `codex/wave-a2-transcode`<br>`../.waves/wave-a2-transcode` | 新增：`backend/internal/transcode/**`<br>收窄：`backend/internal/app/media_probe.go`、`media_dimension_repair.go`、`video_transcode.go` 及对应测试 | `media_transport.go`、`video_processing.go`、`video_token_billing.go`、`video_reference_billing.go`、`billing/**`、共享文件 | **A1, A3** |
| **A3** | `codex/wave-a3-billing`<br>`../.waves/wave-a3-billing` | 扩展：`backend/internal/billing/**`（允许建 `credit/`、`order/` 内部子包，**不改 `billing/video/**` 逻辑**）<br>收窄：`backend/internal/app/billing_auto_refund.go`、`billing_review.go`、`credit_cost.go`、`credit_policy.go`、`finance.go`、`finance_estimates.go` 及对应测试 | `consumption_report.go`、`payment*.go`、`logical_model*.go`、`video_*.go`、共享文件 | **A1, A2** |

> **关键防碰撞检查**：
> - `internal/app` 在 Go 里是同一个 package，但 A1/A2/A3 的文件集合**完全互斥**（6 vs 3 vs 6 文件），且都不改共享的 `app/service.go`。
> - 唯一语义邻接点是 A1 的报价 DTO 与 A3 的订单创建参数：A1 只负责把 `LogicalModelQuote` 稳定在 `internal/logicalmodel`，A3 在 `app/finance.go` 侧按既有 `app.LogicalModelQuote` / 金额字段收窄，**两路无需互相 import**，从而实现完全并行。

---

## 4. 串行与并行编排时序

```text
Step 1 [串行] 调度方执行 Wave 0（基线红灯对照 + 守卫核对 + D/E 专题剥离）
   │           产出冻结基线 commit: <WAVE0_HEAD>
   ▼
Step 2 [串行] 调度方基于 <WAVE0_HEAD> 开 3 个独立 worktree（显式传 <WAVE0_HEAD>，禁止传 HEAD）
   │
   ├──▶ Step 3a [并行] Subagent A1 (internal/logicalmodel) ──┐
   ├──▶ Step 3b [并行] Subagent A2 (internal/transcode)    ──┼──▶ 各自完成窄测+build+commit，停表汇报
   └──▶ Step 3c [并行] Subagent A3 (internal/billing 扩展) ──┘
                                                             │
Step 4 [串行] 调度方按依赖顺序逐个合回并处理共享文件          ◀┘
   │  合并顺序：A2 (transcode，零基线依赖) → A1 (logicalmodel) → A3 (billing)
   │  每合一个：
   │    ① 合入分支
   │    ② 调度方落共享文件（package_roles.go / baseline.json / baseline-moves.json）
   │    ③ 跑增量门禁：go build -p 1 ./... && go test -count=1 ./internal/architecture ./internal/<pkg>...
   ▼
Step 5 [串行] Wave A 总收口验证 & 红灯对照
   │  ① 核对 app_shrink_baseline.json 未增长（624 为 2026-12-07 历史值；现为 target 0 / files []）
   │  ② 核对新增包 0 import app/handler/service/repository
   │  ③ 跑 backend 相关测试并对照 Wave 0 红灯表，确认零新增红灯
   │  ④ 统一更新台账与 VERSION / CHANGELOG（暂不 push）
   ▼
准备进入 Wave B（B1 S4 资源生命周期 + B2 S6 Agent 运行时）
```

---

## 5. Worktree 创建与验证命令模板

### 5.1 调度方派发前建 worktree（Windows PowerShell 示例）
```powershell
# 必须先锁定精确的 WAVE0_HEAD，禁止用 HEAD
$WAVE0_HEAD = git rev-parse HEAD

git worktree add -b codex/wave-a1-logicalmodel ../.waves/wave-a1-logicalmodel $WAVE0_HEAD
git worktree add -b codex/wave-a2-transcode    ../.waves/wave-a2-transcode    $WAVE0_HEAD
git worktree add -b codex/wave-a3-billing      ../.waves/wave-a3-billing      $WAVE0_HEAD
```

### 5.2 子 agent 必跑窄验证清单
每个子 agent 在各自 worktree 结束前必须实跑并贴出原始命令与退出码：
```powershell
cd backend
gofmt -l internal/<target_pkg> internal/app
go build -p 1 ./...
go vet ./internal/<target_pkg>/... ./internal/app
go test -count=1 ./internal/<target_pkg>/...
# 验证新包未反向依赖 app/handler/service/repository
go list -f '{{.ImportPath}} -> {{join .Imports ", "}}' ./internal/<target_pkg>/...
git diff --check
```
> 注意：若子 agent 在未更新 `package_roles.go` 时运行 `./internal/architecture` 报错“new package not registered in packageRoles”，这是预期提示——**不得擅自编辑 `package_roles.go`**，如实记录到「待调度方变更清单」交由调度方合并时统一登记并复跑 `./internal/architecture`。

### 5.3 子 agent 交付汇报模板（缺项视为未交付）
```markdown
1. 起始 HEAD / 结束 commit SHA：
2. 修改与新增文件精确清单（附 git status --short）：
3. 新增/扩展包导入闭包检查（go list 输出，确认无 app/handler/service/repository）：
4. 待调度方修改的共享文件清单（package_roles.go / baseline.json / app_shrink_baseline.json）：
5. 真实执行的验证命令与结果（gofmt / go build -p 1 / go vet / go test / diff-check）：
6. 未完成项、未迁移调用点与需登记的技术债（ID / 描述 / 退出条件）：
7. 是否触碰写域外文件：否
```

### 5.4 合并清理（调度方收口后）
```powershell
git worktree remove ../.waves/wave-a2-transcode
git worktree remove ../.waves/wave-a1-logicalmodel
git worktree remove ../.waves/wave-a3-billing
git branch -d codex/wave-a2-transcode codex/wave-a1-logicalmodel codex/wave-a3-billing
```
