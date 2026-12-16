# 13 canvas 缺口清单：我们的画布还缺哪一块

> 定位：把 `10-canvas-prd.md` §5.1/§6、`10b-canvas-node-and-interaction-spec.md`、`11-canvas-backend-codemap.md`、`12-canvas-frontend-codemap.md` 四份侦察收敛成**一份可执行缺口清单**，对照 `docs/gen2/canvas2/`（README + 01–09）与 `modules/canvas` 现状。
> 组织方式：**主轴缺口 → 挂载缺口 → 需先裁决**。每条给新仓库证据路径（优先 `modules/canvas` 与 `web/src/features/canvas` 实际文件）、老侧对应能力、以及"不补这一块，哪些老能力落不了地"。
> 2026-12-15。范围：仅 canvas。

---

## 0. 一句话结论

**视觉层已经相当完整，缺口全在内核与声明表。**

- 前端 `features/canvas` 有 27 个 ui、13 个 hooks、20 个 model 文件（`web/src/features/canvas/**`），外壳、视口、节点壳、面板、冲突条、任务面板都在位。
- 但 `modules/canvas` 只有 `api/ + node/ + write/ + read/ + view/`，**没有 `store/`、没有 `surface/`、`Subscribe` 没有实现**；`node` 的字段声明表已到 8 类，但 `convert` 未声明（裁决不做）。
- 因此真实链路是断的：前端 `Command` 发不出去（无 HTTP 面）、服务端无处落库（无 `Store` 实现）、变更无处广播（无订阅）、生成结果无处回写（运行态字段已声明但没有回写通道与 CAS）、提交视图不存在（生成按钮仍是 disabled）。
- 5 项口径里 **3 项已于 2026-12-15 裁决**（undo 两层形态、导入导出保留但不并域、媒体本地工具暂缓）；**R1（`outputs[]`/`currentOutputId`/CAS）与 R5（预设/模板归属）仍未裁决**，见 §3.1。

---

## 1. 主轴缺口：写入 → 落库 → 广播 → 提交

### 1.1 链路断点（现状）

```text
前端 features/canvas  ──① Command ──▶ ✗ 无 HTTP 面（surface/http 不存在）
                                        │ 前端已按 GET/POST /canvases/:id[/commands] + SSE changes 写好 client
                                        ▼
                              write.Apply（域内已实现）──②──▶ ✗ Store 无实现（store/ 目录不存在）
                                        │ 端口形状已冻结 api/deps.go:31-41
                                        ▼
                              ChangeSink.Publish ──③──▶ ✗ 无 eventbus 适配；Subscribe 无实现
                                        ▼
                          前端 install（已实现 model/install.ts）──▶ 当前只能跑 app/mock/canvas-fake.ts
                                        ▼
                   ✗ submission 视图不存在 ──④──▶ 生成按钮 disabled（G-01）
                                        ▼
                   ✗ 运行态回写通道不存在 ──⑤──▶ 后端声明无 runtime 字段，program 回写会被 invalid_command 拒
```

### 1.2 缺口表

