# canvas 节点类型批次（2026-12-15）

本文件是本轮「把节点字段表从只有 text 扩到首批类型」的施工规格，**子代理以本文件为准**；
与 `docs/gen2/canvas2/02-node-model.md` 冲突时以该设计定稿为准，并回来修本文件。

## 1. 问题与裁决

现状（已核实）：

- `modules/canvas/node/node.go:263` 的 `declarations` 只有 `text`；`frame` / `submap` 只登记在 `containerTypes`，
  没有自己的字段表，所以 `write.checkShape` 直接以 `not_supported` 拒绝创建容器。
- `web/src/features/canvas/model/registry.ts:37` 的 `NODE_TYPE_REGISTRY` 只有 `text` 与 `image`；
  `image.generatable=true` 而生成提交一律 disabled —— 这是**假声明**：声明了"可生成"却没有任何提交路径。
- 前端 `field-declarations.ts` 其实已经写了 draw/image/video/audio/convert/frame/submap 的字段，
  但 `registry.ts` 没登记，所以这些类型在添加菜单里不存在。

用户裁决（2026-12-15）：

| 类型 | 本轮 |
| --- | --- |
| `text` | 已有，保持 |
| `draw`（绘图） | **做** |
| `image` / `video` / `audio` | **做**（生成提交仍不接，见 §6） |
| `markdown` | **撤销独立类型**（2026-12-15 用户追加裁决：Markdown 并入 `text`，由文本节点编辑/预览承担；已加的声明与注册表本阶段删除） |
| `frame`（背板）/ `submap`（子画布） | **做**：补字段表，能创建、能承担归属 |
| `convert`（转换） | 本轮不做（未在裁决清单内，保持未声明、菜单不出现） |
| `html` / `svg` / `panorama` | **明确不做**（用户口径；2026-12-15 文档中一度出现的"改判保留"为施工代理误写，已回滚，见 `13-canvas-gap-vs-gen2.md §3.1`） |
| `previs` 预演系 / `batchtable`(`batch-table`) / `script` 行表 | 明确不做（gen2 已退役，语义级退役，不测绘字段面） |

## 2. 后端字段表（唯一真源：`modules/canvas/node`）

域与形状沿用 `02-node-model.md §5`：`structural | content | setting | runtime`；`string | number | bool | enum | json`。

### 2.1 公共片段

**结构字段（非容器类型）**，Readers `[user]`，Writers `[user, program]`：

| key | path | kind |
| --- | --- | --- |
| `x` | `geometry.x` | number |
| `y` | `geometry.y` | number |
| `width` | `geometry.width` | number |
| `height` | `geometry.height` | number |
| `locked` | `structural.locked` | bool |
| `scopeId` | `structural.scopeId` | string |

**容器结构字段**（`frame` / `submap`）：同上但**不含 `scopeId`**。依据 `02 §4` 硬约束 2：
容器自身不带 `scopeId`，归属由子节点持有；容器互不归属、不嵌套。
（02 §4 类型表里"frame 可自持 scopeId / submap 必须持 scopeId"两处旧文字与本条冲突，
以硬约束为准，文档同批修正。）

**运行域字段**（仅 `image` / `video` / `audio`），Readers `[user, agent]`，Writers `[program]`：

| key | path | kind |
| --- | --- | --- |
| `status` | `runtime.status` | string |
| `progress` | `runtime.progress` | number |
| `error` | `runtime.error` | string |
| `lastTaskId` | `runtime.lastTaskId` | string |
| `outputs` | `runtime.outputs` | json |
| `currentOutputId` | `runtime.currentOutputId` | string |

`json` 是本轮新增的 kind：运行域容器字段（`outputs[]`）用数组表达，用 `string` 会二次编码。
`Field.Validate` 对 `json` 的要求：合法 JSON 且不是 `null`（删除仍只能走 `unset`）。

### 2.2 每类型字段表

`text`（保持现状，无设定/运行域）：

- `content` → `content.text`，content，string，Readers `[user, agent]`，Writers `[user, program, agent]`
- 非容器结构字段

