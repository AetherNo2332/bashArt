# 画布节点数据模型：四域分层 + 扁平暴露面（2026-12-12 定稿）

> 状态：**设计定稿，施工尚未开始**。本文是 canvas 节点字段分层的当前真相。
> 权威级别：优先于 `docs/design` 下所有历史台账中关于 `generationSpec` / 平铺镜像 / `composerContent` / 快照的旧口径（`architecture-current-state-2026-12-11.md` §11 第 6 条把这些台账定义为历史快照）。旧口径的清理见本文 §9。
> 裁决来源：2026-12-12 用户裁决 + 2026-12-11 侦察（`node-spec-contract-research-2026-12-11.md` 及三路只读侦察）。
> 归档说明（2026-12-14）：本文所引 12-11 侦察稿（`node-spec-contract-research`、`canvas-capability-handoff-orders`、`canvas-buildnode-config-a-archive`、`creationplatform-capability-debt` 等）已在设计定稿后清理归档；裁决本体与四域/扁平暴露面结论以本文为准，所引文件名仅作历史出处标记，不再是有效链接。

## 0. 一句话

画布节点数据收敛为**四个域**：结构域、内容域、设定域（`generationSettings`）、运行域（`task`）。域划分、分包、门面全部是**项目代码侧实现细节**；对 canvas 字段读取和 agent 修改的**暴露面保持扁平业务语义**——看到的是 `prompt xxxxx`、`ratio 9:16`，最多一层浅嵌套，不暴露内部域路径。设定域从"冻结快照"正名为"画布可编辑属性"；冻结只发生在提交那一刻，产物归 `task` 所有。

## 1. 总原则：分层在代码侧，暴露面扁平

| 面 | 看到什么 | 不看到什么 |
| --- | --- | --- |
| **暴露面**（canvas 字段读取 API、agent 工具协议） | 扁平业务字段：`prompt`、`count`、`ratio`、`size`、`references`；最多一层浅嵌套（如 `settings.*`） | 内部域路径 `metadata.composerContent`、`generationSettings.options.ratio`、门面名、冻结/渲染步骤 |
| **代码侧**（本项目的 lib / capability / adapter） | 四域分层、门面、freeze 函数、wire 渲染 | — |

- 这条原则的具体判据：agent 用文件系统视角看一个节点，`ls -l ./image-1` 出来的应该仍是 `prompt xxxxx`、`ratio 9:16` 这样的自然字段，而不是 `composerContent` / `generationSpec.options.ratio`。分层分包门面发生在我们项目代码侧，不改变暴露面的字段形态。
- 字段能改什么（capability）：由**后端根据 model 协议提供**，前端与 agent 共用同一份 capability。前端和 agent 都既能改内容域（prompt、count、参考声明），也能改设定域（ratio、size、modelSelection 等）。

## 2. 四个域

| 域 | 归属 | 内容 | 谁能写 | 当前错位（施工要修） |
| --- | --- | --- | --- | --- |
| **结构域** | canvas document | id / type / 几何 / 父子拓扑 | canvas 自身 | 基本干净 |
| **内容域** | canvas document | **prompt 草稿**（`composerContent` 并入 `metadata.prompt`）、`count`、参考声明（`inputBindings`）、编辑态 | 用户 + agent（同一门面） | prompt 散在 `composerContent` / `prompt` / spec 三处 |
| **设定域** | canvas document 内的命名子空间 `generationSettings` | mode、`options`（ratio / size / quality…）、`modelSelection`、`referenceBindings` | 用户 + agent（同一门面） | 名为 `generationSpec` 且被当"提交快照"读；`options` / `modelSelection` 被当画布当前配置读（其实就该归画布，正名即可） |
| **运行域** | `task` | status / progress / error / stage | 后端回写 | 34 个运行字段摊在 `metadata` 里 |

关键归属裁决：
- **设定域归画布，快照归任务**。`generationSpec` 这个名字误导——它听起来像冻结合同，实际是画布上可反复编辑的属性。改名为 `generationSettings` 固化"可编辑"语义。
- **内容域的参考声明用 `inputBindings`（node scope）**；设定域的 `referenceBindings` 只表达"这次生成实际绑定了哪些媒体"，不再承担画布连线声明。两者互斥的现有语义保留。

## 3. 命名：generationSpec → generationSettings

