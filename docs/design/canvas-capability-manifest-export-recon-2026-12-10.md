# Canvas 能力包契约导出与前端消费：侦察定稿（C1）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：文中 `internal/app` 导出路径与「前端消费后端能力清单」的落点；`internal/app` 已删除，导出在 `cmd/export-agent-tool-schema` 与各能力包。
> 前端消费面现状见权威文档 §7。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 侦察日期：2026-12-10。本轮只读，未改代码、未 commit/push。
> 上游裁决：`t8-penguin-canvas-design-borrowing-2026-12-09.md`（机器可读 manifest 条件性项）、`canvas-field-native-write-design-2026-12-09.md` §11（字段行原生化）。

## 1. 结论

后端 `internal/canvas/capability` 已建成完整契约（Descriptor / PatchField / Fields / Registry），但**没有任何对外出口**：handler 无 capability 路由，包内无 `go:generate`，无导出制品。前端 `lib/canvas` 只能手写镜像——`web/src/lib/canvas/canvas-reference-fields.ts:34-35` 自己写明：

> Mirrors backend capability.BuiltinRegistry… `generation-contract.generated.ts` carries no per-node slot table, and web/ cannot import backend files at build time.

项目已有同构先例：`internal/canvas/contract` → `web/src/lib/canvas/generation-contract.generated.ts`（`go generate` + "Do not edit" 标头）。**导出 manifest 成立**，且不是新造第二真相源——是把手写镜像换成生成物。

## 2. 可导出面 / 不可导出面

| 可序列化 | 证据 | 不可序列化（禁止进 manifest） | 证据 |
| --- | --- | --- | --- |
| `Descriptor` 除 `CreateMetadata` 外全字段；`ConnectionPolicy`；`NodeVariant` | `descriptor.go:22-31,63-99` | `CreateMetadata func` 工厂闭包 | `builtin.go:22-24,55-57,83-96,109-111,227-229` |
| `PatchField` + `JSONSchema()` 派生 JSON Schema | `descriptor.go:33-58`、`patch_field_contract.go:133-149` | `Field.Seed/Read/Store/Normalize` 闭包 | `field_contract.go:66-71` |
| `Field` 数据面（Path/Kind/Order/flags/Enum/Element/Bounds/Default）、`Fields` map | `field_contract.go:36-72,258` | `Registry.descriptors/variants` 私有 map、Hash 内部结构 | `registry.go:14-19,296-318` |
| `Registry.List/AgentList/Types/Hash`（导出时调用，返回数据） | `registry.go:170-206,251-255` | `ValidatePatch/ApplyPatch/ValidateConnection/Metadata` 方法 | `descriptor.go:101-285` |
| Storyboard 列名/默认值/legacy 集；行/批字段表 | `storyboard_columns.go:38-59`、`rows.go:10-47` | `NormalizeStoryboardColumns`/`ValidateEditableFields` 逻辑 | `storyboard_columns.go:65`、`rows.go:54` |

建议顶层结构：`{schemaVersion, hash, agentTypes, types:[{type,version,label,visualOnly,variant,inputKind,generationMode,connection,defaultSize,summaryFields,detailFields,patchFields:{k:JSONSchema},fields:{k:数据面},createable}]}`。
**口径纪律**：`hash` 只覆盖 `registry.go:296-318` 列明字段，不含 `VisualOnly/AddressField`，不要宣称全覆盖。

## 3. 前端重复面

| 文件:行 | 重复内容 | 判定 |
| --- | --- | --- |
| `canvas-reference-fields.ts:36-71` | SOURCE_KINDS 9 + INPUT_KINDS 8 + TARGETS 12，镜像 InputKind/CanSource/CanReference/AcceptedInputKinds/MaxInputCount | **真重复**（注释自认） |
| `node-registry/definitions/builtin-nodes.tsx:22-200` | 20 类 `defaultSize/inputKind/generationMode/acceptsInputKind/maxInputCount` | **真重复** |
| `canvas-storyboard-columns.ts:9-45` | 19 列 + 6 默认 + 4 legacy 集，与 Go 逐项一致 | **真重复**，但 Go 注释 `:5-7` 称前端为"单一来源"——**收敛方向需按本裁决改为后端生成物为准** |
| `types/canvas.ts:29-55` | `CanvasNodeType` 20 值与后端 descriptor 对齐 | **真重复（类型级）**；含 plugin 扩展（`:54-55`），不可被 manifest 收窄 |
| `canvas-workflow-builder.ts:194-231` | `generationModeForNode`/`nodeSize` | **部分真重复**；WORKFLOW_KINDS/布局/prompt 前端专有 |

