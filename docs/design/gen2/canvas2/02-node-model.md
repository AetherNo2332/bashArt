# 02 节点与字段模型

本文件沿用 `docs/design/canvas-node-data-model-2026-12-12.md`（四域分层 + 扁平暴露面）的裁决，只补 canvas2 的落法。

## 1. 三层：什么持久化，什么不持久化

| 层 | 归属 | 是否落画布 | 内容 |
| --- | --- | --- | --- |
| **画布信息字段** | canvas | 是（`canvas_fields`） | 结构（`type` / 几何 / `scopeId` / `locked`）+ 内容（`prompt` 草稿、`content`、`count`） |
| **生成设定字段** | canvas | 是（`canvas_fields`，`settings.*`） | `model`、`ratio`、`size`、`duration`、`seed`、`quality` 等；**可反复编辑的持久属性**，不是冻结合同 |
| **提交快照** | task | 否 | 冻结后的 prompt、冻结的 settings、本次实际绑定的媒体（具体 asset + version）、`fingerprint`；只在任务详情里读 |

关键点：`ratio` 这类生成字段**进持久化**，因为它们是人选、可改、要回显的画布属性；而「这次提交用了什么」属于 task，不回写画布，也不在画布留只读影子字段。

结构字段（几何 `x` / `y` / `width` / `height`、`locked`、`scopeId`）与内容、设定字段**同属画布信息字段**，一起进 §5 的字段声明表。它们暴露给谁由该表按操作面声明（默认只给 `user` 与 `program`，不给 `agent`），不用"结构字段禁止 agent 写"这类特例规则表达。

同一件事在槽位上更明显：画布存的是「参考 7 号节点」「用 asset-a 的 v3」，**不存**「这次实际用的是 asset-a@v3 的哪张图」。解析结果只进快照。两层的数据边界与不等价性见 `03-asset-bindings.md` §2。

`buildGenerationSubmission`（唯一冻结函数）由 `task` 提交链驱动 `generation` 侧实现（`generation` 不直接连接 canvas 域），只消费只读提交视图；模型能力事实来自 `logicalmodel` 的能力规格。canvas2 **不写冻结逻辑**，也不保存冻结结果。

## 2. 四域到三层的映射

| 域 | 对应层 | 谁能写 |
| --- | --- | --- |
| 结构域 | 画布信息字段 | 写核（人 / 程序） |
| 内容域 | 画布信息字段 | 写核 |
| 设定域（`settings`） | 生成设定字段 | 写核（按 capability 枚举） |
| 运行域（`status` / `progress` / `error` / `outputs[]` / `currentOutputId` / `lastTaskId`） | task 回写 | **只由回写写**，人和 Agent 只读 |

运行域是硬边界：运行态字段在字段声明里标注 `Domain=runtime`、可写面只有 `program`；写请求出现运行域 key 一律由声明校验拒绝，不做「忽略」，也不另设第二张运行域 key 黑名单——归属只在声明里写一次（见 §5）。

`outputs[]` 就是节点的结果历史：回写 append 一条，`currentOutputId` 指向被采纳的那条。canvas1 为这件事单独有一个 `mediaversions` 包（版本列表 + 输出归属 + A→B→A 采用封锁 + 纪元/代际双守卫），canvas2 认为它就是一个数组字段加一条 CAS 规则：

1. 追加永远允许；改 `currentOutputId` 要带 `BaseVersion`，与提交时冻结的版本不一致就只追加、不改指向。不需要 `blocked` 状态机——「曾经换过又换回来」在版本号上是可见的。
2. 没有「删掉再重建同一个 id」，因为节点 id 不复用（删除是软删，重建是新 id）。纪元守卫在这里没有成立的前提。

## 3. 暴露面扁平，存储路径是代码侧细节

写请求的字段 key（FieldWrite.Path）是扁平业务字段：

```
内容：prompt、content、count、drawing、conversion
设定：ratio、size、duration、seed、model、references
结构：x、y、width、height、locked、scopeId
```