- 范围：前端类型 / 门面 / golden 产物、后端 contract / capability、agent 工具合同（`TOOL_SCHEMA.json`）、暴露面字段名（暴露面本就用扁平业务字段，本次不改暴露面字段名）。
- 语义变化：从"提交快照合同"改为"画布可编辑的设定属性"。字段成员（version / mode / prompt / modelSelection / options / referenceBindings / textInputMode）保留，但**不再把 `prompt` 当画布正文读**。
- 连带：`canvas-capability.generated.json`、`generation-contract.generated.ts`、`harness/TOOL_SCHEMA.json` 需重生成；相关 baseline 按只降不升处理。

## 4. 三种 prompt 与"已提交词"

| 身份 | 归属 | 存在形态 | 消费者 |
| --- | --- | --- | --- |
| 草稿 prompt（带 `@图片1` 槽位） | 内容域 | `metadata.prompt`（`composerContent` 并入，画布唯一正文源） | 编辑框、搜索、展示、分镜、复制、sync-rebase、agent 编辑 |
| 冻结 prompt（skill/style 处理后） | 提交快照 | `task` payload，不落画布 | 模型请求、任务详情 |
| 已提交词展示 | **不落库**，从 task 快照读 | `taskSnapshot(taskId).prompt` | 历史 / 结果面板 |

- 裁决：**已提交词只放 task 快照，画布不留只读影子字段**。生成节点刷新后编辑框永远显示内容域草稿；要看已提交词只走任务详情快照门面。"刷新显示草稿还是提交词"的纠结由分层消除。
- `composerContent` 与 `metadata.prompt` 的合并是**语义对调**，不是改名：草稿语义搬进 `metadata.prompt`；`metadata.prompt` 今天存的 `effectivePrompt`（提交词）退回 `generationSettings.prompt` / task 快照。收口点是 `canvasGenerationPromptMetadata(composerContent, effectivePrompt)` 的双写调用。
- **双写调用数字口径**：早期设计稿记 19 处，施工前实测为 **17 处生产调用 + 2 处测试断言**（见 `impact-web §2`）；17 处集中在 `canvas-generation-submission.ts:32` 汇合。施工以实测为准，不要按 19 去找。
- 草稿 prompt 带 `@槽位`、冻结 prompt 是处理后纯文本，两者**刻意不相等**（富引用不能退化成纯文本），此区分在分层后继续保留。

## 5. 提交组合：freeze 函数与 wire payload

**存储格式 ≠ 线格式**。画布只存设定域一份；提交那一刻由纯函数冻结，wire 格式按需渲染。

```
buildGenerationSubmission(node, context) -> Submission {
  frozenPrompt = applySkillStyle(nodeContent(node).prompt)       // 内容域 -> 冻结
  settings     = deepCopy(nodeGenerationSettings(node))          // 设定域 -> 快照
  count        = nodeContent(node).count                          // 内容域
  references   = resolve(nodeInputBindings(node), context)       // 内容域声明 -> 实际媒体
  fingerprint  = canonicalize({ frozenPrompt, settings, count, references })
  wire         = renderWirePayload({ frozenPrompt, settings, count, references })
  return { frozenPrompt, settings, count, references, fingerprint, wire }
}
```

- `buildGenerationSubmission` 是**唯一冻结函数**，由 generation 模块实现，只读 canvas 门面，不写画布。
- **30 个平铺字段**（`size` / `imageResolution` / `imageParameters` / `quality` / `transparentBackground` / `audioVoice` / `audioFormat` / `audioSpeed` / `audioInstructions` 等）**完全从画布存储移除**。若 wire payload 仍需它们（后端未迁移的消费者、测试要求的双字段 payload），由 `renderWirePayload` 在生成 payload 时渲染出来，**不写回画布 metadata**。
- 引入冻结指纹 `fingerprint`，作为"同一节点设定是否变化"的判定，替代当前深比较 spec 的逻辑。

### 5.1 施工警戒：`LegacyNodeOptionKeys` 不可误删（影响面侦察修正）