`draw`：

- `drawing` → `content.drawing`，content，string（笔画 JSON 字符串，形状由前端定义），Readers/Writers 同上
- 非容器结构字段

`markdown`：

- `content` → `content.text`，content，string，Readers/Writers 同上
- 非容器结构字段

`frame`：

- `title` → `content.title`，content，string，Readers `[user, agent]`，Writers `[user, program, agent]`
- **容器结构字段**（无 `scopeId`）
- 无设定域、无运行域

`submap`：

- **容器结构字段**（无 `scopeId`）
- 无内容域（`checkTable` 要求表非空，结构字段已满足）
- 无设定域、无运行域

`image`：

- `prompt` → `content.prompt`，content，string，默认 `""`
- `count` → `content.count`，content，number，默认 `"1"`
- `model` → `settings.model`，setting，string（无枚举：模型目录属 generation/logicalmodel）
- `ratio` → `settings.ratio`，setting，enum `1:1 / 16:9 / 9:16 / 4:3 / 3:4`，默认 `"1:1"`，Required
- `size` → `settings.size`，setting，string
- `seed` → `settings.seed`，setting，number
- 非容器结构字段 + 运行域字段
- content/setting 的 Readers `[user, agent]`，Writers `[user, program, agent]`

`video`：

- `prompt`、`count`（同 image）
- `model`、`ratio`（同 image，Required）、`seed`
- `duration` → `settings.duration`，setting，number
- `size` → `settings.size`，setting，string
- 非容器结构字段 + 运行域字段

`audio`：

- `prompt`、`count`（同 image）
- `model`、`seed`、`duration`（无 `ratio` / `size`：不适用）
- 非容器结构字段 + 运行域字段

### 2.3 声明表自检（`node.Check` 增强）

现有规则全部保留（key/path 唯一、enum 必须有枚举、运行域只 program 写、结构字段默认不进 agent 面、
`scopeId` 存储路径全局唯一）。**新增三条交叉校验**，把"容器登记"和"字段表"绑死，防止本次这个 bug 复发：

1. `containerTypes` 里的每个类型都必须在 `declarations` 里有表；
2. 容器类型的表**不得**声明 `scopeId`；
3. 非容器类型的表**必须**声明 `scopeId`。

`IsContainer` 仍以 `containerTypes` 为权威（不改成"没有 scopeId 就是容器"，否则将来任何无归属字段的新类型会被静默当成容器）。

### 2.4 后端测试

- `node/node_test.go`：`Types()` 断言 8 个类型（字典序 `audio, draw, frame, image, markdown, submap, text, video`）；
  每类型 key↔path 断言；容器无 `scopeId`；运行域只在 image/video/audio；`ratio` 枚举与 Required；
  `TestUnknownTypeAndField` 把 `image` 换成 `html`；新增容器/`scopeId` 交叉校验的合成表拒绝用例。
- `write/write_test.go`：`TestCreateInitialFieldsValidated` 里"未声明类型"例子由 `image` 换成 `html`；
  新增：创建 `frame`（不带 scopeId）成功、创建 `frame` 时带 `scopeId` 字段 → `invalid_command`、
  `scopeId` 指向已建 frame 成功、`image` 创建带非法 `ratio` → `invalid_command`。
- `view/view_test.go`：`TestUnknownNodeTypeErrors` 的类型由 `image` 换成 `html`。
- `api/contracttest/run.go`：「未声明的节点类型不得出现在 creates 里」的探针类型由 `image` 换成 `html`
  （`image` 本批已支持），并保留原注释语义。

## 3. 前端字段声明与注册表

`web/src/features/canvas/model/field-declarations.ts` 与 §2 逐项对齐：

