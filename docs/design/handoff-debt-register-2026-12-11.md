# 画布能力层接手：P0 基线红灯债务登记（2026-12-11）

> 性质：P0 只读基线验证产物。**只登记，不改任何业务代码或测试**。
> 依据：`canvas-capability-handoff-orders-2026-12-11.md` §2 P0；`AGENTS.md` §8/§10（验证纪律与硬/软门禁）。
> 执行环境（事实）：分支 `codex/local-changes-bundle-pr9`，实测 HEAD `2e4ad96f4`（施工单写的是 `ca9e3f5ed`，说明写单后 HEAD 已前进；见 "基线漂移"）。
> 工作区（事实）：`git status --short` 共 298 项（261 项 ` M` 已跟踪修改 + 37 项 `??` 未跟踪），非本批产生，本批未触碰、未 add、未 commit。

## 1. 真实验证命令与输出摘要（事实）

| # | 命令（在仓库根或注明子目录执行） | 退出码 | 关键输出 |
| --- | --- | ---: | --- |
| V1 | `cd web && bun run typecheck`（脚本为 `tsc --noEmit --incremental false`） | 0 | `$ tsc --noEmit --incremental false`，无诊断输出 |
| V2 | `cd backend && go test ./internal/architecture/... -count=1` | 0 | `ok yingce/backend/internal/architecture 16.059s` |
| V3 | `cd backend && go vet ./...` | 0 | 无输出（全量 vet 通过） |
| V4 | `cd web && bun test test/canvas-capability-manifest.test.ts test/canvas-capability-accessors-guard.test.ts test/model-capabilities.test.ts test/generation-contract-option-accessor.test.ts` | **1** | `44 pass / 2 fail / 362 expect() calls`；2 处 hash 断言失败，详见 D1/D2 |
| V5 | `cd web && bun run capability:check`（脚本 `node scripts/canvas-capability-guard.mjs --gate`） | 0 | `扫描 1650 个文件，门禁命中 capability-contract-deep-access=15, capability-type-membership=1, capability-size-mirror=2；baseline 冻结 18/4 条`；`门禁通过：无超出 baseline 的违规，且 baseline 额度已用满` |

为定位 D1/D2 追加的只读验证（事实）：

| 命令 | 退出码 | 关键输出 |
| --- | ---: | --- |
| `cd backend && go test ./internal/canvas/capability/... -count=1` | 0 | `ok yingce/backend/internal/canvas/capability 0.436s` |
| `cd backend && go test ./internal/canvas/contract/... -count=1` | 0 | `ok .../canvas/contract` + `? .../contract/generate [no test files]` |
| `cd backend && go build ./internal/generation/... && go test ./internal/generation/... -count=1` | 0 | `ok .../generation`、`ok .../generation/polling` |

## 2. 红灯清单（逐条）

> 分类口径：**(a)** 契约有意变更、同批测试未改 = 软门禁，登记即可；**(b)** 真回归 = 硬门禁，标红并说明阻塞批次。
> 本批 2 盏红灯**全部为 (a)**；**无 (b) 类硬门禁红灯**。

### D1 — DEBT-P0-001：(a) 软门禁 — capability manifest hash 断言陈旧

- **现象**（V4 原文）：`canvas-capability-manifest.test.ts:76` → `Expected: "4f742cb2...f16d5387"` / `Received: "86c40194...da4f3e2"`；用例 `capability manifest 生成物读取 > schemaVersion/hash/character variant 来自生成物` fail。
- **根因归属（推断，有事实支撑）**：契约有意变更 + 同批测试未改。事实链：① `git show HEAD:web/src/lib/canvas/canvas-capability.generated.json` 的 hash 为 `4f742cb2...`，HEAD 测试断言同为 `4f742cb2...`（HEAD 两者一致）；② 工作区生成物 `canvas-capability.generated.json:3` 已重生成到 `86c40194...`，diff 显示 4 处 `count` 字段从生成字段表移除（合同字段变更导致 hash 变更）；③ 后端守卫 `backend/internal/canvas/capability/manifest_golden_guard_test.go:19` 已把 `manifestGuardHash` 锁到 `86c40194...` 且 V2/追加测试通过（后端已认账新 hash）；④ 两份前端测试文件状态为 ` M`，但 `git diff` 中**未出现**该 hash 行的修改（断言常量未随契约更新）。
- **影响路径**：`capability-manifest.ts:131`（`CAPABILITY_MANIFEST_HASH = manifest.hash`）→ 测试断言。运行时代码无回归（V4 中该文件其余 11 个用例全 pass）。
- **临时方案**：不改代码，登记；把测试常量 `4f742cb2...` 更新为 `86c40194...` 作为对应批次的同批测试修改（见"退出条件"）。
- **硬软门禁**：软门禁（(a) 类）。注意：V4 命令本身退出码为 1，若被 CI 直接选用会显红，但按施工单分类，契约变更已由后端守卫确认，属"同批测试未改"。
- **退出阶段**：P1（节点 spec 投影收口，写集含 `web/test/*`）。
- **退出条件**：`canvas-capability-manifest.test.ts:76` 的 hash 断言与 `canvas-capability.generated.json` / `canvas-node-spec.generated.json` 的 hash 同源（现为 `86c40194...`），且 V4 中该文件全绿；重生成后三份生成物 hash 一致。