「扁平」约束的是**暴露 key 不带内部嵌套路径**，不是"只能写生成参数"：几何、归属、锁定都是合法的扁平 key。**不暴露** `content.prompt` / `geometry.x` / `settings.options.ratio` 这类内部路径——存储路径只存在于 `node` 的声明表里，客户端永远写扁平 key。

内部映射只有一张表，放在 `node` 包（完整声明见 §5）：

| 暴露 key | 存储路径 |
| --- | --- |
| `prompt` | `content.prompt` |
| `content` | `content.text` |
| `count` | `content.count` |
| `drawing` | `content.drawing` |
| `conversion` | `content.conversion` |
| `ratio` | `settings.ratio` |
| `size` | `settings.size` |
| `duration` | `settings.duration` |
| `seed` | `settings.seed` |
| `model` | `settings.model` |
| `references` | `slots`（见 03） |
| `x` | `geometry.x` |
| `y` | `geometry.y` |
| `width` | `geometry.width` |
| `height` | `geometry.height` |
| `locked` | `structural.locked` |
| `scopeId` | `structural.scopeId` |

`type` 与节点 `id` 是节点身份，在 `Creates` 时确定，不是可写字段，不进 `FieldWrites`。槽位内部字段（`Kind` / `Label` / `Role` / `Source`）也不是节点字段，不走这张表（见 03 §3）。

canvas1 的教训：扁平键的翻译表（`LegacyNodeOptionKeys`）曾被当成迁移残留误删，结果前端与 Agent 的设置写入同时失效。canvas2 里这张表是**正式合同**，不是兼容层。

## 4. 节点类型

| 类型 | 内容字段 | 生成设定 | 槽位 | 作用域 |
| --- | --- | --- | --- | --- |
| `text` | `content`（纯文本或 Markdown 源码，前端给预览） | 无 | 无 | 可属 `frame` / `submap` |
| `draw` | `drawing`（笔画） | 无 | 0..1 图片（底图） | 同上 |
| `image` | `prompt`、`count` | model / ratio / size / count / seed | 0..N 槽位：`character` / `media.image` / `text`（**不接受** `media.video` / `media.audio`；上限按旧项目口径不限） | 同上 |
| `video` | `prompt`、`count` | model / ratio / duration / count / seed | 0..N 槽位：`character` / `media.image` / `media.video` / `media.audio` / `text`，可带 `Role`（首帧/尾帧/起始帧/风格；上限按旧项目口径不限） | 同上 |
| `audio` | `prompt`、`count` | model / duration / count / seed | 0..1 槽位：`character` / `text`（**不接受** `media.audio`） | 同上 |
| `convert` | `conversion`（操作 + 参数） | 无 | 固定 1（图片 / 视频） | 同上 |
| `frame` | `title` | 无 | 无 | 容器**自身不带 `scopeId`**；子节点的 `scopeId` 指向它；只做结构化整理，禁止作为输入/输出 |
| `submap` | 无 | 无 | 无 | 容器**自身不带 `scopeId`**；子节点的 `scopeId` 指向它；只做结构化整理，禁止作为输入/输出 |

> 2026-12-15 修正：本表原「`frame` 可自持 `scopeId`」「`submap` 必须持 `scopeId`」两处与下面第 2 条硬约束冲突，按硬约束改为容器自身不带 `scopeId`；归属只存在子节点上。
>
> **2026-12-17 裁决（槽位接受词表与上限，已定稿，见 `docs/design/gen2/canvas-reference-constraint-module-2026-12-17.md` §4.2 / §10-1）**：`image` **不接受** `media.video` / `media.audio`；`audio` **不接受** `media.audio`；`text` 无槽位（`text` 仅作为 `offers` 的引用源 Kind）。`Max` 参考旧项目已上线口径：`image` / `video` 不限（0），`audio` = 1，`draw` = 1（底图），`convert` 固定 1。词表唯一真源是 `node` 声明的 `Field.Ref *RefSpec` 与 `offers`（与旧项目 `open-ai-canvas-pr3/backend/internal/canvas/capability/builtin.go:36-44` 的 `AcceptedInputKinds` / `MaxInputCount` 及 `connection/policy.go:133-146` 的 mode 规则一致）。**`scope` 类槽位已禁止（2026-12-17 四次裁决）**：不开放、不列入任何 `Accept`；`frame` / `submap` 只做结构化整理，禁止作为输入/输出，`offers` 不列。**代码已同步（2026-12-17 批次 ③）**：`web/src/features/canvas/model/registry.ts` 的 `acceptsSlotKinds` 已删除，接受/提供关系改由 `node-declarations.json` v3 经 `field-declarations.ts` 的 `acceptsSlotKind` / `offeredKindOfType` 派生。
>
> 2026-12-15 追加裁决：**`markdown` 不做独立节点类型**（撤销同日先行加入的那一行）。`text` 的 `content`
> 允许 Markdown 源码，Markdown 的呈现放在文本节点自己的编辑/预览里，不靠"换一个节点类型"解决；
> `html` / `svg` / `panorama` / previs / 行表仍不做。渲染器选型与实现见
> `docs/build/canvas-node-chrome-parity-2026-12-15.md`。

