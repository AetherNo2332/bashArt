# 画布节点 spec 的三层缺口：声明 → 门面 → 消费

> **口径更新（2026-12-12 画布节点数据模型定稿，进一步取代下方 cutover 口径）**：权威真相见 `docs/design/canvas-node-data-model-2026-12-12.md`。下方口径更新块中的「读取统一走 `generationSpec` 单一真相」「平铺镜像键随批次整体删除」「spec 是提交快照合同」均已过时：设定域改名 `generationSettings`（画布可编辑设定属性，快照归 `task`），读取走内容域 / 设定域门面、冻结走 `buildGenerationSubmission`；平铺字段从**画布存储**移除、wire payload 由冻结函数按需渲染（不是简单删除）。下方块与全部侦察结论保留为 2026-12-11/12 历史证据，执行以新数据模型为准。
> **施工状态（2026-12-12 批次6复核）**：上述改名、prompt 合并与平铺字段移除已由批次1–5 落地并 commit；本块继续作为历史口径提示保留。

日期：2026-12-11  
状态：研究结论，未改动业务代码  
范围：`web/src/lib/canvas/canvas-capability.generated.json`（schemaVersion `canvas-capabilities/v7`，21 个 type 条目 = 20 base + 1 variant，473 个字段声明）→ `capability-manifest.ts`（声明门面）→ `generation-contract.ts`（合同门面）→ 各消费者

前置：画布能力守卫（`web/scripts/canvas-capability-guard.mjs`）已建成并 `--gate` 通过。当前扫描：门禁 `capability-contract-deep-access`=26、`capability-type-membership`=2、`capability-size-mirror`=2；报告项 9 个死访问器、2 条覆盖缺口、7 个未消费字段标志。

本文只回答「三层之间到底缺什么」，不产出代码改动。结论均标注 `file:line` 以便复核。

> **口径更新（2026-12-12 用户裁决，优先于下文 2026-12-11 快照口径）**：canvas 生成合同直接 cutover——**不存在历史画布，平铺镜像键（`generationSpecMetadata` 等）随批次 4 整体删除，读取统一走 `generationSpec` 单一真相；不做 migration、不留历史兜底、不保留 legacy 双通路**。据此：① §1 三个门面端口不再是「靠时间清零 baseline」的过渡手段，仅保留其独立语义价值（类型无关的已存 spec 读取、绑定整体替换）；② §2 的 B 类 15 条（三方合并 8 + 快照 JSON 校验 7）是合并算法与快照校验的固有需求、非 legacy 兼容，保持深取；③ 下文「从平铺派生 / fallback 到平铺键 / 回填平铺镜像 / 靠时间清零 baseline」的表述保留为当时侦察证据，结论按本节 cutover 口径执行。

---

## 0. 一句话结论

三个门面端口缺口**全部成立**；26 处合同深取里**没有一处属于「纯懒」**：11 处是门面端口缺失（C 类），15 处必须保留原始结构（B 类），A 类为 0。**既定口径（2026-12-12 cutover）**：不靠「补端口把 baseline 从 26 降到 15 / 靠时间清零」的过渡路线——平铺镜像键直接删除、读取统一走 `generationSpec` 单一真相；三个端口保留的是独立语义价值（类型无关读取、绑定整体替换），不是过渡手段。B 类 15 条（三方合并 8 + 快照校验 7）是固有算法需求、非 legacy，保持深取。

真正的分层缺陷不在深取数量，而在两处**声明面与消费面不对齐**：

1. 后端把 `generationSpec` / `inputBindings` 放在 `PatchFields`（写合同），前端却要从 `Fields`（读合同）判断「有没有合同」。golden 的 `fields` 面里**没有任何类型声明 `generationSpec`**，`inputBindings` 只出现在 7 个 node 作用域类型上。
2. `richText` 在后端是 `text` 的可写补丁字段（`backend/internal/canvas/capability/editable.go:88`），但从未进入 `fields`，前端只能用 `["text","script"].includes(node.type)` 猜——而且猜错了：真实写 `richText` 的是 `text` 与 `markdown`，不是 `script`。

---

## 1. 问题一：三个门面端口缺口

### 1.1 `storedNodeGenerationSpec(node)` —— 成立，4 处（cutover 后随平铺键删除而不再是过渡手段）

> cutover 定位（2026-12-12）：平铺键整体删除后，「从平铺派生 spec」的路径不复存在；该端口保留的独立语义价值是**类型无关的已存合同读取**（config 与任意 node 作用域目标都能读自己的 spec）与**返回副本不污染节点数据**，不再承担「补端口 → 靠时间清零 baseline」的过渡职能。

**现有 `readNodeGenerationSpec` 的两处语义错配**（`web/src/lib/canvas/generation-contract.ts:92-121`）：

- **错配 A（凭空造合同，cutover 后整段删除）**：`:93-94` 先按 `canvasGenerationMode(node.type)` 判断，非 image/video/audio 直接返回 `undefined`；随后 `:96-106` 在 `stored` 缺失时**从旧平铺字段派生** options，`:115` 再派生 prompt，`:116` 返回 `validateGenerationSpec(派生结果)`。用于「是否存在合同」判断会恒为真。该派生段是 legacy 双通路；cutover 直接删除，读取统一走 `generationSpec`，不做「缺 spec 时从平铺兜底」。
- **错配 B（误判无合同）**：`canvasGenerationMode`（`:7-9`）只认 `image|video|audio`，所以 `config` 节点恒返回 `undefined`。而 golden 里 `config` 的 `patchFields.generationSpec = true`，后端 `mediaScopeKind`（`backend/internal/canvas/references/migrate.go:842-854`）把 `config` 判为 `generation` 作用域。

**四个调用点的真实语义**

| 调用点 | 语义 | 为什么现有门面不行 |
| --- | --- | --- |
| `canvas-project-domain.ts:105` | `if (!node.metadata?.generationSpec) return` —— 只在「已存合同」时同步 | 文件注释（cutover 后派生段已删）：读取统一走 `generationSpec`，「无合同就无合同」由单一真相直接保证，不从平铺派生 |
| `canvas-submap-presets.ts:161` | `const spec = metadata.generationSpec` —— 只重写「确实已存合同」的节点 | cutover 后派生段已删：读取统一走 `generationSpec`，无合同即不写，不给模板子节点凭空造 spec |
| `canvas-node-copy.ts:183` | 复制时「存在即复制」，**含 config** | 注释：config 等生成目标也会存 generationSpec，复制时必须一并重映射其绑定；门面暂无类型无关的已存 spec 访问器 |
| `canvas-reference-migration-issues.ts:47` | 判 scope 是 `generation` 还是 `node` | 注释：这是存在性判断而非按类型派生（config 也属于 generation 作用域），门面暂无该访问器 |

**建议签名**

```ts
/**
 * 只读已存合同，不按节点类型派生、不读平铺键（cutover 后平铺键已整体删除）。
 * 类型无关：config 与任意 node 作用域目标都能读到自己的 generationSpec。
 * 返回副本，调用方修改不会污染节点数据。
 */
export function storedNodeGenerationSpec(node: Pick<CanvasNodeData, "metadata">): GenerationSpec | undefined;
```

实现要点：只取 `node.metadata?.generationSpec`；非对象返回 `undefined`；是对象则过 `validateGenerationSpec`（与 `readNodeGenerationSpec` 的 `:95` 分支同口径）。**不执行** `:96-115` 的派生段——该派生段随平铺键在 cutover 中一并删除。

**改走端口后可收窄的直取**：`canvas-project-domain.ts:105`、`canvas-submap-presets.ts:161`、`canvas-node-copy.ts:183`、`canvas-reference-migration-issues.ts:47` → **4 处**（cutover 后不再以「降低 baseline 额度」为目标，而以统一走 spec 单一真相为目标）。