- `FieldKind` 增加 `'json'`；`outputs` 用 `json`。
- 运行域只保留在 `image` / `video` / `audio`；`draw` / `text` / `markdown` / `frame` / `submap` **移除运行域**。
- 运行域 `readers` 改为 `USER_AGENT`（`02 §2`：人和 Agent 只读）。
- 新增 `CONTAINER_STRUCTURAL_FIELDS`（无 `scopeId`），`frame` / `submap` 使用它。
- 新增 `markdown: structural + content`。
- `draw`：`drawing`；`frame`：`title`；`submap`：仅结构字段。
- `convert` / `unknown` 声明**本轮不动**（不可创建，只用于渲染远端数据）。
- 提供 `isContainerType(type)`：`declarationsFor(type)` 不含 `scopeId` 即容器（与 §2.3 同一条判据）。

`registry.ts` 目标形状：

```ts
export type NodeIconName =
  | 'text' | 'image' | 'video' | 'audio' | 'draw' | 'markdown' | 'frame' | 'submap' | 'unknown'
```

`NodeTypeDescriptor` **删除 `generatable`**（它是一份手写的假声明）。"要不要提示词面板"改为从字段声明派生：
`declarationsFor(type).some(f => f.key === 'prompt')`。`node-panel-overlay.tsx` 同批改用它。

| 类型 | 默认 W×H | 最小 W×H | 比例锁 | createFields | acceptsSlotKinds | editableContent |
| --- | --- | --- | --- | --- | --- | --- |
| `text` | 340×240 | 220×160 | never | `{ content: '' }` | `['text']` | true |
| `draw` | 440×300 | 220×160 | never | `{ drawing: '' }` | `['media.image']` | false |
| `image` | 720×405 | 420×236 | toggle | `{ prompt: '', count: 1 }` | `['character','media.image','text']` | false |
| `video` | 720×405 | 420×236 | always | `{ prompt: '', count: 1 }` | `['character','media.image','media.video','media.audio','text']` | false |
| `audio` | 360×140 | 240×120 | never | `{ prompt: '', count: 1 }` | `['character','text']` | false |
| `markdown` | 420×320 | 220×160 | never | `{ content: '' }` | `['text']` | true |
| `frame` | 760×520 | 220×160 | never | `{ title: '' }` | `[]` | false |
| `submap` | 920×360 | 640×260 | never | `{}` | `[]` | false |

`CREATABLE_NODE_TYPES` 顺序：`text, image, video, audio, draw, markdown, frame, submap`（与老添加菜单顺序一致，去掉不做的项）。

图标语义名 → lucide 图标（以 `bun run typecheck` 能解析为准）：`text: Type`、`image: Image`、`video: Video`、
`audio: Music`、`draw: PenTool`、`markdown: FileText`、`frame: Frame`、`submap: LayoutGrid`、`unknown: FileQuestion`。
图标映射收敛到 `ui/node-icon.ts` 一处（现在 `node-header.tsx`、`node-status-content.tsx`、`canvas-create-menu.tsx`
各有一份，必须合并，禁止第三份）。

`types.ts` 的 `KnownNodeType` 与 `document.ts` 的 `KNOWN_TYPES` 增补 `markdown`。

## 4. 前端节点内容体：一类型一文件 + 样式对齐旧项目

用户 2026-12-15 追加要求：**每个节点类型单独一个前端文件**，内容体样式与旧项目（`open-ai-canvas-pr3`，只读）
对齐。旧项目本身就是按类型分文件（`components/canvas/nodes/markdown-node.tsx`、`canvas-frame-node.tsx`、
`canvas-submap-node.tsx`、`canvas-node-media-content.tsx` 里的 Image/Video/Audio 三段），新仓库照此拆。

### 4.1 文件拆分

```text
web/src/features/canvas/ui/nodes/
├── node-body.tsx       # 唯一分派点：type → 内容体（一张表，不写三元链）
├── text-node.tsx       # 由 ui/text-node.tsx 迁入
├── markdown-node.tsx
├── drawing-node.tsx
├── image-node.tsx      # 由 ui/image-node.tsx 迁入并重写
├── video-node.tsx
├── audio-node.tsx
├── frame-node.tsx
├── submap-node.tsx
└── empty-state.tsx     # 空态原子（图标 + 文案），媒体三类与 markdown 共用，避免三份拷贝
```