### D2 — DEBT-P0-002：(a) 软门禁 — 访问器守卫 hash 断言陈旧

- **现象**（V4 原文）：`canvas-capability-accessors-guard.test.ts:90` → `Expected: "4f742cb2...f16d5387"` / `Received: "86c40194...da4f3e2"`；用例 `三面访问器与 capability golden 对齐 > 版本、hash 与声明存在性对齐 v7 golden` fail。
- **根因归属（推断，有事实支撑）**：与 D1 同源，契约有意变更 + 同批测试未改。同文件其他断言已按删除的访问器改写（如 `getDocumentMergePolicy`→`fields.find(...)`、`getConnectionPolicy`→`connection.acceptedInputKinds` 等，见该文件 diff），唯独 hash 常量留在旧值；后端 golden 守卫已锁 `86c40194...`（`manifest_golden_guard_test.go:19`）并通过。
- **影响路径**：测试读取的 golden hash（`web/src/lib/canvas/canvas-document-contract.generated.json` 与 `canvas-capability.generated.json`，两者 hash 均为 `86c40194...`）→ 断言。运行时访问器行为无回归（该文件其余 5 个用例全 pass）。
- **临时方案**：同 D1，登记；不改代码。
- **硬软门禁**：软门禁（(a) 类）。
- **退出阶段**：P2（生成合同门面收口，写集明确含 `web/test/canvas-capability-accessors-guard.test.ts`）。
- **退出条件**：`canvas-capability-accessors-guard.test.ts:90` hash 断言更新为 `86c40194...`，且 V4 中该文件全绿。

### 基线观察项（非红灯，登记为施工约束）

- **B1 — baseline 额度已用满**：V5 事实输出 `baseline 冻结 18/4 条` + `baseline 额度已用满`。含义（推断）：P1/P2 写集触及 `lib/canvas/**`、`canvas-capability-baseline.json` 时**不能新增**任何 `capability-contract-deep-access` / `capability-type-membership` / `capability-size-mirror` 违规，只能减少；否则 V5 会由绿转红（硬门禁：baseline 只降不升，见 `AGENTS.md` §3）。
- **B2 — 报告层提示（不阻断）**：`capability-coverage-gap`：`REFERENCE_TARGET_TYPES` / `REFERENCE_SOURCE_TYPES` 中 golden 有 `batch-table` 而前端未覆盖；`capability-unconsumed-flag`：`duplicable` / `secret` / `wrap` / `maxRunes` 未在声明层外消费。按施工单 V5 判据为"不阻断"，且与 `architecture-current-state` §9 中 `batch-table` 退役方向一致，非本批红灯。

### 基线漂移（事实，供负责人裁定）

- 施工单写 HEAD `ca9e3f5ed`、294 项改动；实测 HEAD `2e4ad96f4`、298 项改动（261 M + 37 ??）。本批以实测为准，未回滚、未清理。

## 3. P1–P3 起点文件状态核对（只核对，未修改）

编译/类型结论依据 V1（tsc 全绿）、V3（go vet 全绿）、追加的 capability/contract/generation 包测试与构建（全绿）。"实质内容"=非空且有可编译的类型/函数/数据；"纯新增未跟踪"=`git status --short` 为 `??`。