### 1.2 `nodeInputBindings(node)` —— 成立，3 处（cutover 后随平铺键删除而不再是过渡手段）

> cutover 定位：保留的独立语义价值是**读取 node 作用域目标已存声明输入**（与 `generationSpec` 互斥）。cutover 后不再有「从 `referenceNodeIds` 等平铺键回退/二选一」的兜底；平铺键整体删除，声明输入唯一走 spec 内部绑定。

**语义**：读 `node` 作用域目标的声明输入。后端两条路径证明 `generationSpec` 与 `inputBindings` **互斥**：

- `backend/internal/canvas/capability/editable.go:153-156`：只有在 `d.PatchFields` 里**没有** `generationSpec` 时才 add `inputBindings`。
- `backend/internal/canvas/capability/reference_fields_test.go:23-30`：断言 image/video/audio/config 有 `generationSpec` 且**没有** `inputBindings`；compare/panorama/svg/html/chart/colorgrade/media-conversion 反之。

golden 侧完全一致：`fields.inputBindings` 只在 chart / colorgrade / compare / html / media-conversion / panorama / svg 七个类型上为 true。

**调用点**

| 调用点 | 语义 |
| --- | --- |
| `canvas-node-copy.ts:196-197` | 复制时按存在重映射 `inputBindings` 的 `nodeId`，并重排 `order` |
| `canvas-reference-migration-issues.ts:49` | `spec?.referenceBindings ?? metadata?.inputBindings` —— 二选一取声明输入（cutover 后 `?? metadata?.inputBindings` 平铺回退支删除，只读 `spec.referenceBindings`） |

**建议签名**

```ts
/**
 * node 作用域目标的已存声明输入；与 generationSpec 互斥。
 * 不按类型派生、不读平铺键（cutover 后平铺键已整体删除，无 referenceNodeIds 等回退来源）。
 */
export function nodeInputBindings(node: Pick<CanvasNodeData, "metadata">): ReferenceBinding[] | undefined;
```

**改走端口后可收窄**：`canvas-node-copy.ts:196,197`、`canvas-reference-migration-issues.ts:49` → **3 处**（cutover 口径：统一走 spec 单一真相，不留平铺回退）。

### 1.3 `replaceGenerationBindings(node, bindings)` —— 成立，3 处（cutover 后随平铺键删除而不再是过渡手段）

> cutover 定位：保留的独立语义价值是**整体替换 `referenceBindings` 并重排 `order`**（端口职责单一、调用方无需手工拼 `validateGenerationSpec({...spec, referenceBindings})`）。cutover 后不再「用 `generationSpecMetadata` 写回平铺镜像」，也不再从平铺键派生；缺失即无合同，不派生、不回填。

**为什么 `synchronizeGenerationSpec` 不能替代**：`generation-contract.ts:187-211` 的入参是 `Partial<CanvasNodeMetadata>`，内部只按 `GENERATION_OPTION_FIELDS` 的 `field.node` 逐键合并 `options`，并单独处理 `composerContent` / `prompt` / `model`。它**没有** `referenceBindings` 的入口——`referenceBindings` 不是平铺 metadata 字段，而是 spec 内部数组。

**三个写入点，语义完全一致**（整体替换绑定列表后重排 `order`）：

| 调用点 | 场景 |
| --- | --- |
| `canvas-node-copy.ts:193` | 复制时把每个 binding 的 `nodeId` 重映射到新 id，再重排 order |
| `canvas-submap-presets.ts:182` | 按「连线顺序 = 槽位顺序」重建 `@文本N` 绑定 |
| `drama-canvas-projection.ts:318` | 按短剧段参考图 / 首帧重建绑定 |

三处当前都写成 `validateGenerationSpec({ ...spec, referenceBindings })` —— 即手工完成门面本该提供的整体替换。

**建议签名**

```ts
/**
 * 整体替换 referenceBindings，保留 mode/options/modelSelection/prompt/textInputMode。
 * 内部走 validateGenerationSpec 写回 generationSpec（cutover 单一真相，无平铺镜像键双写）。
 * 无已存合同时返回原节点（不派生、不从平铺补 spec、不回填旧键）。
 */
export function replaceGenerationBindings(node: CanvasNodeData, bindings: ReferenceBinding[]): CanvasNodeData;
```

> cutover 口径（2026-12-12）：`drama-canvas-projection.ts:316-318` 原走 `readNodeGenerationSpec`（派生）+ 替换；派生段随平铺键删除而移除，video 节点不再从平铺字段补 spec。端口统一为「缺失即无合同、不派生」，§8 Q5 按此收敛。

### 1.4 端口缺口的净效果

| 端口 | 解锁深取 | 涉及文件 |
| --- | --- | --- |
| `storedNodeGenerationSpec` | 4 | canvas-project-domain、canvas-submap-presets、canvas-node-copy、canvas-reference-migration-issues |
| `nodeInputBindings` | 3 | canvas-node-copy、canvas-reference-migration-issues |
| `replaceGenerationBindings` | 3 | canvas-node-copy、canvas-submap-presets、drama-canvas-projection |
| **合计** | **10 处独立表达式**（守卫按文本出现次数计为 11 条） | 6 个文件 |

按 cutover 口径，平铺镜像键整体删除后这 10 处独立表达式（守卫按文本计 11 条）随平铺派生/回退路径一并消失，不再依赖端口逐条替换；剩余 15 条全是 B 类固有深取。端口仍按上表保留独立语义价值，但不是「靠时间清零 baseline」的过渡手段。

---

## 2. 问题二：26 处深取逐条分类

分类口径：**A 类** 门面已能表达只是没改过去；**B 类** 必须保留原始结构且门面无法表达（给证据）；**C 类** 门面缺口，补端口即可改走。

| 文件 | 行 | 计次 | 类 | 依据 |
| --- | --- | --- | --- | --- |
| `canvas-sync-rebase.ts` | 74 | 3 | **B** | 三方合并条件 `metadata.generationSpec && incoming.metadata?.generationSpec && edited.metadata?.generationSpec`：必须同时拿到 before/incoming/edited 三份**原始** spec 做字段级比对。门面只提供整份 spec 的读/校验/投影，没有字段级合并端口。 |
| `canvas-sync-rebase.ts` | 75 | 5 | **B** | 同表达式的延续：`metadata.generationSpec = { ...metadata.generationSpec, prompt: text(old?.metadata?.generationSpec?.prompt, incoming…, edited…) }`，只合并 `prompt` 一个字段、其余保留。任何整体替换端口都会丢掉另外两份 spec 的其他字段。 |
| `canvas-submap-snapshots.ts` | 117 | 2 | **B** | `assertSnapshotReferences` 读的是**已序列化的模板快照**（`Record<string, unknown>`，非 `CanvasNodeData`），门面签名要求节点类型；且只做结构断言（合同是对象），不能套 `validateGenerationSpec`——文件 `:114-116` 已说明会把只存部分字段的历史模板判为无效。 |
| `canvas-submap-snapshots.ts` | 118 | 2 | **B** | 同上，取 `generationSpec.referenceBindings` 做自包含 nodeId 检查。 |
| `canvas-submap-snapshots.ts` | 120 | 1 | **B** | 同上，`assertBindingList(node, "inputBindings", metadata.inputBindings, check)`。 |
| `canvas-submap-snapshots.ts` | 238 | 1 | **B** | `snapshotRefIds` 读快照 JSON 取绑定 nodeId；注释 `:236-237` 明确门面按节点类型派生/校验，套不进来。 |
| `canvas-submap-snapshots.ts` | 240 | 1 | **B** | 同上。 |
| `canvas-node-copy.ts` | 183 | 1 | **C** | 存在性读取，需含 config → `storedNodeGenerationSpec` |
| `canvas-node-copy.ts` | 193 | 1 | **C** | 整体替换绑定 → `replaceGenerationBindings` |
| `canvas-node-copy.ts` | 196 | 1 | **C** | 存在性读取 → `nodeInputBindings` |
| `canvas-node-copy.ts` | 197 | 2 | **C** | 读取 + 写入 → `nodeInputBindings`（写入侧需配 setter 形态或复用同一端口） |
| `canvas-reference-migration-issues.ts` | 47 | 1 | **C** | 存在性判 scope → `storedNodeGenerationSpec` |
| `canvas-reference-migration-issues.ts` | 49 | 1 | **C** | `spec?.referenceBindings ?? metadata?.inputBindings` → `storedNodeGenerationSpec` + `nodeInputBindings` |
| `canvas-submap-presets.ts` | 161 | 1 | **C** | 存在性读取 → `storedNodeGenerationSpec` |
| `canvas-submap-presets.ts` | 182 | 1 | **C** | 整体替换绑定 → `replaceGenerationBindings` |
| `canvas-project-domain.ts` | 105 | 1 | **C** | 存在性读取 → `storedNodeGenerationSpec` |
| `drama-canvas-projection.ts` | 318 | 1 | **C** | 整体替换绑定 → `replaceGenerationBindings` |

