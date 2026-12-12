# Canvas 三门面字段契约收口施工单（2026-12-10）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：「不碰 `internal/app`（已归零）」的边界表述；目录已删除，边界对象改为 `backend/internal/agent/**`。
> 仍有效：未知字段一律拒绝的字段门与枚举单点化目标。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 状态：施工定稿。前提已确认——本项目是**纯新项目 fresh cut，无历史画布数据兼容负担**。这条前提把「写核字段门」从高风险灰度批次降级为可直接严格实施的批次：未知字段一律拒绝，不需要旧字段宽容路径、不需要降级兜底。

## 1. 目标

让「同一 node 的可见字段 / 可编辑字段 / 枚举值」在 `internal/canvas/capability` 一处声明，三处门面都声明式消费：

- **后端命令门面**：`Descriptor.ValidatePatch/ApplyPatch`（已有，接线保持）；
- **Agent 工具门面**：tool schema + 运行时 `ApplyPatch`（已有，接线保持）；
- **浏览器 UI 门面**：从 `canvas-capability.generated.json` 读字段可见/可编辑/枚举（**本批补齐**）；
- **统一写核**：`setCanvasPath` 入口按字段白名单拒绝未声明字段（**本批补齐**）。

导出链已经打通：`capability/manifest.go` 的 `ManifestField` 已含 `Writable/Editable/Enum/Projected/Summary/Secret/Reference/Bounds/Default`，导出器 → golden → CI artifact 比对均就位（B1/B2）。**问题只在消费侧**：前端 TS 契约把字段收窄丢了，写核没有字段门。

## 2. 现状证据（只读侦察，file:line）

| 落差 | 证据 |
|---|---|
| 前端 TS 丢字段 | `capability-manifest.ts:26-33` 的 `CanvasCapabilityField` 只声明 `path/kind/label/order/maxItems/enum`，`writable/editable/projected/summary/secret/reference/bounds/default/element` 全部丢失 |
| 前端可见性硬编码 | `canvas-node.tsx:159-168` 按 type 决定字段；可编辑判断 `:339` 的 `data.type === Text && !locked`；配置面板 `canvas-config-node-panel.tsx:160-193,233-251` 手写 enum 控件 |
| 写核无字段门 | `operations.go:172-196` `setCanvasPath` 任意 dotted path 写入；`:394-409` patch 循环只做 CAS 与 task 时间戳合并，无字段白名单 |
| 双表无 parity | `Fields.Writable/Editable` 与 `PatchFields` 两套声明，桥接只在 `field_bridge.go:50-78,259-354` 部分派生，无强制等价测试 |
| 枚举四处并存 | generation contract（`generation-contract.generated.ts:31-44`）、capability `enumString`（`structured.go:29-31`）、剧情列 UI 表（`canvas-storyboard-columns.ts:30-50`）、`types/canvas.ts:29-51,69,75` |

依赖方向已确认安全：`backend/internal/canvas/canvas_history.go`、`user_data.go` 已 import `capability`；`capability` 不反向 import canvas，无循环。

## 3. 批次与写集（写集互不重叠，可并行）

### M1 前端门面消费（前端，可独立派）

写集：`web/src/lib/canvas/capability-manifest.ts`、`web/src/components/canvas/canvas-node.tsx`、`web/src/components/canvas/canvas-config-node-panel.tsx`、`web/test/` 下专测。

- 扩 `CanvasCapabilityField` 类型，补齐 manifest 已有字段：`writable/editable/projected/summary/secret/reference/duplicable/searchable/wrap/maxRunes/addressName/bounds/default/element/description`。
- 新增类型化访问器（纯函数）：`getVisibleFields(type, variant?)`（按 `summary/projected/detailFields` + `Fields.Projected` 口径）、`getEditableFields(type, variant?)`（`Fields.Editable && Writable`）、`getFieldSpec(type, path)`、`getFieldEnum(type, path)`。
- 把 `canvas-node.tsx` 字段渲染与 `canvas-config-node-panel.tsx` 的控件/枚举从硬编码改为按上述访问器驱动；**保留**前端专有 UI 元数据（图标、中文文案、控件样式），manifest 只提供"哪些字段、是否可编辑、枚举值"。
- plugin 扩展联合类型（`types/canvas.ts`）不改；manifest 只覆盖 builtin。
- 测试：断言字段可见/可编辑/枚举来自 manifest，关键 type 与旧硬编码在 fresh cut 口径下一致；`character` variant、visualOnly、plugin 扩展不退化。

### M2 写核字段门（后端，可独立派）

写集：`backend/internal/canvas/operations.go`、`backend/internal/canvas/` 下新增字段门测试、**必要时** `backend/internal/canvas/capability/` 下新增一个只读 helper（不改既有导出）。