`image`、`video`、`audio` 三者同构：同一个生成节点形状，只是 `ratio` 与 `duration` 的适用性不同，由 capability 声明谁必填。

`frame` 的 `scopeId` 只表示「这些节点的归属指向这个 frame」，节点上仍是一层扁平 `scopeId`，不是树、不做路径寻址、不做父链遍历。agent 面读视图按字段声明裁剪（§5），结构字段（含 `scopeId`）默认不下放到 agent 上下文；Agent 看到的目录视图是 surface 之上的转译，底层没有目录表。

`frame` 与 `submap` 的作用域规则（硬约束）：

1. 一个节点最多一个 `scopeId`，只能指向一个 `frame` 或一个 `submap`。
2. `frame` 与 `submap` 自身**不带** `scopeId`，因此不存在嵌套。
3. 同一个子节点不能既属于某个 `frame` 又属于某个 `submap`；两种容器也不互相归属。
4. 违反以上任一条的写请求直接拒绝，不做自动改归属或静默丢弃。
5. **容器只做结构化整理（2026-12-17 四次裁决）**：`frame` / `submap` **禁止作为输入/输出**，`offers` 不列、不能被引用；`scope` 类输入槽位禁止实现、不开放（单个 `node` 作为输入才是真的）。容器合法性校验（`RefScope{ContainerTarget:true}`）只服务 `scopeId` 归属字段，不产生输入槽位。详见 `canvas-reference-constraint-module-2026-12-17.md` §4.2 / §11.5-5。

## 5. 字段声明：唯一声明源

每个节点类型一张字段表，声明只放在 `node` 包。表里同时回答三件事：字段存在吗（key ↔ 存储路径）、它是什么形状（Kind / 枚举 / 默认值 / 必填）、它归哪些操作面（谁能读、谁能写）。

```go
type Domain string // structural | content | setting | runtime

// Field 一个节点类型一张字段表；本表是字段归属与暴露面的唯一声明源
type Field struct {
    Key      string    // 扁平暴露 key："x" / "prompt" / "ratio"
    Path     string    // 存储路径："geometry.x" / "content.prompt" / "settings.ratio"
    Domain   Domain    // structural / content / setting / runtime
    Kind     Kind      // enum | number | string | bool | json（json 只用于运行域容器字段，如 outputs[]）
    Control  Control   // 编辑控件：text | longtext | number | select | ratio | stepper | switch | none
    Values   []string  // 静态枚举：1:1、16:9、9:16
    Default  string    // "" 表示无默认；解析顺序见 08 §3.3
    Required bool      // image/video 的 ratio 必填；audio 不适用
    Readers  []Surface // 出现在哪些面的读视图：user | agent
    Writers  []Surface // 允许经 Write.Apply 写入的面：user | program | agent
}
```

四条声明规则：