| ID | 断点 | 新仓库证据 | 老侧对应能力（证据） | 不补则落不了地 | 正确形态 |
| --- | --- | --- | --- | --- | --- |
| **A1** | **落库**：`Store` 端口无任何实现 | `modules/canvas/api/deps.go:31-41`（接口已冻结：`Snapshot/Commit/Command/History`）；仓库无 `modules/canvas/store/`；`module.New` 要求 `Deps.Store` 非空（`api/deps.go:96-107`，`module.go:23-39`） | 老画布的字段行/命令日志/版本快照一整套（`11-canvas-backend-codemap.md` §3.2 表清单 21 张、§3.3.1 写入链路 8 步） | 一切持久化：保存、重开恢复、历史回看、多端一致 | 单事务 `Commit`（revision CAS + op_id 唯一 + 节点/字段写入 + 命令日志），一致读 `Snapshot`，`Store` 只认字符串路径与 `json.RawMessage`，不认识节点语义 |
| **A2** | **HTTP 面**：无 `surface/http`，前端 wire 合同已定但无服务端 | `web/src/services/api/canvas.ts:161-166`（`read/apply/head/changes`）、`:190-215`（`GET {base}/canvases/:id`、`POST …/commands`）、`:168-181`（SSE 帧解析）；仓库无 `modules/canvas/surface/` | 老 handler 13 条画布路由（`11-canvas-backend-codemap.md` §2 入口清单）；老前端 `api/user-data.ts` 的 PATCH operations | 画布打不开真实数据（现在靠 `/canvas/demo-canvas` + fake：`app/router.tsx:13`、`app/providers/canvas-session.tsx:31-34`） | `surface/http` 一消费者一目录：读/写/历史/订阅四条，Principal 由认证边界铸造，越权读统一 404 + `reason=entity_deleted` |
| **A3** | **广播**：`Subscribe` 有意未实现，且没有 `ChangeSource` 端口 | `modules/canvas/api/contract.go:91-98`（注释明示"实现随 eventbus 批次接入，本批不声明、不实现"）、`module.go:12-17`（"订阅门面要等 eventbus 批次"） | 老实时通道 + 事件分页追赶 + 权威探测（`10-canvas-prd.md` §4.9、`12-canvas-frontend-codemap.md` 订阅段） | 多人/多端可见性、任务进度能否推进 UI、断线续读 | `Subscribe.Changes` 出不透明游标；变更权威是命令日志，`ChangeSink` 只唤醒；游标失效明确 reset，不静默重放 |
| **A4** | **运行态回写**：`runtime` 字段已声明（仅 `image/video/audio`），但 `task → canvas` 回写通道与 CAS 规则不存在 | `modules/canvas/node/node.go:350-358`（`runtimeFields()`：`status/lastTaskId/progress/error/outputs/currentOutputId`）、`:388-411`（只 image/video 追加）；`write/` 无 `Surface=program` 路径、无 CAS 分支 | 老画布把 `taskId/taskStatus/taskProgress/taskError` 平铺在节点 metadata（`10-canvas-prd.md` §5.1"运行态字段"行、`canvas_share.go:60-64` 黑名单剔除） | 生成完成后节点永远停在"生成中"；`outputs[]` 与 `currentOutputId` 无处落 | 后端 `node` 声明 `Domain=runtime`、`Writers=[program]`（已就位）；回写走 `Write.Apply(Surface=program)`；`outputs` 追加恒允许、改指针要 CAS，不一致只追加不改指向（`docs/gen2/canvas2/02-node-model.md:28-35`） |
| **A5** | **提交视图**：`submission` 子包不存在，画布对 `task` 无出口 | 无 `modules/canvas/submission/`；前端 `model/registry.ts:31`（`generatable`）、`:52-65`（image `generatable: true` 但注释"本轮一律 disabled，缺口 G-01"） | 老画布侧提交编排与结果落地（`application/task_submission.go`、`platform_submission.go`、`emotion_output.go`；见 `10-canvas-prd.md` §5.1"提交路径"行与 `11-canvas-backend-codemap.md` AP-02/AP-07） | 生成按钮、任务面板真实数据、结果回填节点（G-01/G-03） | `submission` 只装配**意图**（参考哪个节点/哪版资产、prompt、ratio）→ `refs` 出 `ref1..N`；冻结/fingerprint/wire 映射归 `generation`；画布不保存冻结结果 |
| **A6** | **装配根**：无 `cmd/server/`、无 `assembly/` | 仓库顶层只有 `modules/`、`web/`、`docs/`、`scripts/`（见 `02-new-repo-current-state.md` §1） | —（老项目单体型 `bootstrap.Host`，不作为参照） | 任何域都无法真正启动；`module.New` 目前只能被测试或前端 fake 满足 | `cmd/server` 组装根 + `assembly/` 按用例注入 `Store/Authorizer/ChangeSink` 适配器；实现边只落 `assembly/`、`surface/`、`store/` |

### 1.3 主轴缺口的连带效应（写给排期看）

- A1+A2 不补 → 画布只能是 demo，`features/canvas` 的 60 个文件全是"离线件"；一切"用户真的画了一张图并保存下来"的能力都不存在。
- A3 不补 → 即便 A1+A2 补了，多标签页/多设备两个视图会各说各话；`revision` 的语义也无法被客户端验证（"零事件 ≠ 已追平"没有 head 可对）。
- A4 不补 → 生成链路即使接通，节点也拿不到结果；且 `program` 面写入会因字段未声明被 `invalid_command` 拒绝（这是**声明驱动的必然结果**，不是 bug）。
- A5 不补 → 画布与 `task` 之间没有合法出口，画布只能"自己提交"，直接复刻老的越界形态（`10-canvas-prd.md` §7 第 4/5/6 条）。

---

## 2. 挂载缺口：节点声明表与前端注册表

### 2.1 现状