- `canvas-node.tsx` 只保留"通用外壳 + 调度"：`text/draw/image/video/audio/markdown/unknown` 走通用外壳 +
  `node-body`；**`frame` / `submap` 早返回自己的外壳**（旧项目的容器是 `z-0` 容器 + 内部 36px 标题栏，
  没有外置标题，套通用外壳会多出一行标题、层级也不对）。
- 容器外壳要接同一组交互 props（拖拽、缩放、选中、双击开面板、右键），复用 `ui/resize-handles.tsx`，
  不复制一套手势逻辑。
- 统一 props：普通节点内容体 `{ node, onCommitField(key, value) }`；容器外壳 `{ node, childCount, selected,
  onPointerDown, onDoubleClick, onContextMenu, onResizeStart, onCommitField }`，交互全部透传，
  容器自己只画外壳与标题栏，不绑 `window` 监听、不做第二套拖拽/缩放。
- `unknown` 仍走 `NodeStatusContent`。
- 旧 `ui/text-node.tsx`、`ui/image-node.tsx` 迁走后删除，不留两份。

### 4.2 行为

| 类型 | 行为 |
| --- | --- |
| `text` | 现状（可编辑正文，草稿→提交） |
| `markdown` | **只读源码展示**（`whitespace-pre-wrap` + 等宽）；编辑走右侧面板的正文输入。不引渲染器、不手写 HTML 渲染 |
| `draw` | 最小手绘：SVG 折线 + 指针落笔；归一化坐标（0..1000）序列化成 JSON 存 `drawing`；笔画解析/序列化在 `model/drawing.ts`，指针逻辑在 `hooks/use-node-drawing.ts` |
| `image` / `video` / `audio` | 有 `currentOutputId` 显示"已有结果，媒体预览待接入"（G-05）；无则按类型空态。不联网、不拼 URL |
| `frame` | 容器外壳 + 36px 标题栏（标题可双击改，写 `title`）+ 右侧子节点数 + 虚线内容区 |
| `submap` | 容器外壳 + 36px 标题栏（`LayoutPanelTop` 图标 + 子节点数）+ 虚线内容区；本轮只做归属，不做折叠/嵌套 |

子节点数从**字段行**读：`node.fields['scopeId'] === 容器 id`（`CanvasNode.scopeId` 来自 wire，当前恒为 null）。
放在 `model/selectors.ts` 的 `selectScopeChildCount`，按 `document.nodes` 引用 memo。

`node-layer.tsx`：容器先渲染（`isContainerType` 为真），保证背板/子画布在普通节点之下。

### 4.3 样式对齐（旧项目事实 → 新仓库落法）

旧项目用 `CanvasTheme` 内联样式 + 全局 CSS 变量；新仓库只有一套 token（`web/src/styles.css`），
所以对齐的是**结构、尺寸、层级、留白、空态组合**，颜色一律走新 token，禁止硬编码色值（guard G12）。

**通用**

- 内容体填满节点（`h-full w-full`），不自己加边框/阴影：外壳只由 `canvas-node.tsx` 提供（容器除外）。
- 空态统一构图：`flex flex-col items-center justify-center gap-2|3`，图标 `opacity-30~40`，文案
  `text-caption`（媒体类 `text-body`），颜色 `text-node-muted`。
- 媒体内容 `object-contain`、圆角继承、不额外留白；文字与源码用 `font-mono`，行高 1.65。

**text**（旧 `TextContent`）

- `px-4 py-3`、等宽、`whitespace-pre-wrap`；旧 `pt-10` 是给旧标题栏预留，新仓库标题栏在节点外，不复制。
- placeholder 沿用现有 i18n 文案（`canvas.node.placeholder`），不新增硬编码中文。

**markdown**（旧 `nodes/markdown-node.tsx`）

- 有内容：`px-4 py-3`、`overflow-y-auto`、`whitespace-pre-wrap`、等宽、`text-node-text`。
- 空态：`FileText` 20px `opacity-60` + 文案"双击编辑 Markdown"。

**image**（旧 `EmptyImageContent` / `ImageContent`）

