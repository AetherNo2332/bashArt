# `cmd/server/bootstrap` 拆空与组合根防二次膨胀方案（2026-12-10）

> **背景**：截至 PR #10（`codex/composition-guard-wiring` Step 18，`9aada8da2`），外部消费端与历史门面指标已全部归零：`internal/app` 生产文件 `546 → 0`、`*_bridge.go` `17 → 0`、`handler` 对 `*service.Service` 棘轮 `197 → 0`、`internal/service` 对 `app.` 引用 `620 → 0`。  
> **核心问题**：虽然 `internal/app` 物理消失，但强绑定 `s.repo`、锁与运行时状态的 `app.Service` 单体并未被真正拆散，而是以 `bootstrap.Host` 的形态整体平移到了 `backend/cmd/server/bootstrap`，造成组合根二次膨胀。

---

## 1. 现状盘点（实测基线）

在 `backend/cmd/server/bootstrap` 中当前共存在：

- **生产文件**：**200 个 / 32,998 行**
- **测试文件**：**626 个 / 109,820 行**

### 1.1 生产文件构成

| 分类 | 文件数 | 说明与代表文件 |
| --- | ---: | --- |
| `step17_*` | 56 | Step 17 迁出的 `agent_*` / `cloud_agent_*` 适配与宿主方法包装 |
| `step16_*` | 45 | Step 16 迁出的 `task_*` / `provider*` / `workflow*` / `text*` 适配 |
| `cloud_agent_*` | 36 | Step 18 平移的核心编排与状态机（单文件 528–683 行，如 `cloud_agent_output_recovery.go` 683 行、`cloud_agent_context_budget.go` 656 行、`cloud_agent_pi_turn.go` 568 行） |
| `step15_*` | 29 | Step 15 内容生产域适配（`drama`/`project`/`canvas`/`creation`/`appearance`） |
| `step14_*` | 8 | Step 14 管理/渠道/模型路由适配 |
| `host_*.go` | 4 | `host_0.go`（454 行）、`host_1.go`（194 行）、`host_adapter_0.go`（348 行）、`host_adapter_1.go`（239 行） |
| 其余独立/域装配 | 22 | `prepare.go`、`ecommerce_*`（4）、`ark_*`（2）、`storage_*`（2）、`step13_*`（1）等 |

### 1.2 `*Host` 单体真实分布

全包 200 个生产文件中，**真正带有 `(*Host)` 方法接收者的仅 40 个文件**：
- `cloud_agent_*.go`：**35 个**
- `host_*.go`：**4 个**
- `prepare.go`：**1 个**

其余 **160 个文件**绝大多数是围绕 `*Host` 或跨端口 DTO 编写的无状态适配器、宿主包装与兼容投影。

### 1.3 为什么会二次膨胀（4 个根因）

1. **`app.Service` 改名 `bootstrap.Host` 平移**：强绑定 `s.repo`、锁、coordinator 的方法未完全拆成“域包纯逻辑 + 极薄 `cmd` 适配器”，而是直接将 `func (s *Service)` 改为 `func (s *Host)`（例如 `cloud_agent_pi_turn.go` 仍在 `bootstrap` 内直接调用 `s.repo.TaskForUser`、解析 `ResultJSON`、构造领域错误）。
2. **架构守卫对 `cmd/` 存在盲区**：`app_shrink`、O3、`package_roles.go` 主要约束 `internal/`；`backend/internal/architecture/check.go` 中 `layerOf` 对 `cmd/` 返回 `""`，且 `InAgentScope` 仅对 `cmd/server/bootstrap/cloud_agent_*.go` 与 `agent_*.go` 生效，其余 `step*` 文件无体积/文件数棘轮与业务方法禁令。
3. **按 Step 流水号堆积碎片 + 各自补兼容投影**：Step 14–17 按步编号落了 138 个文件；跨窄端口后因 `json.RawMessage -> any` 丢失 `int`/`int64`/`[]map[string]any` 具体类型，多个工具在 `bootstrap` 各自修补 `legacy projector`，直接诱发 Step 18 收口期的多起回归（`TestCloudAgentStoryboardPrecisionAndPermission`、`TestCloudAgentModelDetailsProjectBillableCombinations` 等）。
4. **626 个白盒测试整体迁入**：原 `internal/app/*_test.go` 绑死全量 `Host` 装配，在 `bootstrap` 形成 11 万行单包测试雪球，使微调组合根触发大范围回归且定位困难。

---

## 2. `cmd/server/bootstrap` 拆空方案（Phase 2）

**终态目标**：销毁 `type Host struct` 中心单体，使 `cmd/server/bootstrap` 只承担 **进程生命周期（DB/Redis/Coordinator/Worker）+ 各域 `application.New(...)` 装配 + HTTP `domain_routes` 注入**；目标体量压降至 **≤ 20 个生产文件 / ≤ 2,500 行**。