### P1（节点 spec 投影收口）

| 文件 | 状态 | 行数 | 实质内容 | 编译/类型错误 | 判定 |
| --- | --- | ---: | --- | --- | --- |
| `backend/internal/canvas/capability/manifest_node_spec.go` | `??` | 58 | 有（`ManifestNodeSpec`、`ManifestNodeSpecTable`、`NodeSpecTableOf`、`MarshalNodeSpecTable`） | 无（追加 capability 测试通过） | 纯新增未跟踪 + 半成品，可接续 |
| `web/src/lib/canvas/canvas-node-spec.ts` | `??` | 71 | 有（第三份生成物门面 + 类型，import `canvas-node-spec.generated.json`） | 无（V1 通过） | 纯新增未跟踪 + 半成品，可接续 |
| `web/src/lib/canvas/canvas-node-spec.generated.json` | `??` | 420 | 有（schemaVersion `canvas-capabilities/v7`、hash `86c40194...`、nodes 表） | 无（JSON，hash 与另两份同源） | 纯新增未跟踪 + 已生成，可接续 |
| `web/src/constant/canvas.ts` | ` M` | 155 | 已改（已跟踪修改） | 无（V1 通过） | 已存在的改动，需核对是否仍重复声明尺寸/标签 |

### P2（生成合同门面收口）

| 文件 | 状态 | 行数 | 实质内容 | 编译/类型错误 | 判定 |
| --- | --- | ---: | --- | --- | --- |
| `web/src/lib/canvas/generation-contract.ts` | ` M` | 440 | 有（已跟踪修改） | 无（V1 通过） | 半成品，可接续 |
| `web/src/lib/canvas/generation-contract.generated.ts` | ` M` | 265 | 有（已跟踪修改） | 无（V1 通过） | 半成品，可接续 |
| `backend/internal/canvas/contract/generation.go` | ` M` | 369 | 有（已跟踪修改） | 无（追加 contract 测试通过） | 半成品，可接续 |
| `web/scripts/canvas-capability-baseline.json` | ` M` | 25 | 有（冻结 18/4 条，见 B1） | 无（V5 通过） | 已改，注意"只降不升" |

### P3（值域收后端）

| 文件 | 状态 | 行数 | 实质内容 | 编译/类型错误 | 判定 |
| --- | --- | ---: | --- | --- | --- |
| `backend/internal/generation/capability_catalog.go` | `??` | 125 | 有（目录类型 + `CapabilityOptionControl`/`CapabilityOptionConstraint`/`CapabilityOption` 等） | 无（`go build`/`go test ./internal/generation/...` 通过） | 纯新增未跟踪 + 半成品，可接续 |
| `web/src/lib/model-capabilities.ts` | ` M` | 843 | 有（已跟踪修改） | 无（V1 通过；`model-capabilities.test.ts` 11/11 pass） | 半成品，可接续 |
| `web/src/lib/doubao-audio-voices.ts` | 无变更（已跟踪、干净） | 118 | 有（现有值域表，尚未迁出） | 无（V1 通过） | 未开始，P3 按 §0.1 裁决决定是否 re-export/删除 |

## 4. 结论（可否安全施工）

- **硬门禁**：V1/V2/V3/V5 全绿；无 (b) 类真回归红灯。P0 在"无未登记红灯"意义上收口完成。
- **软门禁**：D1、D2 两盏 (a) 类陈旧 hash 断言，已登记；**不阻塞** P1/P2 起步，但必须在对应批次把测试常量更新到 `86c40194...` 并复跑 V4，否则会随批次交付持续显红。
- **P1 起点**：可安全施工（3 个纯新增未跟踪半成品 + 1 个已改文件，无编译错误）。前置：修 D1；遵守 B1（baseline 只降不升）。
- **P2 起点**：可安全施工（3 个已改半成品 + baseline，无编译错误）。前置：修 D2；遵守 B1。
- **P3 起点**：可安全施工（1 个纯新增未跟踪半成品 + 1 个已改文件 + 1 个干净待迁出文件，无编译错误）；`model-capabilities.test.ts` 全绿。无红灯阻塞。
- **串行纪律**：P1–P3 共享 `web/src/lib/canvas/**` 与 `generation-contract.*`，必须串行，不得并行派多个 agent 改同一片前端（施工单 §3）。