1. **一个字段只登记一次。** 不按面拆成多张表——同一个 key 的 Kind、枚举、默认值抄成几份必然失去同步；面归属用记录上的两个清单表达。
2. **读面与写面分开写。** 运行域字段被 `user` / `agent` 只读展示、只由 `program` 写；结构字段给 `user` 与 `program` 读写。
3. **结构字段默认不进 agent 面。** `x` / `y` / `width` / `height` / `locked` / `scopeId` 默认 `Readers=[user]`、`Writers=[user, program]`；agent 要编辑它们，就在该字段声明里加上 `agent`——工具 schema 与写校验同批生效，不需要改分派代码，也不需要额外开关。
4. **运行域用声明表达归属。** `Domain=runtime` 的字段 `Writers` 只能含 `program`，声明加载期校验，出现 `user` / `agent` 即失败。这取代"另写一张运行域 key 黑名单"。
5. **编辑控件形状也进声明（2026-12-15 追加）。** `Kind` 只回答"值是什么形状"，回答不了"面板该画什么控件"——`content` 与 `title` 都是 `string`，但一个要多行编辑、一个要单行。缺这一层时前端只能靠 `key === 'content'` 这类字面量判断，那就是第二份字段清单。因此 `Control` 与 `Kind` 并列、同属声明：`select/ratio ↔ enum`、`switch ↔ bool`、`text/longtext ⊆ string`、`number/stepper ↔ number`，`none` 不挑 `Kind`（表示"不由面板编辑"：运行域回写、`scopeId` 归属、`drawing` 笔迹都归画布专用编辑器）。其中 `ratio` 是比例图标网格选择器（把 `a:b` 枚举画成等比矩形按钮），`stepper` 是「快捷胶囊 + 自定义步进」整数选择器（生成张数），二者与 `select` / `number` 同源，只是控件形状不同（2026-12-20 追加）。相容性在声明加载期校验，不相容即拒绝启动；前端只按 `control` 分派，不按字段名分派。

字段声明驱动下游，各层不写第二份清单：

| 下游 | 从声明读什么 |
| --- | --- |
| `write` 校验 | 字段存在性；命令 `Surface` 是否在该字段 `Writers`；静态枚举与类型 |
| `view` 装配 | `user` 面给全集；`agent` 面按 `Readers` 裁剪（结构字段不下放） |
| agent 工具 schema | `Readers` 含 `agent` 的字段成为工具入参，`Kind` / 枚举 / 必填取自声明 |
| 前端类型与候选 | 只读生成物（`model/generated/node-declarations.json`：类型 / 枚举 / 必填 / 默认值 / 读写面 / 控件） |
| 前端设置面板 | 分区取 `Domain`、控件取 `Control`、可编辑取 `Writers` 含 `user`、字段标签走约定 `canvas.field.<key>`；面板不维护 key→文案或 key→控件映射表 |
| 默认值解析 | 同一份声明的 `Default`，顺序见 08 §3.3 |

两级校验，时机不同：

- **写入时**按声明校验字段存在性、面可写性与静态枚举 / 类型。
- **提交时**由 `generation` 用模型能力校验（数量、时长、比例是否真支持），失败在入队前返回，不入队、不扣费。

未声明给某面的字段被写入 → `invalid_command`，整条命令不落库。**不裁剪、不忽略、不静默成功**——静默丢弃会让调用方以为写入已生效，持久态与请求态分叉；这与"运行域字段只由 `program` 写"、"槽位带生成参数直接拒绝"、"写面出现 `edges` 直接报错"是同一条 fail-closed 口径。

**声明面不是权限**：`Writers` 说的是"这个字段属于哪个操作面的合同"，能不能写这块画布仍由 `Authorizer` 判（见 05 §2）。

canvas1 是「入队后由 worker 失败」，canvas2 把这个失败提前到提交前。

> 补充（2026-12-14）：**编辑期按 kind 的能力水位提示——是标注，不是第三级拒绝**。用户多配的槽位或生成参数，在编辑期即可按引用 kind 标注「当前模型不支持」，但照常写入、不丢用户意图；能力是否真的不支持仍只在提交期由 `generation` 硬判定，不把失败拖到 worker。
>
> | 环节 | 做什么 | 拒绝写入？ |
> | --- | --- | --- |
> | 编辑期（前端 / 只读 view） | 按引用 kind 的能力水位，把多配的槽位/生成参数标为「当前模型不支持」，原值保留 | 否 |
> | 写入时 | 静态枚举与类型校验（第一级） | 仅静态不合规时拒绝 |
> | 提交时 | `generation` 按模型能力硬校验（第二级） | 是（入队前返回） |
>
> 与上述两级机制共存：编辑期只做提示/标注，不设门禁——既不把「能力不支持」升级为写入拒绝，也不替代提交期硬校验；两级校验的时机与分工不变。