**不收敛（前端协议/UI 元数据）**：`canvas-operation-contract.ts:8-16,401-430`、`canvas-context-discovery.ts:240-258`、`canvas-changes.ts:4-32`、`canvas-field-patch.ts:3-13`、`canvas-connection-policy.ts:13-58`。

## 4. 关键风险 / 施工前必守

1. **`character` 是 variant 不是 base type**（`builtin.go:141`）：`Types()` 不含它（`registry.go:182-192`），但前端 `nodeKey()` 映射为 `"character"`（`canvas-reference-fields.ts:77-79`）。manifest 若按 `Types()` 扁平化，会**错误放开 `add_node`**。导出必须保留 `variant` 维度。
2. **`script`/`batch-table` 是 `VisualOnly`**（`builtin.go:65,102`）：`AgentList()` 剔除（`registry.go:197-206`），前端仍需保留其 UI 能力。manifest 必须带 `visualOnly` 标记，消费侧分别取全量/agent 子集。
3. **plugin 扩展不可收窄**：`CanvasNodeType` 含 plugin 字符串（`types/canvas.ts:54-55`），manifest 只覆盖 builtin 20 类，消费侧保留扩展联合类型。
4. **CI 纪律**：按 `t8-...:171`「生成物只读、CI `--check`、无明确收益即停」，不新建 quality job——挂到 `scripts/verification-plan.mjs:82-94` 的 `backend:tool-contract` 正则。

## 5. 施工清单

| 批次 | 写集 | 测试/验收 | 回退 |
| --- | --- | --- | --- |
| B1 导出器 | `backend/cmd/export-canvas-capability-schema/main.go` + capability 内 DTO（新文件） | `go run ./cmd/export-canvas-capability-schema` 输出稳定；`go test ./internal/canvas/capability -count=1` | 删 cmd/DTO，零调用方 |
| B2 Golden + CI | `web/src/lib/canvas/canvas-capability.generated.json`、比对测试、`scripts/verification-plan.mjs:90` 正则 | `WRITE_CAPABILITY_MANIFEST=1 go test …` 后无 diff；`node scripts/verification-plan.test.mjs` | 摘除正则与测试，保留 JSON |
| B3 消费 | `canvas-reference-fields.ts`、`builtin-nodes.tsx`、`canvas-storyboard-columns.ts`、`canvas-workflow-builder.ts`、可能 `types/canvas.ts` | `web/scripts/run-tests.mjs` + 相关单测 | 分批回退单文件，manifest 保留 |
| B4 文档 | `AGENTS.md:31` 增同步说明（生成命令） | grep 校验 | 文档独立回退 |

导出脚本模式：仿 `backend/cmd/export-agent-tool-schema/main.go:15-39`（`-output` 参数，stdout 默认，2 空格缩进 + 换行）；产物带 "Generated… Do not edit" 标头（对齐 `generation-contract.generated.ts:1`）。

## 6. 反例判断（不该导出）

闭包工厂（`CreateMetadata` 等）、运行时状态（revision/taskStatus/storageKey，`canvas-context-discovery.ts:101-127,240-258`）、鉴权/审批、模型目录容量（`canvas-connection-policy.ts:98-103`）、业务语义（workflow prompt/布局，`canvas-workflow-builder.ts:163-232`）、ChangeSet/diff 语义（`canvas-changes.ts`、`canvas-field-patch.ts`）。这些进 manifest 会形成第二真相源。