- 平铺字段从**画布存储**移除，不等于删除 `backend/internal/canvas/capability/generation_sync.go:164-176` 的 `LegacyNodeOptionKeys` 表。
- 该表有两个用途：① `applyGenerationMirrors` 里"写后即删"的镜像清理（这部分随平铺存储移除而消失）；② **`generation_sync.go:56-100,107-130` 的编辑键翻译真相源**——patch 进来的扁平键（`size`/`seconds`/`audioVoice`…）靠它翻译成设定域写入。用途 ② 必须保留，重命名/迁移为"设定域键映射表"，不要随镜像清理一起删除，否则 agent 与前端的设置面板写入全部失效。
- 关联：`generation.go:59-81` 的冻结快照、`generation_params.go:12,17,47` 仍读 `metadata.imageParameters`，这些是 wire 渲染层的输入，归 `renderWirePayload`，不写回画布。
- 施工原则：先确认某个平铺键的**消费者**（编辑入口 vs 镜像副本 vs wire 渲染），再决定删除/迁移/保留；按 `impact-agent-debt §5` 技术债清册逐条处置。

## 6. 暴露面：agent 与前端看到什么

### 6.1 agent patch 协议

- agent 写 prompt / ratio 时，暴露面看到的是**扁平业务字段**：`prompt`、`ratio`、`count`、`references`，最多一层浅嵌套。
- patch key 到内部域的翻译在**代码侧**完成：`prompt` → `writeNodeContent`（内容域）；`ratio` / `size` / `modelSelection` → `writeGenerationSetting`（设定域）。协议层不暴露两层路径，也不要求 agent 知道字段属于哪个域。
- agent 工具合同（`agent/harness/`、`backend/scripts/export-agent-tool-schema`）按此重生成，暴露面字段清单保持扁平。

### 6.2 前端 capability manifest

- 前端声明"哪些字段可见 / 可编辑 / 枚举值"的机制继续以扁平字段为 key；内部门面对接域。
- 当前 `content.path=metadata.composerContent`、`size.path=metadata.size` 这类内部路径声明收敛后，对外仍表现为 `prompt` / `ratio` 扁平字段；内部路径只在代码侧门面里存在。
- `generationOption*` 门面与 capability 声明不再各写一套：两者都从后端 codegen 产物派生，单一真相。

### 6.3 后端 capability

- capability 由后端**根据 model 协议提供**：哪些字段可编辑、枚举值、约束来自 model capability，前端与 agent 共用。
- 后端 capability 门认得设定域内部路径（`options.ratio`），但对暴露面输出扁平字段描述。

## 7. 门面清单与依赖方向

| 门面 | 读 / 写 | 规格 |
| --- | --- | --- |
| `nodeIdentity` / `nodeGeometry` | 读 | 结构域 |
| `nodeContent` / `writeNodeContent` | 读写 | 内容域；prompt / count / 参考声明唯一入口 |
| `nodeGenerationSettings` / `writeGenerationSetting` | 读写 | 设定域；**前端和 agent 共用**这一对，patch key 翻译成门面调用 |
| `buildGenerationSubmission` | 纯函数 | 唯一冻结函数，generation 模块实现，只读 canvas 门面 |
| `taskSnapshot` / `nodeRuntime` | 只读 / 后端写 | 快照与运行态 |

依赖方向：
- `generation → canvas 门面（只读）`
- `agent adapter → canvas 门面（不直写 metadata）`
- 后端 capability 门 ↔ 前端门面共用一个 codegen 出的字段目录
- 单一真相来源：后端 model 协议 → capability 声明 → codegen 产物 → 前端 / agent 暴露面

### 7.1 正式边界：画布生成走 task + generation，不走 creationplatform SDK

**边界陈述（精确）**：画布生成的提交走 `task` 控制面 + `generation` 执行（`use-canvas-generation-executor.ts` → `generation-task.ts` → `task-center.ts` 的 `http.post("/tasks")` → `SubmitTaskRaw` → task → worker → `generation.Engine.Execute`）；**不走 creationplatform 的提交网关与 TypeScript SDK**。画布确实 import creationplatform（如 `platform_submission.go`），但只用于分镜 / `CreationRun` / 提交记录模型，不构成生成提交路径；CP 的 `/platform/v1/*` 是独立路由组，画布生成从未调用。

**定位**：画布有一套自己的机制去提交和消费 `task`、`generation` 两个基础能力包——这是分工，不是遗漏。`task` 是全局唯一控制面，`generation` 负责执行；画布作为消费者接入，而不是再造第二套提交网关。

**不走 CP 的四条原因**：

