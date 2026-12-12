# 画布节点数据模型改版：后端影响面施工前侦察（2026-12-12）

> 只读侦察，真相源 `docs/design/canvas-node-data-model-2026-12-12.md`。施工未开始；本文不授权派发。※ = git status 已 modified / 未跟踪，**并发改动，施工时需协调**。

**一句话结论**：后端不是"改一个结构体字段"，而是 `contract` / `capability` / `canvasruntime` 三个包对 `generationSpec` 与 `composerContent` 的**双写契约整体换位**——约 60 个 Go 文件 + 4 份 codegen 产物 + 3 类 baseline + 57 个测试受影响；OpenAPI 无需改（画布文档在该层是不透明 JSON），但 manifest/golden hash 与 tool schema 必须重生成，且近半核心文件已被并发 session 改动。

## 总表

| 改动轴 | 影响文件数 | 关键文件:行 | 改动类型 | 风险 |
| --- | --- | --- | --- | --- |
| 1 spec→settings 改名 | ~30 Go + 1 产物 | `contract/generation.go:94,300` | 改名+语义（快照→可编辑） | 高：扁平路径常量散在 agentadapter |
| 2 composerContent 合并 | ~12 Go + 2 产物 | `capability/field_bridge.go:87,276` | 语义对调 | 高：草稿/提交词判定易反转 |
| 3 平铺字段移除 | ~8 Go | `capability/generation_sync.go:168-176` | 删除+移到 wire | 高：编辑键仍依赖镜像表 |
| 4 capability 由 model 协议 | ~6 Go | `generation/capability_rules.go:279,307` | 目录映射扩展 | 中 |
| 5 codegen 链路 | 3 生成器 + 3 产物 | `contract/generate/main.go:11` | 重生成 | 中：产物 index 全量漂移 |
| 6 架构 baseline | 3 JSON | `architecture/baseline.json:22,102` | 只降不升 | 低 |
| 7 测试 | 57 Go 测试 | `contract/artifact_test.go:40` ※ | 断言改/红灯 | 高 |
| 8 agent 工具合同 | 2 Go + 1 产物 | `cmd/export-agent-tool-schema/main.go:16` | 重导出 | 中：字段枚举变动 |

## 分轴详细清单

**轴1 `generationSpec`→`generationSettings`**
- `contract/generation.go:94-102` 结构体 `GenerationSpec`（成员保留）；`:127,130,133,207` 校验/报错串含 `generationSpec`；`:300` `NodeMetadata()` 双写 `"generationSpec" + "prompt" + "composerContent"` 是收口点；`:321,337,344` `NodeGenerationProjection` 白名单。
- `capability/generation_sync.go:12,16,25` 读写 `patch["generationSpec"]` / `meta["generationSpec"]`。
- `capability/editable.go:154,222` patch key `generationSpec` 与 `addGenerationEditableFields` 的门面守卫。
- `canvasruntime` 硬编码路径：`:canvas_field_index.go:22`（`metadata.generationSpec.modelSelection`）、`:node_field_image.go:18-19`（`options.size` / `options.imageParameters`）、`:node_patch.go:77,99`、`:node_model_read.go:39`、`:node_field_capability.go:72,86`、`:canvas_run.go:280`、`:canvas_run_inputs.go:71`、`:canvas_command_delivery.go:28,59`、`:read_set.go:356`。
- `shell_spec.go:30`、`canvas_mutation_plan.go:67`、`canvas_page_delivery.go:45`、`canvas_path.go:265`、`canvas_reference_write.go:111` 均按字符串键分支。
- OpenAPI `internal/handler/openapi.yaml` **grep 零命中**：canvas 文档为不透明存储，本轴不改 OpenAPI（`openapi-route-baseline.txt` 只记路由，不受字段改名影响）。
- JSON tag：字段名自身由外层 `metadata` map 承担，结构体 json tag 无需改；改名影响的是**存储键**与错误路径串。

**轴2 `composerContent` 合并**
- `capability/field_bridge.go:87-90` priority `prompt=2` / `composerContent=3` 去重逻辑；`:276,300,308` 三处 `Path: "metadata.composerContent"`（image/video/audio、script、config）。
- `capability/builtin.go:153-155` SummaryFields/DetailFields 双列 `prompt+composerContent`；`:229` `generatedMetadata` 双写；`editable.go:86,101-102,136,166` patch key 与 resettable 列表。
- `references/prompt.go:12-17` 不存 composerContent，但 `{{ref:id}}` 句柄是草稿 `@槽位` 的实现；调用方 `canvas_reference_read.go:93`、`mediaflow/storyboard.go:121`、`storyboard/prompt.go:20`。
- `canvas_state.go:229,247-262` 草稿/已提交词比对逻辑随语义对调重写；`canvas_content.go:110`、`canvas_anchor.go:76`、`read_views.go:63`、`canvas_new_receipt.go:80` 读双字段。

