# 画布节点数据模型施工前影响面侦察：前端 web/（2026-12-12）

**一句话结论：** 前端目前**没有** `buildGenerationSubmission`、`generationSettings` 或任何 `renderWirePayload`（均为新增）；改动实质是「1 类型源 + 2 codegen 产物 + 2 门面 + 5 个执行器里的 17 处双写 + 约 40 个读写文件」的整体收口，`generationSpec` 改名与 30 平铺字段移除预计使约 25 个测试文件红灯，且多数关键文件已被并发修改，施工前必须协调。

> 真相源：`docs/design/canvas-node-data-model-2026-12-12.md`（已完整读取）。本次只读侦察，未改 `web/src`、`web/test`、`web/scripts`，未跑 build/test，未 commit/stage。
> 标记 `※` = git status 中已 modified，**并发改动，施工时需协调**。

## 总表

| 改动轴 | 影响文件数（约） | 关键文件:行 | 改动类型 | 风险 |
| --- | --- | --- | --- | --- |
| 1 `generationSpec`→`generationSettings` | 25 src + 20 test | `web/src/types/canvas.ts:380`；`web/src/lib/canvas/generation-contract.generated.ts:34`；`web/src/lib/canvas/generation-contract.ts:84,151,175` | 改名 | 高：字符串键散在 golden/守卫/fixture |
| 2 `composerContent` 并入 `metadata.prompt` | 25 src + 20 test | `web/src/lib/canvas/canvas-generation-submission.ts:32`；`web/src/lib/canvas/generation-contract.ts:277,287,298,338` | 合并（语义对调） | 高：17 处双写 + 展示/搜索/分镜读点 |
| 3 移除 30 平铺字段 | 15 src + 12 test | `web/src/types/canvas.ts:453-469`；`web/src/lib/canvas/canvas-node-size.ts:116,129`；`generation-contract.generated.ts:212` | 删除（移到 wire） | 高：首屏几何快路径依赖 `metadata.size` |
| 4 新增 freeze `buildGenerationSubmission` | 6 src + 2 test | `web/src/lib/canvas/canvas-generation-submission.ts:36`；`use-canvas-generation-executor.ts:219-243` | 新增 | 中：prompt 计算分散在执行器 |
| 5 capability guard / baseline | 7 | `web/scripts/canvas-capability-guard.mjs:48,58`；`canvas-capability-baseline.json:5-23` | 改名 + 基线只降不升 | 中：深取白名单计数 |
| 6 测试红灯 | 25 test | `web/test/canvas-resource-mention-editor.test.ts:81-88` 等 | 断言改 | 高：按裁决「不绿直接记录」 |
| 7 暴露面扁平化 | 8 | `web/src/lib/canvas/capability-manifest.ts:198,255`；`canvas-node-search.ts:7,32` | API 改 | 中：`fieldSpec.path` 仍是内部路径 |

## 分轴详细清单

### 1. `generationSpec` → `generationSettings`（改名）
- 类型：`web/src/types/canvas.ts:380` ※；生成源 `web/src/lib/canvas/generation-contract.generated.ts:5-42`（`GenerationSpec`）、`:212-265`（`GENERATION_OPTION_MIRROR_KEYS`，13 个平铺镜像键）、`:1` 注释的 go generate 链。
- golden 字符串键：`web/src/lib/canvas/canvas-capability.generated.json:256,262,286,562,1408,4096,4349,5079,7002,7531,10735,10762,10938,12974,15009,15765,16054,17172` ※（需重生成，非手改）。
- 门面/核心：`generation-contract.ts:84-86`（validate）、`:145,151-152`（stored）、`:158,171`（inputBindings 互斥）、`:220,234`（option 读取）、`:271-274`（prompt 读取）、`:298`（canonical）、`:374,389-401`（写入/绑定）※。
- 其他 src：`canvas-connection-policy.ts:62-63`；`canvas-reference-fields.ts:88,93,216,222,259,306,378`；`canvas-project-generation.ts:214,475-483` ※；`canvas-submap-snapshots.ts:75-79,124-126,245-246` ※；`canvas-sync-rebase.ts:76-77` ※；`canvas-node-copy.ts:180` ※；`canvas-node-prompt.ts:32`；`canvas-reference-migration-issues.ts:46` ※；`canvas-reference-image-size.ts:61`；`drama-canvas-projection.ts:271` ※；`canvas-submap-presets.ts:94,137` ※；`canvas-node-prompt-panel.tsx:63,217`；`canvas-node-prompt-config.ts:32`；`canvas-node-media-content.tsx:216`。
- 字符串/测试：`web/scripts/canvas-capability-guard.mjs:48,58`、`.test.mjs:229,241,247` ※；`web/test/fixtures/canvas-editor-capabilities.json:74-75,409-410,723-724,1403-1404`；测试文件见红灯清单。

