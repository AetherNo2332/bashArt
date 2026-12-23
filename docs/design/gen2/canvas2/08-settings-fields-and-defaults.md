# 08 设定字段：切模型保留/回退，与统一默认值读取

> 状态：**提案，待用户裁定**（§8 三条）。本文只补 `02-node-model.md` 没展开的两件事：
> ① 生成设定字段在切换模型时的「支持则保留、不支持报错」规则；
> ② canvas 侧「外部默认值读取」只能有一个入口。
> **2026-12-21 用户裁定（覆盖本文原「回退默认」提案）**：切模型时旧值被新模型支持则原样保留；不支持则整条命令报错 `unsupported_value`（不静默回退/覆盖）；显式写 A 类字段同样按当前模型能力校验；前端切模型预检与选项渲染只消费 logicalmodel 发布能力，目录与能力前端一次缓存，切换不重复请求。
> 现状证据来自 2026-12-14 三路只读侦察（前端保留链路 / 前端默认值读取面 / 后端能力目录），结论均带 `文件:行号`。

## 1. 一句话

用户记忆里的那个「draft 字段」就是 canvas2 的**编辑层设定字段**（`settings.*`，`03` §2 直接叫它 draft）：今天这条规则**只实现了一半**——纯函数层有「支持则保留、否则回落默认」（`web/src/lib/model-capabilities.ts:695-794`），但画布写库路径没有用它：切模型时图片直接盖新模型默认值（`web/src/lib/model-capabilities.ts` 的调用方 `web/src/lib/model-selection.ts:329-341` + `web/src/components/canvas/canvas-node-prompt-panel.tsx:377-386`），视频/音频先清空旧参数（`web/src/lib/canvas/canvas-project-domain.ts:267-303`）。默认值本身则分散在前后端各两套表、前端 12 份比例候选清单里。canvas2 要把两件事各收成一个落点：**规则进写核（`write` + `node` 纯函数），默认值只经 `ModelCatalog` 端口 + 节点字段声明**。

## 2. 现状事实

### 2.1 「保留 / 回退」今天在哪

| 层 | 事实 | 证据 |
| --- | --- | --- |
| 纯函数层（有规则） | `normalizeImageValue` / `normalizeImageSizeSetting` / `normalizeVideoValue` / `resolveVideoRatioValue` / `resolveVideoResolutionValue`：命中候选集保留，否则回落 `profile.*.default` → `values[0]` → `"auto"`/`""` | `web/src/lib/model-capabilities.ts:695-743`、`:750-755`、`:765-771`、`:788-794` |
| 装配/提交层（用规则） | `resolveModelGenerationDefaults` 在组装 config 时调用上面几个函数；归一结果只用于本次请求，**不回写节点** | `web/src/lib/model-selection.ts:347-402`；`web/src/lib/canvas/canvas-project-generation.ts:535-570` |
| 写库层（**没有**规则） | 切模型：image 分支 `onConfigChange(node.id, { model, ...defaultImageParamsForModel(...) })` 直接盖新模型默认值；video/audio 只发 `{ model }`，旧参数由 `resetGenerationParamsOnModelSwitch` 全部置空 | `web/src/components/canvas/canvas-node-prompt-panel.tsx:377-386`；`web/src/lib/model-selection.ts:329-341`；`web/src/lib/canvas/canvas-project-domain.ts:267-303` |
| 其他入口 | 批量弹窗、局部编辑、图层拆解、图片编辑、媒体工具都复用 `defaultImageParamsForModel`；Agent 审批用 `normalizeImageValue`；短剧/剧本**未接任何归一函数** | `web/src/components/canvas/batch-generation-settings-dialog.tsx:46-48`；`web/src/components/agent/agent-image-approval-settings.tsx:22-28`（短剧、`pages/projects` 未找到匹配） |

即：**「保留」没有实现，只有「重置或提交前归一」**。用户在 4:3 上换模型，图片节点会变成新模型默认比例（通常 1:1），视频/音频节点比例变空、由装配层回落——两种行为都不是用户描述的语义，且互不一致。

### 2.2 默认值今天有几个真源