| 侧 | 现状 | 证据 |
| --- | --- | --- |
| 后端声明表 | **已扩到 8 类**：`text` / `draw` / `markdown` / `image` / `video` / `audio` / `frame` / `submap`；**`convert` 仍未声明**（2026-12-15 裁决本轮不做，见 `canvas-node-types-batch-2026-12-15.md` §1、§10 D-CANVAS-08） | `modules/canvas/node/node.go:364-` 起（`declarations` 八张表）；容器集合见 `:230-233`（`containerTypes`） |
| 后端运行域 | 只挂在 `image` / `video` / `audio`（`runtimeFields()`：`status/lastTaskId/progress/error/outputs/currentOutputId`）；`text` / `draw` / `markdown` / `frame` / `submap` 无运行域 | `node.go:355-358`（运行域片段）、`:388-411`（image/video 表追加 `runtimeFields`） |
| 前端注册表 | 与后端一致：8 类都在 `NODE_TYPE_REGISTRY`，`CREATABLE_NODE_TYPES` 8 项；生成提交仍未接（G-01），`image/video/audio` 的 `generatable` 是待接的声明 | `web/src/features/canvas/model/registry.ts:44-148`（8 张表）、`:151`（`CREATABLE_NODE_TYPES`） |
| 前端字段声明 | 不再是手写镜像：由后端声明生成 `node-declarations.json`，前端只读适配（B3 已收敛） | `canvas-node-types-batch-2026-12-15.md` §9（生成器/生成物/守卫/残余） |

### 2.1.1 覆盖矩阵（老 12 类在测类型 × 新仓库三处）

老的节点枚举共 14 值（`types/canvas.ts:28-42`）；扣掉退役的 `script`/`batch-table`，在测 12 类；`character` 不是独立类型（是 `workflowKind` 变体，`builtin-nodes.tsx:31`）。见 `10b-canvas-node-and-interaction-spec.md` §2.2/§7.2。

| 老类型（在测 12 类） | 后端 `node` 声明 | 前端注册表 `NODE_TYPE_REGISTRY` | 前端字段声明 | 结论 |
| --- | --- | --- | --- | --- |
| `text` | ✅ | ✅ | ✅ | 端到端可用 |
| `image` | ✅ | ✅ | ✅ | 字段齐；生成提交仍 disabled（G-01/A5） |
| `drawing`（gen2 名 `draw`） | ✅ | ✅ | ✅ | 可用（笔迹形状由前端定义） |
| `video` | ✅ | ✅ | ✅ | 字段齐；提交未接 |
| `audio` | ✅ | ✅ | ✅ | 字段齐；提交未接 |
| `media-conversion`（gen2 名 `convert`） | ❌ **裁决本轮不做**（未声明，`Creates` 里出现即被拒） | ❌（菜单不出现） | — | 有意缺失，见 batch §1 / D-CANVAS-08 |
| `frame` | ✅（含容器/`scopeId` 交叉校验） | ✅ | ✅ | 能建、能承担归属 |
| `submap` | ✅ | ✅ | ✅ | 同上 |
| `markdown` | ✅（本阶段撤销） | ✅（本阶段删除） | — | 【已裁决】不做独立类型，Markdown 并入 `text` 的编辑/预览 |
| `svg` | ❌ 明确不做 | ❌ | — | 【已裁决】不做（2026-12-15 用户口径，见 §3.1 B5） |
| `html` | ❌ 明确不做 | ❌ | — | 同上 |
| `panorama` | ❌ 明确不做 | ❌ | — | 同上 |

一句话：**首批声明已补到 8 类（`convert` 按裁决缺省）；`markdown` 本阶段撤销、并入 `text`；`svg`/`html`/`panorama` 明确不做；剩下的是"提交与运行态"而非"声明缺类型"。**

### 2.2 缺口表

