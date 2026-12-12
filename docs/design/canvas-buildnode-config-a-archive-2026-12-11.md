# A 版 buildNodeConfig 落档（删除前存档，2026-12-11）

> **口径更新（2026-12-12 画布节点数据模型定稿，优先于下文存档口径）**：权威真相见 `docs/design/canvas-node-data-model-2026-12-12.md`。本文「删除后的唯一实现」中「唯一真相 `generationSpec.options`；cutover 后平铺镜像键已删除、无平铺兜底、不回填旧键」及「`synchronizeGenerationSpec` 写入 `generationSpec`（cutover 单一真相，不再保留平铺镜像键双写）」已被取代：设定域改名 `generationSettings`；读取走内容域 / 设定域门面、冻结走 `buildGenerationSubmission`；平铺字段从**画布存储**移除、wire payload 由冻结函数按需渲染（不是简单删除）。A/B 差异与行号保留为删除前历史证据，不随新口径改写。
> **施工状态（2026-12-12 批次6复核）**：上述改名、prompt 合并与平铺字段移除已由批次1–5 落地并 commit；本块继续作为历史口径提示保留。

## 结论

`web/src/components/canvas/canvas-config-node-panel.tsx` 里私有的 `buildNodeConfig`（HEAD `ed05070aa` 时起始于 `:478`，辅助函数 `buildModelNodeConfig` 起始于 `:544`）是**死代码**：唯一调用点 `:130` 的 `const config = buildNodeConfig(...)` 的结果在全文件零引用。本文件在删除前完整记录 A 版实现与 A/B 差异；删除后 `web/src/components/canvas/canvas-node-prompt-config.ts:25` 导出的 B 版 `buildNodeConfig` 为唯一实现。

该落档只服务于可追溯性，不代表 A 的行为被保留。

## A 版实现全貌（HEAD `ed05070aa` 原文口径）

- 签名：`function buildNodeConfig(globalConfig: AiConfig, node: CanvasNodeData, mode: CanvasGenerationMode, requirements: ModelRequirements): AiConfig`，仅本文件可见，无 `export`。
- 入口先做 `node = { ...node, metadata: canonicalGenerationMetadata(node, mode) }`；`workflowProvider = mode === "text" ? "model" : resolveCanvasWorkflowProvider(node.metadata)`；若 provider 为 `model` 则委派给同文件的 `buildModelNodeConfig`。
- 工作流分支：用 `configuredModelMatchesCapability(globalConfig, storedModel, mode)` 直接判断节点 storedModel 是否匹配，再依次取 defaultModel / fallbackModel；`model` 直接等于 preferredModel，不再做 `resolveCompatibleModel` 兼容重路由。
- 依据 `node.metadata.runningHubWorkflowId` 与 `runningHubWorkflowKind` 在 `globalConfig.runningHub.workflows` 中找条目，字段来自 `workflow.fields` 或 `workflowVideoFieldsFromJson(workflowJson)`；用 `workflowImageCapabilityConfig` / `workflowVideoCapabilityConfig` 造能力画像。
- 读取 `workflowParameters["source:..."]`：`workflowParameter("quality")`、`workflowParameter("videoSeconds")`、`workflowParameter("vquality")`；`workflowOutputSizeValue(selectedWorkflowFields, workflowParameters)` 决定工作流输出尺寸。
- `normalizedImage = normalizeImageValue(...)` 汇总 size / quality / transparentBackground / count；`rawVideoSettings` 汇总 seconds / ratio / resolution，再由 `videoProfile` 生成 `normalizedVideo`。
- 返回对象重写 `taskWorkflowProvider`、整个 `runningHub`（enabled / selectedKind / workflowId / capability）、`model`、`quality`、`size`、`transparentBackground`、`videoSeconds`、`vquality`、`videoGenerateAudio`、`videoWatermark`、音频语音/格式/语速/语言/方言/指令与一整组情绪参数，以及 `count`。
- `buildModelNodeConfig` 走另一条路径：`configuredModelMatchesCapability` 直取 storedModel → `resolveCompatibleModel(..., requirements)` → `resolveModelGenerationDefaults(...)`；模型分支固定 `taskWorkflowProvider: "model"`，并用 `modelCapabilityConfigFor(globalConfig, model).video` 的 `generateAudio.supported` / `watermark.supported` 门控两个布尔值，能力不支持时强制 `"false"`。
- 随后未使用的 `videoConfigPatch` / `audioConfigPatch`（HEAD 时在 B 文件里也有同形函数）负责把面板键 `videoSeconds` / `videoGenerateAudio` / `videoWatermark` / `videoArkPrivateAssetUpload` 映射为节点元数据键。