### 5.1 生成链：一份声明，两个消费端

**声明表是唯一真源，前端字段表是生成物。** 跨语言的"清单"不允许两边各写一份——两份清单之间没有编译器，
漂移只会表现为"前端能存、后端拒写"或反向，且每加一个类型要改两处。落地形状：

```text
modules/canvas/node（declarations + containerTypes）
        │  生成：UPDATE_NODE_DECLARATIONS=1 go test ./node -run TestDeclarationArtifactCurrent
        ▼
web/src/features/canvas/model/generated/node-declarations.json   （v2：type / container / fields[]，每条带 control）
        │  只读 import
        ▼
model/field-declarations.ts   （适配器：不再含任何 `path:` 字面量）
```

> **2026-12-17 裁决增补（参考/关联字段约束）**：生成物升 **v3**，只增不改——字段增 `ref` 块（来自 `node.Field.Ref *RefSpec`：`kind/accept/sources/roles/max/containerTarget`），类型增 `offers`（节点作为引用源可提供的槽位 Kind）。`references`（暴露 key）→ `slots` 既是普通声明字段（`Kind=json`、`Control=none`），又带 `ref` 约束；槽位内部四字段不进本表。生成命令、字节稳定规则、陈旧检查与 `declaration-mirror` 守卫沿用本节；前端 `slotDeclarationFor/offeredKindOfType` 只读生成物。完整裁决见 `docs/design/gen2/canvas-reference-constraint-module-2026-12-17.md`。

> **2026-12-23 补记（DEBT-CANVAS-AX-04 结项，提交 `6af9d0668`）**：`offers` 回归**单一语义**——「本类型作为引用源能提供什么槽位 Kind」。「本类型**自身**承不承载生成提交」是**另一条轴**，判据取自**同一张声明表**：该类型是否声明了模型选择字段（`optionsFrom=modelCatalog`）——不新建 kind 白名单 / 类型映射表。前端 `model-capability.ts` 的 `nodeTypeUsesModel` 取的是同一个事实，前后端不各立一份清单。**声明面未改 ⇒ 生成物字节一致 ⇒ 前端镜像零改动**；新增的声明自洽规则只加在装配期校验（`node.Check()`），不改字段表 / 容器表 / `offers` 登记。

| 环节 | 规则 |
| --- | --- |
| 真源 | 只在 `node` 包；`container` 取自 `containerTypes`，前端不靠"没有 `scopeId`"反推 |
| 生成物 | 只由生成命令写；v2 每条字段带 `control`；类型字典序、字段声明序、可选字段省略，同一份声明两次生成字节相同 |
| 陈旧检查 | `TestDeclarationArtifactCurrent` 逐字节比对，不一致即红——**改声明不重生成，CI 就红** |
| 禁手写 | `guard.mjs` 的 `declaration-mirror`：`field-declarations.ts` 必须 import 生成物，且文件内不得出现 `path: '`；`ui/` 与 `model/` 不得出现 `canvas.nodePanel.field.*` 这类 key→文案映射表，也不得出现 `key === '<声明字段名>'` 这类按字段名分派 |
| 语义校验 | `model/field-declarations.test.ts`：可创建类型都有非空表、容器无 `scopeId`、运行域只归 `program`、结构域不进 agent、enum 有值、`ratio` 必填、每字段 `control` 与 `Kind` 相容 |
| 控件相容 | 后端声明加载期校验（`TestControlCompatibility`）：`select/ratio↔enum`、`switch↔bool`、`text/longtext ⊆ string`、`number/stepper↔number`、`none` 不挑 `Kind`；错配即拒启动 |
| 标签文案 | 约定 `canvas.field.<key>`，由 `bun run i18n:gen` 对照声明生成并硬校验：声明字段缺标签 key 即红，运行时缺 key 显示裸 key |
| 未声明类型 | `convert` / `unknown` 显式空表：不猜字段，扁平 key 全进 `undeclared` 供观测 |

