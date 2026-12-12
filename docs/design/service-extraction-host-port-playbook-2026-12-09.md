# service 从 app 拆出：宿主/仓储窄端口抽取施工手册（2026-12-09）

> **现状校正（2026-12-11）**：本文是抽取手册，其「适用对象」——`backend/internal/app/<主题>*.go`——已不存在（step 18 删除该目录）。
> 手册的窄端口/组合根原则仍然有效：唯一组合根是 `backend/cmd/server`，宿主适配留在 `cmd/server/bootstrap/`（G5–G8 棘轮：文件清单与总行数只减不增），`internal/service` 只是别名层（16 个文件，禁止新增函数）。
> 后续若有同类抽取，落点从 `internal/app` 改为 `cmd/server/bootstrap` 或对应域包。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> **性质**：施工手册（怎么做）。**不改生产代码、不改基线、不派发施工**；供后续专项批次按此执行。
> **证据基线**：HEAD `86fc8bbf3`，实测见 [四路侦察报告](service-extraction-recon-2026-12-09.md)。示例坐标均为当前快照，施工前在目标分支复核。
> **上游裁决**：[app 拆空规划](app-composition-root-cutover-plan.md) §1/§3.2（三层分类、Port 注入、cmd 唯一组合根）、[拆除与抽包顺序](app-teardown-vs-extraction-ordering.md)（抽包与拆 app 同批）、[消费者迁移债务登记](capability-consumer-migration-debt-2026-12-09.md) `CM-BE-00/01/02`。本文不重开裁决。
> **适用对象**：任何 `backend/internal/app/<主题>*.go` 文件，只要它出现 `s.repo`、`s.coordinator.*`、`s.*Mu`、`s.<域实例>` 或直接 `*gorm.DB`/Redis 调用。

---

## 0. 结论先行

| 问题 | 答案 |
| --- | --- |
| 一句话流程 | **定消费面 → 域包定义窄 Port → cmd 写适配器 → 组合根注入 → 搬规则/状态 → 翻别名 → 删 app 实现 → 同 PR 收基线**。 |
| 能先翻别名吗 | **不能**。620 条 `app.X` 背后是宿主状态；没有 Port 时翻别名只是把编译错误换个位置，或留下第二份真相。 |
| Port 定义在哪 | 授权/读这类**消费侧能力**定义在消费侧（`taskControlGrantor` 范式）；仓储/门面这类**被复用能力**定义在能力侧（`task.TaskReadStore`、`ark.Store` 范式）。签名一律不含 `*Service`、GORM、Redis 类型。 |
| 适配器放哪 | `backend/cmd/server/`（目标态：`ark_store.go`）。过渡期允许 app 内 `xxxHost{svc}` 实现（`canvas_bridge.go:44`、`generation_bridge.go:16`），但必须登记为债务并在专项批次清零。 |
| 宿主状态怎么办 | mutex/Once、wake channel、active map、缓存、协调器、事务句柄留宿主；纯规则、归属过滤读、CAS 写调用、可重建只读缓存随域包搬或改走 Port。 |
| 什么算完成 | 四件事**同一提交**：消费点迁完 + `service` 别名改指域包 + app 旧实现删除 + 对应 baseline allowance/文件条目删除；守卫 exit 0。 |

---

## 1. 前置判据：什么条件下允许翻一条别名

逐条过，缺一不可：

| # | 判据 | 验证 |
| --- | --- | --- |
| 1 | 目标域包符号**真实存在**且类型兼容 | `grep -R 'type X\b\|func X\b' backend/internal/<域>`；`go build ./...` |
| 2 | 目标顶层包已在 `architecture/package_roles.go` 分类 | `go test ./internal/architecture -run TestPackageClassification` |
| 3 | 目标域包不回 import `service` / `app` / `handler` | `grep -R 'internal/\(service\|app\|handler\)' backend/internal/<域>` 应为空 |
| 4 | 目标若是 capability/agent 包，其自身 import 不产生新 O3 违例 | `go run ./cmd/check-architecture-baseline --base <SHA>` |
| 5 | 别名形态仍是 `type X = domain.X` / 合法常量 / 直接再导出 | `go test ./internal/architecture -run TestResponsibilities` |
| 6 | 消费方（handler）签名与 JSON wire 不变 | 相关 `go test ./internal/handler -run <Test>` |
| 7 | 若 app 保留兼容门面，复用 baseline 内已有文件路径并登记 `facadeFiles` | `responsibilities.go:9-27` + `app_shrink.go:226-233` |

`architecture` 守卫是 AST 扫描、不做类型检查（`check.go:1-5`）：**守卫绿不等于能编译**，第 1 项必须靠 build/test 兜底。

---

## 2. 六个动作模板

### 动作 1 · 圈定消费面（不改代码）