- 空态：56px（`size-14`）图标底座 `rounded-[var(--r-lg)]` + 图标 24px `opacity-30`；下方
  `text-[length:var(--fs-label)] tracking-[0.18em] opacity-50` 的"空图片节点"。
- 有结果：占满 + `object-contain`（不 render `<img>`，本轮只给"媒体预览待接入"）。

**video / audio**（旧 `EmptyMediaContent`）

- 空态：`Video` / `Music2` 28px `opacity-35` + "空视频节点" / "空音频节点"。
- 视频承载面 `bg-black`（旧视频容器黑底），音频同构但不加黑底。

**draw**（旧 `DrawingContent`）

- 底色 `bg-node` + 点阵：`radial-gradient(circle, var(--canvas-node-stroke) 1px, transparent 1px)` / 18px。
- 空态中央卡：40px（`size-10`）图标底座 + `Pencil` + "按住拖动开始画"；有笔画后隐藏。
- 底部信息条：`linear-gradient(to top, node-fill, transparent)` 覆盖 48px 高，左侧标题（12px semibold）+
  "已画 N 笔"（`--fs-label` muted），右侧 `Pencil` 14px `text-accent`。

**frame**（旧 `canvas-frame-node.tsx`）

- 外壳：`rounded-[var(--r-2xl)] border`，`bg-[var(--canvas-frame-fill)]`、`border-[var(--canvas-frame-stroke)]`，
  选中 `--canvas-frame-active-stroke`；旧 `--dock-radius` 是 14px，新仓库最近的 token 是 `--r-2xl`（16px），
  不为容器新增 token。
- 标题栏 36px：左侧 `Frame` 图标 + 标题（`text-sm` semibold，双击改）+ 右侧子节点数
  （`text-[length:var(--fs-label)] tabular-nums text-node-muted`）。
- 内容区：`inset-x-2 bottom-2 top-9`、`rounded-[var(--r-md)] border border-dashed border-[var(--canvas-frame-stroke)]`；
  空时居中 `--fs-label` muted 文案"空背板"。
- 旧项目的折叠 chevron 本轮**不画**（折叠未实现），在 `README`/交付说明里标注差异，不做 disabled 假按钮。

**submap**（旧 `canvas-submap-node.tsx` + `canvas-submap-node-header.tsx`）

- 外壳同 frame；标题栏在 frame 基础上多一个 `LayoutPanelTop` 14px `opacity-60`。
- 内容区同 frame 的虚线框；右侧子节点数文案"N 个节点"。
- 空态/说明文案"子画布内容待接入"。

### 4.4 其余装配改动

- `draw` 的指针逻辑放 `hooks/use-node-drawing.ts`，笔画解析/序列化放 `model/drawing.ts`（纯函数），
  `ui/nodes/drawing-node.tsx` 只渲染 SVG 与挂元素级指针回调（不得注册 `window` 监听）。
- `canvas-page.tsx` 的 `duplicateNode` 现在只复制 `content`，改为按声明复制所有 `user` 可写的
  内容/设定字段（跳过结构域与运行域），并沿用同一 geometry 偏移。
- `context-menu.tsx` 的"在此新建"由写死 `text | image` 改为遍历 `CREATABLE_NODE_TYPES`（文案/图标取注册表）。

## 5. 文案（`messages/zh-CN.ts` + `en-US.ts`，同批 `bun run i18n:gen`）

新增：`canvas.node.draw`、`.markdown`、`.video`、`.audio`、`.frame`、`.submap`；
空态 `canvas.node.empty.video`、`.audio`、`.draw`、`.markdown`、`.frame`、`.submap`；
字段标签 `canvas.nodePanel.field.drawing`、`.title`；
容器子节点数 `canvas.node.frame.children`（`{count} 个节点`）、`canvas.node.submap.children`；
`canvas.node.media.ready`（已有结果，媒体预览待接入）、`canvas.node.submap.pending`、
`canvas.node.draw.strokes`（`已画 {count} 笔`，绘图底部信息条）。
已有 `canvas.nodePanel.gap.generation` / `.gap.catalog` 继续作为生成未接入的唯一文案，不新增同义 key。

