# `workflow_field.go`

> 域：generation · 角色：云端工作流字段的兼容解析与动态来源推断 · 迁移判断：改判修订 · 代码量：约 342 行（非空）

## 1. 角色（承担什么）

云端工作流（RunningHub 等）字段描述 `WorkflowField` 的兼容反序列化：字段值/默认值/上下界/选项/来源/开关的多套别名归一；`ID` 缺失时生成 `nodeID::fieldName`；并按字段名/类型推断画布动态绑定来源（`aspectRatio/vquality/count/quality/duration/.../mask/width/height/...`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 字段：`id/nodeId/classType/fieldName/value/fieldValue/fieldType/label/role/safeToOverride/optionsSource/options/min/max/step/randomEnabled/bindPrompt/enabled(指针)/source/sourceIndex/imageOrder/sourceFromUpstream/required/sourceAutomatic`；`enabled` 指针区分“未配置（默认启用）”与显式 false（`workflow_field.go:12-41`）。
- ✅ 别名：`node/node_id/nodeID→NodeID`、`input/inputName/input_name/name→FieldName`、`fieldId/field_id/key→ID`、`type→FieldType`、`title→Label`、`options/values/choices/enum/fieldOptions/field_options→Options`；`min/max/step` 的 `*Value/*_value` 别名与嵌套 `options/values/choices/range/...`；`defaultValue/default_value/default→FieldValue`（仅未显式提供 fieldValue 时）；`source_index/index`、`image_order`、`isRequired/is_required`、`random_enabled`、`bind_prompt`（`:70-136`）。
- ✅ 来源：`source/bind/from`；`binding` 为空且 `BindPrompt` 且未配置 source → `prompt`；未配置 source 且未配置上游来源时按 `WorkflowDynamicSource(fieldName, fieldType)` 推断；未配置上游来源且类型为 image/video/audio → `SourceFromUpstream=true`；`SourceConfigured` 记录是否显式配置（`:107-136,43-47`）。
- ✅ `ID` 缺失且 `NodeID+FieldName` 非空 → `NodeID+"::"+FieldName`（`:64-66`）。
- ✅ 动态来源：字段名去 `_-空格` 小写后，含 `mask`→`mask`；维度名（前后缀 width/height 等）→`width/height`；`resolution` 按 mode（video→vquality，image→size）；别名表覆盖 `ratio/aspectratio→aspectRatio`、`videoresolution/videoquality→vquality`、`imagesize/imageresolution→size`、`batch/count/numimages→count`、`quality→quality`、`duration/seconds/...→videoSeconds`、`generateaudio→videoGenerateAudio`、`watermark→videoWatermark`、`audioformat/voice/audiospeed/audioinstructions`、`transparentbackground`；类型 IMAGE/VIDEO/AUDIO→referenceImage/referenceVideo/referenceAudio（`:283-366`）。
- ✅ `NormalizeFieldName` 去 `_ - 空格` 并小写（`:363-366`）。
- ❓ 字段别名极其庞杂（来源项目多种 JSON），没有版本号/来源标识；很难证明哪套别名仍有真实流量。绿地 W1 不做云端工作流时应整体退役，若保留需有真实样本驱动测试。

## 3. 连接（谁用它 / 它用什么）

- 上游：`Config.WorkflowFields`（`types.go:110`）；`tools/workflow/application`（RunningHub 工作流执行）、`task_capability.go:81-90` 的 `ValidateWorkflow`、canvas 动态数据源（`WorkflowDynamicSource*` 被画布/生成合同使用）。
- 下游：仅 stdlib。
- 跨域边：`task`/canvas/tools-workflow 共享“工作流字段来源”语义；绿地若保留云工作流，应归 `capability/provider`（workflow 适配）或独立 workflow 模块，不占 generation 不变量。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：“显式来源优先、未配置才推断”“类型→上游来源”“动态参数来源映射”是旧工作流集成的真实业务知识（与 RunWorkflow 配套）。
- 反例：**342 行兼容别名解析**（`UnmarshalJSON` 自定义）把“多个旧前端版本的数据形状”带进核心域；这是历史兼容债，不是生成规则。
- 反例：来源推断用字段名包含/前后缀猜（`WorkflowDimensionNameSource` 13 个前缀），字段改名即漂移。
- 反例：`sourceConfigured` 是未导出字段 + `SetSourceConfigured` 后置写入，属于可变状态穿行。
- 反例：与 W1 范围不符——PR13 04 §1.4 generation 落地只有能力匹配/参考/操作/冻结/轮询；RunningHub 不在 W1。绿地应明确延后/退役。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider`（workflow/RunningHub 适配；如后续恢复）或新 `modules/workflow` 的数据源投影；**不进入** `capability/generation`。W1 可整体暂缓，旧文件仅作兼容参照。
- 保留：来源优先级、类型→来源、动态来源别名表（作为适配层数据）。
- 改变：工作流领域模型归 workflow 适配；用显式版本化 schema，不做无限别名；不让 generation 依赖工作流。
- 最小测试（若迁）：别名归一、ID 生成、`sourceConfigured`、dynamic source 映射表；若延后，在 L1 开放问题登记。

## 6. 证据

- `backend/internal/generation/workflow_field.go:12-68` — 字段结构与反序列化。
- `backend/internal/generation/workflow_field.go:70-136` — 别名与来源推断。
- `backend/internal/generation/workflow_field.go:283-366` — 动态来源映射与名称归一。
- 消费：`backend/internal/generation/types.go:110`、`backend/internal/generation/task_capability.go:81-90`。