- 在 `setCanvasPath` 之前（`operations.go:394-409` patch 循环内）按 node type 解析 capability registry：dotted path 必须以 `Fields` 中某字段的 path 前缀匹配（含 `Element` 递归），且该字段 `Writable=true`；否则返回 `ErrCanvasOperationConflict` 类错误（字段级 409，与既有 CAS 冲突同口径）。
- **fresh cut 纪律**：未知字段一律拒绝，不写"宽容未知字段"降级路径。保留三类系统例外（不是历史兼容，是运行时必需）：`id`、`canvasNodeBookkeepingFields`（`updatedAt`）、task 结果/时间戳路径（`metadata.taskId`/`taskUpdatedAt` 等，见 `:244-297,383-388`）。这些例外需在测试里逐一钉住。
- node type 从实体取；取不到 type 时保守拒绝并返回明确错误（fresh cut 下不应出现无 type 节点）。
- **字段门只按 `Fields.Writable`（内核声明源），不要求与 legacy `PatchFields` 逐 key 等价。** 2026-12-10 首派 M2 时发现 21 个 descriptor 两表全不等价而停下；复核确认这是迁移期合法状态，不是声明缺陷：`descriptor.go:87` 明写 `PatchFields` 是增量迁移期保留的 4AI legacy 表；`field_bridge.go:255-257` 明写 enrich 时"不改动 current commands 仍在消费的 legacy PatchFields，显式声明覆盖转换字段"；`kernelFieldFromPatch:100` 默认 `Writable:true`，随后由显式声明覆盖。`Fields` 是 `PatchFields` 派生 + 显式声明的结果，是内核写门的正确口径；`PatchFields` 仍是 Agent 命令门面的输入表，两者职责不同、无需 parity。测试改为断言：每个 builtin descriptor 的 `Fields.Writable()` 非空且 path 唯一、可门控（不需要与 PatchFields 对齐）。
- 不动 handler、不动 `document_commit.go` 事务结构、不动事件投影；不改导出签名；不碰 `internal/app`（已归零）。

### M3 枚举收口（前后端，依赖 M1 的类型扩展，串行派）

写集：`web/src/lib/canvas/capability-manifest.ts`（若 M1 已覆盖则不重复改）、`web/src/components/canvas/canvas-config-node-panel.tsx`、`web/src/lib/canvas/canvas-storyboard-columns.ts`、`web/test/` 下枚举专测。

- 配置面板的字段枚举控件选项从 `getFieldEnum(type, path)` 读，删除面板内手写 enum 数组。
- 剧情列：`canvas-storyboard-columns.ts:30-50` 的列集合与 legacy 集与 manifest 的 `script.summaryFields/detailFields` / `fields.visibleColumns.enum` 对齐；manifest 缺的 UI 专有部分（中文列标签、列顺序）保留并注释，不削足适履。
- `generation-contract.generated.ts` 保持独立单一事实源（它有自己的导出链与 CI 比对），只在 `capability-manifest.ts` 显式注释两者分工，不合并生成链。
- 测试：枚举选项来自 manifest、UI 专有标签不丢失、character/visualOnly 不退化。

### B4 Agent schema enum（可选，另立域级批次，本单不派）

frozen harness 的 patch schema 当前是 type-only 无 enum（`tool_patch_schema.go:78-113`），完整 enum 靠 `canvas_list_node_types` 运行时查询。要补需 bump tool schema 并按 `domain-level-tool-schema-variants-2026-12-09.md` 另立批次，不混入本单。

## 4. 不可变纪律

1. 声明式单一事实源只在 `capability`；前端/写核/Agent 都是消费方，不新建第二套字段表。
2. `generated.json` 是 CI 比对的 golden，M1/M3 只读它，不改它；若 manifest 需扩展字段，走后端导出器 + B2 artifact 比对链，另立批次。
3. 三面写入仍收敛 `CommitDocument` 单事务；字段门是写核入口的校验，不是新写路径。
4. receipt/事件链/D2 安全缝/N7 冻结/D3 归档都不动。
5. fresh cut：不加任何历史数据兼容层、降级路径、字段宽容开关。

## 5. 验收（每批自行 commit 并报告 hash，默认不 push）

- M1/M3：`cd web && bun run typecheck`（0 error）+ 专测 + 既有 canvas 套件；`git diff --check -- <写集>`。
- M2：`cd backend && go test ./internal/canvas/... ./internal/architecture/... -count=1`（已知 previs golden 缺 testdata 单独说明）+ `git diff --check -- <写集>`。
- 每批只暂存本批写集（显式列路径，不用 `git add -A`），pathspec commit，中文 message。

## 6. 不碰的写集

- 并发 session：`main.tsx`、`i18n/*`、`project.tsx`、`agent-canvas-realtime.test.tsx`、`docs/design/pr9-step18-final-composition.md`。
- 前批写集：事件链（consumer / authority-probe / lifecycle / mutation-batches / install / api）、`user-data-sync.ts`、`canvas-field-patch.ts`、`capability-manifest.ts` 之外的 lib/canvas 生成物与 golden。
- 后端：`internal/app`、`document_commit.go`、handler、任何 WS/realtime 协议。