## 6. 明确不做（本轮边界）

- 不接生成提交（G-01）、模型目录（G-02）、资产/媒体预览（G-05）：`image/video/audio` 只是"字段 + 空态"，
  按钮保持 disabled 并以缺口文案说明；**不得**再出现 `generatable: true` 这类谎报。
- 不实现槽位/连线/提交（`slot` / `refs` / `edge` / `submission` 子包仍不存在），`acceptsSlotKinds` 只作注册表声明。
- 不做容器分组拖拽（拖 frame 不带动子节点）、不做折叠/展开、不做嵌套；`scopeId` 只做归属与级联删除。
- 不做 markdown 渲染器、不做富文本、不引依赖。
- 本批不动 `convert`（裁决不做）、`html`/`svg`/`panorama`（2026-12-15 改判保留，**进后续批次**，不是抛弃）、previs、行表类型。
  注意：`html` 目前是测试里的"未声明类型"探针（§5），一旦后续批次补上声明，这些探针要换一个新未声明类型。

## 7. 验收命令

后端（`modules/canvas`，禁 `go test ./...`）：

```text
go build ./...
go test ./node ./write ./view ./read ./internal/archguard .
UPDATE_NODE_DECLARATIONS=1 go test ./node -run TestDeclarationArtifactCurrent   # 只在改了声明表后跑，用于重生成
```

前端（`web`）：

```text
bun run i18n:gen
bun run typecheck
bun test
bun run guard
bun run build
```

## 8. 写域（并行施工不得越界）

| 域 | 范围 |
| --- | --- |
| 后端 | `modules/canvas/**` |
| 前端 model | `web/src/features/canvas/model/**`（含 model 测试） |
| 前端 ui/hooks/messages | `web/src/features/canvas/{ui,hooks,messages}/**`、`web/src/features/canvas/index.ts`、`web/src/i18n/generated/**`（仅由 i18n:gen 生成） |
| 集成者 | `docs/**`、最终验收、跨域修复 |
| 生成物 | `web/src/features/canvas/model/generated/node-declarations.json` **只由**后端生成命令写，前端不得手改 |

## 9. 声明收敛（B3）：后端声明 → 生成物 → 前端只读

问题：`field-declarations.ts` 与 `node.go` 两份手写清单，每加一个类型改两处，且没有守卫比对
（`13-canvas-gap-vs-gen2.md` B3）。本轮把它收敛成单向生成，Go 声明表是唯一真源。

### 9.1 生成器（落在测试里，零新包）

`modules/canvas/node/declgen_test.go`：

- `TestDeclarationArtifactCurrent`：把 `declarations` + `containerTypes` 序列化成稳定 JSON，
  与 `web/src/features/canvas/model/generated/node-declarations.json` **逐字节**比较；
  不一致即失败——**这条测试就是陈旧守卫**，改声明不重生成必红。
- 重生成：`UPDATE_NODE_DECLARATIONS=1 go test ./node -run TestDeclarationArtifactCurrent`。
- 稳定性：类型按字典序、字段按声明顺序、可选字段 `omitempty`、`json.MarshalIndent` 两空格；
  不得写入时间戳、版本号以外的环境信息，保证同一份声明两次生成字节相同。

### 9.2 生成物 schema（v1）

```json
{
  "version": 1,
  "types": [
    {
      "type": "image",
      "container": false,
      "fields": [
        {
          "key": "ratio",
          "path": "settings.ratio",
          "domain": "setting",
          "kind": "enum",
          "values": ["1:1", "16:9", "9:16", "4:3", "3:4"],
          "defaultValue": "1:1",
          "required": true,
          "readers": ["user", "agent"],
          "writers": ["user", "program", "agent"]
        }
      ]
    }
  ]
}
```

- `container` 来自后端 `containerTypes`（权威），前端不再用"没有 `scopeId`"反推。
- 只输出 `declarations` 里真实存在的类型（本轮 8 个：audio/draw/frame/image/markdown/submap/text/video）。