1. 本文已定运行域 = `task`，唯一冻结函数 `buildGenerationSubmission` 由 `generation` 实现且只读 canvas 门面（`generation → canvas 门面（只读）`），边界已在 §2 / §5 / §7 固化。
2. 通用合同装不下画布的节点绑定 / 文档版本 / 结果放置：CP 的 `GenerationRequest` 只有 prompt / model / parameters / references / business / cost / idempotency，`BusinessRef` 只有 application / projectId / objectType / objectId / operationId；画布提交依赖 `TargetNodeID`、`Consumer{RowID,ColumnID,Field,OutputNodeID}`、`Command{CanvasID,DocumentEpoch}`（`task/canvasbinding/contracts.go:20-38`）与文档版本校验（`active_target.go:12-25`）。把画布字段塞进 `Parameters map[string]any` 会绕过类型检查与幂等指纹。
3. `web/src/sdk/creation-platform/` 在画布侧生产零调用（仅 SDK 自身、一处纯类型 import、3 个测试文件），没有既有路径可以“顺手接入”。
4. 强推会踩 `CPDT-01`：视频操作推导已存在双真相且口径分叉，用户裁决“暂不施工，仅登记为技术债”（`creationplatform-capability-debt-2026-12-11.md`）；且 2026-11-05 SDK 推广计划里“画布走统一合同”从未在真实画布页面验证（F1/F8 未勾选，S7 证据自述待补录），没有兜底。

**这不否定 creationplatform 对其他业务域的价值**：CP 仍是短剧 / 电商等域的统一合同与报价 / 归属 / 审批层；本边界只规定画布不接入它的提交网关与 TS SDK。

## 8. 技术债与验收口径（不为 legacy 留旁路）

用户裁决：**不为兼容 legacy 消费者留旁路或兼容层**。

- legacy 消费者（仍在读平铺字段 / 双写 payload 的后端路径、测试夹具）由**施工 agent 落档记录**为技术债，写入技术债台账；不为它们保留兼容分支。
- **test 不绿直接记录**：若某批次因移除平铺字段导致相关测试红灯，施工 agent 记录失败用例与原因即可，不为了让测试变绿而留旁路。
- 不做 migration、不留历史兜底、不保留 legacy 双通路（沿用 2026-12-12 cutover 口径并扩展到本次平铺字段移除）。
- 基线（baseline）只降不升；codegen 产物与 golden 逐字节比对。

## 9. 对已有文档口径的修正（施工前清理）

### 9.1 冲突的三个语义锚点

| 锚点 | 旧文档说法（原文+行号） | 新设计 | 冲突性质 |
| --- | --- | --- | --- |
| **spec 的身份** | "`generationSpec` 为单一真相"（`docs/design/canvas-capability-handoff-orders-2026-12-11.md:16`）；"读取统一走 `generationSpec`"（`docs/design/node-spec-contract-research-2026-12-11.md:43,405`） | 改名 `generationSettings`，是**画布可编辑设定属性**；快照归 task | 正名，旧称"合同/快照"误导 |
| **画布当前状态读哪** | "`storedNodeGenerationSpec` 类访问器必须只读 `metadata.generationSpec`"（handoff-orders:61）；"读取统一走 generationSpec"（research:405） | `spec.prompt`/`options`/`modelSelection` 被当画布当前配置读是**错位**，要切到内容域/设定域门面 | ⚠️ **方向相反**：旧要求统一走 spec，新设计要把这些读点从 spec 切走 |
| **平铺字段归宿** | "平铺镜像键已整体删除、无平铺兜底、不回填旧键"（`docs/design/canvas-buildnode-config-a-archive-2026-12-11.md:44-45`；research:32,86,428） | 从**画布存储**移除，但 wire payload 由 `buildGenerationSubmission` **按需渲染**（不是简单删除） | 位置改变不是删除；旧口径会让 wire 缺字段 |
| **prompt 双字段** | "`metadata.composerContent`" 是正文（research:210-211,219） | `composerContent` 并入 `metadata.prompt`，语义对调：草稿进 prompt，提交词退回快照 | 合并 + 语义反转 |
| **`metadata.prompt` 含义** | 当前代码 `metadata.prompt` = 已提交词/effectivePrompt（`docs/content/docs/backend/http-api.mdx:675`） | `metadata.prompt` = 内容域**草稿**；已提交词只在 task 快照 | 同一字段两种语义，必须反转 |