### 2. `composerContent` 合并进 `metadata.prompt`（合并）
- 双写函数：`web/src/lib/canvas/canvas-generation-submission.ts:32-34` ※，返回 `{ composerContent, prompt: effectivePrompt }`；语义须反转为草稿唯一源 `metadata.prompt`，提交词退回 `generationSettings.prompt`/task 快照。
- 17 处调用（设计文档口径 19，含 2 处测试断言）：`canvas-media-generation-executors.ts:63,189`；`canvas-image-generation-executor.ts:127,156,179` ※；`canvas-text-generation-executor.ts:57,60` ※；`use-canvas-media-tools.ts:870,888,1024,1177,1331,1470,1520,1636`；`use-canvas-generation-executor.ts:166,349` ※。
- 读点/初始值：`generation-contract.ts:277-287`（nodeGenerationPrompt，优先 spec.prompt 再 composerContent）、`:287`、`:298`、`:350,363`（patch 双写）※；`canvas-node-prompt.ts:36-37`；`canvas-node-search.ts:28,42` ※；`canvas-node-search-modal.tsx:147`；`canvas-workspace-node-list-panel.tsx:132`；`canvas-script-node.tsx:166`；`canvas-media-versions.ts:212`；`agent-approval-presentation.ts:40`；`creative-agent-controller.ts:348`。
- sync-rebase / Agent patch / 编辑器：`canvas-sync-rebase.ts:68-71` ※；`use-canvas-node-editor.ts:232,237,256`；`project.tsx:1309,1747,1754,2339,2354-2355,2410,2520,2552,2558,2718,2757,2846` ※；`use-canvas-storyboard.ts:131-137,242-271,357,489-514` ※；`use-canvas-connection-controller.ts:334,338`；`use-canvas-previs.ts:98,288`；`use-canvas-operation-history.ts:142`；`use-canvas-media-tools.ts:236`；`use-canvas-upload.ts:331`；`drama-canvas-projection.ts:194,384` ※；`canvas-workflow-builder.ts:95,114`；`canvas-batch-table-state.ts:70-75` ※；`canvas-project-domain.ts:110,375` ※；`canvas-media-generation-executors.ts` / executors 的 `effectivePrompt` 计算。
- capability 双字段 path：`canvas-capability.generated.json:1408,5079,8557,10938,17172`；`test/fixtures/canvas-editor-capabilities.json:57,392,700,959-963,1203-1204,1386`。

### 3. 30 平铺字段从画布存储移除（删除）
- 类型声明：`web/src/types/canvas.ts:453-469`（`size/quality/imageResolution/imageParameters/transparentBackground/count/textCount/seconds/vquality/generateAudio/watermark/audioVoice/audioFormat/audioSpeed/audioInstructions/references`）※；合同侧 `generation-contract.generated.ts:7-21`（Options）、`:46-210`（GENERATION_OPTION_FIELDS）、`:212-265`（镜像键表）。
- 写入/读取：`generation-contract.ts:232-265`（generationOption* 读取平铺键）※；`canvas-project-generation.ts` ※（30 处匹配，含 `:214` spec 写入）；`canvas-reference-image-size.ts:61-63`；`canvas-batch-table-state.ts:70` ※。
- **首屏几何快路径**：`web/src/lib/canvas/canvas-node-size.ts:116`（图片 `metadata.size`）、`:129`（视频目标比例 `metadata.size`），移除后必须改走 `nodeGenerationSettings` 或预渲染几何字段，否则首屏尺寸抖动；配套测试 `web/test/canvas-batch3-display-reads.test.ts:20,24,30`。
- UI 设置面板：`image-settings-panel.tsx:42,75-81,120-169` ※；`image-parameter-fields.tsx:130-161,205-211` ※；`audio-settings-panel.tsx:15-18,36-71` ※；`canvas-image-settings-popover.tsx`、`canvas-audio-settings-popover.tsx` ※；`canvas-node-prompt-config.ts:32-40`；保存链 `use-canvas-node-editor.ts:256`。
- wire payload 双字段测试要求：`web/test/canvas-batch4-spec-mirror-removal.test.ts:69`（payload metadata 仍含 `options.size`）、`web/test/canvas-generation-submission.test.ts:26`、`web/test/canvas-resource-mention-editor.test.ts:81-88`（断言双写次数）；施工须改由 `renderWirePayload` 渲染，**不写回画布**。