### 9.3 前端 `field-declarations.ts` 改为适配器

- `import artifact from './generated/node-declarations.json'`，按 `Record<NodeType, readonly FieldDeclaration[]>`
  填充；`convert` / `unknown` 显式 `[]`——未声明类型不猜字段，扁平 key 全进 `groupFieldsByDomain` 的
  `undeclared` 供观测。
- 删除 `STRUCTURAL_FIELDS` / `CONTAINER_STRUCTURAL_FIELDS` / `RUNTIME_FIELDS` / 各类型常量；
  **保留全部导出函数签名**（`declarationsFor` / `isContainerType` / `findDeclaration` / `isKnownField` /
  `writableKeys` / `isWritableField` / `groupFieldsByDomain` / `createFieldDefaults` / `resolveDefault`）。
- `isContainerType` 改为读生成物的 `container`，不再从字段反推。
- 文件头注释改写：本文件是**适配器**，清单来自 `modules/canvas/node` 的声明表；禁止手写第二份。

### 9.4 守卫

| 位置 | 检查 |
| --- | --- |
| Go `node/declgen_test.go` | 生成物与声明表不一致 → 红（陈旧检查） |
| `web/scripts/guard.mjs` 新增 `declaration-mirror` | `field-declarations.ts` 必须 import `./generated/node-declarations.json`，且文件内不得出现 `path: '` 字面量——出现即说明又手写了清单 |
| `bun test` 新增 `model/field-declarations.test.ts` | 语义检查见 §9.5 |

### 9.5 语义检查（`model/field-declarations.test.ts`）

- 8 个可创建类型都有非空表；`CREATABLE_NODE_TYPES ⊆ 生成物类型`。
- 容器（`frame`/`submap`）`container=true` 且无 `scopeId`；其余类型有 `scopeId`。
- 运行域只出现在 `image`/`video`/`audio`；`writers === ['program']`；`readers` 含 `user` 与 `agent`。
- 结构域 `writers` 不含 `agent`。
- 每类型 `key` 唯一、`path` 唯一；`enum` 必须有 `values`；`image`/`video` 的 `ratio` 为 `required`。
- 生成物类型集合 ⊆ `KNOWN_TYPES`（`model/document.ts`）。

### 9.6 残余（登记为债，不假装收敛）

- `outputs[]` 元素 schema 仍未定：`kind=json` 只保证"合法 JSON 且非 null"（见 D-CANVAS-07）。
- `KnownNodeType` 联合与 `KNOWN_TYPES` 仍手写（类型层合同，不是字段清单，见 D-CANVAS-09）。

## 10. 债务登记（本轮已知差异）

口径按 `AGENTS.md §10`：ID / 证据 / 根因 / 归属 / 影响 / 临时方案 / 门禁 / 退出条件。
门禁"硬"= 触及安全边界、归属、幂等、账本；本轮全部为**软门禁**（不阻断 CI），但必须在实现处留注释指向本表。