对目标 app 文件做三件事：

```bash
F=backend/internal/app/<主题>.go
grep -nE 's\.repo|s\.coordinator|s\.[A-Za-z]+Mu|sync\.|\*gorm\.DB|\bredis\b' "$F"
grep -rhoE '\b(s|svc)\.[a-z_][A-Za-z0-9_]*' "$F" | sort -u
go list -deps ./internal/<目标域> | grep internal/app   # 应为空
```

产出一张「导出符号 → 被谁调用 → 依赖哪个宿主字段」的清单。清单就是域包 API 草案；**不要照搬 app 私有 helper**。

### 动作 2 · 域包定义窄 Port

按三类选址：

| 类型 | 定义位置 | 真实样本 |
| --- | --- | --- |
| 授权 / 目标准入 | 消费侧 | `app/canvas_task_submitter.go:25-27:taskControlGrantor`（单方法 `GrantForTarget`），nil 时 fail-closed |
| 归属过滤读 / CAS 写 | 能力侧 | `task/store.go:24-30:TaskReadStore`、`:35-39:CancellationStore` |
| 仓储 / 事务 / 插件注册表 | 能力侧或 cmd 侧 | `ark/service.go:27:Store`；`task/contract.go:229-236:ControlPlane`（只收 `identity.Principal`，不收裸 userID） |

硬约束：

- Port 签名不得出现 `*repository.Repository`、`*app.Service`、`*gorm.DB`、redis client；事务用 `StoreTxPort` 之类的语义化接口，不把 GORM 回调传进域包（`app/drama_actions.go:243` 就是反例）。
- 业务语义互不透明：签名里不要出现对方领域概念（billing 不看 taskID，收 `FailureFacts`）。
- 能单方法就不聚合；`canvas.Host` 的 13 方法形状只作过渡，不新造。

### 动作 3 · cmd 写适配器

目标态样本：`cmd/server/ark_store.go:14-22`。

```go
type arkStore struct { /* repo / 窄依赖 */ }
var _ ark.Store = (*arkStore)(nil)   // 编译期接口断言
// :24-38 错误哨兵映射：仓储错误 → 域包语义错误
```

注入点：`cmd/server/main.go:174:ConfigureArkStore(newArkStore(repo))`。同理 `main.go:181:SetTaskControl`。

要求：nil / 未注册必须 fail-closed，不能静默退化成直连 repo（参照 `canvasControlBinding` 在 `taskControl == nil` 时的行为）。

### 动作 4 · 组合根注入

- 唯一权威实例放 cmd/server：`taskRuntime.Control` 在 `cmd/server/task_runtime.go:81-84` 构造，`:101-114` 与 worker/center 共享。
- 过渡期用 setter 注入 app（如 `main.go:180-182`），终态直接注册给 handler，不经过 app。
- 域实例若仍被 `xxxHost{svc}` 包装（`app/service.go:273-277`），该包装必须在同一专项批次换成 cmd 侧适配器，不能长期留在 app。

### 动作 5 · 搬规则与状态

| 必须留宿主 | 可随域包搬 / 改走 Port |
| --- | --- |
| `sync.Mutex` / `sync.Once` / `RWMutex` | 纯规则、校验、投影、状态机 |
| wake channel（`taskDispatcherWake`、`agentToolWake`） | 归属过滤读、CAS 写**调用** |
| active map（`activeCancels`、`pendingStorage`、`agentConflictStreak`） | 可重建的只读缓存（改由 Port 读取） |
| 路由目录 / 健康 / 可用性缓存与版本号 | DTO、错误消息、wire 兼容转换 |
| Redis coordinator、GORM 事务句柄、`repo`、跨消费者 grant 权威 | 领域自己的、生命周期随实例的轻量状态 |
| 测试/运行钩子（`canvasCommandMode`、`drama*Hook`） | — |

判据：把消费者换成另一个业务模块，签名仍成立才算隔离干净；若某状态被两个以上消费者共享，它属于宿主。

### 动作 6 · 翻别名 + 删实现 + 收基线（同一提交）

```bash
# 1. 翻别名：只改目标，不改形态
#    backend/internal/service/aliases_<主题>.go
#    type X = app.X  →  type X = <域包>.X
# 2. 删 app 内原实现文件（或缩为已登记的单 return 门面）
# 3. 同 PR 删 app_shrink_baseline.json 对应文件条目 / 降 target
# 4. 同 PR 删 baseline.json 对应 stale 条目；O3 import 消失则删 allowance
# 5. 债务表 CM-BE-01 条目状态 → 已销账（带 commit + 日期）
```

---

## 3. 一条真实别名怎么翻（演示）

以 `backend/internal/service/aliases_types.go:112:CanvasLibraryPage = app.CanvasLibraryPage` 为例：