**统计**：A=0、B=15、C=11（合计 26，与 baseline 逐文件额度 `5+1+2+2+7+8+1` 完全吻合）。

### 2.1 B 类的共性

15 处 B 类只有两种形态，都不是「懒得改」。**cutover 口径（2026-12-12）**：以下三方合并与快照 JSON 校验是合并算法 / 模板快照校验的固有需求，**不是 generationSpec 平铺键的 legacy 兼容兜底**，不受「不留 legacy / 不做 migration」影响，保持深取；文中「永久豁免」只针对这两类固有深取，与历史画布兼容无关。

1. **三方合并（8 条，`canvas-sync-rebase.ts:74-75`）**：需要三个版本的原始 spec 做字段级 merge。门面定位是「单一兼容边界」（`generation-contract.ts:91` 注释），天然只给一份结果。要表达这个语义，端口得接受 `before/remote/local` 三份 spec 并返回合并结果——那是把 `mergeCanvasText` 的领域语义搬进合同门面，违反 `docs/design/capability-layering-and-wiring-lessons-2026-12-11.md` §2「分界线是协议缺口 vs 领域语义」。**结论：保留深取，从 baseline 中永久豁免。**
2. **快照 JSON 结构校验（7 条，`canvas-submap-snapshots.ts`）**：输入是用户上传的模板文件，不是 `CanvasNodeData`。这类校验的契约是「宽容读取（部分字段合法即可）」，与门面「严格校验完整合同」的契约相反。**结论：保留深取。**

### 2.2 对 baseline 的影响

按 cutover 口径，平铺镜像键整体删除、相关派生/回退路径移除后，`canvas-capability-baseline.json` 应从 26 条收敛为 15 条（下表 C 类归零不再靠「补端口逐条替换」，而是随平铺键删除直接消失）：

| 文件 | 当前 | 补端口后 |
| --- | --- | --- |
| `canvas-sync-rebase.ts` | 8 | 8（B 类，永久） |
| `canvas-submap-snapshots.ts` | 7 | 7（B 类，永久） |
| `canvas-node-copy.ts` | 5 | 0 |
| `canvas-reference-migration-issues.ts` | 2 | 0 |
| `canvas-submap-presets.ts` | 2 | 0 |
| `canvas-project-domain.ts` | 1 | 0 |
| `drama-canvas-projection.ts` | 1 | 0 |
| **合计** | **26** | **15** |

**守卫规则问题**：B 类（三方合并 + 快照校验）是固有算法需求、不是待清理的 legacy 兼容，cutover 后仍永远无法清零；但当前 baseline 假设「额度只减不增、最终归零」。端口/C 类收口后守卫会要求把这 15 条 `max` 也降到 0，而实际仍是 15 → 永久 stale，门禁失效。需要针对这两类固有深取的永久豁免机制，见 §9.1（与历史画布兼容无关）。

---

## 3. 问题三：capability-type-membership 2 处

### 3.1 现状

`web/src/lib/canvas/canvas-sync-rebase.ts:68`：

```ts
for (const field of ["prompt", "composerContent", ...(["text", "script", "markdown"].includes(node.type) ? ["content"] : [])] as const) {
```

`web/src/lib/canvas/canvas-sync-rebase.ts:77`：

```ts
if (["text", "script"].includes(node.type) && incoming.metadata?.richText?.type === "doc" && …)
```

### 3.2 为什么不能直接等价化为声明读取

**障碍一：`content` 这个 key 在不同类型上指向不同 path。** golden 实测：

| 类型 | `fields.content.path` |
| --- | --- |
| text / markdown / shortplay-asset | `metadata.content` |
| script | `metadata.composerContent` |
| image / video / audio / config | `metadata.composerContent` |

所以「有没有 content 字段」这个判断本身失效——**所有生成节点都有 `content` key**，只是落点不同。真正要表达的是「content 落在 `metadata.content` 的正文节点」。

这带来一条可等价化路径：`getFieldSpec(type, "content")?.path === "metadata.content"`。但它会**改变行为**：原清单含 `script`，而 `script.content.path` 是 `metadata.composerContent`，即当前代码在 script 上三方合并 `metadata.content`，而 golden 声明 script 正文在 `metadata.composerContent`。

顺带发现同类漂移：`web/src/lib/canvas/canvas-node-search.ts:25` 用 `node.metadata?.content` 取 script 的正文——同样指向非声明路径。

> **本报告最需要裁决的发现之一**：script 的正文到底在 `metadata.content` 还是 `metadata.composerContent`？后端 `editable.go:101-102` 同时注册了 `composerContent` 与 `content` 两个 patch key，但**都映射到 `metadata.composerContent`**；`field_bridge.go:297-304` 的 `fields.content.path` 也是 `metadata.composerContent`。即后端认为 script 正文只在 `composerContent`，前端两处读 `metadata.content` 可能一直是空值。

**障碍二：`richText` 根本不在任何类型的 `fields` 声明里。** golden 21 个条目的 `fields` 中 `richText` 出现 **0 次**。它只出现在：

- `taskContract.resultKeys`（`["status","content","storageKey","assetId","richText"]`，见 `backend/internal/canvas/capability/conflict_policy.go:46`）；
- `text` 的 `patchFields.richText`（`backend/internal/canvas/capability/editable.go:88`，位于 `case "text":` 分支内，`:85`）。

实测确认：`text.patchFields` 含 `richText`，`markdown.patchFields` **不含**，`script.patchFields` **不含**。即后端只在 text 上给了富文本写通道，markdown 的富文本正文（前端确实在写）目前**没有声明**。

**而 `:77` 的清单 `["text","script"]` 本身是错的**：

- `web/src/pages/canvas/project.tsx:1788`：`if (node.type !== CanvasNodeType.Text && node.type !== CanvasNodeType.Markdown) return;` —— 富文本编辑器只对 **text / markdown** 打开；
- `web/src/components/canvas/canvas-text-editor-modal.tsx:202`：markdown 分支同样写 `richText`；
- `web/src/pages/canvas/project.tsx:3973`：`metadata: { ...node.metadata, content, richText }` —— 无条件写回。

即真实写 `richText` 的是 **text 与 markdown**，`script` 从未写过。

### 3.3 后端 golden 最小增补建议

**候选 A（推荐）：把 `richText` 补进 `text` 与 `markdown` 的 `fields`。** 在 `backend/internal/canvas/capability/field_bridge.go` 的 `case "text", "markdown":` 分支（`:264-272`）补一条：