| ID | 缺什么 | 新仓库证据 | 落不了地的老能力 | 正确形态 |
| --- | --- | --- | --- | --- |
| **B1** | ~~七类后端字段声明全无~~ → **已补**：`text`/`draw`/`markdown`/`image`/`video`/`audio`/`frame`/`submap` 八类已声明；**仍缺 `convert`**（2026-12-15 裁决本轮不做，不是漏项） | `node/node.go:364-` 起（八张表）、`:230-233`（`containerTypes`）；`convert` 见 `:363` 注释与 batch §10 D-CANVAS-08 | 老侧"媒体转换"节点（转换任务本身归 `task`/`generation`，节点类型暂不做） | 若日后要做：在 `node` 声明表加一张表（`Key/Path/Domain/Kind/Values/Default/Required/Readers/Writers`），`Check()` 与架构守卫同批覆盖；不做则添加菜单永不出现该类型 |
| **B2** | ~~生成设定字段无后端声明~~ → **已补**（`image`/`video`/`audio` 的 `model/ratio/size/seed/duration/count` 已进声明表）；`convert` 无声明故无设定字段 | `node.go:388-411`；对照 `02-node-model.md:51-73`（扁平 key ↔ 存储路径唯一映射表） | 参数面板现在能经 `Write.Apply` 落库；**生成提交链路本身仍缺**（见 A5），参数存得住但跑不起来 | 声明表内一次性登记；`ratio` 等按 `capability` 声明必填；**唯一映射表是正式合同，不是兼容层**（`02-node-model.md:73`） |
| **B3** | **前后端两份声明**（前端 `field-declarations.ts` vs 后端 `node.go`） | `web/.../field-declarations.ts:6-8` 自述"后端由 `modules/canvas/node` 用同一形状声明并 codegen 下发；外协合同未到之前，这里就是唯一清单" | 前后端默认值/枚举/可写面必然漂移；漂移时前端能存后端拒，或反之 | 后端声明为唯一真源，前端类型/枚举/必填/默认值**只读生成物**（codegen），删掉手写镜像 |
| **B4** | `slot/`、`refs/`、`edge/`、`submission/` 四个子包不存在 | 仓库无对应目录（`02-new-repo-current-state.md` §2 表） | 老画布的参考节点、`@`、资产绑定、连线投影、`ref1..N` 归一（`10-canvas-prd.md` §2.3 六条） | `slot`：四字段 `Kind/Label/Role/Source`，不带生成参数；`refs`：只读槽位、只出 `ref1..N` + 文本 + 内部 Trace，连续单调、全序确定（`07-reference-resolution.md`）；`edge`：纯投影，不落库；`submission`：见 A5 |
| **B5** | 展示型节点裁决（用户口径，2026-12-15）：`markdown` **不做独立类型**（并入 `text` 的编辑/预览）；`svg` / `html` / `panorama` **明确不做**。老侧 `character` 角色卡仍是 `workflowKind` 变体，不是独立类型 | `10b-canvas-node-and-interaction-spec.md` §2.2、§7.2；`docs/build/canvas-node-chrome-parity-2026-12-15.md` | 老侧 Markdown 展示改由文本节点承担；SVG/HTML/全景不做 | 后端不加表、前端不加注册表；Markdown 只做 `text.content` 的预览（不新增类型/字段）。**曾出现的"改判保留进后续批次"是误写，不成立** |

> **2026-12-15 状态**：B1/B2 已补——`node` 声明表曾扩到 8 类，其中 `markdown` 于同日追加裁决撤销（并入 `text`），
> 目标态 7 类（text/draw/image/video/audio/frame/submap），`convert` 仍不声明；容器字段表补齐且与
> `containerTypes` 交叉校验。B5 已裁决：`svg` / `html` / `panorama` **明确不做**，Markdown 并入文本节点。
> B3 已收敛——后端声明表 → 生成 `node-declarations.json` → 前端只读适配，陈旧检查落在 `node/declgen_test.go`。
> 本轮已知差异全部登记为 D-CANVAS-01..09（`canvas-node-types-batch-2026-12-15.md` §10）。

### 2.3 挂载缺口的分期含义

- B1+B2 曾是**声明驱动**的硬前置：写核校验、读视图裁剪、agent 工具 schema、前端候选枚举全部从声明派生（`node/node.go:1-8`、`02-node-model.md:127-135`）；2026-12-15 八类声明已补，这条前置对 canvas2 首批已解除，但**新类型（`svg`/`html`/`panorama` 等）仍必须先补声明**，否则后续各层写多少都是"第二份真相"。
- B3 曾是**结构性债**（两份声明并存，每加类型改两处、无守卫比对）；2026-12-15 已收敛为
  后端声明表 → 生成 JSON → 前端只读适配，陈旧检查进 `node` 测试，剩余类型层手写见 D-CANVAS-09。
- B4 决定"画布语义能不能出域"：没有 `slot/refs`，提交就必然把槽位/节点结构漏给 `task`，直接违背"画布语义不出域"。

---

## 3. 需先裁决才好动工的（口径未定，动手即返工）