### 4. 新增 freeze 函数 `buildGenerationSubmission`（新增）
- 落点：`web/src/lib/canvas/canvas-generation-submission.ts` ※（现有 `canvasGenerationRequestFingerprint:36-59`、`runCanvasGenerationSubmissionOnce:73-86`；缺 `buildGenerationSubmission`/`renderWirePayload`/`fingerprint` 的 settings 快照与 references 解析）。
- 当前组 submission：`use-canvas-generation-executor.ts:105`（单次提交锁）、`:120,193,199`（`buildGenerationConfig`）、`:219-225`（skill/style 算 `effectivePrompt`）、`:243`（注入 context）、`:281`（请求 `prompt`）、`:340,349`（config 节点 prompt）；执行器落地 `canvas-image-generation-executor.ts:127,156,179,229`、`canvas-media-generation-executors.ts:63,123,189,209`、`canvas-text-generation-executor.ts:57,82`、`use-canvas-media-tools.ts:870-1636`。
- 冻结 prompt 计算分散：`use-canvas-generation-executor.ts:219-225`（skillExecution → styleRuntime），需收敛到 freeze 内 `applySkillStyle(nodeContent(node).prompt)`。

### 5. capability guard / baseline（改名 + 基线）
- `web/scripts/canvas-capability-guard.mjs:33`（唯一读取门面 `capability-manifest.ts`）、`:39-44`（golden→manifest 绑定）、`:48,58`（`CONTRACT_FIELDS = ["generationSpec", ...]`）、`:77,111`（baseline 路径与 golden 加载）、`:395,401`（manifest import 检测）※。
- `web/scripts/canvas-capability-guard.test.mjs:229,241,247,391` ※；`web/scripts/canvas-capability-baseline.json:5-13`（深取白名单 max 7/8，改名后计数须重核）、`:15-23`（size-mirror / type-membership  allowance）；`web/scripts/architecture-baseline.json`（645 行）※ 只降不升。
- `web/src/lib/canvas/canvas-capability.generated.json` ※、`web/src/lib/canvas/capability-manifest.ts:181-256` ※、`web/scripts/architecture-guard.mjs:124` ※。

### 6 & 7. 测试红灯 + 暴露面扁平化
- 红灯高危：`canvas-batch1-config-merge`、`canvas-batch2-result-spec`、`canvas-batch3-display-reads`、`canvas-batch4-spec-mirror-removal`、`canvas-node-config-facade/reset`、`canvas-model-policy`、`canvas-generation-contract-option-accessor/constraints`、`canvas-generation-submission`、`canvas-resource-mention-editor:81-88`、`canvas-facade-field-contract:66,71,83`、`canvas-node-prompt.test.ts:28-111`、`canvas-reference-roundtrip`、`canvas-submap-presets/snapshots`、`drama-canvas-projection`、`canvas-storyboard-video-prompt`、`image-parameters`、`audio-settings-panel` ※、`canvas-batch-table-state` ※、`core-recheck-sync-repro:266`、`canvas-tool-integration:28-31` 等。
- 暴露面 API 仍以内部 path 为 key：`capability-manifest.ts:198`（`getFieldSpec`）、`:216`（enum）、`:222`（搜索字段）、`:251-256`（可见/可编辑）；`canvas-node-search.ts:7,32,42`；`canvas-submap-snapshots.ts:108`；`canvas-sync-rebase.ts:70`；`canvas-config-node-panel.tsx:14,158-160`；`canvas-node.tsx:38,182,185`。改名后需把 `metadata.composerContent`/`generationSpec` 转为扁平 `prompt`/`ratio`/`size`，否则 UI 门禁恒为 false。

## 并发改动重叠文件（git status 已 modified，施工需协调）
`web/src/types/canvas.ts`、`web/src/lib/canvas/{canvas-capability.generated.json,canvas-generation-submission.ts,canvas-node-copy.ts,canvas-node-search.ts,canvas-project-domain.ts,canvas-sync-rebase.ts,capability-manifest.ts,drama-canvas-projection.ts}`、`web/src/components/{image-settings-panel.tsx,image-parameter-fields.tsx,audio-settings-panel.tsx,canvas/canvas-*-settings-popover.tsx}`、`web/src/pages/canvas/{project.tsx,canvas-text-generation-executor.ts,use-canvas-generation-executor.ts,use-canvas-media-tools.ts}`、`web/test/{audio-settings-panel.test.tsx,canvas-model-policy.test.ts,canvas-node-config-reset.test.ts,generation-batch-limit.test.ts}`、`web/scripts/{canvas-capability-guard.mjs,canvas-capability-guard.test.mjs,architecture-baseline.json,architecture-guard.mjs}`。新增未跟踪：`web/src/lib/canvas/canvas-document-contract.generated.json`、`web/src/lib/canvas/script-table/`、`web/test/script-table.test.ts`。以上均需在施工批次派发前与其他 session 对齐写集。