### 阶段 B1：收敛 `json.RawMessage -> any` 兼容投影 & 厘清状态所有权
先止血 Step 18 暴露出的两类结构问题，避免拆解过程中继续扩散：
- **单一边界兼容层**：将分散在各工具/适配器的 `legacy projector`（`[]map[string]any`、`int64`、`InputConstraint`/`OptionConstraint`）收敛到显式的边界兼容 DTO 转换文件（只存在于组合/兼容层，严禁回流到领域包导出签名），并逐步将调用方与测试迁往强类型结构体。
- **统一状态持久化所有权**：明确如 `mediaflow`（`Calls`/`CallIndex`）与 `batch.CallID` 的事务归属，由单一事务所有者持久化 dispatch attachment，消除 Host 在调用前补写带来的竞争与双重职责；保持 `migration gate` 先于依赖型 fail-closed（如 `AgentMediaForStore`）。

### 阶段 B2：剥离 35 个 `cloud_agent_*` 的 `(*Host)` 方法下沉回域包
这是砍掉一半体量（~1.8 万行）的关键批次：
- **定义窄端口**：在 `internal/agent/...`（通用 Pi/Context/Budget/Turn/Recovery/Timeout）与 `internal/canvas/agentadapter/...`（画布/分镜/导演/媒体批）定义最小语义化端口（如 `RunStore`、`TaskLookup`、`LeaseStore`、`MediaDispatchStore`），签名严禁出现 `*Host`、`*repository.Repository`、`*gorm.DB`、Redis client。
- **规则下沉**：将 35 个 `cloud_agent_*` 中的状态机、上下文裁剪、错误映射、JSON 编解码迁入对应域包（严守 **O3：`internal/agent` 零 `business_domain` 依赖**）。
- **薄适配器留守**：`cmd/server` 仅保留参照 `cmd/server/ark_store.go` 范式的几十行级 repo 适配器实现。

### 2.1 执行进展（2026-12-11）

- B2 的 17 个候选已全部迁出；`cmd/server/bootstrap` 降至 **174 个生产文件 / 32,584 行 / Host 418 方法 / 678 条 composition allowance**。
- 最后三批：preflight（prewarm/read/node models → `runops`，preflight execution → `mediaflow`，纯 codec → `creationplatform/application`）、usage_anchor（usage store/events → `agent/runtime`，generation batch → `sessiontask`，canvas read → `runops`）、output_recovery（runtime context → `canvasruntime`，read projection → `readprojection`，director/stop/lease → `runops`，recovery ports → `runlife`）。
- 剩余 B3 目标：销毁 `Host`、把 14 个未入映射的 step 生产文件与 68 个 step 标识符按职责合并/重命名；完整业务回归、`P2-B1-VERIFY` 与已知测试债仍待收敛。

### 阶段 B3：销毁 `type Host struct`，按域拆散 `step14–17_*`
- **取消 `Host` 聚合**：将 `host_0.go` 中 50+ 个域实例字段拆成彼此独立的领域装配单元（`composeAgentRuntime`、`composeCanvasRuntime`、`composeTaskRuntime`、`composeEcommerceRuntime`、`composeChannelModel` 等），彼此仅通过窄端口接口传递能力，彻底删除 `type Host struct` 与 `NewHost()`。
- **合并并重命名 `step13–17_*`**：将 139 个按流水号命名的适配器按真实领域职责合并归位，删除纯粹因中转 `*Host` 而存在的薄包装，不再保留 `stepXX_*` 文件名。

### 阶段 B4：626 个 `legacy_*_test.go` 随逻辑下沉解耦
- **单测回流域包**：纯规则与状态机单测随 `cloud_agent_*` 一起迁回 `internal/agent/...`、`internal/canvas/...`、`internal/task/...` 等，使用内存端口 stub 跑毫秒级单测。
- **组合根只留集成验收**：`cmd/server/bootstrap` 仅保留端到端装配校验、跨模块真实事务/生命周期冒烟测试，打破 11 万行单包测试雪球。

---

## 3. 防止 `cmd/` 二次膨胀的硬守卫设计（Phase 2 同期落地）

基于 `backend/internal/architecture/composition_guard.go` 现状：`compositionFindings(src)` 在 `isCmdServerSource(src.path)` 分支目前仅执行 `cmdServerImportFindings`（只检查禁止 `import internal/app`），且 `check.go` 的 `InAgentScope` 在 `cmd/server/bootstrap` 仅覆盖 `cloud_agent_*.go` 与 `agent_*.go`。因此直接复用现有 AST 扫描器与棘轮机制，在 `backend/internal/architecture/` 补齐以下 **4 条硬守卫**，确保“拆完不反弹”：