```go
fields["richText"] = Field{
    Path: "metadata.richText", Kind: KindObject, Label: "富文本正文", Order: 21,
    Writable: true, Editable: true, Projected: true,
    Description: "编辑器结构化正文；与 content 互斥校验",
}
```

同时要在 `backend/internal/canvas/capability/editable.go` 补 markdown 分支：该文件的 `switch d.Type` 里**只有 `case "text":`（`:85`）**，没有 `case "markdown":`，所以 markdown 目前完全没有 `richText` 的 patch 通道（golden 实测 `markdown.patchFields` 只有 `content`/`fontSize`/`height`/`locked`/`manualSize`/`title`/`width`/`x`/`y`）。需要新增 `case "markdown":` 并 `add("richText", "metadata.richText", "富文本正文", richTextField())`。前端即可等价化：

```ts
const richTextSpec = getFieldSpec(node.type, "metadata.richText");
if (richTextSpec?.editable && richTextSpec.writable && …)
```

**候选 B：新增数据面布尔标志 `bodyText`。** 若不想让 `richText` 进 `fields`（它是 object 结构而非标量），可加语义标志标识「正文落在 `metadata.content`」。但 `ManifestField` 已有 19 个布尔标志，再加是继续膨胀；且 `wrap` 标志**恰好已精确表达这件事**——实测 `wrap=true` 只出现在 `text.content` 与 `markdown.content` 两处。候选 B 的实质是「复用 `wrap`」，语义不如 A 直接。

**候选 C：导出 `AddressField`。** 后端 `Descriptor.AddressField`（`descriptor.go:91`）已标识「正文地址字段」，`field_bridge.go` 在 `:272`（text/markdown）、`:296`（script）、`:304`（config）、`:318`（batch-table）、`:401` 五处赋值为 `"content"`——它指的是 **`Fields` 的 key 名**，不是 metadata 路径，因此无法区分 `metadata.content` 与 `metadata.composerContent`，粒度不够；且 `manifest.go:128` 明确写了「不含 …… AddressField」是刻意设计。**不推荐。**

### 3.4 结论

- `:77` → 候选 A 后等价化成立，且**顺带修掉 script 的误判**（少一次无用的 `richText` 合并）。
- `:68` → 可等价化为 `getFieldSpec(type, "content")?.path === "metadata.content"`，但会改变 script 行为，需裁决（§8 Q2）。

---

## 4. 问题四：9 个无生产调用方的声明访问器

口径：**接 UI** = 有明确散落实现可被替换；**删声明** = 能力已被其他门面覆盖，或前端本就不该消费。

| 访问器 | 结论 | 依据与落点 |
| --- | --- | --- |
| `getDocumentFieldSpec` | **删声明**（改内部） | 唯一调用方是同文件 `getDocumentMergePolicy`（`:125`）。`documentFields` 的消费面是 `services/user-data-sync.ts:205` 的 `getDocumentFields()`（取 `optional`），不需要按名查。降为模块内非导出函数即可。 |
| `getDocumentMergePolicy` | **接 UI** | 真实双源：`web/src/lib/canvas/canvas-actions/types.ts:19-22` 手写 12 个 set_field 字段名（title/projectId/chatSessions/activeChatId/starterMode/appearance/backgroundMode/showImageInfo/previsScenes/timeline/idCounters/edgePresentation），与 golden `documentFields` 的 12 个键**完全一致**。应在 reducer/translate 写路径加运行时白名单校验，读此访问器。 |
| `isTaskResultPath` | **删声明** | 前端只用 key 粒度（`isTaskResultKey`，`canvas-sync-rebase.ts:14`）。dotted path 判定是后端 `references` 的职责，前端无调用场景。 |
| `listSelectableTypes` | **删声明** | `manifest.agentTypes` 是云端 Agent `add_node` 白名单，前端不创建 agent 节点。`web/src` 全域搜 `agentTypes` 只命中门面自身。 |
| `listUiSelectableTypes` | **接 UI** | 更严重的双源：golden 每条有 `createable` 字段，**前端零消费**（全域搜 `createable` 只命中 golden）。可选类型实际由 node-registry 的 `showInCreateMenu` 手写（`builtin-nodes.tsx` 21 处布尔字面量）。两者语义不同（`createable` = agent 可创建，`showInCreateMenu` = UI 菜单可见），需裁决（§8 Q3）。 |
| `getConnectionPolicy` | **删声明**（或降内部） | 连线策略已由 `getNodeAcceptedInputKinds` / `getNodeMaxInputCount` / `getNodeInputKind`（node-registry → manifest）覆盖，`canvas-connection-policy.ts:17,28` 走的是后者。该访问器是绕一层的等价物；它独有的 `canGraphSource/canGraphTarget` 前端从未消费（见 §6）。 |
| `getVisibleFields` | **不是死访问器（守卫误报）** | 它被同文件 `isFieldVisible`（`capability-manifest.ts:236-239`）调用，而 `isFieldVisible` 有 3 处生产调用：`components/canvas/canvas-node.tsx:183`、`components/canvas/canvas-config-node-panel.tsx:181`、`:183`。守卫 `findDeadAccessors`（`canvas-capability-guard.mjs:307`）跳过声明文件本身，看不到这层链式消费。**真正待接线的是**：`canvas-node-content.tsx:175,179` 仍硬编码 content/previewContent/composerContent/prompt 的显示链，应改由 `getVisibleFields(type)` 驱动。 |
| `getEditableFields` | **接 UI（确为死）** | 与 `getVisibleFields` 不同，`isFieldEditable`（`:241-244`）**没有**调用它，只直接读 `spec.editable && spec.writable`。可编辑面目前散落在 `canvas-config-node-panel.tsx:182,184` 与 `canvas-node.tsx:186`（`getFieldSpec(...).editable === true`）。应改为按 `getEditableFields(type)` 生成面板字段集合，保留 UI 专有控件类型与文案。 |
| `getStoryboardColumnMetadata` | **接 UI**（部分） | `canvas-storyboard-columns.ts:64` 只读了 `getStoryboardVisibleColumnEnum()`，未读 `visibleColumnsField.maxItems`（golden 值 20）。应补列数上限校验；`summaryFields/detailFields` 两个返回值仍无消费，可先保留。 |

**共性结论**：9 个里 **8 个确为死访问器**，1 个（`getVisibleFields`）是守卫跳过声明文件导致的误报——它经 `isFieldVisible` 已被生产消费。真正「无人用」的 `getEditableFields` / `getConnectionPolicy` / `listUiSelectableTypes` 对应的正是**可编辑性、连线策略、可选类型**三件事，它们在调用方各自手写。这不是门面设计问题，是**接线未完成**。

---
## 5. 问题五：2 条协议覆盖缺口与 `FRONTEND_INPUT_KINDS` 静默回落

### 5.1 缺口一：`REFERENCE_TARGET_TYPES` 缺 `batch-table` —— **有意收窄，不是缺口**

- 声明：`web/src/lib/canvas/capability-manifest.ts:281` 的 `REFERENCE_TARGET_TYPES` 不含 `batch-table`。
- 消费端：`canvas-reference-fields.ts:40` 的 `TARGETS` 是 `REFERENCE_TARGET_POLICIES` 的别名（`capability-manifest.ts:319`），键集完全由 `REFERENCE_TARGET_TYPES` 决定，因此同样不含；且 `canvas-reference-fields.ts:87`、`:161` 两处显式 `batch-table` 排除。
- 判定：**两侧一致**。`batch-table` 的行引用是「表格行 ID」，不是画布节点 ID，不进入 `referenceNodeIds` 这套引用图。守卫报缺口是因为它只比对「manifest 声明集」与「golden 全集」，看不到这条业务排除。
- 处理：不改声明，改守卫口径（见 §9.3）。