**新增一个节点类型，只有这一条顺序**（漏一步就红，不靠记忆）：

1. `node` 声明表加一张表（容器同时进 `containerTypes`，且表里不带 `scopeId`）；
2. 跑生成命令，提交 `node-declarations.json`；
3. 前端 `registry.ts` 加描述项（图标、默认尺寸、`createFields`、`acceptsSlotKinds`——**UI 策略不进声明**；**2026-12-17 裁决：`acceptsSlotKinds` 属领域合同，已收回 `node` 声明 / 生成物 v3 的 `ref` 块，registry 只留纯 UI 策略**，见 `docs/design/gen2/canvas-reference-constraint-module-2026-12-17.md` §6）；
4. `ui/nodes/<type>-node.tsx` 加内容体，`node-body.tsx` 加一行分派；
5. 文案 + 验收（`go test ./node ./write ./view ./read ./internal/archguard .`、`bun run typecheck/test/guard/build`）。

判据只有一句：**前端出现 `path:` 字面量、或出现第二份 key 列表，就是第二份清单**。
跨端清单的全量台账见 `docs/gen2/declaration-ledger.md`。

### 5.2 结论：不支持槽位级覆盖

- 槽位只有 `Kind` / `Label` / `Role` / `Source` 四个字段，**不带任何生成参数**。
- 生成参数（`ratio` / `size` / `duration` / `seed` / `model`…）只在节点上，一个节点一套值。
- 写请求若在槽位上携带生成参数，直接拒绝，不做合并、不做忽略。
- 快照只记录一套生效参数；`fingerprint` 对节点参数与 `ref1..N` 取值（归一规则见 `07`）。
- 将来某个模型确实提供按参考图粒度的控制（权重、裁剪、区域），以**具名字段**扩展（如 `slot.influence`），并在同批补快照与 `fingerprint` 规则；不引入通用覆盖表。

## 6. 版本与并发

- `canvas_nodes.version`：节点级单调版本，任何字段变更 +1。
- `canvas_fields.version`：字段级版本，用于观测与本地未确认保护，**不再作为同字段写入的拒绝条件**。
- 同一 `(nodeId, path)` 的多来源写入按服务端到达顺序覆盖（LWW）：后到者生效，回执返回实际生效的 `fieldVersion`；不合并、不拒绝、不回退。跨节点批量操作（整理、复制、删除 scope）用画布级 `revision` + 单事务。
- 结构操作仍要 CAS：`creates` 的 `opId` 幂等与节点 id 唯一、写入已软删节点返回 `entity_deleted`（不复活）、`scopeId` 归属移动受 frame/submap 互斥与不嵌套约束、运行态 `currentOutputId` 改指向不一致时只追加。

## 7. 删除与作用域

- 节点软删；字段行随节点软删，不物理清理。
- 删除 `frame` / `submap` 时，其 `scopeId` 下的子节点一并软删，不做自动上提；因为不嵌套，级联只有一层。
- 子节点不能跨 `scopeId` 移动后遗留旧归属；移动是一次字段写（`scopeId`），不是删除重建。
- 引用被删节点的槽位置为失效（见 03 §6），不静默丢弃。

## 8. 与 canvas1 的差异

| 项 | canvas1 | canvas2 |
| --- | --- | --- |
| 真源 | 文档 JSON + 字段行双份 | 只有字段行 |
| 写入 | operations / 整份保存 / 文档提交三路 | 一条字段写入路径 |
| prompt | `composerContent` / `prompt` / spec 三处 | 一个 `content.prompt`（草稿） |
| 生成设定 | `generationSpec` 被当快照读 | `settings.*`，明确是画布属性 |
| 运行态 | 34 个字段摊在 metadata | 独立分区，只读 |
| 行表 | `script` / `batch-table` | 不做 |
| 目录 | 无 | 一层 `scopeId`，不建模树 |
