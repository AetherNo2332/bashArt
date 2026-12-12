# 画布节点数据模型：Agent 暴露面 / 技术债 / 并发边界影响分析（2026-12-12）

> 施工前只读侦察；真相源 `docs/design/canvas-node-data-model-2026-12-12.md`。不改代码、不跑 build/test、不动其他文档。

## 一句话结论
Agent patch 现状是「**平铺 key + `generationSpec` 两层嵌套值**」的混合体；改为 `prompt`/`ratio` 自然字段需新建 `writeNodeContent`/`writeGenerationSetting` 门面并改约 12 处声明点、重生成 6 份 harness 制品；legacy 平铺消费者全部登记为技术债且不留旁路；工作区 200+ 文件已被其他 session 改动，冲突热点在 capability、bootstrap 测试与 `docs/design`。

## 总表
| 维度 | 现状 | 施工动作 | 主要落点 |
| --- | --- | --- | --- |
| patch 协议 | 平铺 key + 嵌套 `generationSpec` 值 | key 全扁平，翻译进门面 | `tool_patch_schema.go`、`descriptor.go` |
| 暴露面 | `prompt`/`composerContent` 双 key，`size` 平铺 | `prompt`→内容域、`ratio`→设定域 | `builtin.go`、`canvas_state.go` |
| harness | 生成 + 逐字节比对 + 基线 | 重生成 6 制品，基线只降不升 | `export-agent-tool-schema`、`baseline.json` |
| capability | 按 node type 注册 | 后端按 model 出可编辑字段 | `manifest.go`、`capability_rules.go` |
| 技术债 / 并发 | 多消费者 / 大量未提交改动 | 落档不留旁路 / 按 session 协调 | 见 §5、§7 |

## 1. Agent patch 协议现状
| 事实 | 证据 | 说明 |
| --- | --- | --- |
| patch key **平铺** | `tool_patch_schema.go:9,22-26,73` | 注册 key 即 patch key：`title/content/prompt/composerContent/model/size/quality…`；`cloudAgentPatchCommonFields` 列常见平铺 key |
| schema 由 capability 派生 | `tool_patch_schema.go:26-50`、`patch_field_contract.go:133` | 遍历 `descriptor.PatchFields`，`field.JSONSchema()` 出契约；非平铺字段只暴露 type |
| 内部路径两段 | `descriptor.go:224-254` | `applyPatchFields` 按 `strings.Split(field.Path, ".")` 写 `metadata.<key>`；声明见 `builtin.go:21,34,155`、`editable.go:201-203` |
| `generationSpec` 两层嵌套值 | `descriptor.go:157-175`、`node_patch.go:77-91,99-106`、`tool_contracts.go:33,111-135` | 值含 `options.ratio`/`modelSelection`/`referenceBindings`；`modelSelection` 禁直写、由 `model` selectionId 注入；文案直接出现 `generationSpec.referenceBindings` |
| prompt 双 key 共存 | `canvas_state.go:224-264`、`canvas_content.go:40-52` | index 折叠把 `prompt`/`composerContent` 压成 `promptExcerpt`；detail 按 `field.Path` 两段取正文 |
| 结论 | — | **平铺 key 与两层嵌套值混合**，非纯平铺也非纯两层路径；正是 §6.1 要消除的形态 |

## 2. 暴露面扁平：要改的声明点
| # | 声明点 | 改动 |
| --- | --- | --- |
| 1-2 | `tool_patch_schema.go:9,22-50,73` | 去 `composerContent`、加 `ratio` 平铺 key；`PatchFields` 派生改扁平清单，`generationSpec` 不再作为对象暴露 |
| 3-4 | `node_patch.go:9-49,51-93,95-106` | patch 应用从 `d.ApplyPatch` 改门面调用；取消 `generationSpec` 特判，`modelSelection` 走 `writeGenerationSetting`（当前**无** `writeNodeContent`/`writeGenerationSetting`，需新建） |
| 5-6 | `descriptor.go:129-176,179-222,224-254` | 删 `generationSpec`/`prompt`/`composerContent` 一致性镜像校验；`updatedGenerationSpec`/`applyGenerationMirrors`/`applyPatchFields` 被门面取代 |
| 7 | `builtin.go:155`、`editable.go:154,197-209` | `composerContent` 并入 `metadata.prompt`；平铺 `size/quality/audioVoice…` 收进设定域 key |
| 8-9 | `canvas_state.go:175-220,224-264`、`canvas_content.go:40-52` | 折叠逻辑随双 key 合并简化；正文按 `field.Path` 两段取 → 走 `nodeContent` |
| 10-11 | `tool_contracts.go:33,111-135`、`tool_compile.go:237,382,402-414` | 错误文案 `generationSpec.referenceBindings` → 扁平字段/门面名；三工具字段清单同步扁平化 |
| 12 | `capability/manifest.go:62,227` | `manifestPatchFieldsOf` 输出扁平 key，供 codegen |

## 3. Harness 制品与守卫
| 环节 | 位置 | 要点 |
| --- | --- | --- |
| 生成 | `backend/cmd/export-agent-tool-schema/main.go:14-38`（`go run ./cmd/export-agent-tool-schema -output ../agent/harness/TOOL_SCHEMA.json`，`AGENTS.md:31`） | 走 `bootstrap.ToolCatalog().Artifact()`，缩进 2 空格 + 末尾换行 |
| 重写 / 比对 | `legacy_cloud_agent_tool_schema_artifact_test.go:38-44`、`:26-52,50` | `WRITE_TOOL_SCHEMA=1` 重写；逐字节比对（仅归一 CRLF），漂移即红；测试在 `backend/cmd/server/bootstrap` |
| 6 制品 | `agent/harness/{TOOL_SCHEMA.json,TOOL_DESCRIPTIONS.md,SOURCE.json,PI_WIRE_IDENTITY.json,MEDIA_POLICY.md,SYSTEM_POLICY.md}` | `TOOL_DESCRIPTIONS.md` 内嵌于 `tool_schema.go:16-17` |
| 基线 | `backend/internal/architecture/baseline.json:25`、`web/scripts/canvas-capability-guard.mjs` | baseline 只降不升；golden 逐字节 |

