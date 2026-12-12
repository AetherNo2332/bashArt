# 画布节点数据模型：技术债落档（2026-12-12 批次6）

> 性质：批次1–5 施工后的正式技术债台账。真相源 `docs/design/canvas-node-data-model-2026-12-12.md` §8；清册来源 `canvas-node-data-model-impact-agent-debt-2026-12-12.md` §5/§6 与批次5 验收报告。
> **统一处置口径（§8 用户裁决）**：这些红灯**只记录原因，不留兼容旁路、不为变绿回退代码**；不做 migration、不回填旧键、不新增 baseline 上界。状态列为批次6 实测（生产代码 `generationSpec` / `composerContent` 已零残留）。

## 1. Legacy 平铺消费者清册（§5 的 6 行按文件/声明拆为 11 条）

| # | 文件:行 | legacy 内容 / 为何 legacy | 批次6 状态与处置 |
| --- | --- | --- | --- |
| 1 | `web/src/types/canvas.ts:263` | `BatchGenerationSettings` 仍 Pick 平铺 `imageResolution/quality/size/imageParameters/transparentBackground/count` | 仍在（生成配置面类型，非画布真相）；记录，不留旁路 |
| 2 | `web/src/types/canvas.ts:380,423,458` | 旧存储类型 `generationSpec?` / `composerContent?` / `imageParameters?` | 前两者已随批次1/4 清零；`imageParameters` 仅配置面；记录 |
| 3 | `web/src/lib/canvas/canvas-capability.generated.json:1408,1810,8842,9044` | `path: metadata.composerContent/size/imageParameters` 泄露内部路径 | 已随批次1/4/5 重生成；记录，不手改产物 |
| 4 | `web/src/lib/canvas/agent-approval-presentation.ts:40` | `composerContent` →「下一版提示词」文案，双 key 展示 | 已改为 `prompt` 草稿口径；记录，不留双 key |
| 5 | `web/src/lib/canvas/canvas-generation-submission.ts` | 提交组合读平铺字段 + 双写调用（17 处汇合） | 已由 `buildGenerationSubmission` / `renderWirePayload` 收口；记录 |
| 6 | `web/src/stores/use-creation-preferences-store.ts:10,48` | 持久化平铺 `imageParameters` | 仍在（用户偏好配置副本）；记录，不回填画布 |
| 7 | `web/src/pages/workbench/image-workbench-page.tsx:926` | `normalizeImageValue` 平铺参数消费者 | 仍在（wire/请求构造输入）；记录，由 wire 层渲染 |
| 8 | `web/src/components/agent/agent-image-approval-settings.tsx:29` | 审批面平铺 key（size/quality/imageParameters…） | 仍在（审批编辑面）；记录，改扁平门面 key，不加兼容分支 |
| 9 | `backend/internal/canvas/capability/editable.go:201-203` | 20+ 平铺 patch key → `metadata.*` | 编辑键翻译表按设计 §5.1 保留；镜像写入已移除；记录 |
| 10 | `backend/internal/canvas/capability/descriptor.go:157-175` | `generationSpec` 镜像一致性校验 | 已随批次1 移除；记录，不恢复双写校验 |
| 11 | `backend/internal/canvas/agentadapter/canvasruntime/node_patch.go:77-91` | `generationSpec.modelSelection` 两层写 | 已改为扁平 key → 门面翻译；记录 |

> 第 10/11 条在影响面文档中使用 `backend/.../descriptor.go`、`backend/.../node_patch.go` 缩写，实际包路径分别如上。

## 2. Bootstrap 14 个红灯（批次5 报告口径）

对比方法：`go test ./cmd/server/bootstrap -count=1` 在 HEAD 与施工前基线 `c61118b09` 各跑一次；14 盏 = 基线既有 7 + 本轮触发 7。全量对比：当前 111 个顶层失败（173 行含子测试），基线 104 个，净新增 7 个（即下表「本轮触发」）。