| 类别 | 真源 | 是否持默认值 | 证据 |
| --- | --- | --- | --- |
| 节点类型/字段/尺寸 | 后端 golden `canvas-capability.generated.json` → `capability-manifest.ts` | 字段 `default` 在 manifest 里（`CanvasCapabilityField.default`） | `web/src/lib/canvas/capability-manifest.ts:20-22, :66` |
| 生成入参合同 | `generation-contract.generated.ts` → `generation-contract.ts` | **不持默认值**，缺省由调用点承担 | `web/src/lib/canvas/generation-contract.generated.ts:46-211` |
| 模型能力默认（前端） | 前端手写 `default*CapabilityConfig`，非后端下发 | 是（图片 `1:1`、视频 `16:9`/`720p`/6s、音频 alloy/mp3/1） | `web/src/lib/model-capabilities.ts:352-362, :370-521, :523-630` |
| 模型能力默认（后端） | `ModelCapabilityConfig`（渠道落库）/ 逻辑模型 `Defaults` / `DefaultModelCapabilityConfigForModel` 兜底表 | 是 | `backend/internal/generation/types.go:152, :222-319`；`backend/internal/generation/capability_defaults.go:156-235`；`backend/internal/logicalmodel/source.go:251-315` |
| 全局配置快照 | `defaultConfig` | 是（与能力默认重复） | `web/src/lib/model-config/constants.ts:14-49` |

关键缺口：后端把默认值投影到 `OptionConstraint` 时**丢掉了 Default**（`backend/internal/generation/capability_spec.go:36-41`），只能靠旁路 `CapabilityView.Defaults` 单独带（`backend/internal/generation/capability_view.go:15-19, :186-229`）；节点字段声明 `PatchField` 也没有 Default、没有字段级 Required（`backend/internal/canvas/capability/descriptor.go:33-58`）。所以「这个节点这套参数缺省该是什么」在后端**没有任何一处能自解释**：前端页面硬编码 `1:1`/`16:9`/`720p`（`web/src/pages/workbench/image-workbench-page.tsx:186, :890, :894`），前端能力表 `1:1` 共 13 处，比例候选清单 12 份（`canvas-style` 之外），前端能力默认与后端默认表平行手写、只能人工对齐（`backend/internal/generation/capability_defaults.go:156-235` vs `web/src/lib/model-capabilities.ts:370-582`）。

### 2.3 结论

两个诉求都不是「新功能」，而是**把已经存在但不生效/不唯一的规则搬回唯一落点**：

- 规则已存在（纯函数），但没有进入写库路径，也没有任何服务端实现 → Agent、批量、短剧各写各的。
- 默认值已存在（多份），但没有任何一个门面能回答「这个字段在这个模型下缺省是什么」→ 页面、面板、提交路径各取一份。

## 3. 目标语义

### 3.1 字段归属

设定字段（`settings.*`）是**编辑层、持久化、可反复编辑的属性**（`02` §1）。参与本规则的键固定为：

`model`、`ratio`（存储 `settings.ratio`，画布内落到 `options.size`）、`size`、`duration`、`resolution`、`quality`、`seed`、`count`（画布拆单数）、以及图片 preset 选择的派生字段（如 `sizePreset`，若保留）。

`count` 不属模型能力（拆单数是画布系统行为），**永不参与本规则**——沿用 `canvas-project-domain.ts:267-280` 的裁决口径。

### 3.2 切模型规则（判定表）

一次写请求里出现 `settings.model` 变更（`M1 → M2`）时，对每个**本请求未显式给出**的设定键 `k`：

| 当前值 `v` | 新模型能力 | 结果 |
| --- | --- | --- |
| 未设置（字段行不存在） | — | 保持未设置（读/提交时按 §3.3 解析默认） |
| `""` 或 `auto`/`any` | — | 保留（画布不把「让模型决定」改成具体值；同上游 `capability_view.go:61-63` 口径） |
| `v ∈ supported(k, M2)` | 支持 | **原样保留**（字节不变，不重写、不改写大小写） |
| `v ∉ supported(k, M2)` | 不支持 | **报错 `unsupported_value`**：整条命令拒绝，旧模型与旧值保持原样（用户 2026-12-21 裁定；不再回退默认） |
| 本请求显式带了 `k` | — | 以显式值为准，只做「是否支持」校验；不支持 → `unsupported_value` |
| `settings.sizeSource = reference` | — | 尺寸不参与本规则，由参考图规则重算（见 §8 D3） |

不变量：

1. **保留优先**：能保留就不动，避免用户在切模型时丢端口/画幅意图。
2. **不支持即报错、不静默改写**：切模型或显式写入不支持的 A 类值时返回 `unsupported_value`，命令整体不提交；前端切模型前用已缓存的后端模型能力预检并在控件下报错，服务端写核仍是最终权威。
3. **幂等**：同一 `opId` 重放产出同一组 changes；reconcile 输入输出都是字段值，不依赖时钟。
4. **只对 `model` 变更触发**：普通字段 write 不做回退，只做值域校验（§3.4）。