## 4. Capability 由 model 协议提供
| 层 | 现状 | 目标 |
| --- | --- | --- |
| 注册 | `capability/registry.go`、`builtin.go`、`editable.go:197-209` 按 `GenerationMode` 铺字段 | 后端按 model 产可编辑字段/枚举 |
| 模型 / 派生 | `tool_compile.go:325`（`model_list` selectionId）、`generation/capability_rules.go`、`generation_sync.go`、`capability/manifest.go:185`、`canvas-capability.generated.json`、`backend/cmd/export-canvas-capability-schema/main.go` | 字段约束来自 model capability，agent/前端共用；单一真相：model 协议→capability→codegen→前端/agent |

## 5. 技术债清册（legacy 平铺字段消费者；记录，不留兼容旁路）
| 文件:行 | legacy 内容 | 为何 legacy / 处置建议 |
| --- | --- | --- |
| `web/src/types/canvas.ts:263,380,423,458` | `generationSpec?`/`composerContent?`/`imageParameters?`、`BatchGenerationSettings` 平铺 `imageResolution/quality/size/transparentBackground/count` | 旧 masonry 存储类型，与 30 平铺字段同源 → 改 `generationSettings`/`prompt`，平铺项收设定域，参数移 wire |
| `web/src/lib/canvas/canvas-capability.generated.json:1408,1810,8842,9044` | `path: metadata.composerContent/size/imageParameters` | 内部路径泄露进产物 → 重生成，path 收敛门面 |
| `web/src/lib/canvas/agent-approval-presentation.ts:40`、`canvas-generation-submission.ts` | `composerContent`→「下一版提示词」文案、提交组合读平铺字段 | 双 key 展示 + 冻结函数未收口 → 改 `prompt`、归 `buildGenerationSubmission` |
| `web/src/stores/use-creation-preferences-store.ts:10,48`、`web/src/pages/workbench/image-workbench-page.tsx:926`、`web/src/components/agent/agent-image-approval-settings.tsx:29` | 持久化 `imageParameters`、`normalizeImageValue` 平铺参数、审批面平铺 key | 平铺字段副本与 wire 消费者 → 由 `renderWirePayload` 产，删副本，改扁平门面 key |
| `backend/internal/canvas/capability/editable.go:201-203` | 平铺 `size/quality/audioVoice…`→`metadata.*` | 后端源头 → 收进设定域 |
| `backend/.../descriptor.go:157-175`、`backend/.../node_patch.go:77-91` | `generationSpec` 镜像一致性、`generationSpec.modelSelection` | 双写校验与两层写 → 删镜像、改平铺 + 门面 |

## 6. 测试红灯预期
| 类别 | 预计红灯 | 原因 |
| --- | --- | --- |
| golden / 合同 | `capability/manifest_golden_guard_test.go`、`parity_test.go`、`editor_reset_test.go`、`node_ratio_contract_test.go`、`canvas_generation_contract_test.go` | manifest/PatchFields 变化、ratio/generationSpec 契约变动 |
| schema 漂移 | `legacy_cloud_agent_tool_schema_artifact_test.go` | TOOL_SCHEMA 未重生成 |
| 投影 / 类型 | `legacy_cloud_agent_projection_test.go`、`semantic_delivery_test.go`、`web/scripts/canvas-capability-guard.test.mjs`、`web/test/canvas-model-policy.test.ts` | 双 key 折叠 / path / model capability 变化 |

## 7. 并发边界（`git status --short` 全量）
| 分类 | 文件（代表） | 协调要点 |
| --- | --- | --- |
| 本次施工会碰（已 M） | `backend/internal/canvas/capability/{builtin.go,generation_sync.go,structured.go,parity_test.go,manifest_golden_guard_test.go}`、`agentadapter/canvasruntime/canvas_tool_rules.go`、`backend/cmd/export-canvas-capability-schema/main.go`、`backend/cmd/server/bootstrap/legacy_cloud_agent_*test.go`、`web/src/lib/canvas/canvas-capability.generated.json`、`web/src/types/canvas.ts`、`web/scripts/canvas-capability-guard.mjs`、`backend/internal/architecture/baseline.json` | 全部 M：施工前先 diff，避免覆盖其他 session |
| 其他 session 已改需协调 | `docs/design/*`（近 150 份 M）、`web/src/**`（约 60 份 M）、`scripts/verification-*`、`AGENTS.md`、`CONTRIBUTING.md`、`.github/scripts/check-dependency-tests.py` | 本文未碰；design 批量改动与另外两份 impact 文档并行 |
| 未跟踪（??，本轮新增） | `capability/manifest_document.go`(+test)、`contract/artifact_test.go`、`catalog_test.go`、`eventsync/classify.go`(+test)、`eventbus/frame/cursor.go`(+test)、真相源 `canvas-node-data-model-2026-12-12.md` | 新增文件可能是并行施工产物，勿重复创建 |
| 未跟踪（??，待清理） | `web/.tmp-p5.cjs`、`web/src/lib/canvas/canvas-document-contract.generated.json`、`web/src/lib/canvas/script-table/`、`web/src/services/canvas-event-sync/` | 确认归属再动 |

> 施工几乎无法在干净工作区开始；每批派发前按上表认领文件锁，尤其 capability 与 bootstrap 测试两个热点。