### 9.2 三份台账各自撞在哪

| 文档 | 核心冲突（行号） | 处理 |
| --- | --- | --- |
| `node-spec-contract-research-2026-12-11.md` | 通篇 cutover 口径——单一真相(43,405)、平铺整体删除(32,86,131,170,379,428)、spec 是快照(163)、composerContent 正文(210-219)；Q2 script 正文在 composerContent 的裁决(408-411)与字段合并直接相关 | 文首已加口径块，历史证据不动 |
| `canvas-capability-handoff-orders-2026-12-11.md` | §合同骨架 generationSpec 单一真相(16)；§注意 storedNodeGenerationSpec 只读 metadata.generationSpec(61) | 文首已加口径块 |
| `canvas-buildnode-config-a-archive-2026-12-11.md` | 唯一真相 generationSpec.options、平铺键整体删除不回填(44)；synchronizeGenerationSpec 写入 spec 不再双写(45) | 文首已加口径块 |

### 9.3 一致部分与滞后部分（非冲突）

- **一致**：旧 cutover 的「不留兼容旁路、不回填、不做 migration」与本文 §8 技术债口径一致，沿用。
- **滞后（非冲突）**：`docs/content/docs` 9 处描述的是当前代码真实字段，字段名代码未改、改文档会失真，列入「待代码变更后同步」清单：`agent-tools.mdx:26`、`agent-prompt-policy.mdx:77`、`http-api.mdx:570,675`、`code-map.mdx:19`、`canvas-capability-guard.mdx:30,153`、`shortplay-canvas-port-tracker.md:171,191`、`gitee-replay-execution.md:73`。

## 10. 施工前置条件

1. 本文 §9 的文档口径清理完成（施工前）。
2. 技术债台账建立，legacy 消费者清册落档。
3. 影响面与回归分析先于任何派发（用户一贯纪律）：约 107 文件跨前后端门面 + codegen + golden + 基线，另加本次新纳入的 agent 工具合同与暴露面。
4. **施工顺序裁决（2026-12-12 用户确认）**：采用**串行施工**，先改名与 codegen，再净化职责——
   - **批次 1（先行）**：`generationSpec` → `generationSettings` 全局改名 + codegen 产物重生成（前后端 contract/capability/golden/harness 一起对齐），让后续批次在稳定命名上进行，避免在新旧名字上反复返工。
   - **批次 2**：spec 职责净化（prompt 回内容域；`modelSelection` 画布读点切设定域门面）。**连线声明归 `inputBindings` 从本批移出**——施工实测发现 `declaredBindings` 当前优先读 `generationSettings.referenceBindings`，它是生成绑定的真相（`canvas-reference-fields.ts:93,216`、`references/reconcile.go:40`、`canvas_run_inputs.go:83`）；在冻结函数建好前硬切会丢生成绑定，故挪到批次 5 一并做。
   - **批次 3**：暴露面扁平化在代码侧收口（agent patch 协议 + 前端 manifest + capability 门统一扁平字段，新建 `writeNodeContent`/`writeGenerationSetting` 门面）。
   - **批次 4**：`composerContent` 合并进 `metadata.prompt` + 双写调用收口（17 处生产调用）。
   - **批次 5**：平铺字段移除 + `buildGenerationSubmission`/`renderWirePayload` 冻结函数落地（按 §5.1 警戒，保留编辑键翻译表）+ **连线声明归 `inputBindings`**（批次 2 移入：冻结函数接管生成绑定后，`generationSettings.referenceBindings` 不再承担画布连线声明，`declaredBindings` 改读 `inputBindings`）+ **版本快照写回收口**（批次 4 移入：`backend/internal/canvas/mediaversions/history.go:462` 的 `GenerationKeys` 快照/取出逻辑仍把提交词写回 `metadata.prompt`，须由冻结函数统一产出，画布不回写提交词）。
   - **批次 6**：文档 / 基线只降不升 / 技术债落档 / 全量验收。
   - 每批 lint + test + commit；test 因 legacy 移除而红灯的，按 §8 记录技术债原因，不留旁路。
5. **串行纪律**：一次只派一个施工 agent、只改一个批次写集，禁止并行写同一批文件；每批 commit 后再派下一批。

> 注意："暴露面两层化"这个措辞仅指代码侧门面对两个域分别收口；暴露面本身是扁平的，不引入新的嵌套层级。