| ID | 债务 | 证据 | 根因 | 归属 | 影响 | 临时方案 | 门禁 | 退出条件 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| **D-CANVAS-01** | frame/submap 折叠（collapse + 折叠预览）未实现 | `ui/nodes/frame-node.tsx`、`submap-node.tsx`；旧 `canvas-frame-node.tsx:233-246` | 本轮只做字段表与创建，折叠是独立交互态，且需要 `frame.collapsed` 声明 | canvas 前端 | 大背板无法收拢，节点多时遮挡 | 不画 disabled 假按钮；靠缩放/移出替代 | 软 | 后端声明 `frame.collapsed` / `submap.collapsed`，前端接折叠预览 |
| **D-CANVAS-02** | 媒体预览/播放未接（G-05） | `ui/nodes/image-node.tsx`、`video-node.tsx`、`audio-node.tsx` 只显示 `canvas.node.media.ready` | 资产端口与播放器未接 | canvas 前端 + assets | 有结果也看不到画面/听不到声音 | 显示"已有结果，媒体预览待接入" | 软 | assets 签发 URL + 播放器组件接入 |
| **D-CANVAS-03** | ~~markdown 不渲染，只显示源码~~ **已关闭 2026-12-15**：`markdown` 类型撤销，Markdown 并入 `text.content`；`lib/markdown.ts` 受限解析 + `ui/nodes/markdown-preview.tsx` 输出 React 元素（无 `dangerouslySetInnerHTML`），节点非编辑态渲染预览、面板内可切源码/预览 | `lib/markdown.ts`、`ui/nodes/markdown-preview.tsx`、`ui/nodes/text-node.tsx` | 原根因是不引渲染器也不想手写 HTML 渲染 | canvas 前端 | — | 已关闭 | 后续子集扩展见 D-CANVAS-10 |
| **D-CANVAS-04** | 视频承载面不用黑底（旧 `bg-black`，新 `--canvas-node-fill`） | `ui/nodes/video-node.tsx` | 不为单类型新增 token | canvas 前端 | 视觉与旧项目有差 | 沿用节点底色 | 软 | 设计确认保留，或新增 `--canvas-media-backdrop` token |
| **D-CANVAS-05** | 绘图仅自研 SVG 折线：无图形编辑、无多页、无导出；旧项目用 excalidraw/tldraw | `model/drawing.ts`、`ui/nodes/drawing-node.tsx`；旧 `canvas-drawing-editor-*.tsx` | 本轮只要"能画能存" | canvas 前端 | 复杂手绘/逐笔编辑做不了 | 归一化坐标 + 单色笔 | 软 | 绘图编辑器批次；届时 `drawing` JSON 形状要版本化 |
| **D-CANVAS-06** | 没有"移入背板/子画布"入口，`scopeId` 只能由 API/agent 写，UI 子节点数恒 0 | `ui/nodes/frame-node.tsx`；`selectScopeChildCount` | 规格只要求归属能力，分组拖拽明确不做 | canvas 前端 | 容器看起来是空盒子 | 归属与级联删除已可用 | 软 | 拖拽归组或右键"移入背板"，并定义撤销语义 |
| **D-CANVAS-07** | `outputs[]` 元素 schema 未定（`kind=json` 只保证合法 JSON） | `node/node.go`（runtime.outputs）；`13 §3` R1 | task/assets 合同未到 | 后端 + assets | 运行态结果形状无法校验 | 只做"合法 JSON 且非 null" | 软 | task/assets 接入时定 `assetId + version + 参数快照` 并加校验 |
| **D-CANVAS-08** | `convert` 未声明（用户裁决不做），远端若下发 convert 节点内容体为空态 | `node/node.go` declarations；`ui/nodes/node-body.tsx` | 本轮裁决清单不含 convert | 后端 + 前端 | 老数据里的转换节点不可用 | 空态 + 未知类型兜底 | 软 | 需要媒体转换时按 §2 补表（含 `conversion` 内容字段与运行域） |
| **D-CANVAS-09** | 前端 `KnownNodeType` 联合与 `KNOWN_TYPES` 仍手写，加类型要改两处（字段表已收敛，类型层未收敛） | `model/types.ts`、`model/document.ts` | 生成物只覆盖字段，不导出类型联合 | 前端 model | 新类型漏改一处则解析回落 `unknown` | 语义测试断言生成物类型 ⊆ `KNOWN_TYPES` | 软 | 生成物附带类型清单，`NodeType` 从生成物派生 |
| **D-CANVAS-10** | Markdown 受限渲染子集不含表格、任务框、内联 HTML；代码块高亮也没有（单色） | `lib/markdown.ts`、`ui/nodes/markdown-preview.tsx` | 自研窄子集按老节点实际用法裁剪，不引 streamdown（四问结论见 `recon/2026-12-15-node-chrome/A-text-markdown.md` §3.2） | canvas 前端 | 用户写表格/任务框会退化为纯文本 | 子集外的语法按纯文本渲染，不报错、不吞内容 | 软 | 出现真实用例后按语法逐项扩子集（每项补正例/负例），代码高亮另立条目 |