# 第六份基准规范：Arch Guard v2（Gen2 按性质判定 + 结构免疫守卫）

> **性质**：`D:\DevProjects\bashArt-greenfield\backend\scripts\arch\` 的下一代升级规范。  
> **生效时机**：**Slice 2（Batch 2A 返修 + Batch 2B）全部验收合流后、Slice 3（Canvas 2.0）开工前**统一实装（施工期不突然加严守卫打断进行中的 `dsh` 会话）。  
> **上游依据**：[00-overall-construction-map.md](00-overall-construction-map.md) §2.3、[domain-package-discipline-2026-12-14.md](../design/gen2/domain-package-discipline-2026-12-14.md) §4A / §7 / §7.1、[canvas-construction-plan-2026-12-14.md](../design/build/canvas-construction-plan-2026-12-14.md) §3.2 / §3.6。

---

## 一、升级目标：把人工复审经验固化为编译/守卫期硬红线

Slice 1 与 Slice 2 暴露出两类仅靠“人记住写对”极易复发的问题：
1. **已有 Gen2 规则与 `scripts/arch/` v1 脱节**：`g1_export_surface.go` 仍用数字阈值当硬报错、`g5_subpackage_discipline.go` 定义了 `ioRoster()` 却未接入 `g5InternalImports`、域根缺正面三类白名单（导致根包散落 `.go` 文件及 `wire/` 逃逸）。
2. **高频安全/一致性 P0/P1 缺乏静态拦截**：如 `NoRoute`/空路径绕过、`DELETE` 路由漏校验 `/`、`actor == ""` 落库后才校验、状态表 `UPDATE ... WHERE id = ?` 缺前置状态 CAS、纯 `fakeDB` 掩盖 SQL 方言缺陷。

Arch Guard v2 保持**零 baseline、零豁免、全部自带正反例单测**。

---

## 二、现有 `G1–G7` 的 3 项对齐改造

### 1. `G1`（`g1_export_surface.go`）：性质硬拦截 + 数量降级观测
- **硬门禁（失败退出非 0）**：
  - `api/` 只允许 4 类导出（接口、DTO 值类型、常量、sentinel error）；禁止导出包级函数（`api/contracttest` 除外）、GORM struct tag、`*gorm.DB`、`repository` 类型；
  - `<sub>.go` 必须且仅有 1 个 `New(deps Deps) (*T, error)`，仅允许导出 `T`、单向接口、`New` 与必要值类型；**禁止接口方法把 `*T` 或同包实现双向回传**；
  - 禁止在 `api/` 或同一域内重复定义第二份通用能力实现（如域内自算 `Quote`/自建 `AdminGate`）。
- **观测输出（`[observe]` 打印报告，不阻断 CI）**：
  - `api/` 导出符号数与接口数（参考线 `40 / 12`）、`<sub>.go` 导出符号与方法数（参考线 `10 / 3`）。

### 2. `G3`（`g3_deps_refs.go`）：对齐 `canvas-construction-plan` §3.2 口径
- `*/api/deps.go` 中声明的端口接口仅禁止**跨域**引用；
- 允许同域 `module.go`、`surface/*`、`api/**` 与 `assembly/` 引用；
- 允许 `store/` 通过结构化方法集匹配实现端口而不强制 import `api/deps.go`（由 `assembly/` 做 `var _ api.Store = ...` 编译期断言）。

### 3. `G5`（`g5_subpackage_discipline.go`）：正面三类白名单 + 接通 `ioRoster()` + 7 类 DI 旁路
- **域根正面三类白名单**（在原有 8 类黑名单目录之上先验正面）：
  - `capability/<p>/` 或 `modules/<m>/` 根目录**只允许**出现：① `api/` ② `facade.go`、`module.go`（及 `*_test.go`）③ 平铺不变量子包目录 + `store/` + `surface/<consumer>/`；
  - 禁止根目录散落其他工具/逻辑 `.go` 文件（直接拦住 `matching.go`、`references.go`、`manifest.go` 类逃逸）。
- **强制子包内脏目录名 `internal/`**：
  - 不变量子包下禁止出现非 `internal/` 的常规子目录（直接拦住 `wire/` 等逃逸，确保 Go 编译器物理隔离生效）；
  - 允许 `module.go` 与 `surface/*` import 同域 `facade.go` 与 `api/deps`，禁止不变量子包 import `facade.go`。
- **接通 `ioRoster()`（修复 v1 空转漏洞）**：
  - 在 `g5InternalImports` 中**强制调用 `ioRoster()`**：凡属于 IO 能力名册（`store`、`billing`、`assets`、`task`、`generation`、`audit`、`eventbus`、`policysettings`、`identity` 等）的兄弟包，即使出现在 `dag.txt` 内，也严禁在 `<sub>/internal/` 直接 import，必须走 `Deps` 端口；
  - 同步拦截在 `Deps` 中声明兄弟纯值类型（纯值应走门面边）。
- **补全 7 类 DI 旁路检测（对齐 `G4` + §4A.3）**：
  - 封堵 `func` 字段依赖袋（`>=5` 或嵌入运行时）、`Option` 变参、`init()`、非常量/非 `Err*` 包级可变 `var`、`sync.Once`、`Set*` 后置注入、`context.WithValue` 传依赖。
- **增加 `blast radius = 0` 检查脚本**（CI 变更集模式）：当改动落在单一不变量子包内时，若同域其他不变量子包出现联动改动则告警/阻断，`api/` DTO 变更需显式标注契约变更。

---

## 三、新增 2 条“结构免疫”守卫（`G8` & `G9`）

### `G8` · `http-safety-hygiene`（扫描 `*/surface/http/*.go`）
1. **显式路由安全策略（Default-Deny）**：每个路由注册/分组必须显式绑定认证或公开只读策略函数（如 `RequireAuth`、`RequireAdmin`、`PublicSafe`），禁止无门禁裸挂 handler。
2. **禁止 `NoRoute` / 空路由放行漏洞**：只读/配额守卫中间件内，禁止出现对 `route == ""` 或 `NoRoute` 直接 `return`/`Next()` 放行的分支。
3. **路径段截取完整性检查**：凡使用 `strings.TrimPrefix(..., "/...")` 解析 `:id` 的端点（尤其 `DELETE` / `PUT` / `PATCH`），必须紧跟 `id == "" || strings.Contains(id, "/")` 校验，防止多段路径误匹配。

### `G9` · `mutation-invariants`（扫描 `*/module.go`、`*/store/*.go`）
1. **审计与 `actor` 前置守卫**：凡注入 `audit.Recorder` 的写方法，禁止在 `store.*` 写操作调用**之后**才检查 `actor == ""` 或记录前置参数错误（推荐统一走 `withAdminAudit(actor, fn)` 包装）。
2. **核心状态表 CAS 更新门禁**：`store/` 中针对 `tasks`、`billing_orders`、`route_attempts`、`resource_deletion_jobs` 等状态表的 `UPDATE ... SET status/dispatch_state = ...`，`WHERE` 子句必须包含前置状态条件或版本号条件（如 `AND status = ?`、`AND dispatch_state = ?`、`AND version = ?`），严禁仅凭 `WHERE id = ?` 无条件覆盖。
3. **实库迁移测试强制门禁**：每个含 `store/` 的包必须存在至少 1 个调用 `migrations.Apply` 的真实 SQLite `:memory:` 测试文件（禁止仅以 `fakeDB` 冒充持久层测试）。

---

## 四、Slice 3 / Slice 5 预留守卫扩展（按分片按需开启）

| 预留规则 | 启用阶段 | 检查内容 |
| --- | --- | --- |
| **`C1` 出域结构净化** | Slice 3 (`modules/canvas`) | 交给 `task`/`generation` 的 `Submission` 及其嵌套字段与 JSON tag 严禁包含 `nodeId`/`slotId`/`canvasId`/`scopeId`/`edge`。 |
| **`C2` 禁止裸字段路径字面量** | Slice 3 (`modules/canvas`) | `write`/`view`/`surface` 禁止出现裸存储路径字面量（如 `"geometry.x"`），统一引用 `node` 字段声明常量（行级中性的 `store/` 例外）。 |
| **`F1–F3` 前端绿地守卫** | Slice 5 (`web/`) | `@/features/<x>` 仅允许经 `index.ts` 导入；前端 IO 名册（`fetch`、`EventSource`、`localforage`、路由、媒体 SDK）禁入 `ui/`/`model/`；删域可构建验证；无 AntD 导入与无模块顶层 `translate()`。 |

---

## 五、升级验收清单
1. `scripts/arch/` 下每条新增/修改规则（`G1`、`G3`、`G5`、`G8`、`G9`）均配备正例 + 负例 Go 单元测试。
2. 在完整仓库上跑通 `powershell -ExecutionPolicy Bypass -File .\scripts\arch\check.ps1`：0 findings、0 baseline、G7 全目标孤立 `-race` 通过。