| 步 | 动作 | 结果 |
| --- | --- | --- |
| 1 | 确认域包符号：`backend/internal/canvas/user_data_page.go:50:type CanvasLibraryPage struct` | 存在 |
| 2 | 确认 import 路径 `yingce/backend/internal/canvas`，无 `canvas → service` 反向 import | 依赖方向合法 |
| 3 | grep handler：`service.CanvasLibraryPage` 直接引用 0 处 | 无 handler 签名破坏 |
| 4 | **核对字段兼容性**（app 实现未读，标「待核对」） | 施工前必做，不可跳过 |
| 5 | 改为 `type CanvasLibraryPage = canvas.CanvasLibraryPage` | 别名形态合法 |
| 6 | 删 app 对应实现文件 + 同 PR 收基线 | 完成 |

验证：`go test ./internal/handler -count=1`、`go test ./internal/architecture -count=1`。

**反例**：把 `aliases_types.go:317:Service = app.Service` 直接翻成某个域包符号。它暴露整个宿主（217 次引用 / 138 handler 文件），不存在等价的单一域包；必须先按能力切成窄端口，见 §4。

---

## 4. 两种错配的后果（守卫视角）

| 错配 | 后果 |
| --- | --- |
| app 原文件删了、别名未改 | `go build`/`go test` 因 `app.X` 未定义失败；app-shrink 给 stale 告警，删基线条目后消除 |
| 别名改了、app 原实现还在 | 守卫**不会**因「重复遗留实现」自动红；若同时删了基线条目但文件仍在 → `app_shrink_file_new` 红；文件变短但 `baseline.json` 未降 → `stale_baseline` 红。留下第二份真相，专项批次结束前必须清掉 |
| 新门面文件落进 `internal/app` | `app_shrink_file_new` 硬拦；即使登记 `facadeFiles` 也不放行，必须复用基线内已有路径 |
| 目标域包未登记角色 | `package_classification` 红，且不可基线豁免 |
| 目标域包回 import service/app | `layerViolation` 红，且不可基线豁免 |

---

## 5. 最小验证命令清单

迭代期（窄测，<8 分钟）：

```bash
cd backend
gofmt -l .                                             # 必须为空
go vet ./...
go test -count=1 ./internal/architecture
go test -count=1 ./internal/service ./internal/<目标域包>
go test -count=1 ./internal/handler -run '<相关测试>'
go run ./cmd/check-architecture-baseline --base <可信基准SHA>
ls internal/app/*_bridge.go | wc -l                    # 单调下降
```

必须全量：推送前、汇总收敛、共享核心/workflow、未映射 backend 路径。`service/aliases_*.go` 与 `architecture/**` 在 `scripts/verification-policy.mjs` 中**无窄测映射**，改动会扩成 full backend（`scripts/verification-plan.mjs:237-248,344-351`）。全量入口：

```bash
cd <repo> && bun scripts/verify-before-push.mjs
# CI: node scripts/verification-execution.mjs ...（.github/workflows/quality.yml:122-152）
```

注：实际路径是 `scripts/verification-policy.mjs`，不是 `web/scripts/...`。

---

## 6. 反模式清单

| 反模式 | 后果 |
| --- | --- |
| 先翻别名、后补 Port | 编译失败或第二份真相；违背 [拆除与抽包顺序](app-teardown-vs-extraction-ordering.md) §3 的裁决 |
| 把接线塞回 app 过渡 | 撞 app-shrink 棘轮；参照 [BREAKPOINT §4](foundational-capability-construction-2026-12-06/BREAKPOINT-2026-12-06.md) 的 +485 行实证 |
| 把 `*gorm.DB` / GORM 回调传进域包 | 域包与底座强绑定；`drama_actions.go:243` 是待改样本 |
| 新造聚合型 `Host` 接口 | 把宿主整体搬进域包，等于换个地方重建 `app.Service` |
| 放宽基线 / 删断言 / 把新文件登记进基线来「修绿」 | 明确禁止；基线只减不增 |
| 只删 app 文件不改别名，或只改别名不销账 | 编译失败或账实不符 |
| 在新分支上默认「bridge 已 17→0」 | 当前 HEAD 与可见 worktree 均无 0；必须重取 |

---

## 7. 边界声明

1. 本文是施工规范，不含任何生产代码改动；未 add/commit/push。
2. 所有示例坐标是 HEAD `86fc8bbf3` 快照；`CanvasLibraryPage` 字段兼容性标「待核对」，是演示不是已验证的迁移。
3. 批次划分、主题优先级与债务条目见 [模块拆分债务清单](service-extraction-module-debt-2026-12-09.md)；消费点事实源仍为 [消费者迁移债务登记](capability-consumer-migration-debt-2026-12-09.md)。