### 3.3 默认值解析顺序（唯一）

```
default(k, model, nodeType)
  1. capability.Options[k].Default         // 模型能力默认（渠道/逻辑模型下发）
  2. node.SettingField(k).Default          // 节点类型静态默认（codegen 产物）
  3. ""                                    // 无默认：留空，Required 时在提交前失败
```

顺序本身写在 `node` 包一处，`write`、`view`（只读展示「缺省值」）、`submission`（冻结时补齐）都调它，**不允许各自拼**。前两层数据来源不同但形态相同（都是「支持集 + 默认」），这也解释了为什么它能收口：默认从来不是常量，而是「该字段在该模型下的属性」。

### 3.4 与提交时校验的关系（不推翻 `02` §5）

- **写入时**：静态类型 + **当前/目标模型能力**（仅当节点已有或正在设置 `model`）：不合规值返回 `unsupported_value`（含模型切换保留值与显式值）；模型变更同样按 §3.2 校验，不支持即拒绝。
- **提交时**：`generation` 仍按 `02` §5 用能力硬校验（数量/时长/比例），失败在入队前返回、不入队、不扣费。reconcile 不替代它——它只保证「草稿里不留必然失败的组合」，不保证「一定可提交」。
- **禁止继承 canvas1 的 fail-open**：`task_capability.go:518-524`（无渠道 profile 的自定义视频直通）、`task_capability_image.go:46-50`（nil 图片 profile 直通）在 canvas2 提交前校验里应当是「无法判定 → 拒绝」，不是放行。

## 4. canvas2 落位（后端）

### 4.1 各包职责

| 包 | 新增/改动 | 说明 |
| --- | --- | --- |
| `node` | `SettingField` 扩为 `{Key, Path, Domain, Kind, Values, Min, Max, Step, Default, Required, Readers, Writers}`（与 `02` §5 的字段声明同形）；新增 `Capability` / `OptionCapability` 自有类型；新增纯函数 `Defaults(fields, cap) map[string]string` 与 `ReconcileSettings(fields, current, cap, explicit) (writes, notes)` | 只依赖 foundation；不 import `generation`/`logicalmodel`/`provider`/`channeladmin`；不持端口；**字段归属面由 `Readers` / `Writers` 声明，不另设 agent 可编辑清单** |
| `port` | `ModelCatalog.Capabilities(ctx, modelID) (node.Capability, error)` | 参数与返回值都是 canvas2 自有类型（`01` §3 已有该端口，只是要扩返回形状）；模型能力事实来自 `logicalmodel` 已发布能力规格 |
| `write` | 按节点解析当前/目标模型能力（同命令多节点各取各的能力）：切模型与普通写 A 类字段均经 `node.UnsupportedSettings` 校验，不支持 → 整条命令 `unsupported_value`；能力不可用 → `capability_unavailable`（fail closed）；支持的值不重写 | 写核不自己维护候选或回退，只编排 |
| `view` | 只装配字段行；`Defaults` 供 UI 展示「未设时是什么」，不做写回 | 不 normalize、不落库 |
| `submission` | 冻结时用 `node.Defaults` 补齐缺省（不进画布） | 快照归 task |
| `adapters`（`cmd/server`） | `logicalmodel` 已发布能力规格 + 默认值 → `node.Capability` | 唯一认识外部类型的地方；模型能力事实来自 `logicalmodel`（不是 `generation`），外部泛化只改这里 |

### 4.2 类型形状（提案）

```go
// node/capability.go —— canvas2 自有类型，端口只收发它
type OptionCapability struct {
    Values   []string // 枚举支持集（空 = 不限）
    Min, Max, Step *float64
    Default  string   // "" = 无默认
    Required bool
}

type Capability struct {
    ModelID          string
    Mode             Mode
    Options          map[string]OptionCapability // key = 扁平字段名：ratio/size/duration/resolution/quality/count/seed
    Inputs           InputCapability             // 参考素材 min/max/大小/时长
    Operations       []string
    DefaultOperation string
}

// node/settings.go —— 纯函数，无端口依赖
func Defaults(fields []SettingField, cap Capability) map[string]string
func ReconcileSettings(fields []SettingField, current map[string]string,
    cap Capability, explicit map[string]bool) (writes map[string]string, notes []Note)
```