| ID | 待裁决 | 为什么挡住动工 | 证据 | 建议倾向（非裁决） |
| --- | --- | --- | --- | --- |
| **R1** | **【仍未裁决】** 运行态字段与 `outputs[]` / `currentOutputId` 的形状：`outputs` 是字符串数组还是对象数组？`currentOutputId` 指向什么？CAS 用什么版本？ | A4 的落地形态完全由它决定；当前后端 `outputs` 声明为 `KindJSON`、前端曾按 `kind:'string'` 声明，两边口径未定 | `02-node-model.md:32-35`（数组 + 一条 CAS 规则）、`node.go:355-358`、`field-declarations.ts` | **仅为讨论材料，不是裁决**：候选方向是 `outputs` 元素为对象（assetId + version + 生成参数快照引用），CAS 版本待定 |
| **R2** | ~~前端 undo/redo 形态~~ → **【已裁决 2026-12-15】两层形态，见 §3.1** | 已定：`features/canvas/hooks/` 保留本地栈，但只回退前端自管动作；已发 Command 的撤销走新反向 `Command` | `10-canvas-prd.md` §5.1"撤销重做"行（老实现 50 条内存快照栈，含会话/外观等非节点态） | 见 §3.1 R2（含待明确项：缓冲器聚合窗口 = Command 边界 = undo 粒度） |
| **R3** | ~~导入导出是否保留~~ → **【已裁决 2026-12-15】保留，独立模块，不并 canvas 域，见 §3.1** | 已定：`services`/独立模块侧承接；canvas 只经契约边提供读面与 `Write.Apply` | `10-canvas-prd.md` §5.1"导入导出"行 | 见 §3.1 R3（模块名/子包切分/manifest 版本归属仍待定） |
| **R4** | ~~媒体本地工具归属~~ → **【已裁决 2026-12-15】暂不做，增值业务另议，见 §3.1** | 已定：不进首批排期，架构归属后续单议；**不是永久不做** | `10-canvas-prd.md` §5.1"媒体本地工具"行；`use-canvas-media-tools.ts` 2181 行 | 见 §3.1 R4 |
| **R5** | **【仍未裁决】** 预设/模板归属：老的节点预设、子画布预设（200 上限）、风格选择器 | 决定它是 `node` 声明的模板制品，还是账号侧资产 | `10-canvas-prd.md` §5.1"预设/模板"行 | **仅为讨论材料，不是裁决**：模板制品进声明目录、用户级预设归账号/资产能力包（候选） |

> 已裁决不用再议：分享与协同编辑**不做**（`docs/gen2/canvas2/README.md:33`）；previs/director 与行表节点**不做**（同 §2）。
> **R1 与 R5 本轮只讨论、不落裁决**，任何引用都不得写成结论。

### 3.1 裁决台账（2026-12-15）

> 本节记录本轮用户裁决，逐条给【已裁决】标签、理由与改判说明。**与正文其他位置冲突时以本节为准**（本节更新更晚）。

#### R2 前端 undo ——【已裁决】

- **裁决内容**：undo **只回退"前端自己管理的动作"，不承担画布整体修改的回退**。形态定为两层：
  1. **前端本地动作层**（手势期未提交的改动、UI 态、投影态）→ 前端本地栈直接回滚，不产生任何 `Command`；
  2. **已发出 `Command` 的修改** → **不由本地栈回滚**。撤销时发一条**新的反向 `Command`**（新 `OpID`，**不改 `revision`、不删历史**），只允许撤销自己 `Surface=user` 的写；若目标字段已被后来者 LWW 覆盖，**不静默改回**，出冲突提示（走 `conflicts[]` 的 `superseded` 语义）。
- **边界**：其他端 / agent / program 的回写**不进撤销栈**，只能经历史读面（`Read.History`）回看。
- **理由**：与 canvas2 合同一致——订阅事件是变更唯一权威、回执只作 ACK，`revision` 只增不减；本地快照栈回滚已落库状态会产生"本地与服务端两份真相"，且老实现 50 条快照栈把会话/外观等非节点态也塞进撤销，撤销语义不可解释。
- **改判说明**：原 §3 R2 的"本地投影栈 + 只对节点字段生成反向 Command"方向保留，但**明确不再允许本地栈回滚已成功的 Command**；`BaseVersion` 不参与撤销判定（已降级为观测值）。
- **待明确项（未裁决）**：**缓冲器聚合窗口决定一次 `Command` 的边界，即 undo 的粒度**。建议按"一次手势 / 一次面板提交"聚合；窗口策略未定时，undo 粒度随实现漂移。