| 守卫 | 挂载位置 | 检查目标 | 规则、门槛与棘轮 |
| --- | --- | --- | --- |
| **G5 · `cmd_bootstrap_shrink` 双棘轮** | 新增 `cmd_bootstrap_shrink.go` + `cmd_bootstrap_shrink_baseline.json` | `backend/cmd/server/bootstrap` 非测试 `.go` | 复用 `app_shrink.go` 机制，冻结当前 200 个生产文件清单与总行数（32,998）为只减不增棘轮，禁止再按 `stepXX_*` 流水号新建文件；压降至目标阈值（≤ 20 文件 / ≤ 2,500 行）后锁死上限。 |
| **G6 · 组合根禁用上帝结构体** | `composition_guard.go` (`isCmdServerSource`) | `backend/cmd/server/...` 所有 `ast.StructType` | 扫描非测试文件中的结构体字段数，超过阈值（如 > 10 个服务/仓储字段）即报错 `cmd_god_struct`；现存 `host_0.go:Host` 字段数暂入 `cmd_composition_ratchet.json` 只减不增直至删除。 |
| **G7 · 组合根禁用业务方法挂靠与复杂度豁免** | `composition_guard.go` + `ast.go` | `backend/cmd/server/bootstrap` | 组合根仅允许 `New*`/`Compose*`/`Register*` 装配函数与极薄单接口适配器（如 `ark_store.go`）；用棘轮锁死现有 `(*Host)` 方法数只减不增、禁止新增超过 5 个方法的组合根接收者，并对 `bootstrap` 全包启用函数行数/圈复杂度检查（`step*` 与 `cloud_agent_*` 现存超标随迁消减）。 |
| **G8 · 统一跨边界扫描范围** | `check.go` (`InAgentScope`) + `composition_guard.go` | `backend/cmd/server/bootstrap` 全包 | 将 `untyped_protocol_map` 导出边界扫描、`*gorm.DB` 直传禁令及跨多域+`repository` 同时混编限制覆盖至 `cmd/server/bootstrap` 全部文件，消除 `step*` 盲区。 |

### 3.1 受控语义重命名（2026-12-11 实装）

- **G5 `renames`**：`cmd_bootstrap_shrink_baseline.json` 记录 `{from,to}` 文件路径迁移。校验旧路径存在于上一版、已从当前清单删除、目标为当前新文件、目标 basename 非 `step[0-9]+`、映射唯一且不可链式；文件数与 `total_lines` 不增长。证据按一次性消费：上一版已记录的映射视为历史，不再授予新文件额度，重放旧路径会按新增文件拒绝。
- **composition `moves`**：`cmd_composition_ratchet.json` 记录 `{from,to,reason}` 债务 ID 迁移。只允许同规则种类（boundary/god_struct/receiver/untyped_protocol_map/mixed_domains）之间转移，目标额度 `max` 不得增加，旧 ID 必须删除，目标必须是 bootstrap 包或其非 step 文件；同样按一次性证据消费，历史 move 不再授权旧额度。
- **B3a 实测应用**：按合流后的真实扫描分三批执行，共 61 个 `step13–16` 生产文件、215 条 composition ID（step13/14 32 条、step15 63 条、step16 120 条）。合流后仍为 177 文件 / 33,093 行 / Host 426 方法 / 701 条 allowance；未新增或回加额度。
- **偏差与残量**：`step15GenerationStore` 因与 `step16GenerationStore` 目标同名改为 `creationGenerationStore`；`step15Workbench` 因与 `internal/workbench` 导入冲突改为 `creationWorkbench`。B3a 映射未覆盖的 14 个 step 生产文件与 69 个 step 标识符仍保留，需下一版映射后处理。

---

## 4. 与原 `refactor-playbook`（B1–B5）规划对照

对照 `docs/design/app-composition-root-cutover-plan.md` 与 `app-teardown-vs-extraction-ordering.md`：
- **原计划终态**：`cmd/server` 仅做一次性构造与注入；`cloud_agent` 等业务编排归属各自业务/Agent 域包（“不新建统一的层去接住编排——那只会换壳重建一个组合根”）。
- **PR #10 真实进展**：Steps 1–13 严格按原计划清零 `*_bridge.go` 与外部消费面；Step 14–18 因缺失针对 `cmd/` 的 G5–G8 守卫，在 18 步硬期限压力下将 `app.Service` 改名 `bootstrap.Host` 平移至 `cmd/server/bootstrap`。
- **本方案定位**：把 B5 未走完的最后半程拉回原计划正轨——将 `bootstrap` 内 35 个 `cloud_agent_*` `(*Host)` 方法剥回 `internal/agent` 与 `internal/canvas/agentadapter`，销毁 `Host` 单体，并用 G5–G8 补齐原本缺失的 `cmd/` 守卫。

---

## 5. 执行次序建议

1. **当前（PR #10 收口）**：由 OpenCode 跑通暂停现场的最后 5 个回归用例并完成全套 Step 18 验收、本地提交与 PR #10 补推，先锁死 `internal/app = 0`、`handler = 0`、`service app. = 0` 里程碑。
2. **下一步（PR #11：先立守卫再拆 `bootstrap`）**：
   - 第 1 步先落地 **G5–G8 守卫与 `cmd_bootstrap_shrink` 基线**（阻止继续膨胀）；
   - 第 2 步完成 **阶段 B1（兼容 DTO 收口 + `mediaflow` 所有权厘清）**；
   - 第 3–4 步分批执行 **阶段 B2–B4（35 个 `cloud_agent_*` 下沉 → 销毁 `Host` 与 `step*` 合并 → 测试随逻辑回流域包）**，直至 `cmd/server/bootstrap` 收敛为极薄组合根。