## A/B 六处实质差异（删除前逐条留痕）

1. **模型判定口径**：A 用 `configuredModelMatchesCapability` 直取 storedModel（A 的 `model = preferredModel`，不做兼容重路由）；B 用 `resolveCanvasGenerationModel` 解析节点/默认模型，再 `resolveCompatibleModel` 落到可用模型，避免旧 storedModel 与当前渠道能力不一致时面板显示与提交分叉。
2. **视频布尔能力门控**：A 的 `videoGenerateAudio` / `videoWatermark` 受 `videoProfile.supported` 约束（`workflowVideoCapabilityConfig` 或 `modelCapabilityConfigFor(...).video`，不支持时写死 `"false"`）；B 只按节点值 / 全局值 / 默认值三级取值，不做能力表门控。
3. **参考图尺寸**：A 没有 `withReferenceImageSize`；B 在 image 模式解析 preferredModel 后先调用 `withReferenceImageSize(globalConfig, node, preferredModel, referenceImage)`，让面板显示尺寸与 `buildGenerationConfig` 的提交尺寸同口径。
4. **Ark 私有素材上传**：A 完全不产出 `videoArkPrivateAssetUpload`；B 输出 `node.metadata?.arkPrivateAssetUpload ?? globalConfig.videoArkPrivateAssetUpload ?? defaultConfig.videoArkPrivateAssetUpload`。该键不是生成合同选项，仍走节点平铺键。
5. **工作流提供方字段**：A 写 `taskWorkflowProvider: workflowProvider`（model 分支写 `"model"`）并整体投影 `runningHub`（enabled/selectedKind/workflowId/capability）；B 不写这两个字段，生成侧由 `buildGenerationConfig` 自己判定 workflowProvider，避免面板配置副本携带另一份提供方真源。
6. **RunningHub 工作流参数解析**：A 有 `workflowOutputSizeValue`、`source:` 参数、`workflow.fields`/`workflowJson` → 能力画像 → `normalizedImage`/`normalizedVideo` 的完整解析链；B 没有这套解析，只处理普通模型生成参数。

补充差异：A 的返回对象还带 `audioLanguage` / `audioDialect` 与 11 个 `audioEmotion*` 字段（后端已不接收，B 的工作树版本只保留语音/格式/语速/指令四项）；A 的 `count` 兜底用 `canvasImageCount || count`，B 同源但先经 `resolveModelGenerationDefaults`。

## 为什么是死代码

- `const config = buildNodeConfig(globalConfig, node, mode, requirements)`（HEAD `:130`）之后的组件主体（HEAD `:131-328`）没有任何 `config.xxx` 读取；`grep -n "\bconfig\b"` 命中的只是导入名、`useEffectiveConfig` 和 manifest 字段名 `"config"`。
- 真正的工作流逻辑在组件主体，不在 A 函数里：`:98-99` 解析 provider，`:131-139` 选 RunningHub 条目与动态字段，`:141-158` 自动补工作流，`:182-185` 能力/插件校验与 `canGenerate`，`:300` 渲染 `WorkflowParameterControls`；生成动作直接 `onGenerate(node.id)`（`:309`），最终由 `buildGenerationConfig` 组装提交配置。
- A 的返回值从未进入事件、请求或渲染，任何 A/B 差异都不会影响运行时；保留两份只会让参数口径分叉并使后续合同收敛改错文件。

## 删除后的唯一实现

- `canvas-config-node-panel.tsx` 删除私有 `buildNodeConfig` / `buildModelNodeConfig` 及 `:130` 的死变量与仅为它计算的 `requirements`；组件主体保持原样。
- B 版 `buildNodeConfig` 由 `canvas-node-prompt-config.ts` 导出，并经 `canvas-node-prompt-panel.tsx` 的 re-export 提供给既有调用方；新增调用直接从 `canvas-node-prompt-config` 导入，避免经 panel 产生循环依赖。
- 节点侧生成参数统一读 `generation-contract` 的 `generationOptionString`/`generationOption`（唯一真相 `generationSpec.options`；cutover 后平铺镜像键已删除，无平铺兜底、不回填旧键）；`count` 是拆单数，仍读 `metadata.count`。
- `videoConfigPatch` 删除；视频设置面板的 `videoSeconds` / `videoGenerateAudio` / `videoWatermark` 改写成 `seconds` / `generateAudio` / `watermark`，由 `applyNodeConfigPatch → synchronizeGenerationSpec` 写入 `generationSpec`（cutover 单一真相，不再保留平铺镜像键双写）；`videoArkPrivateAssetUpload` 写 `arkPrivateAssetUpload`（非合同字段，保留在 metadata）。