**轴3 平铺字段移除**
- `generation_sync.go:164-176` `applyGenerationMirrors` 删 model 身份键与 `LegacyNodeOptionKeys`；`:56-100,107-130` 编辑键翻译仍以镜像表为真相——删除平铺存储后此表用途从"镜像"变"迁移读取"，不可直接删。
- `generation.go:59-81` `LegacyNodeOptionKeys` 冻结快照；`generation_params.go:12,17,47` 仍读 `metadata.imageParameters`；`editable.go:201-203` 加 20+ 平铺 patch key，`:166` resettable 列表含 `size/seconds/audioVoice...`。
- 冲突点：前端写入平铺键后 `applyGenerationMirrors` 再删除，需改由 `writeGenerationSetting` 翻译，避免"写后即删"。

**轴4 capability 由 model 协议提供**
- `generation/capability_rules.go:279-300` `CanonicalCapabilityOptionName/CanonicalModelOptionName` 别名映射；`:307-323` `IsCapabilityOptionFor` 从目录派生；`capability_catalog.go:52,71-91` `ContractField` 目录（13 个合同字段 + count/fpsBand 非合同）。
- 映射链：model 协议 → `CapabilityOptions()` → `Options`（generation.go:43-57）→ patch 字段；本次需把 `ratio/size/modelSelection` 以扁平暴露面 key 呈现，内部 `options.ratio` 仅代码侧可见。

**轴5 codegen 链路**
- `contract/generate/main.go:11-14`（`go generate ./internal/canvas/contract`）→ `web/.../generation-contract.generated.ts`；`contract/typescript.go:17,78,111` 派生字段表与镜像键表。
- `cmd/export-canvas-capability-schema/main.go:25-42` ※ 一次 BuildManifest 出全量 golden / document contract / node-spec 三份产物。
- 重生成顺序：先改 contract → `go generate ./internal/canvas/contract` → `WRITE_CAPABILITY_MANIFEST=1 go test ./internal/canvas/capability` → 校验 `verification-plan.mjs:83,107`（`backend:tool-contract` / `web:capability`）。

**轴6 baseline**
- `architecture/baseline.json:22` (`cloudAgentGenerationSpec:complexity`)、`:102` (`GenerationSpec.Validate:complexity`)、`:30-31` (`completeBuiltinEditableFields` complexity/lines，composerContent 合并后应下降)；`baseline-moves.json:48-49` 迁移条目。`capability_dependency_baseline.json` 无本轴条目。改名后需按"只降不升"更新 id，不许新增上界。

## 测试红灯预期

- **必红灯**：`contract/catalog_test.go:20,44,64` ※（Options↔目录↔LegacyNodeOptionKeys 双向镜像）、`contract/artifact_test.go:23,40` ※（生成物逐字节）、`capability/manifest_golden_guard_test.go:19,95-105` ※（hash `86c40194...` 必变）。
- **语义断言要改**：`capability/parity_test.go` ※、`capability/editor_reset_test.go` ※、`capability/registry_test.go`、`canvasruntime/canvas_generation_contract_test.go`、`canvasruntime/read_set_test.go`、`canvasruntime/node_ratio_contract_test.go`。
- **BOOTSTRAP 批量红灯**：`cmd/server/bootstrap/legacy_cloud_agent_*_test.go` 共 20 个（node_model / node_model_contract / reference_contract / canvas_run / projection / parity_review / media 等），多为快照键断言。
- **预期记录不修**：平铺键移除导致的 legacy 消费者红灯按设计 §8 落技术债台账，不留旁路。核心相关测试 57 个（其中 20 个 bootstrap）。

## 并发改动重叠清单（施工时需协调）

※ 与本次写集直接重叠且已被其他 session 修改：`export-canvas-capability-schema/main.go`、`architecture/baseline.json` ※、`architecture/responsibilities.go` ※、`canvas/capability/{builtin.go,generation_sync.go,structured.go,parity_test.go,editor_reset_test.go,manifest_golden_guard_test.go}` ※、`generation/{capability_rules.go,types.go,protocol_request.go}` ※、`canvasruntime/canvas_tool_rules.go` ※、`canvas/commands/upstream_pure.go` ※、`canvas/references/{migrate.go,migrate_test.go}` ※。
※ 新增未跟踪：`contract/{artifact_test.go,catalog_test.go}` ※、`capability/manifest_document.go(_test.go)` ※。
施工派发前须与占用上述文件的 session 对齐写集；本侦察未改任何 backend 文件、未跑 build/test、未 stage/commit。
