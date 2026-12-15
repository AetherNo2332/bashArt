# `capability_catalog.go`

> 域：generation · 角色：模型驱动选项的唯一目录 + 音频静态值域 · 迁移判断：保留并重写 · 代码量：约 258 行（非空）

## 1. 角色（承担什么）

把“用户可选的生成参数”声明成唯一目录：字段名、任务键、类型、适用模式、控件、校验约束、是否进入画布生成合同；并附带音频协议的固定音色/格式/语速窗口。路由（`IsCapabilityOptionFor`）与画布生成合同从它派生，避免各处自写白名单（`capability_catalog.go:1-10`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 目录条目（`capabilityOptions`）：`size`（image/video，size-picker）、`imageResolution`、`imageParameters`、`quality`、`count`（image，1–100，**不进合同**：画布拆单数）、`transparentBackground`、`durationSeconds`（任务键 `videoSeconds`，0–86400）、`resolution`（`vquality`）、`generateAudio`（`videoGenerateAudio`）、`watermark`（`videoWatermark`）、`audioVoice/audioFormat/audioSpeed/audioInstructions`、`fpsBand`（video，hidden，**不进合同**：计费档位）（`capability_catalog.go:70-92`）。
- ✅ `audioSpeed` 约束 `0.25–4`、步长 `0.05`；`Count` 约束 `1–100`、步长 1（`:79,87`）。
- ✅ 控件枚举：`select/text/text-with-options/textarea/number/switch/size-picker/parameters/hidden`（`:16-35,100-105`）。
- ✅ 静态值域：OpenAI 音色 13 个（`alloy..cedar`）、OpenAI 格式 6 个（`mp3/wav/opus/aac/flac/pcm`）、豆包格式 4 个（`mp3/wav/ogg_opus/pcm`）、豆包默认音色 `zh_female_shuangkuaisisi_moon_bigtts`、语速窗口 `{min:0.25,max:4,step:0.05,default:1}`；豆包 1.0 音色表约 100+ 条（`:145-258`）。
- ✅ `CapabilityOptionFor` 按 JSON 字段名查找；`capabilityOptionAppliesTo` 按 modes；`IsCapabilityOptionFor("text",...)` 恒为 false（因 text 不在目录）——`text` 的 systemPrompt 是内容不是路由能力（`capability_rules.go:302-313`）。
- ❓ 目录是包级 `var` 切片（仅返回副本），并非编译期只读；绿地应改不可变常量/生成产物，并保持“路由/合同一份目录”。

## 3. 连接（谁用它 / 它用什么）

- 上游：`capability_rules.IsCapabilityOptionFor`、`capability_view` 默认值回填（`IsCapabilityOptionFor("image", parameter.Name)`）、画布合同导出（按注释）、`logicalmodel` 路由约束。
- 下游：无外部包（纯数据）。
- 跨域边：generation 目录 → logicalmodel 路由/报价选项 + canvas 生成合同选项 + 前端导出；绿地应由 `capability/generation/api` 暴露只读 schema，避免 canvas 抄一份。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：“目录只声明一次，路由/合同派生”；`count` 与 `fpsBand` 不属于用户可选但保留路由语义的区分很关键。
- 问题：音色表等**供应商静态数据**塞在 generation 不变量文件里（`:153-257`），包因此巨大且每次改音色都碰核心域；应归 `capability/provider/audio` 或 `channeladmin` 目录。
- `durationSeconds` 约束 `max:86400` 与能力校验的 `1–3600` 不一致（两套上限），说明目录只作路由粗筛；绿地应让目录与能力校验共用同一上限来源。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/api`（选项目录：name/taskKey/modes/constraint/contractField 的只读表）+ `capability/provider/audio`（音色/格式/语速静态值域）。
- 保留：字段→任务键映射、`count`/`fpsBand` 的“不进合同”语义、控件枚举。
- 改变：值域数据与核心目录分家；约束数字单一来源；目录由 `module.New` 冻结为只读值，不做包级可写 var。
- 最小测试：每个目录项字段名唯一、任务键映射、`IsCapabilityOptionFor` 对 image/video/audio/text 的矩阵、 `count`/`fpsBand` 不进入合同。

## 6. 证据

- `backend/internal/generation/capability_catalog.go:70-92` — 目录全量。
- `backend/internal/generation/capability_catalog.go:145-258` — 音频音色/格式/语速值域。
- `backend/internal/generation/capability_rules.go:302-323` — 目录驱动的路由约束。
- 相关测试：`backend/internal/generation/capability_catalog_test.go`。