`ReconcileSettings` 的 `explicit` 就是「本命令里显式给出的键」，用来实现 §3.2 最后两行；`notes` 里放 `missing_required` / `replaced(field, from, to)`，直接喂回执。

### 4.3 依赖与禁止

- `node` 不得 import canvas2 内其他包，也不得 import `generation`/`logicalmodel`/`provider`/`channeladmin` 的任何默认表（`01` §2 硬约束 1、6）。
- `write` 可以用 `port.ModelCatalog`，但**不得**把 `logicalmodel` / `generation` 类型泄漏进 `Command`/`Receipt`。
- 全仓只允许 `adapters` 读取 `logicalmodel` 发布的能力规格与默认值并映射为 `node.Capability`；能力包 DTO 留在能力包 `api/`，不下沉 `foundation/`。

### 4.4 能力声明下发（供前端消费）

> 补充（2026-12-14）：枚举值与展示元数据同源下发；节点字段声明与能力枚举以只读生成物交给前端消费，避免前端手写镜像与后端漂移。

**枚举值连展示元数据一起下发。** 比例、音色等枚举值不能只下发 `value`；`label`（展示名）、`scene`、`language` 等展示元数据随 `OptionCapability` 一起由能力目录下发。前端不留 `value → 中文名` 的硬编码映射——否则换一处就抄一遍，正是 §2.2 已记录的痛点。

`OptionCapability` 扩展示例（在 §4.2 形状上增加 `Options`，`Values` 保留作机器可读支持集）：

```go
type Option struct {
    Value    string
    Label    string // 展示名，如「16:9」「清亮女声」
    Scene    string // 适用场景：image / video / audio
    Language string // 展示语言，如 zh-CN
}

type OptionCapability struct {
    Values   []string   // 静态枚举支持集（机器可读）
    Options  []Option   // 枚举值 + 展示元数据，前端据此渲染选项
    Min, Max, Step *float64
    Default  string
    Required bool
}
```

**能力/字段声明生成物供前端消费。**

| 项 | 规则 |
| --- | --- |
| 产物 | 节点字段声明与能力枚举由后端生成只读 manifest 生成物（形态同 `canvas-capability.generated.json` / `generation-contract.generated.ts`），前端只读消费；同一份生成物也是 agent 工具 schema 的输入——未声明给 `agent` 的字段不进工具入参 |
| CI | 生成物带 `--check`：生成结果与提交物不一致即失败，漂移当场暴露 |
| 停手条件 | 无明确收益即停——不为生成而生成，不新增第二份真源 |
| 门面原则 | 不违反「消费方不 import 子包、只经门面」：前端走的是只读生成物（数据快照），不是运行时 import 域包 |

## 5. 前端落位（web）

canvas2 只解决后端口径；前端今天有 4 个真源、13 处 `1:1`、12 份比例候选表、128 条架构 baseline（`web/scripts/architecture-baseline.json`），需要自己的门面，否则 canvas2 的默认仍在被绕过。

### 5.1 唯一门面

新建 `web/src/lib/canvas/canvas-settings-defaults.ts`，职责只有三件，**不复制归一实现**：

```ts
export function nodeSettingDefaults(nodeType, model, config): Partial<GenerationOptions>; // 新建节点 / 未设字段的展示默认
export function reconcileNodeSetting(nodeType, current, nextModel, config): { options, notes }; // 前端预览与回执一致
export function resolveSettingValue(field, profile, value): string; // 委托 model-capabilities 的既有纯函数
```

静态默认值来自 `capability-manifest.ts`（codegen，节点类型层），模型默认值来自渠道能力（`model-capabilities.ts`）；门面是**两层的合并点**，不是第三个真源。门面之外，canvas 范围（`lib/canvas/`、`pages/canvas/`、`components/canvas/`、`constant/`）**只允许**这一个文件 import `default*CapabilityConfig`、`image-size-presets`、`model-config/constants`。

### 5.2 收口清单（按场景）

| 场景 | 现状 | 目标 |
| --- | --- | --- |
| (a) 新建节点默认 | 散在 `canvas-*` 各 executor + `NODE_DEFAULT_SIZE` 直读 19 处 | 走门面 `nodeSettingDefaults` |
| (b) 面板候选/摘要 | `image-settings-panel.tsx:21-38` 自写 `aspectOptions`；各 popover 用不同归一 | 候选一律来自 capability，摘要走 `resolveSettingValue` |
| (c) 提交缺省 | `canvas-generation-submission.ts:65` `count ?? 1` 等 10+ 处 | 提交缺省统一由门面产出（与后端 `Defaults` 同序） |
| (d) Agent/批量/短剧 | 批量、编辑弹窗各调 `defaultImageParamsForModel`；短剧完全不接 | 同一门面 |