### 5.2 缺口二：`REFERENCE_SOURCE_TYPES` 缺 `shortplay-asset` —— **真实缺口**

- 声明：`capability-manifest.ts:279` 的 `REFERENCE_SOURCE_TYPES` = `text`、`markdown`、`skill`、`svg`、`html`、`image`、`video`、`audio`、`character`（9 项），不含 `shortplay-asset`；而 golden 里 `shortplay-asset` 的 `connection.canSource=true`、`canReference=true`。
- 消费端：`canvas-reference-fields.ts:38` 的 `SOURCE_KINDS` 是 `REFERENCE_SOURCE_POLICIES`（`capability-manifest.ts:297`）的别名，键集由上面 9 项决定；`:50` 的 `sourceKind()` 因此对 `shortplay-asset` 返回 `undefined`，该节点**永远不会被登记为引用来源**。
- 实际影响：golden 里 `shortplay-asset` 的 `inputKind` 是 `"shortplay-asset"`（不是 `image`）。前端 `SOURCE_KINDS` 不含它，所以它既不能作为 `sourceKind` 参与连线策略，也不会进入 `ownerScoped`（`canvas-reference-fields.ts:86-89`）的判定，`reconcileOwners`（`:156`）做 owner 归属重算时整类节点被跳过。
- 判定：**真实缺口，需补声明**。落点在后端 `field_bridge.go`（`shortplay-asset` 分支）与前端 `SOURCE_KINDS` 同步补 `shortplay-asset`。

### 5.3 缺口二附带的「多出 `character`」—— **守卫口径错误**

- 守卫 `findCoverageGaps`（`canvas-capability-guard.mjs`）用 `entry.variant === ""` 过滤出 baseEntries 再比对；`character` 在 golden 里是 **variant 条目**（`canvas-capabilities/v7` 的 21 条 = 20 base + 1 variant），被过滤掉了。
- 于是「golden 有、声明无」被算成「声明多出」，方向刚好相反。
- 判定：**确定性误报**，声明侧无需改动。修守卫口径见 §9.3。

### 5.4 `FRONTEND_INPUT_KINDS` 静默回落

- 位置：`web/src/lib/canvas/node-registry/definitions/builtin-nodes.tsx:20`。
- 形状：`manifestInputKind()`（`:27-29`）用 `FRONTEND_INPUT_KINDS.includes(kind) ? kind : <fallback>`，`manifestAcceptedInputKinds()`（`:36-38`）同理。
- 根因不是「忘了加 `shortplay-asset`」，而是**类型值域更窄**：`CanvasNodeInputKind`（`node-definition.ts:8`）= `"image" | "video" | "audio" | "text" | "table_data"`。而 golden 的 `inputKind` 实际取值有 7 种：`text`、`image`、`video`、`audio`、`character`、`shortplay-asset`，以及 `config`/`frame`/`submap` 的空串。`FRONTEND_INPUT_KINDS`（`builtin-nodes.tsx:20`）只放了 `image`/`video`/`audio`/`text` 四种，`character` 与 `shortplay-asset` 都会落到 fallback（短剧素材 trait 自己写了 `inputKind: "image"`，`builtin-nodes.tsx:192-198`，所以实际被压成 `image`）。
- 判定：**静默回落是缺陷**，但修法有两种取舍：
  - 修法 A（窄）：把 fallback 从「静默」改成「开发期 `console.warn` + 保留原值」，即 `manifestInputKind` 返回 `kind as CanvasNodeInputKind` 并告警。改动小，但把不一致推到运行时。
  - 修法 B（宽）：扩 `CanvasNodeInputKind` 值域并同步 `canvas-connection-policy.ts:17` 的匹配逻辑。正确但波及面大。
  - 本报告倾向 A 作为止血、B 作为收敛目标；属 §8 待裁决范围之外的技术判断，可直接采纳 A。

---

## 6. 问题六：7 个「声明层之外无消费」的字段标志

守卫 `FIELD_FLAGS`（`canvas-capability-guard.mjs`）= `duplicable`、`searchable`、`secret`、`wrap`、`reference`、`maxRunes`、`maxItems`。7 个全部命中「声明有、前端零读取」。

### 6.1 实测真值分布（golden `canvas-capabilities/v7`，473 字段）

| 标志 | true / 出现次数 | 分布 | 消费现状 |
| --- | --- | --- | --- |
| `duplicable` | **0** | 无 | 前端零消费，后端也只在 `editable.go:80` 的 `duplicate_node` Actions 里间接体现 |
| `secret` | **0** | 无 | 前端零消费，后端零消费 |
| `searchable` | 9 | 正文/标题类字段 | 搜索实际用 `canvas-node-search.ts:52-64` 的 `canvasNodeSearchTerms` 手写字段表 |
| `wrap` | 2 | 仅 `text.content`、`markdown.content` | UI 用 `whitespace-pre-wrap` 硬编码（`canvas-node-content.tsx:175,179,282,305,352`） |
| `reference` | 9 | `image`/`video`/`audio`/`config` 的 `referenceNodeIds`、`referenceTextNodeIds` + `video` 的 `videoStartFrameNodeId`、`videoEndFrameNodeId` | 引用图用 `canvas-reference-fields.ts` 的 `REF_ARRAY_FIELDS`/`REF_SCALAR_FIELDS` 手写（`canvas-submap-snapshots.ts:19-20` 又复制一份） |
| `maxRunes` | 268 | 9 个 distinct 值：240 / 16000 / 80 / 500 / 2000 / 1048576 / 128 / 120 / 32 | 前端只在文本编辑弹窗做本地长度提示，未读声明 |
| `maxItems` | 32 | 6 个 distinct 值：100 / 16 / 10 / 20 / 12 / 10000 | **零校验**：`canvas-submap-snapshots.ts` 对 `referenceNodeIds` 无上限检查，而声明是 16（`field_bridge.go:281-293`、`:313-315`） |

### 6.2 逐条结论

| 标志 | 结论 | 理由与落点 |
| --- | --- | --- |
| `reference` | **接线（高优先）** | 声明侧已是真源（`REFERENCE_*_POLICIES` 从 manifest 派生），但 `canvas-submap-snapshots.ts:19-20` 的 `REF_ARRAY_FIELDS`/`REF_SCALAR_FIELDS` 仍是**手写镜像**；且 `canvas-reference-fields.ts:259,263,264,305,377` 五处自行判断 `generationSpec`/`inputBindings` 存在性。应统一读 `getFieldSpec(type, name).reference`。 |
| `maxItems` | **接线（高优先）** | `referenceNodeIds`/`referenceTextNodeIds` 声明 `maxItems=16`（`field_bridge.go:283,288,315`），后端 `field_contract.go:151-152` 会硬拒；但前端全域搜 `maxItems` 在 `web/src` 下**零命中**（只在 `canvas-capability.generated.json` 里作为数据存在）。`canvas-submap-snapshots.ts` 对引用数组无上限校验，`canvas-node-copy.ts:170-171` 复制后可能超限。属**数据完整性**问题。 |
| `searchable` | **接线（中优先）** | golden 里 `searchable=true` 共 9 处；`canvas-node-search.ts:52-64` 的 `canvasNodeSearchTerms` 手写字段表与之独立维护，漂移风险中等；搜索是读路径，接线成本低。 |
| `wrap` | **双源但当前等价（低优先）** | 实测 `wrap=true` 只有 `text.content`、`markdown.content`，与 UI 硬编码的 `whitespace-pre-wrap` 集合一致。**现在不产生 bug**，接线只是防漂移。 |
| `duplicable` | **冗余声明，建议后端删** | 0 处 true，前端零消费，`duplicate_node` 是 Action 而非字段属性。保留它只会让 `FIELD_FLAGS` 永远报一条无效告警。 |
| `secret` | **保留待真值** | 0 处 true 是**当前无密文字段**，不是设计废弃。删掉后将来加密钥类字段就得重新引入。建议保留并在守卫侧豁免「全 false」的情况。 |
| `maxRunes` | **前端大部分不该消费** | 268 处声明绝大多数由后端 `field_contract.go` 做写入校验；前端只需在**输入型 UI**（文本编辑弹窗、配置面板）读当前字段那一个值。守卫把它整体列为「未消费」是口径问题（见 §9.5）。 |