#### R3 导入导出 ——【已裁决：保留】

- **裁决内容**：导入导出**保留**。落地形态为**独立模块 + 子包 + 接线，不并入 canvas 域**。
- **canvas 的边界**：只经**契约边**提供读面与 `Write.Apply`；**导入器不得直连 `store`、不得建自己的画布表**（否则成为第二写者，违反"字段唯一真源 + 单写者"）。
- **理由**：导入导出是"制品 ↔ 画布"的搬运，不属于画布不变量；并进 canvas 会让画布域承担文件格式、manifest 版本与第三方入口（LibTV/TapNow），与"域内只做领域语义映射 + 编排"相悖。
- **改判说明**：原 §3 R3 的倾向"首批不做"作废，改为**保留**；"导出制品归 `services` 侧"升级为"独立模块，不并 canvas 域"。
- **仍待定（未裁决）**：模块名与归属路径、子包切分、manifest 版本归属（由该模块管还是 `docs/gen2` 台账管）。落地前不得把这三项写成已定。

#### R4 媒体本地工具 ——【已裁决：暂不做】

- **裁决内容**：裁剪 / 放大（超分）/ 图层分解 / 抽帧 / 字幕 **暂不做**，后续作为**增值业务模式单独讨论架构归属**；**不进首批排期**。
- **理由**：这五项是"增值经营能力"，不是画布不变量；且都落在前端本地重算力（`use-canvas-media-tools.ts` 2181 行），先做会把 `features/canvas/hooks` 与 `assets` 端口形状绑死在未定的商业模式上。
- **改判说明**：§5 映射中原"R4 媒体工具 → 裁剪、放大、图层分解"一行保留，但状态改为 **"暂缓·增值业务另议"**——**不得写成永久不做**。

#### B5 节点类型 ——【已裁决】

- **裁决内容（用户口径，2026-12-15）**：`markdown` **不做独立节点类型**——Markdown 并入 `text`，由文本节点的编辑框提供
  源码与预览；`svg` / `html` / `panorama` **明确不做**；`convert` 本阶段不做。
- **落地形态**：`text.content` 接受 Markdown 源码；预览在前端文本节点内实现；后端不新增类型、不新增字段。
- **回滚说明**：本文件与 batch 文件曾出现一段"【改判】svg/html/panorama 保留进后续批次，用户裁决"的记录，
  **该记录为施工代理误写，用户从未作出此裁决**；已按用户原话回滚为"明确不做"。
  纪律：`docs/**` 由集成者维护，施工代理不得代用户改判；确有改判必须来自用户原话。
- **作废口径**：无。此前若有人引用"保留进后续批次"，以本节为准。

#### 事实校正（非裁决）

- `modules/canvas/node/node.go` 阶段一后为 8 类（含 `markdown`）；**本阶段按用户裁决撤销 `markdown`**，目标态 7 类
  （`text` / `draw` / `image` / `video` / `audio` / `frame` / `submap`），`convert` 仍缺。原 §2.1.1 写 `markdown ❌`、
  原 §2.2 说"首批 8 类含 `convert`"均为过时事实；以代码与 §3.1 B5 为准。

---

## 4. 不做清单（一行式退役，不写字段面、不出 PRD）

| 类型 | 一句结论 | 证据 |
| --- | --- | --- |
| storyboard 行表类（`script` / `batch-table`，含分镜脚本表、电商批量换装表） | 语义级退役：gen2 明确不做行表节点；老侧实现仅作"它曾经存在"的证据，不复刻 | `docs/gen2/canvas2/README.md:32`；老侧 `web/src/components/canvas/canvas-script-node.tsx`（1042 行） |
| previs 预演系（白膜/深度/法线/世界场景、预演台、`previsSceneId` / `ShotId`） | 语义级退役：gen2 明确不做 previs/director 系节点 | `docs/gen2/canvas2/README.md:31`；老侧 `web/src/components/canvas/previs/**` |
| 分享与协同编辑（token/有效期/白名单投影、presence、光标、逐字符合并） | 不做；但**字段级 LWW 是基础写入语义，要留** | `README.md:33`；老侧 `handler/canvas_share.go`、`canvas/realtime.go` |
| 旧画布兼容（legacy 双读、整份文档、mediaversions、materializer、编辑租约） | 不做；对应新形态见 §2 B4 与 `13 §5` | `module` 契约与 `02-node-model.md:180-191` |

---

## 5. 「这块不补 → 哪些老能力落不了地」映射