| # | 用例 | 分类 | 失败原因 | 处置 |
| --- | --- | --- | --- | --- |
| 1 | `TestCanvasCapabilityManifestExporterGuardGoldenContract` | 基线既有 | 导出器 hash 与陈旧断言不符（基线即 mismatch，本轮改名后 hash 再变） | 记录，不改断言 |
| 2 | `TestCloudAgentModelQueryStoryboardRealEntry` | 基线既有 | 5s/10s 预期两组，实际合并为 1 组 | 记录，非本次引入 |
| 3 | `TestCloudAgentStoryboardSingleRowProvenanceAndQuoteStates` | 基线既有 | `defaultedFields` 含 row duration | 记录，非本次引入 |
| 4 | `TestCloudAgentFourCombinationOnlyOneBillableTier` | 基线既有 | combo-video 缺少 enabled combination | 记录，非本次引入 |
| 5 | `TestCloudAgentNodeCapabilityCardsExplainStoryboardTradeoffs` | 基线既有 | capability schema version 期望值不符（实际 2） | 记录，非本次引入 |
| 6 | `TestCloudAgentCreatesAndReadsStructuredStoryboard` | 基线既有 | 分页读丢失 rowId / pagination | 记录，非本次引入 |
| 7 | `TestCloudAgentNodeTypesExposeExecutableAllowList` | 基线既有 | 期望 20 个内置适配器，实际 0（依赖未配置） | 记录，环境问题 |
| 8 | `TestAgentParityStoryboardVideoDurationAndCanonicalOptions` | 本轮触发 | 断言要求 `seconds` 不回传为平铺节点字段；平铺移除后 legacy wire 仍输出 | 记录，不加回写旁路 |
| 9 | `TestCloudAgentCanvasApprovalPreviewDescribesUpdateTargetAndFields` | 本轮触发 | 预览误改媒体结果（prompt / next prompt 合并后语义变化） | 记录，不回退合并 |
| 10 | `TestCloudAgentCanvasUpdatesExistingVideoDraftThroughCapabilityContract` | 本轮触发 | 断言期望改媒体结果，现只写 `metadata.prompt` 草稿 | 记录，不恢复双字段 |
| 11 | `TestCloudAgentNodeModelConfigMode` | 本轮触发 | config 节点模型读写闭环断言仍按旧读点 | 记录，不改门面方向 |
| 12 | `TestCloudAgentNodeModelRoundTrip` | 本轮触发 | 回读 `selectionId` 为空（旧模型读点） | 记录，不改门面方向 |
| 13 | `TestCloudAgentStoryboardPlotToolRoundTrip` | 本轮触发 | 分镜脚本节点「不支持更新字段 prompt」 | 记录，不恢复旧 patch key |
| 14 | `TestCloudAgentToolsFollowCanvasCapabilityRegistry` | 本轮触发 | `patch field generationSettings (audio) missing from tool schema` | 记录，不改 schema 迁就旧断言 |

## 3. 其他遗留（记录，不修）

- **references resolve 旧格式识别**：`backend/internal/canvas/references/reconcile.go:44-47` 仍把 `generationSettings` 当旧格式连线声明识别；live 画布 `declaredBindings` 只认 `inputBindings`（批次5 已归位）。仅迁移路径识别，不扩为兼容旁路。
- **wire 后端迁移残留**：`backend/internal/canvas/agentadapter/canvasruntime/node_field_write.go:122` 仍写 `metadata["imageParameters"]`、`node_field_image.go:202` 仍回落读该平铺键；`contract/typescript.go:98` 注释保留历史 wire 键说明。按设计 §5/§5.1 由 wire 层渲染，不回写画布真相；本批只登记，不在本批改代码。
- **baseline**：本轮 5 份 baseline 对比 `c61118b09` 均为零新增、零上界调高；仅 `architecture/baseline.json` 两条上限下调（41→37、145→134）。符合 §8「只降不升」。

## 4. 结论

红灯按 §8 全部**登记即收口**：不为任何 legacy 消费者留旁路，不为变绿回退代码，不新增 baseline 上界。后续若需清理，应另起批次并通过主 agent 裁决。