---

## 7. 问题七：结论落点分类、优先级与依赖顺序

### 7.1 四类落点

| 类 | 落点 | 条目 | 性质 |
| --- | --- | --- | --- |
| ① 门面补端口 | `web/src/lib/canvas/generation-contract.ts`、`capability-manifest.ts` | `storedNodeGenerationSpec`、`nodeInputBindings`、`replaceGenerationBindings` 三个端口 | 纯新增导出，无行为变更 |
| ② 后端 golden 补声明 | `backend/internal/canvas/capability/field_bridge.go`、`editable.go` | text/markdown 分支补 `fields["richText"]` 与 `add("richText", ...)` | 影响 golden 生成物，需同批跑 `go run ./cmd/export-canvas-capabilities`（或等价导出）与前端 golden 同步 |
| ③ 前端接线 | `canvas-reference-fields.ts`、`canvas-submap-snapshots.ts`、`canvas-node-search.ts`、`canvas-storyboard-columns.ts`、`canvas-actions/types.ts` | `reference` / `maxItems` / `searchable` / `getStoryboardColumnMetadata` / `getDocumentMergePolicy` / `listUiSelectableTypes` / `getVisibleFields` / `getEditableFields` | 改消费端，逐项可独立验收 |
| ④ 删声明 / 降内部 | `capability-manifest.ts`、`generation-contract.ts` | `getDocumentFieldSpec`（降模块内）、`isTaskResultPath`、`listSelectableTypes`、`getConnectionPolicy` | 删除公共导出，需确认无外部调用方；`getVisibleFields` **不在此列**（守卫误报，已有生产消费） |

**关键约束**：① 必须先于 ③。`replaceGenerationBindings` 不落地，`canvas-node-copy.ts:196-197` 与 `drama-canvas-projection.ts:316-318` 就得继续深取，深取计数降不下来。② 与 ③ 无依赖，可并行（后端与前端两条线）。④ 与 ①③ 无依赖，可最先做（只减不加，风险最低）。

### 7.2 依赖顺序

```
④ 删声明（无依赖，先做）
    |
    +--> ① 补三个端口 ---> ③ 前端接线（引用图 / 搜索 / 面板 / 列元数据）
    |                          |
    +--> ② golden 补 richText -+--> ③ 中 type-membership 等价化（:68 / :77）
```

`type-membership` 的两处（`canvas-sync-rebase.ts:68`、`:77`）依赖 ②，因为它们的等价化前提是「能读到 richText 声明」。其余 ③ 项不依赖 ②。

### 7.3 baseline 收敛路径

| 阶段 | `capability-contract-deep-access` | `capability-type-membership` | 说明 |
| --- | --- | --- | --- |
| 现状 | 26 | 2 | 全部冻结在 baseline |
| cutover / 完成 ① 后 | **15** | 2 | 11 条随平铺键删除直接消失（非迁移、非过渡），15 条 B 类固有需求永久保留（三方合并 8 + 快照校验 7） |
| 完成 ② + ③（type-membership）后 | 15 | **0** | `:68`、`:77` 等价化为声明读取 |
| 终态 | 15（若采纳永久豁免）或 15 条 baseline 条目 | 0 | 见 §8 Q6 |

**注意**：守卫 G8 的计数口径是按**文本出现次数**，不是按表达式。`canvas-sync-rebase.ts:74` 一行里 `spec.metadata` 出现 3 次计 3 条，`:75` 出现 5 次计 5 条——8 条「违规」实际只对应 2 行代码、1 个三方合并逻辑。所以 baseline 从 26 降到 15 的**真实收益是解锁 10 处独立表达式**（不是 11 处）。详见 §9.2。

### 7.4 优先级排序（按风险与收益）

1. **P0 — `maxItems` 接线**（`referenceNodeIds` 上限 16 前端零校验）。数据完整性硬门禁，超限写出会被后端拒绝或产生孤儿引用。
2. **P0 — `reference` 标志接线**（三处手写清单统一）。新增引用字段时三处不同步就会静默丢引用。
3. **P1 — ① 三个门面端口**。cutover 后平铺键删除，端口以单一真相访问器身份保留（类型无关读取、绑定整体替换）；不再是「解锁表达式、降 baseline」的过渡前提。
4. **P1 — `shortplay-asset` 补进 `REFERENCE_SOURCE_TYPES` / `SOURCE_KINDS`**。真实缺口，影响 owner 归属重算。
5. **P2 — ② golden 补 `richText`**。解锁 `type-membership` 两处等价化。
6. **P2 — `getEditableFields` / `getDocumentMergePolicy` / `listUiSelectableTypes` 接线**，以及让 `canvas-node-content.tsx` 的显示链改由 `getVisibleFields` 驱动。消除四类散落实现，但当前无正确性 bug。`getVisibleFields` 本身已被 `isFieldVisible` 消费，不需要「复活」，只需要把剩余硬编码接上去。
7. **P3 — ④ 删四个死访问器**。只减代码，无风险，可最先做也可最后做。
8. **P3 — `duplicable` 后端删除**、`FRONTEND_INPUT_KINDS` 加告警。

---

## 8. 待用户裁决（Q1–Q6）

> 以下 6 项**不能由研究单方面定性**，需要业务/产品判断或真实数据验证。每项都给出研究侧的倾向与理由，便于直接裁决。
> **cutover 更新（2026-12-12）**：Q1、Q5 已按「平铺键直接 cutover、读取统一走 spec、不派生不回填」收敛，见各自小节的 cutover 口径；Q6 的「永久豁免」仅针对 B 类固有深取，非 legacy 兼容。Q2/Q3/Q4 仍待裁决。

### Q1：三个门面端口是否全部补齐？（cutover 收敛：保留，但仅作单一真相访问器）

- cutover 口径（2026-12-12）：平铺镜像键已整体删除，端口不再承担过渡/兜底职能；三个端口仍保留，理由是**类型无关读取、绑定整体替换**这些独立语义价值，而非「靠端口把 baseline 清零」。读取统一走 `generationSpec`。
- 签名：`replaceGenerationBindings` 取**整体替换**（`canvas-node-copy.ts:193`、`canvas-submap-presets.ts:182` 均为赋值语义），缺失即无合同、不派生、不回填旧键。

### Q2：`script` 的正文到底在 `metadata.content` 还是 `metadata.composerContent`？

- 冲突证据：golden 里 `script` 的 `fields.content.path` = `metadata.composerContent`；但 `canvas-sync-rebase.ts:68` 的 type-membership 清单 `["text","script","markdown"]` 把 script 当作「正文在 `metadata.content`」。
- 研究倾向：**清单是错的，正文在 `composerContent`**。依据：`field_bridge.go:297-304` 的 `case "script"` 与 `case "config"` 同构（都走 `composerContent`）；而 `canvas-text-editor-modal.tsx:54` 的 `isMarkdown` 与 `project.tsx:1788` 的 `openTextNodeEditor` 都只认 `text`/`markdown`。
- 但**需要真实画布数据验证**：如果历史数据里 script 节点确实把正文写进了 `metadata.content`，则清单是对的、golden 是错的。这一项必须查真实数据，不能凭代码推断。

### Q3：`createable` 与 `showInCreateMenu` 是什么关系？