### 5.3 守卫扩展

在 `web/scripts/canvas-capability-guard.mjs` 增加一条门禁规则 `capability-defaults-bypass`：`CAPABILITY_SCOPE`（`:51`）内除门面外出现 `default*CapabilityConfig` / `image-size-presets` / `model-config/constants` 的 import 即失败；baseline 按现状冻结为 4~8 条，只降不升。注意该守卫当前**不覆盖** `model-capabilities.ts`/`model-selection.ts`/`services/api`（`:238-239`），扩面前先确认这些文件是否要纳入（属于另一批，不在本提案）。

## 6. 需要同步修订的既有条目

| 文档 | 位置 | 修订点 |
| --- | --- | --- |
| `01-module-map.md` | §3 端口表 | `ModelCatalog` 返回值从 `Capability` 占位改为 §4.2 形状；补一句「默认值只经此端口进 canvas2」 |
| `02-node-model.md` | §5 `SettingField` | 补 `Default`、`Min/Max/Step`；补「写入校验 = 静态枚举 + 当前模型能力」；补 §3.2 reconcile 规则归属 `write` |
| `06-cutover.md` | §1「前端零改动」 | 本规则若放写核，切模型时前端不能再预填新模型默认值（见 §8 D1），这句话的适用面要写清楚 |

## 7. 施工批次（串行，一次一批）

1. **批次 0（可不依赖 canvas2）**：建前端门面 `canvas-settings-defaults.ts`，把 `defaultImageParamsForModel` / 提交缺省 / 面板候选的默认读取迁进去；加守卫规则；baseline 只降不升。产物：一份口径、一处合并点，行为不变。
2. **批次 1**：`node` 扩 `SettingField` + 新增 `Capability` + `Defaults`/`ReconcileSettings` 纯函数与不变量测试（表驱动：保留/回退/auto/显式优先/count 不参与/无默认且 Required）。
3. **批次 2**：`port.ModelCatalog` 类型 + adapter（`logicalmodel` 能力规格/默认值 → `node.Capability`）+ 写核接入（`settings.model` 触发 reconcile，fail closed，回执标注）。等价测试：同一操作序列 vs canvas1 在「两模型都支持」时输出逐字段一致。
4. **批次 3**：前端切模型改为只发 `settings.model`（新画布路由下），删除写库路径里 `defaultImageParamsForModel` 的预填；批量/编辑弹窗/短剧接入门面。
5. **批次 4**：候选表收敛——12 份比例清单与 `1:1`/`16:9`/`720p` 硬编码逐条归并到 codegen/能力；每删一处留下对照证据（`usage-before/after`）。
6. **批次 5**：文档、baseline、技术债（含 canvas1 两处 fail-open 缺口）落档。

测试按 `06` §4：不变量测试为主，等价测试只对「两模型都支持」区间，契约测试锁 `changes[].reason`。不为 legacy 留双读。

## 8. 待裁定

- **D1 规则放哪**：建议放写核（服务端权威，Agent/批量/短剧自动同口径），代价是前端切模型时必须**只发 `model`**，不再预填新模型默认值——这与 `06` §1「前端零改动」的严格读法冲突（实际改动约 1 个函数 + 3 处调用）。若坚持前端零改动，规则只能留前端，Agent/短剧要各写一份，属反模式。
- **D2 能力不可用时**：建议 fail closed（整条命令失败 `capability_unavailable`，沿用 canvas1 已选模型但能力解析不可用即报错的既有口径，`backend/internal/canvas/agentadapter/canvasruntime/node_ratio_contract_test.go:36-55`）。备选是保留旧值 + 标 `unverified`，但会让草稿里存在「不知道支不支持」的值。
- **D3 参考图驱动尺寸**：建议升为显式字段 `settings.sizeSource ∈ {default, manual, reference}` 并持久化，reconcile 在 `reference` 时跳过尺寸。否则「参考图定比例」这条链（`web/src/lib/canvas/canvas-reference-image-size.ts:67-92`）会和 reconcile 互相覆盖，重现 issue #254 那类叠加问题。