| 缺口 | 直接落不了地的老能力（`10-canvas-prd.md` §2 能力清单） |
| --- | --- |
| A1 Store | 打开画布、保存、重开恢复、历史回看、导出（依赖读面） |
| A2 HTTP | 所有真实读写；画布列表/新建/删除；分享链接（已不做） |
| A3 订阅 | 多端一致、任务进度推进、断线续读、"零事件核对 head" |
| A4 运行态 | 生成中/成功/失败三态、结果回填、`outputs[]` 选版、任务面板真实数据 |
| A5 submission | 生成动作本身（图/视频/音频）、批量生成、重试 |
| B1 节点声明 | 生图/生视频/生音频/手绘/背板分组/子画布**已可建**（8 类声明已补）；仍落不了地的只剩"媒体转换"节点（`convert` 裁决本轮不做） |
| B2 设定字段 | 参数面板落库**已通**；切模型保留/回退仍缺规则落地（§2.3） |
| B4 slot/refs | 参考图、`@` 提及、连线作为参考、首帧/尾帧角色 |
| R1 运行态形状 | 同上 A4（形状定不下来就只能先空着） |
| R2 undo | 撤销重做 —— **【已裁决】**（§3.1 R2）：本地动作层本地栈回滚；已发 `Command` 用新 `OpID` 的反向 `Command`，不改 `revision`、不删历史 |
| R3 导入导出 | 画布存档、跨环境搬运 —— **【已裁决】保留**（§3.1 R3）：独立模块 + 子包 + 接线，不并 canvas 域；模块名/切分/manifest 归属待定 |
| R4 媒体工具 | 裁剪、放大（超分）、图层分解、抽帧、字幕 —— **暂缓·增值业务另议**（§3.1 R4）：不进首批排期，非永久不做 |
| R5 预设 | 模板复用、风格选择 |

---

## 6. 建议动工顺序（与既有 P1–P6 / G-xx 对齐）

| 批次 | 内容 | 依赖 | 验收信号 |
| --- | --- | --- | --- |
| **M1 主轴打通（最小可保存）** | `store/` 实现 + `surface/http` 读写历史四条 + `cmd/server`/`assembly` 最小装配 | 无 | 真机上打开画布→改文本→刷新仍在；`revision` 单调；同 `OpID` 重放返回原回执；越权读 404 |
| **M2 声明补齐（挂载）** | ~~补 7 类字段表~~ → 已完成 8 类（`convert` 按裁决不做，`markdown` 已补）；剩余：前端候选枚举/默认值彻底只读 codegen、`svg`/`html`/`panorama` 三类按后续批次补声明 + 渲染器 | M1（写核要能校验新字段） | 8 类节点都能被创建；未声明面写入 → `invalid_command`；前端无手写字段清单 |
| **M3 引用归一** | `slot/` + `refs/` + `edge/` 投影 | M2（槽位声明的 `Role`/`Rank` 来自声明） | 参考图/`@`/连线三入口在 `refs` 收敛成连续 `ref1..N`；解析两次字节相同 |
| **M4 广播与回写** | `Subscribe` + eventbus `ChangeSource` 适配 + `program` 回写通道（`outputs[]` / `currentOutputId` CAS） | M1、R1 | 两个标签页互相可见；任务回写后节点状态变化；游标失效明确 reset |
| **M5 提交** | `submission` 视图 + 与 `task`（域外）的合同对接 | M3、M4 | 生成按钮不再 disabled；失败在入队前返回、不扣费（能力校验归 `generation`） |
| **M6 前端缺口解除** | G-01~G-05 中与画布相关的项逐个删登记；`image` 壳变真节点 | M5 | `canvas-frontend-parity-plan` §7 的 G 项逐条勾掉 |

> 纪律：每批只跑窄测试 + 类型检查 + build + 守卫；改一个子包，同域其它子包命中应为 0。

---

## 7. 与既有缺口登记的对应关系

`docs/build/canvas-frontend-parity-plan-2026-12-14.md` §7 已登记 G-01~G-14。本清单不重复登记，只标"归哪个缺口"：