- 现状：golden 每条有 `createable`（`batch-table`/`character`/`frame`/`script` 为 false，其余 true），**前端零消费**；UI 菜单可见性由 node-registry 的 `showInCreateMenu` 21 处布尔字面量手写。
- 语义差异：`createable` 在 manifest 注释里的语境是「云端 Agent 可创建」，`showInCreateMenu` 是「UI 新建菜单可见」。两者**可能刻意不同**（Agent 不该创建的节点，UI 也许要能创建）。
- 需要裁决：是「两个概念，前端应新增读 `createable` 的 UI 门控」，还是「一个概念，UI 应改为读 `createable`」？研究倾向后者（当前 21 处手写与 golden 的真值分布已完全重合，说明没有刻意的差异）。

### Q4：`secret` 标志保留还是删？

- 现状：golden 0 处 true，前后端零消费。
- 研究倾向：**保留**。0 处 true 表示「当前无密文字段」，不是「设计废弃」；删掉后将来加密钥/Token 类字段要重新引入标志位并改守卫 `FIELD_FLAGS`。
- 若保留，建议在守卫侧加「全 false 时不报 unconsumed」的豁免，否则这条告警永远不会消失。

### Q5：`replaceGenerationBindings` 是否允许「缺失时派生」？（cutover 收敛：不派生）

- cutover 口径（2026-12-12）：**不允许从平铺键派生、不回填旧键、不做历史兜底**。平铺镜像键已随 cutover 整体删除，`readNodeGenerationSpec` 的派生段一并移除；「缺失时从平铺补 spec」的语义不再存在。
- `canvas-node-copy.ts:196-197` 的纯赋值语义（源节点没有就不写）即为统一口径；`drama-canvas-projection.ts:316-318` 原先依赖的派生逻辑随平铺键删除而移除，不再需要「缺失时派生」。
- 端口只做整体替换，职责单一，符合 AGENTS.md §11.3「通用层留端口，不留策略」。

### Q6：B 类 15 条是否需要「永久豁免」机制？

- 现状：B 类 15 条（三方合并 8 + 快照 JSON 结构校验 7）在**架构上永久需要**访问 `metadata` 原始结构——三方合并必须看键的存在性而非声明值，快照校验必须验证 JSON 形状。
- 问题：baseline 的语义是「待还的债」，只降不升。B 类不是债，是**正当需求**。混在一起会导致：将来谁再想加一条正当深取，只能往 baseline 里塞，看起来像又欠了一笔债。
- 研究倾向：**引入 `permanent: true` 标记**（`canvas-capability-baseline.json` 条目级），守卫遇到 `permanent` 条目时：① 仍要求条目精确匹配位置（防止位置漂移后误放行）；② 不计入「只降不升」的收敛指标；③ 在 `--json` 输出里单独归类为 `permanent-allowed`。
- 代价：要改 `canvas-capability-guard.mjs` 与 baseline schema，属工具改动，需用户批准。

---

## 9. 守卫规则本身的问题（只记录，本报告不改）

按 `docs/content/docs/progress/canvas-capability-guard.mdx` 的规则设计逐条核对 `web/scripts/canvas-capability-guard.mjs`，发现 7 处口径问题。**本报告不修改守卫、不修改 baseline、不修改 golden**，仅登记供后续工具改造参考。

### 9.1 缺「永久豁免」概念（结构性缺陷）

- 位置：`canvas-capability-baseline.json` 全部 9 条 allowance 语义相同，都是「冻结待还」。
- 问题：B 类 15 条深取（三方合并、快照结构校验）在架构上永久需要原始 `metadata`，不属于技术债。与真债混放后，baseline 的「只降不升」语义被稀释。
- 影响：将来新增正当深取只能往 baseline 塞，看起来像新增债务；评审也无法区分「该还的」和「本就该有的」。
- 建议：条目级加 `permanent: true`，守卫输出单列 `permanent-allowed` 类别，不计入收敛指标（对应 §8 Q6）。

### 9.2 G8 按文本出现次数计数，一个表达式计多条

- 位置：`GATE_RULES` 中 `capability-contract-deep-access` 的统计方式。
- 现象：`canvas-sync-rebase.ts:74` 一行内 `metadata.generationSpec` 出现 3 次 → 计 3 条；`:75` 出现 5 次 → 计 5 条。两行代码贡献 8 条「违规」，占 26 条的 31%。
- 后果：**收敛指标失真**。26 → 15 听起来降了 42%，真实收益是解锁 10 处独立表达式。评审时容易高估改造价值，也容易低估 B 类占比。
- 建议：按「表达式」或「行」计数，而非按 token 出现次数。

### 9.3 coverage-gap 的 variant 口径错误（确定性误报）

- 位置：`findCoverageGaps` 用 `entry.variant === ""` 过滤 baseEntries。
- 现象：golden 21 条 = 20 base + 1 variant（`character`）。过滤后 `character` 不在 baseEntries 里，于是「golden 有、声明无」被报成「声明多出 `character`」。
- 后果：确定性误报，每次运行都会出现，消耗评审注意力。
- 建议：比对前把 variant 条目按 `type` 并入 baseEntries，或单独比较 variant 的声明集。

### 9.4 `capability-type-membership` 的 MEDIA_KINDS 豁免过宽

- 位置：该规则对 `MEDIA_KINDS` 内的类型清单不检查。
- 现象：`canvas-sync-rebase.ts:68` 的清单 `["text","script","markdown"]` 里 `script` 是错的（真实写 `richText` 的是 text 与 markdown），但因为它在 MEDIA 之外的字符串数组里，规则只做了「是否用字面量数组」的检查，没校验成员正确性。
- 后果：规则能发现「不该手写清单」，但发现不了「手写清单写错了」。而 `:77` 的错误正是后者。
- 建议：规则只解决「是否绕门面」，成员正确性靠 golden 声明 + 消费端接线解决（本报告 §3 的候选 A）。

### 9.5 `unconsumed-flag` 抓不到语义消费

- 位置：`FIELD_FLAGS` 7 项全部报「无消费」。
- 现象：`maxRunes` 报 268 处未消费，但后端 Go 侧 `editable.go` 已用它做写入校验——只是不在前端 `CAPABILITY_SCOPE`（`lib/canvas/`、`pages/canvas/`、`components/canvas/`、`constant/`）范围内。规则只扫前端四个目录，把「后端消费」误判成「无人消费」。
- 同样 `searchable` 的消费在 `canvas-node-search.ts`（在 scope 内），但规则只匹配「直接读 `field.searchable`」这一种形态，读不到「手写等价字段表」这种语义消费。
- 建议：规则改名或分级为「前端未直读」，并允许条目注明后端消费点。

### 9.6 `dead-accessor` 不区分「链式死」

- 现象：`getDocumentFieldSpec` 被报为死访问器，但它有唯一调用方 `getDocumentMergePolicy`（同文件 `:125`）。真正的问题是 `getDocumentMergePolicy` 自己也死，所以整条链都死。
- **反向误报更严重**：`getVisibleFields` 被报死，但它经同文件 `isFieldVisible`（`:238`）已有 3 处生产调用。`findDeadAccessors`（`canvas-capability-guard.mjs:307`）用 `if (relative === DECLARATION_FILE) continue;` 跳过声明文件，导致**任何只在声明文件内部被复用的访问器都会被误判为死**。
- 后果：报告把「链式死」的中间节点和叶子节点并列，读起来像 9 个独立问题，实际是 4 个根因（文档字段链、任务结果路径、可选类型、连线策略），且其中 1 条（`getVisibleFields`）是纯误报。
- 建议：把声明文件自身纳入调用统计（区分「导出后被外部用」与「仅内部用」），或按调用链聚合输出。

### 9.7 `CONTRACT_OWNER_FILES` 整文件豁免过宽