| 既有 ID | 归入 | 说明 |
| --- | --- | --- |
| G-01 生成提交与冻结 | A5 + M5 | 画布只出 `submission`；冻结归 `generation` |
| G-02 模型目录与能力 | 域外（`logicalmodel`/`generation`） | 画布侧只需端口 |
| G-03 任务进度/额度/取消 | A3 + A4 | 订阅 + 运行态回写 |
| G-04 历史与版本 | A1 + A2 | `Read.History` 需要 `Store.History` 与 HTTP 面 |
| G-05 资产库/上传/Blob | 域外（`assets`/`storage`） | 画布只持引用身份（B4） |
| G-06 鉴权与路由壳 | A2（Principal 铸造） | 主体只能由认证边界铸造 |
| G-07 分享/协同 | 不做（§4） | — |
| G-08 agent 面 | 本清单不含（agent 域不在本次范围） | 画布侧只留 `Surface=agent` 的位置 |
| G-09 媒体播放/抽帧/转码 | R4 | 前端本地工具边界 |
| G-10 富文本 tiptap | B5（若 `markdown` 进首批） | — |
| G-11 短剧侧栏 | 不做（drama 域不在本次范围） | — |
| G-12 未做节点类型 | **B1 + B2 + B5** | 本清单把 G-12 展开成具体声明清单 |
| G-13 语言 | 不回退 | — |
| G-14 动效库 | 已解除 | — |

---

## 8. 证据索引（新仓库为主）

**主轴**
1. `modules/canvas/api/deps.go:31-41` — `Store` 端口形状（`Snapshot/Commit/Command/History`）。
2. `modules/canvas/api/deps.go:88-107` — `Deps{Store,Authorizer,ChangeSink}` 与 fail-closed `Validate`。
3. `modules/canvas/api/contract.go:91-98` — `Subscribe` 存在但注明本批不实现、不声明 `ChangeSource`。
4. `modules/canvas/module.go:12-39` — 只暴露 `Read/Write`，`Subscribe` 等 eventbus 批次。
5. `web/src/services/api/canvas.ts:161-166` — 前端期望的四个动作：`read/apply/head/changes`。
6. `web/src/services/api/canvas.ts:190-215` — 端点形状 `GET/POST {base}/canvases/:id[/commands]`。
7. `web/src/app/providers/canvas-session.tsx:31-34` — 无后端时自动退到 `app/mock/canvas-fake.ts`。
8. `web/src/app/router.tsx:13` — 默认路由 `/canvas/demo-canvas`。

**挂载**
9. `modules/canvas/node/node.go:364-` — `declarations` 八张表（text/draw/markdown/frame/submap/image/video/audio）；`:363` 注释 D-CANVAS-08 `convert` 未声明。
10. `modules/canvas/node/node.go:230-233` — `containerTypes`（`frame/submap`）+ "未声明字段的类型仍不能出现在 Creates 里"。
11. `modules/canvas/node/node.go:284-302` — `Check()`：声明驱动的启动校验。
12. `web/src/features/canvas/model/registry.ts:44-148` — 前端注册表 8 类（text/draw/image/video/audio/markdown/frame/submap）；`:151` `CREATABLE_NODE_TYPES` 8 项。
13. `web/src/features/canvas/model/field-declarations.ts:1-19` — 声明**适配器**（读 `./generated/node-declarations.json`），明写"禁止手写第二份"；`convert`/`unknown` 故意留空表。
14. `web/src/features/canvas/model/generated/node-declarations.json` — 由 `modules/canvas/node` 的 `declgen_test.go` 单向生成的字段清单（B3 收敛物）。
15. `modules/canvas/node/declgen_test.go` — 生成器 + 陈旧检查（`TestDeclarationArtifactCurrent`，`UPDATE_NODE_DECLARATIONS=1` 重生成）。

**目标态依据（gen2）**
16. `docs/gen2/canvas2/README.md:36-51` — 首批 8 类节点与 `frame/submap` 互斥不嵌套。
17. `docs/gen2/canvas2/02-node-model.md:75-97` — 类型 × 内容字段 × 生成设定 × 槽位 × 作用域。
18. `docs/gen2/canvas2/02-node-model.md:28-35` — 运行域归属与 `outputs[]` + `currentOutputId` 一条 CAS。
19. `docs/gen2/canvas2/02-node-model.md:127-135` — 声明驱动下游五处。
20. `docs/gen2/canvas2/07-reference-resolution.md:29-57` — `refs` 输出形状与"连续、确定、不可重排"。
21. `docs/gen2/canvas2/README.md:28-34` — 不做清单（previs/行表/分享协同/legacy）。

> 老侧证据（写入语义、双写核、四份引用真源、越界点）见 `10-canvas-prd.md` §3/§5.1/§7、`11-canvas-backend-codemap.md` §3/§7、`12-canvas-frontend-codemap.md` §5.3/§7，本文件不重复搬运。