- 位置：`CONTRACT_OWNER_FILES = {"lib/canvas/generation-contract.ts", "lib/canvas/canvas-reference-fields.ts"}`。
- 现象：`canvas-reference-fields.ts` 整个文件被豁免，于是 `:259`、`:263`、`:264` 三处 `inputBindings` 存在性判断**逃过守卫统计**。
- 后果：深取计数**低估**。真实需要走门面的位置比 26 条更多；本报告 §2 的 A/B/C 分类已把这三处按「应走 `nodeInputBindings` 端口」处理，但守卫不会因修复而减少计数，导致「修了但指标不动」。
- 建议：把整文件豁免收窄到具体行，或对 owner 文件也统计但归入独立类别。

---

## 10. 证据索引

| # | 位置 | 用途 |
| --- | --- | --- |
| 1 | `web/scripts/canvas-capability-guard.mjs` | 守卫全量规则：`GATE_RULES` 8 条、`REPORT_RULES` 3 条、`CAPABILITY_SCOPE`、`FIELD_FLAGS`、`CONTRACT_OWNER_FILES` |
| 2 | `web/scripts/canvas-capability-baseline.json` | 9 条 allowance，version 1 |
| 3 | `web/src/lib/canvas/capability-manifest.ts:279-283` | `REFERENCE_SOURCE_TYPES` / `REFERENCE_INPUT_TYPES` / `REFERENCE_TARGET_TYPES` / `REFERENCE_INPUT_KIND_SET` |
| 4 | `web/src/lib/canvas/capability-manifest.ts:188,197,213,251,266` | `getVisibleFields` / `getEditableFields` / `getFieldSpec` / `getStoryboardColumnMetadata` / `getStoryboardVisibleColumnEnum` |
| 5 | `web/src/lib/canvas/generation-contract.ts:92-121` | `readNodeGenerationSpec` 的两处语义错配 |
| 6 | `web/src/lib/canvas/generation-contract.ts:187-211` | `synchronizeGenerationSpec`（可作为 `replaceGenerationBindings` 的签名参照） |
| 7 | `web/src/lib/canvas/canvas-sync-rebase.ts:13-15,68,74-75,77` | `isCanvasTaskResultKey`、type-membership 两处、三方合并 8 条深取 |
| 8 | `web/src/lib/canvas/canvas-submap-snapshots.ts:19-20,93,114-116,222,236-237` | 引用字段清单复制、快照结构校验 6 条深取 |
| 9 | `web/src/lib/canvas/canvas-node-copy.ts:183,193,196-197` | 存在性读 spec、整体替换、inputBindings 深取 |
| 10 | `web/src/lib/canvas/canvas-submap-presets.ts:161,182` | 同上形态 |
| 11 | `web/src/lib/canvas/drama-canvas-projection.ts:316-318` | 原派生语义需求；cutover 后随平铺键删除而移除（见 §8 Q5） |
| 12 | `web/src/lib/canvas/canvas-project-domain.ts:105` | 存在性判断 |
| 13 | `web/src/lib/canvas/canvas-reference-migration-issues.ts:47,49` | 判 scope、二选一 |
| 14 | `web/src/lib/canvas/canvas-reference-fields.ts:38-40,50,86-89,156,161,251-252,259-264` | 引用图手写清单与 owner 重算 |
| 15 | `web/src/lib/canvas/node-registry/definitions/builtin-nodes.tsx:20,27-29,36-38,192-198` | `FRONTEND_INPUT_KINDS` 静默回落、`shortplay-asset` trait |
| 16 | `web/src/lib/canvas/node-registry/node-definition.ts:8` | `CanvasNodeInputKind` 值域更窄的根因 |
| 17 | `backend/internal/canvas/capability/field_bridge.go:264-272,281-293,297-318` | `text/markdown` 分支（缺 `richText`）、`referenceNodeIds` MaxItems:16、`script`/`config` 走 `composerContent` |
| 18 | `backend/internal/canvas/capability/editable.go:40,80,85-88,101-102,153-156,221-223` | `completeBuiltinEditableFields`、`duplicate_node`、`add("richText")`、`composerContent`+`content` 双注册、互斥条件 |
| 19 | `backend/internal/canvas/capability/manifest.go:20-30,97-124,128,131,162` | `Manifest` 结构、19 个布尔标志、刻意排除 `AddressField` |
| 20 | `backend/internal/canvas/references/migrate.go:842-854` / `reconcile.go:31-45` | scope 判定用 PatchFields vs metadata 存在性（两套口径） |
| 21 | `backend/internal/canvas/capability/conflict_policy.go:46` | `ResultKeys` 含 `richText` |
| 22 | `web/src/lib/canvas/canvas-actions/types.ts:19-22` | set_field 12 个字段名手写（对应 `getDocumentMergePolicy`） |
| 23 | `web/src/lib/canvas/canvas-storyboard-columns.ts:20,40,64` | 列枚举手写、未读 `maxItems=20` |
| 24 | `web/src/components/canvas/canvas-node-content.tsx:175,179,282,305,352` | `whitespace-pre-wrap` 硬编码（对应 `wrap`） |
| 25 | `web/src/pages/canvas/project.tsx:1788,3971-3973` / `components/canvas/canvas-text-editor-modal.tsx:54,202` | 真实写 `richText` 的只有 text 与 markdown |
| 26 | `web/src/lib/canvas/canvas-node-search.ts:25,52-64` | 搜索手写字段表（对应 `searchable`） |
| 27 | `web/src/lib/canvas/canvas-connection-policy.ts:17,28` | 连线策略已由 node-registry 覆盖 |
| 28 | `web/src/services/user-data-sync.ts:205` | `getDocumentFields()` 的唯一生产消费 |

**实测命令与结果**（可复现）：

```
cd web && node scripts/canvas-capability-guard.mjs --json
  -> exit 0, violations: []
  -> gateByRule: contract-deep-access=26, type-membership=2, size-mirror=2
  -> report: dead-accessor=9, coverage-gap=2, unconsumed-flag=7

cd web && node -e "const g=require('./src/lib/canvas/canvas-capability.generated.json'); ..."
  -> schemaVersion canvas-capabilities/v7, types.length=21, 473 fields
  -> fields.generationSpec: 全部 21 条为 false
  -> patchFields.generationSpec: true 仅 4 条 (audio/config/image/video)
  -> fields.inputBindings: true 仅 7 条 (chart/colorgrade/compare/html/media-conversion/panorama/svg)
  -> richText 在 fields 中出现 0 次
```

---

## 11. 本报告未做的事

1. **未改任何业务代码**。`web/src/` 与 `backend/internal/` 零改动。
2. **未改守卫、baseline、golden**。`canvas-capability-guard.mjs`、`canvas-capability-baseline.json`、`canvas-capability.generated.json` 全部原样。
3. **未验证 Q2（script 正文路径）**。需要真实画布数据；本报告只给出代码层推断与反证。
4. **未验证 Q3（`createable` 语义）**。需要产品/后端确认 manifest 该字段的原始设计意图。
5. **未跑测试与构建**。研究任务，未执行 `bun run build` / `go test` / `go run ./cmd/export-canvas-capabilities`。若采纳 ② 落点，必须同批重跑 golden 导出并比对。
6. **未触碰并发改动**。工作区存在其他会话对 `web/src/lib/event-sync/`、`web/src/services/event-bus/`、`web/src/services/canvas-event-sync/`、`web/src/lib/agent/agent-event-cursor.ts` 等的改动，本报告未读入、未修改、未回滚。
7. **未把结论写进 `docs/content/docs/`**。按 AGENTS.md §9，架构结论应进 `docs/design/architecture-current-state-2026-12-11.md`；本报告是施工台账性质，等裁决后再决定是否上提。
