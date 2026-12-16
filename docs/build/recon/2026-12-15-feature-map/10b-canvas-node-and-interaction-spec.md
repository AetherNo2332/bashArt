# 老画布节点类型规格 + 交互规则规格（只读侦察，2026-12-15）

> 侦察对象：老仓库 `F:\Trae projects\open-ai-canvas-pr3`（只读）。新框架落点：`modules/canvas/node` 声明表、`features/canvas/model` 注册表。本文只写"在新框架该长成什么样"，不写迁移/兼容建议。
> 证据口径：每条结论带 `file:line`；查不到写"未验证"。数字只作观测，不作结构判据。
> 收窄范围：行表/分镜脚本类（`script`、`batch-table`）与 previs 预演系**不测绘字段、尺寸与交互**，只在 §2.4 留一行式退役条目。

## 1. 范围与边界

### 1.1 已读（canvas 前端内核）

| 域 | 文件 |
| --- | --- |
| 类型枚举与节点数据形状 | `web/src/types/canvas.ts` |
| 能力 manifest 投影（默认尺寸/输入类别/连线策略） | `web/src/lib/canvas/canvas-node-spec.generated.json`、`web/src/lib/canvas/canvas-node-spec.ts` |
| 节点注册表机制与内置 trait | `web/src/lib/canvas/node-registry/definitions/builtin-nodes.tsx`、`node-registry.ts`、`node-definition.ts` |
| 节点默认标题/初始 metadata 种子 | `web/src/constant/canvas.ts` |
| 内容分派与四态渲染 | `web/src/components/canvas/canvas-node-content.tsx`、`canvas-node-media-content.tsx`、`canvas-node-status-content.tsx`、`canvas-node.tsx` |
| 工具注册表 | `web/src/lib/canvas/tool-registry/`（`tool-definition.ts`、`tool-registry.ts`、`definitions/{main-toolbar,add-node-menu-tools,selection-toolbar-tools,node-hover-tools}.tsx`） |
| 交互控制器 | `web/src/pages/canvas/use-canvas-viewport-controller.ts`、`use-canvas-selection-controller.ts`、`use-canvas-connection-controller.ts`、`use-canvas-keyboard.ts`、`use-canvas-upload.ts` |
| 视图与连线组件 | `web/src/components/canvas/canvas-viewport.tsx`、`canvas-connections.tsx`、`canvas-mini-map.tsx`、`canvas-zoom-controls.tsx`、`canvas-context-menu.tsx` |
| 纯函数规则 | `web/src/lib/canvas/canvas-viewport.ts`、`canvas-live-viewport.ts`、`canvas-selection.ts`、`canvas-connection-policy.ts`、`canvas-connection-hit.ts`、`node-resize-geometry.ts`、`use-canvas-node-resize.ts`、`canvas-node-size.ts` |
| 生成合同 | `web/src/lib/canvas/generation-contract.generated.ts`、`canvas-project-domain.ts`（切模型规则） |

### 1.2 明确不读 / 不做

- `drama` / `shortplay` / `ecommerce` / `workbench` / `admin` / `agent` 域：不读、不出规格；跨域动作（采用到短剧、同步短剧版本、项目剪辑时间线等）不写入工具表与交互断言。
- 行表/分镜脚本类：`script`（分镜脚本表）、`batch-table`（批量创作表/电商批量换装表）；previs 预演系（白膜/深度/法线/世界场景、预演台、`previsSceneId/ShotId` 等）。字段面、尺寸、交互、PRD 条目一律不展开，见 §2.4。
- 后端 `backend/internal/canvas*`：本文不测绘，仅在需要合同字段时引用前端类型。
- 外观像素、配色、动效时长：不重复测绘（见 `old-canvas-frontend-recon-2026-12-14.md`）。

---

## 2. 节点类型全集表（与代码枚举逐项对齐）

### 2.1 枚举事实

- `CanvasNodeType` 枚举共 **14 个**值，定义于 `types/canvas.ts:28-42`：`image / text / drawing / script / video / audio / frame / markdown / svg / html / panorama / media-conversion / batch-table / submap`。其中 `script`、`batch-table` 属 §2.4 退役类，本表只列其余 12 个在测类型。
- `canvas-node-spec.generated.json:46-63` 另有一条 `character`（角色卡，264×352），**它不在枚举里**：`character` 是挂在文本/图片节点上的 `workflowKind` variant，`builtin-nodes.tsx:31` 显式登记为"有意回落"，不是独立持久化类型。
- `CanvasNodeStatus = "idle" | "success" | "loading" | "error"`：`types/canvas.ts:53`。
- 默认尺寸/标签/输入类别/连线策略的唯一真源是 manifest 生成物 `canvas-node-spec.generated.json`；常量层经小表门面 `canvas-node-spec.ts:57-70` 读取，缺条目直接抛错（`constant/canvas.ts:22-27`）。
- 拉伸下限与锁比例来自注册表 trait（`builtin-nodes.tsx:70-179`），运行时经 `node-registry.ts:79-126` 读取。

### 2.2 在测类型规格表

> 尺寸单位：画布世界像素。"可生成"= 注册表声明了 `generationMode`（`node-registry.ts:105-107`）。"槽位/参考位"= 该类型可作为上游被连线/引用，或自身接受输入。字段列只列本类型专属字段，通用字段见 §2.3。

| # | 类型 id（枚举值） | 中文名/用途 | 可生成 | 默认尺寸 W×H | 最小尺寸 W×H | 锁比例 | 槽位/参考位（manifest acceptedInputKinds / 计数） | 内容渲染组件 | 关键可编辑字段（来源行号） |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | `image` | 图片：AI 生成或上传的静态图 | 是（image） | 720×405（`generated.json:122-125`） | 420×236 媒体下限；`freeResize` 时 80×80（`canvas-node-size.ts:5`、`node-registry.ts:84-89`） | 是，且 = `!metadata.freeResize`（`builtin-nodes.tsx:74`） | 可被引用；接受 `character/image/text`（`generated.json:133-137`） | `ImageNodeContent`（`canvas-node-content.tsx:187`） | `content`/`storageKey`/`previewContent`(395-396)、`naturalWidth/Height`(447-448)、`bytes`/`mimeType`(508-509)、`prompt`(413)、`freeResize`(449)、`imageSizeSource`(443)、`count`(444)、`referenceNodeIds`(539) |
| 2 | `text` | 文本：提示词/正文/角色引用载体 | 是（text） | 340×240（`generated.json:259-262`） | 220×160 非媒体下限（`builtin-nodes.tsx:12,82`） | 否（无 trait，`node-registry.ts:92-94`） | 作为文本输入被上游引用；不接受输入（`generated.json:268-271`） | `TextContent`（`canvas-node-content.tsx:185,256-300`） | `content`(395)、`richText`(411)、`prompt`(413)、`fontSize`(428)、`textCount`(445)、`workflowKind`(519)、`characterAssetId`(551) |
| 3 | `drawing` | 绘图：画布内手绘板产出，素材按图片计 | 否（无 generationMode，`builtin-nodes.tsx:88-95`） | 440×300（`generated.json:67-69`） | 220×160（`builtin-nodes.tsx:90`） | 否 | 产出图片素材；不参与连线（`generated.json:73-79`） | `DrawingContent`（`canvas-node-content.tsx:190,198-254`） | `drawingId`(679)、`drawingRevision`(681)、`drawingPreviewUrl`(684)、`drawingShapeCount`(685) |
| 4 | `video` | 视频：AI 生成或上传视频 | 是（video） | 720×405（`generated.json:277-280`） | 420×236（`builtin-nodes.tsx:112`） | 是，恒等比例（`builtin-nodes.tsx:113`） | 可被引用；接受 `audio/character/image/text/video`（`generated.json:288-294`） | `VideoNodeContent`（`canvas-node-content.tsx:188`） | `content`/`storageKey`、`durationMs`(510)、`naturalWidth/Height`、`bytes`/`mimeType`、`subtitleEntries`(639)、`referenceNodeIds` |
| 5 | `audio` | 音频：配音/音效 | 是（audio） | 340×120（`generated.json:7-10`） | 220×160（`builtin-nodes.tsx:121`） | 否 | 可被引用；接受 `character/text`，`maxInputCount=1`（`generated.json:18-23`） | `AudioNodeContent`（`canvas-node-content.tsx:189`） | `content`/`storageKey`、`durationMs`、`bytes`/`mimeType`、`referenceNodeIds` |
| 6 | `frame` | 背板：视觉容器/分组（含文件夹变体），非素材、不参与计数 | 否 | 760×520（`generated.json:84-87`） | 220×160（`builtin-nodes.tsx:131`） | 否 | 不参与连线（`generated.json:90-97`） | `UnknownNodeContent` 兜底（`canvas-node-content.tsx:191`）；子级经 `scopeId`/`parentId` 归属（`types/canvas.ts:738,740`） | `frame:{collapsed,expandedWidth,expandedHeight}`（`constant/canvas.ts:85`）、`collapsed`(545) |
| 7 | `markdown` | Markdown 展示节点：渲染源码，按文本计 | 否（`builtin-nodes.tsx:142`） | 420×320（`generated.json:144-147`） | 220×160（`builtin-nodes.tsx:137`） | 否 | 不被引用；不接受输入（`generated.json:150-157`） | `MarkdownNodeContent`（`canvas-node-content.tsx:192`） | `content`(395) |
| 8 | `svg` | SVG 展示节点：源码按文本计 | 否 | 420×320（`generated.json:239-242`） | 220×160（`builtin-nodes.tsx:146`） | 否 | 接受 `text` 输入（`generated.json:250-253`） | `SvgNodeContent`（`canvas-node-content.tsx:193`） | `content`(395) |
| 9 | `html` | HTML 展示节点 | 否 | 520×380（`generated.json:102-105`） | 220×160（`builtin-nodes.tsx:155`） | 否 | 接受 `text` 输入（`generated.json:113-116`） | `HtmlNodeContent`（`canvas-node-content.tsx:194`） | `content`(395) |
| 10 | `panorama` | 全景查看器：消费上游图片，自身不作为素材被引用 | 否 | 520×300（`generated.json:183-186`） | 420×236（`builtin-nodes.tsx:161`） | 否 | 接受 `image`，`maxInputCount=1`（`generated.json:194-198`） | `PanoramaNodeContent`（`canvas-node-content.tsx:195`） | `content`/`storageKey`、`naturalWidth/Height` |
| 11 | `media-conversion` | 转换：非生成类媒体处理（试穿/转格式等） | 否（`builtin-nodes.tsx:167-178`） | 480×460（`generated.json:162-165`） | 400×360（`builtin-nodes.tsx:169`） | 否 | 只接受 `image/video`，`maxInputCount=1`（`generated.json:173-178`） | `MediaConversionNodeContent`（`canvas-node-content.tsx:98`） | `mediaConversion:{status,outputKind,resultStorageKey,...}`(643) |
| 12 | `submap` | 子画布：嵌套容器，折叠/展开 | 否 | 920×360（`generated.json:221-224`） | 640×260（`builtin-nodes.tsx:98`） | 否 | 不参与连线（`generated.json:227-234`） | 自定义 `renderNodeContent`；`showOutputConnection=false`（`builtin-nodes.tsx:100`） | `collapsed`(545；初始种子 `constant/canvas.ts:61`)、`scopeId`/`parentId`(738,740) |

补充事实：

- **媒体尺寸上下限**：`MEDIA_NODE_MIN_SIZE = 420×236`；`IMAGE_NODE_MAX_SIZE = VIDEO_NODE_MAX_SIZE = 720×520`（`canvas-node-size.ts:5-7`）。上传/生成后按此区间适配（`canvas-node-size.ts:26,29,145-146`）。
- **文件夹不是独立类型**：`frame` 节点的变体，经 `isCanvasFolderNode` 判定（`canvas-context-menu.tsx:41,195`）；菜单项 `folder` 是命令 id，不是节点枚举值（`add-node-menu-tools.tsx:21`）。
- **自定义渲染判定**（`canvas-node-content.tsx:60-68`）：除退役类外，带 `previsSceneId`、`workflowKind="character"` 且有 `characterAssetId`、`workflowKind="story_input"`（非编辑态）、`workflowKind="styleboard"`（无 content）走外部注入的 `renderNodeContent`。
- **插件节点**：manifest 之外由 `registerPluginCanvasNodes` 注册（`node-registry.ts:29-31`），内容走 `PluginCanvasNodeContent`（`canvas-node-content.tsx:103-104,153-177`）。
- **上传接受类型**：图片目标 `image/*`、视频目标 `video/*`、音频目标 `audio/*,.mp3,.wav`、文本目标 `text/plain,text/markdown,.txt,.md,.markdown`；无目标时回落全量 `image/*,video/*,audio/*,.mp3,.wav,text/plain,text/markdown,.txt,.md,.markdown`（`use-canvas-upload.ts:527-536`；回落常量 `canvas-file-upload.ts:5`）。

### 2.3 通用节点字段（跨类型，`types/canvas.ts`）

| 字段 | 类型/含义 | 行号 |
| --- | --- | --- |
| `id` / `type` / `title` | 标识、枚举类型、显示标题 | `729-733` |
| `position: {x,y}` / `width` / `height` | 结构几何字段 | `735-737` |
| `parentId` / `scopeId` | 背板/子画布归属；一个节点最多一个 `scopeId` | `738,740` |
| `metadata.status` | 四态：idle/success/loading/error | `418`（类型 `53`） |
| `metadata.locked` | 锁定位置与尺寸；锁定后不可拖拽/缩放 | `422`；拖拽豁免 `use-canvas-selection-controller.ts:200-204`；缩放豁免 `use-canvas-node-resize.ts:12,20` |
| `metadata.content` / `storageKey` / `previewContent` | 资源正文/存储键/预览图 | `395-396,507` |
| `metadata.prompt` / `richText` | 提示词 / 富文本 | `413,411` |
| `metadata.referenceNodeIds` | 旧版媒体参考节点 id 列表；另有 `referenceTextNodeIds`（文本参考）、`derivedFromNodeIds`（派生血缘） | `539,541,543` |
| `metadata.inputBindings: ReferenceBinding[]` | 归一后的参考绑定（新合同口径） | `371` |
| `metadata.workflowKind` | 用途变体：free/script/story_input/character/scene/storyboard/shot/final/styleboard/reference_set/reference_video/action_board | `519`；类型 `67` |
| `metadata.fileUpload` | 上传态 `uploading | error`（区别于生成态） | `420` |
| 连线 `relation` / `storyboardRowId` | 分镜/批次产物归属，挂在 `CanvasConnection` 上，不在节点 metadata | `types/canvas.ts:752-753` |

### 2.4 退役 / 不做清单（一行式，不展开字段与交互）

| 退役类 | 语义级退役说明 | 证据 |
| --- | --- | --- |
| `script`（分镜脚本表） | 行表式分镜工作台，含行表编排、分镜产物归属；新框架首批不做行表节点，其语义后续由创作域编排承接 | `types/canvas.ts:32`；`generated.json:201-218`；`builtin-nodes.tsx:102-109` |
| `batch-table`（批量创作表） | 行表式批量生成编排（参考列/行/并发）；新框架首批不做，批量编排不进画布节点 | `types/canvas.ts:41`；`generated.json:26-45`；`builtin-nodes.tsx:166` |
| previs 预演系 | 世界引擎/导演工作台 3D：白膜/深度/法线/世界场景、预演台及 `previsSceneId/ShotId` 等挂接字段；`web/src/lib/canvas/previs/**` 46 个文件实测存在，新框架不做 | `add-node-menu-tools.tsx:28`；`types/canvas.ts:630-631`；目录 `web/src/lib/canvas/previs/` |

---

## 3. 生成相关字段规格

### 3.1 合同形状（`generation-contract.generated.ts`）

- **`GenerationSettings`**（`34-42`）：`{ version, mode: "image"|"video"|"audio", prompt, modelSelection?, options, referenceBindings, textInputMode }`。
  - `textInputMode: "prompt-only" | "append-sources"`（`41`）。
  - **合同无 seed（种子）字段**：全文检索 `seed` 无命中；种子不在节点生成合同内。
- **`ModelSelection`**（`5`）：逻辑模型 `{kind:"logical", logicalModelId}` 或渠道模型 `{kind:"channel", channelId, modelKey}`，二选一不混用。
- **`Options`**（`7-21`）：`size / imageResolution / imageParameters / quality / transparentBackground / durationSeconds / resolution / generateAudio / watermark / audioVoice / audioFormat / audioSpeed / audioInstructions`。
  - 图片：`size`（宽高比）、`imageResolution`、`imageParameters`、`quality`、`transparentBackground`。
  - 视频：`durationSeconds`、`resolution`、`generateAudio`。
  - 音频：`audioVoice`、`audioFormat`、`audioSpeed`、`audioInstructions`；`watermark` 通用。
- **`ReferenceBinding`**（`23-32`）：`{ id, nodeId?, resourceId?, transientId?, mediaType: image|video|audio|text, role: reference|source-text|first-frame|last-frame|mask, order, resolution: latest|snapshot }`。
  - 角色：`reference` 参考、`source-text` 源文本、`first-frame` 首帧、`last-frame` 尾帧、`mask` 遮罩。
  - `resolution`：`latest` 取最新 / `snapshot` 钉版本。

### 3.2 旧版节点 metadata 上的生成参数（兼容读取口径）

- 模型：`metadata.model`；尺寸/比例 `size`；质量 `quality`；时长 `seconds`；视频质量 `vquality`；`imageSizeSource: "user"|"default"|"reference"`（`types/canvas.ts:443`）；拆单数 `count`（`444`）；文本条数 `textCount`（`445`）。
- 旧参数经 `readNodeGenerationSettings` / `resolveGenerationSelection` 归一到合同（`canvas-connection-policy.ts:3,62-63`）。
- 内容/素材元数据：`naturalWidth/naturalHeight`(447-448)、`durationMs`(510)、`bytes`/`mimeType`(508-509)、`subtitleEntries`(639)。

### 3.3 默认值怎么来

- 节点创建时的初始 metadata 种子在 `constant/canvas.ts:46-121`：媒体类 `{content:"",status:"idle"}`；文本追加 `fontSize:14`；绘图 `status:"success"`；背板/子画布/转换各有专属种子。
- 节点未显式设置的参数，在 build 配置时按"**节点优先、全局兜底**"合并（`canvas-project-domain.ts:265` 注释；`110,117` 同步逻辑）。
- 合同上限：`nodeTitle 240 / prompt 16000 / canvasOperations 20`（`generation-contract.generated.ts:3`）。

### 3.4 切模型保留 / 回退规则

- **切模型即清空旧模型专属档位**：模型标识变化时，下列参数在节点级重置为 `undefined`，回落全局配置；同批显式传入的 patch 仍优先（`canvas-project-domain.ts:294-303`）。
- 重置清单 `NODE_MODEL_GENERATION_PARAMS`（`267-280`）：`size, imageSizeSource, quality, transparentBackground, seconds, vquality, generateAudio, watermark, audioVoice, audioFormat, audioSpeed, audioInstructions`。
- **`count`（拆单数）刻意不在重置清单**：它是画布系统行为，与模型能力无关，切模型不清（`canvas-project-domain.ts:266`）。
- 选 `size` 且节点还没有产物、且未手动改过尺寸时，按宽高比反算节点框并居中（`canvas-project-domain.ts:287-289`）；已有 `content` 或 `manualSize` 则不改框。
- 连线校验也按"当前路由到的兼容模型"判容量，不用模型组里不支持参考的成员把节点挡掉（`canvas-connection-policy.ts:49-67,98-103`）。

### 3.5 新框架落点

- 字段声明表（`modules/canvas/node`）：每类型声明 `generationMode`、`options` 字段集、接受的 `referenceBindings.role`/`mediaType`；模型档位参数不进域内自算。
- `features/canvas/model`：合同类型与 `ModelSelection`/`ReferenceBinding` 的派生只读；节点 patch 应用与切模型清空规则由写面统一执行，面板不另写一份参数表。

---

## 4. 工具注册表规格

### 4.1 注册表机制

- 工具栏标识 `ToolbarId = "main" | "selection" | "node-hover" | "add-node-menu"`（`tool-definition.ts:9`）。
- 工具条目 `ToolDefinition`：`id / toolbar / category / label / icon / defaultVisible / defaultOrder / nodeToolbar / active / disabled / danger / expands / switchGroup / applicable / run`（`tool-definition.ts:166-201`）。
- 分类 `ToolCategory`：`navigation | history | create | appearance | selection | layout | arrange | danger | node-state | resource`（`tool-definition.ts:14`）；分类边界自动插入分隔符，danger 隔离渲染（`tool-registry.ts:123-136`）。
- 注册与解析：`registerToolbarTools`（同名 id 覆盖）、`getToolbarTools` 按 `defaultOrder` 升序、`resolveToolbarTools` 先过 `applicable` 再过用户显隐/排序（`tool-registry.ts:15-23,35-38,90-103`）。
- 添加菜单命令 `AddNodeMenuCommand`：`section: "node" | "workflow" | "project" | "resource"`（`tool-definition.ts:204-214`）；插件节点按需并入（`tool-registry.ts:49-65,115-117`）。
- 回调聚合 `ToolbarHandlers`：主工具条 / 多选条 / 节点悬停条全部经 `ctx.handlers.onXxx` 访问（`tool-definition.ts:17-108`）。

### 4.2 主工具条（`main`，`main-toolbar-tools.tsx`）

| 顺序 | id | 分类 | 触发动作 | 生效条件 | 行号 |
| --- | --- | --- | --- | --- | --- |
| 10 | `tool-canvas-mode` | navigation | 区域选择 / 抓手分段切换（switchGroup） | 常显 | `13-27` |
| 30 | `tool-undo` | history | 撤销 | `canUndo` 为真才可用 | `29-38` |
| 40 | `tool-redo` | history | 重做 | `canRedo` 为真才可用 | `40-49` |
| 50 | `tool-add` | create | 展开添加节点面板（expands） | 常显 | `51-61` |
| 60 | `tool-assets` | resource | 打开素材库 | 未关联项目（`!isProjectLinked`） | `63-72` |
| 62 | `tool-pose-library` | resource | 打开姿势库 | 提供了 `onOpenPoseLibrary` | `74-83` |
| 70 | `tool-style` | appearance | 展开画布外观面板 | 常显 | `85-95` |
| 80 | `tool-settings` | appearance | 展开工具栏设置 | 常显 | `97-107` |
| 90 | `tool-delete` | danger | 删除选中（N 个节点） | `selectedCount > 0` | `109-119` |
| 100 | `tool-clear` | danger | 清空画布 | 常显 | `121-130` |
| 65 | `tool-workspace` | navigation | 打开工作区 | 提供了 `onOpenWorkspace` | `12` |

### 4.3 添加节点菜单（`add-node-menu`，`add-node-menu-tools.tsx`）

| 顺序 | 命令 id / 类型 | 分区 | 触发动作 | 生效条件 | 行号 |
| --- | --- | --- | --- | --- | --- |
| 10 | `style` | project | 打开项目画风 | 未关联项目 | `14` |
| 10 | `Text` | node | 新建文本节点 | 常显 | `16` |
| 20 | `Drawing` | node | 新建绘图节点 | 常显 | `17` |
| 35 | `Submap` | node | 经 `onAddExtensionNode` 新建子画布 | 常显 | `19` |
| 40 | `Frame` | node | 新建背板 | 非 simple 模式 | `20` |
| 45 | `folder` | node | 新建文件夹（frame 变体） | 常显 | `21` |
| 50 | `Image` | node | 新建图片节点 | 常显 | `22` |
| 55 | `project-character` | node | 打开项目角色卡选择 | 常显 | `23` |
| 60 | `Video` | node | 新建视频节点 | 常显 | `24` |
| 65 | `MediaConversion`（badge 本地） | node | 经扩展入口新建转换节点 | 常显 | `26` |
| 80 | `Audio` | node | 新建音频节点 | 非 simple 模式 | `29` |
| 10 | `upload` | resource | 上传文件 | 常显 | `31` |
| 30 | `assets` | resource | 从素材库插入 | 未关联项目 | `32` |
| 35 | `pose-library` | resource | 姿势库 | 提供回调 | `33` |

> **入口未验证**：`markdown / svg / html / panorama` 四类在注册表 `showInCreateMenu=true`（`builtin-nodes.tsx:138,147,155,162`），但添加菜单命令表未注册对应条目；运行时经 `onAddExtensionNode(type)` → `createNode(type)` 创建（`project.tsx:2831,3367`），或由插件/Agent 注入。新框架应以声明表的"可创建"标记为准，不复制这套双入口。
> 退役类（`Script`、`BatchTable`、`previs`）命令见 §2.4，本表不展开。

### 4.4 多选工具条（`selection`，`selection-toolbar-tools.tsx`）

| 顺序 | id | 动作 | 生效条件 | 行号 |
| --- | --- | --- | --- | --- |
| 10-30 | `selection-align-left/center-x/right` | 水平三对齐 | 常显 | `6-8` |
| 40-60 | `selection-align-top/center-y/bottom` | 垂直三对齐 | 常显 | `9-11` |
| 70 | `selection-distribute-x` | 水平等距 | 选中 ≥3 | `12` |
| 80 | `selection-distribute-y` | 垂直等距 | 选中 ≥3 | `13` |
| 90-120 | `arrange-row/column/grid/flow` | 横向/纵向/宫格/按连线整理 | 默认隐藏，用户可调出 | `14-17` |
| 140 | `selection-create-reference-group` | 创建引用组 | 选中 ≥2；默认隐藏 | `19` |
| 145 | `selection-batch-connect` | 批量连接 | 选中 ≥2 | `20` |
| 148 | `selection-send-to-agent` | 发送到 Agent | 选中 ≥1 | `21` |
| 150 | `selection-merge-videos` | 合并选中视频（N） | 选中视频 ≥2；合并中禁用 | `22-33` |

### 4.5 节点悬停工具条（`node-hover`，`node-hover-tools.tsx`）

工具按 `nodeToolbar.group` 分层：`primary / adjust / camera / sheet / process / workspace / utility / more`（`tool-definition.ts:11`）；分组与顺序由注册表 `resolveNodeToolbarPlacement` 统一决定（`tool-registry.ts:106-112`）。

| 工具 id | 触发动作 | 可见/可用条件（谓词） | 行号 |
| --- | --- | --- | --- |
| `info` | 查看节点信息（角色卡显示角色详情） | 常显 | `121-136` |
| `delete` | 移除节点（danger） | 常显 | `137-149` |
| `retry` | 重新生成 / 重试失败项 | 状态 error 且非审核拦截、非上传文件 | `151-163` |
| `extractFrames` | 截取视频画面存为图片节点 | 有视频产物、非 simple 模式；提取中禁用 | `164-177` |
| `extractAudio` | 提取视频声音为 MP3 | 有视频产物、非 simple；提取中/截取中禁用 | `178-191` |
| `trimRegenerate` | 截取视频片段生成新视频 | 有视频产物、非 simple；提取中/截取中禁用 | `192-205` |
| `enhanceVideo` | 视频画质增强另存新视频 | 有回调、有视频产物、非 simple、非 loading；无素材禁用 | `206-219` |
| `saveAsset` | 加入我的素材 | 图片/视频/可编辑文本 | `220-232` |
| `download` | 下载图片/视频/音频 | 有对应媒体产物 | `233-245` |
| `edit` | 打开生成设置 / 文本生成 | 可弹窗节点（可编辑文本 / 非图源图片 / 视频） | `246-258` |
| `editText` | 放大编辑文本 | 可编辑文本 | `259-271` |
| `generateImage` | 用文本生图 | 可编辑文本 | `272-284` |
| `decreaseFont` / `increaseFont` | 减小/增大字号 | 可编辑文本、非 simple | `285-310` |
| `uploadImage` / `uploadVideo` / `uploadAudio` | 上传/替换对应媒体 | 对应类型；无产物时落在 primary | `311-336,404-416` |
| `subtitles` | 编辑字幕 | 有视频产物 | `337-349` |
| `mediaVersions` | 版本历史 | 有回调且存在多版本 | `377-390` |
| `node-lock` | 锁定/解锁位置与尺寸 | 常显；active 反映锁定态 | `417-430` |
| `createEditCopy` | 创建编辑副本（保留原图） | 有图片产物、非图层组/图层/拆层 | `86-99` |
| `rotateClockwise / Counterclockwise / restoreImageOrientation` | 右转 90° / 左转 90° / 恢复原方向 | 有图片产物、可旋转；旋转中/无原方向禁用 | `100-119` |

> **未在注册表内注册的节点动作**：局部重绘、图片编辑、抠图、情绪、人像质感、裁切、拆分、超分、超分辨率、视角、看图、反推提示词、复制提示词、自由拉伸开关、标注等，回调在 `ToolbarHandlers` 声明（`tool-definition.ts:78-107`），但未在本工具注册表定义独立条目；它们经节点弹窗/媒体工具流程触发。新框架应以声明表工具面为准，能力是否进入节点工具条由分组谓词决定。
> 跨域动作（采用到短剧、同步短剧版本、项目剪辑时间线）属 drama 域，按 §1.2 不纳入本表。

---

## 5. 交互规格表（可写测试粒度）

### 5.1 视口（缩放 / 平移 / 网格 / 适配 / 小地图）

| 规则 | 触发条件 | 期望行为 | 边界/夹取 | 证据 |
| --- | --- | --- | --- | --- |
| 缩放区间 | 任意缩放入口 | 缩放系数 `k` 夹取在 **[0.05, 2]** | 低于 0.05 提到 0.05，高于 2 压到 2 | `canvas-viewport.ts:77`；`canvas-zoom-controls.tsx:121` |
| 滚轮缩放 | Ctrl/Cmd + 滚轮（触控板捏合） | 以指针位置为中心缩放 | 普通滚轮平移；捏合 delta 阈值 24，滚轮 delta 72，缩放因子 `1.1^(-deltaY/zoomDelta)` | `canvas-viewport.tsx:229,277-278`；`canvas-viewport.tsx:38-39` |
| 步进缩放 | Ctrl/Cmd + `+`/`=`/小键盘加；`-`/`_`/小键盘减 | 步长 **±0.1** | 文本输入框内不触发 | `use-canvas-keyboard.ts:97-105`；`use-canvas-viewport-controller.ts:296-297`；`canvas-zoom-controls.tsx:142,157` |
| 精确滑杆 | 缩放面板滑杆 | 值域 **5%–200%**，步长 1% | 提交前再次夹取到 [0.05,2] | `canvas-zoom-controls.tsx:193-199` |
| 快捷档位 | 面板四档按钮 | **25% / 50% / 100% / 200%** | 同上夹取 | `canvas-zoom-controls.tsx:28,202-216` |
| 恢复 100% | Ctrl/Cmd + `0`、Ctrl/Cmd + `1` | `k=1`（实际尺寸） | 文本框内不触发 | `use-canvas-keyboard.ts:107-111,142-144` |
| 适应内容 | 工具条"适应画布" / Ctrl/Cmd + `2` | 节点包络按视口收缩，`maxScale=1`，内边距默认 96 | 不放大于 100% | `use-canvas-viewport-controller.ts:222-225`；`canvas-viewport.ts:58-60` |
| 适应选择 | Ctrl/Cmd + `3` | 选中包络适配，`maxScale=1.25` | 缩放不低于当前 k | `use-canvas-viewport-controller.ts:227-231` |
| 平移 | 按住空格 / 中键拖动 / 抓手工具 / 触控板双指 | 拖动视口原点 | 平移手势阈值 **3px** 内视为点击，不平移 | `canvas-shortcuts.ts:69-75`；`canvas-viewport.tsx:187-198,413` |
| 网格三态 | 背景模式切换 | `dots`（点阵，基准 24px）/ `lines`（网格线，基准 32px）/ `blank`（隐藏网格） | 缩放时间距在基准的 2/3 ~ 4/3 之间翻倍/折半；颜色按 appearance 解析 | 三态枚举 `canvas-theme.ts:2`；基准间距 `canvas-viewport.tsx:567,572`；间距翻倍/折半 `canvas-live-viewport.ts:45-49`；颜色 `canvas-appearance.ts:217-223` |
| 小地图尺寸 | 打开小地图 | 画布 **240×160**；节点包络外扩 500 世界单位后等比缩放 | 空画布用默认 1000×1000、scale 0.16 | `canvas-mini-map.tsx:11-12,34,45-51` |
| 小地图导航 | 点按/拖动小地图 | 世界点对齐视口中心，**保留当前 k** | 拖动过程走 preview，松手提交 | `canvas-mini-map.tsx:107-115,125-141` |

### 5.2 选择（点选 / 框选 / 多选 / 命中）

| 规则 | 触发条件 | 期望行为 | 边界 | 证据 |
| --- | --- | --- | --- | --- |
| 点击阈值 | 指针按下后位移 | 位移 > **3px**（屏幕像素）才判定为拖动；否则按点击处理 | 1~3px 抖动不产生拖拽预览 | `use-canvas-selection-controller.ts:298-300` |
| 框选阈值 | 空白处拖动 | 世界位移 < **4/k** 不构成框选 | 阈值随缩放反向换算 | `use-canvas-selection-controller.ts:332-333` |
| 选择策略 | 修饰键组合 | 无修饰=替换；`Alt`=移除；`Ctrl/Cmd`=切换；`Shift`=追加 | 优先级 Alt > Ctrl/Cmd > Shift > replace | `canvas-selection.ts:63-67`；`use-canvas-selection-controller.ts:178-189` |
| 框选命中规则 | 拖动方向 | 向右拖=**包含**（节点矩形完全在框内）；向左拖=**相交**（矩形有重叠） | 含/相交判定按世界坐标矩形 | `canvas-selection.ts:70-91` |
| 锁定节点 | 点击 `metadata.locked=true` 的节点 | 可选中；**不可拖动**、不可缩放 | 锁定节点排除出拖拽/缩放集合 | `use-canvas-selection-controller.ts:200-204,216`；`use-canvas-node-resize.ts:12,20` |
| 成组拖拽 | 拖背板/子画布 | 子级随父一起拖动；父已选时子级并入拖拽集 | 背板/子画布子级经 `getFrameChildIds/getSubmapChildIds` | `use-canvas-selection-controller.ts:209-214` |
| 对齐吸附 | 拖动多选或单节点 | 对齐线吸附容差 **7/k** 世界像素 | 吸附后出对齐引导线 | `use-canvas-selection-controller.ts:251,304` |
| 背板落放 | 拖动节点落到背板上 | 落放即写入 `scopeId`；脱离背板解除 | 链接文件夹优先于背板落放 | `use-canvas-selection-controller.ts:268-273` |
| 全选 | Ctrl/Cmd + `A` | 选中全部节点，清空连线选择 | 文本框外生效 | `use-canvas-keyboard.ts:160-167` |
| 空白点击 | 点击无节点/连线的背景 | 清空当前选择 | 面板/浮层内不触发 | `canvas-viewport.tsx:300,442-444` |

### 5.3 拖拽与缩放（吸附 / 对齐线 / 锁比例 / 最小尺寸 / 边界）

| 规则 | 触发条件 | 期望行为 | 边界 | 证据 |
| --- | --- | --- | --- | --- |
| 缩放手柄 | 四角手柄 `top-left/top-right/bottom-left/bottom-right` | 先解算尺寸，再保持对角锚点不动 | 锁定/只读/非左键/非正缩放系数时直接拒绝 | `node-resize-geometry.ts:3,15-34`；`use-canvas-node-resize.ts:18-21` |
| 锁比例 | `shouldKeepAspectRatio(node)` 为真 | 按 `naturalWidth/naturalHeight` 比例联动宽高；取主导手势轴 | 图片可被 `freeResize` 解除；视频恒锁比例 | `node-resize-geometry.ts:20-26`；`use-canvas-node-resize.ts:34`；`builtin-nodes.tsx:74,113` |
| 最小尺寸 | 缩放过程 | 宽高不低于注册表 `minSize`；图片非自由拉伸时短边保持 ≥160px 等比 | 自由拉伸图片下限 80×80 | `node-registry.ts:79-89`；`node-resize-geometry.ts:18-19,24` |
| 最小高度覆盖 | 有内容最小高度的节点 | 传入 `minimumHeight` 覆盖注册表高度下限 | 宽度仍取注册表下限 | `use-canvas-node-resize.ts:26,33` |
| 边界 | 节点可拖到任意世界坐标 | 无全局画布边界钳制（未验证有世界边界约束） | — | `未验证`（拖拽位移直接写回 position，`use-canvas-selection-controller.ts:272-273`） |

### 5.4 连线（建立 / 删除 / 命中 / 视觉 / 校验）

| 规则 | 触发条件 | 期望行为 | 边界/失败语义 | 证据 |
| --- | --- | --- | --- | --- |
| 吸附半径 | 拖拽连线靠近目标 | 命中半径 **56 屏幕像素**，换算世界 = 56/k（k 下限按 0.05 保护） | 不可见主体时只测端口圆 | `use-canvas-connection-controller.ts:60,496,528`；`canvas-connection-hit.ts:54` |
| 自连禁止 | 起点与终点同一节点 | 直接放弃，不创建 | 两处判定：提交前与落点处理 | `use-canvas-connection-controller.ts:229,760` |
| 重复连线 | 同 from/to/handle 已存在 | 不新增，仅更新锚点比例 | 句柄 id 一并参与去重 | `use-canvas-connection-controller.ts:253-255` |
| 短按出新建菜单 | 按下后位移 ≤ **5px**（屏幕像素）松手 | 打开"连接到新节点"快捷菜单 | 超过阈值走正常落点提交 | `use-canvas-connection-controller.ts:848-857` |
| 类型校验 | 落点节点 `acceptedInputKinds` | 源类别不在接受集 → 拒绝并提示"只接受 X 输入" | 转换节点特殊判定：图片/视频均可 | `canvas-connection-policy.ts:17-27`；`canvas-connection-hit.ts:39-41` |
| 数量上限 | 目标 `maxInputCount>0` | 去重后输入数超上限 → 拒绝"最多连接 N 个输入" | 上限来自 manifest | `canvas-connection-policy.ts:28-32` |
| 模型容量校验 | 按目标生成模式 | 图片节点拒接视频/音频；文本节点拒接音频；音频节点拒接图片/视频、角色卡最多 1；超模型参考容量拒绝 | 容量按路由后的兼容模型计算 | `canvas-connection-policy.ts:39-57,61-68,98-103` |
| 隐藏节点排除 | 折叠背板内子级、折叠容器隐藏子级 | 不作为连线候选 | 帧节点本身不可连线 | `canvas-connection-hit.ts:35` |
| 命中区域 | 连线点击/右键 | 透明加粗拾取线 **16px** 宽，`vectorEffect="non-scaling-stroke"`（不随缩放变粗） | 可见线宽度取主题 `CANVAS_CONNECTION_STROKE_WIDTH`（1.4） | `canvas-connections.tsx:63-82,87-88`；`canvas-theme.ts:4` |
| 连线形态 | 两点间贝塞尔曲线 | 控制点水平偏移 = `max(dx*0.5, 50)` | 端口 Y：普通节点取边垂直中心 | `canvas-connections.tsx:162-164,188-198` |
| 删除连线 | 选中连线后 Delete/Backspace，或右键菜单"删除连接" | 仅删该连线；**不级联删除两端节点** | 节点删除时其连线随节点清理（未在本控制器内展开） | `use-canvas-keyboard.ts:188-191`；`canvas-context-menu.tsx:353-355` |
| 连线权威 | — | 老实现里连线是投影，画布参考以 `referenceNodeIds/inputBindings` 为准；连线不落独立真源表 | 新框架：连线只作前端投影，写入物化为槽位 | `canvas-connection-policy.ts:78-96`；对照简报 §2.1 |

### 5.5 右键菜单项（按菜单类型）

| 菜单类型 | 条目（分组） | 条件/禁用 | 证据 |
| --- | --- | --- | --- |
| 背景（canvas，多选） | 自适应整理画布；下载 N 个资源 | 整理需回调；下载需有可下载媒体 | `canvas-context-menu.tsx:248-253` |
| 背景（canvas） | 添加节点（子菜单）；上传到这里；从素材库插入；撤销；重做；粘贴 | 素材库仅未关联项目；撤销/重做/粘贴按 canUndo/canRedo/canPaste | `255-261` |
| 背景（子画布范围） | 展开/折叠子画布；发送到 Agent；复制子画布及内容；创建子画布副本；另存为模板；导出工作流；删除子画布 | 仅 `menu.scopeId && isSubmap` | `262-273` |
| 多选节点 | 已选 N 个；自适应整理；复制 N 个；下载；发送到 Agent；删除 N 个 | 复制/删除需回调 | `276-286` |
| 节点-角色卡 | 查看角色详情；发送到 Agent；复制角色引用；创建引用副本；删除节点 | `workflowKind="character"` 且有 `characterAssetId` | `289-300` |
| 节点-图片/视频 | 进入全景预览；版本历史；设置资产分类（子菜单）；上传到方舟素材库（图片）；发送到 Agent；复制节点；复制图片；复制图片/视频地址；创建生成副本；创建参数变体；删除节点 | 预览/复制地址需有内容；版本历史需多版本 | `301-319` |
| 节点-其他（文本/绘图/音频/背板/子画布） | 保存到我的素材 / 折叠展开（背板、子画布）；放大编辑（文本）；打开绘图（绘图）；版本历史（音频）；用文本生图（文本）；发送到 Agent；复制节点/背板/子画布；复制文本；创建副本/参数变体；另存模板/导出工作流（子画布）；粘贴；删除 | 各谓词见 `320-348` | `320-348` |
| 连线 | 删除连接（danger） | 仅连线类型菜单 | `351-355` |

### 5.6 快捷键全集（键位 → 行为 → 生效条件）

| 键位 | 行为 | 生效条件 | 接线证据 | 声明证据 |
| --- | --- | --- | --- | --- |
| Ctrl/Cmd + `+`/`=`/小键盘加 | 放大画布（+0.1） | 非文本编辑目标 | `use-canvas-keyboard.ts:97-101` | `canvas-shortcuts.ts:105-109` |
| Ctrl/Cmd + `-`/`_`/小键盘减 | 缩小画布（-0.1） | 非文本编辑目标 | `102-106` | `106-108` |
| Ctrl/Cmd + `0` | 恢复 100% | 非文本编辑目标 | `107-111` | `117` |
| Ctrl/Cmd + `1` | 实际尺寸 | 非文本编辑目标 | `142-144` | `118` |
| Ctrl/Cmd + `2` | 适应画布内容 | 非文本编辑目标 | `145` | `119` |
| Ctrl/Cmd + `3` | 适应选择 | 非文本编辑目标 | `146` | `120` |
| Ctrl/Cmd + `S` | 保存画布 | 非重复触发；非文本目标 | `113-118` | `52-59` |
| Ctrl/Cmd + `F` | 搜索节点 | 不在弹层/下拉内 | `119-127` | `28-35` |
| Shift + Ctrl/Cmd + `F` | 进入/退出专注模式 | 同上 | `124` | `61-67` |
| `Alt + L` | 批量连接 | 已有选中节点；非修饰快捷键 | `132-136` | `167-173` |
| `?` | 打开快捷键中心 | 无修饰键 | `137-141` | `36-43` |
| Ctrl/Cmd + `Z` | 撤销 | 非文本目标 | `149-153` | `199-206` |
| Ctrl/Cmd + Shift + `Z` | 重做 | 同上 | `151` | `212-214` |
| Ctrl/Cmd + `Y` | 重做 | 同上 | `155-159` | `215` |
| Ctrl/Cmd + `A` | 全选节点 | 非文本目标 | `160-167` | `160-166` |
| Ctrl/Cmd + `C` | 复制选中节点 | 无窗口文本选中；非文本目标 | `168-173` | `176-182` |
| Ctrl/Cmd + `V` / paste 事件 | 粘贴节点/文本/图片 | 优先内部节点复制，再回系统剪贴板 | `174-187,208-220` | `183-190` |
| `Delete` / `Backspace` | 删除选中节点；无节点选中时删选中连线 | 节点优先于连线 | `188-191` | `191-198` |
| `Esc` | 取消选择/关闭浮层；专注模式下无选中且无弹层时退出专注 | 按焦点覆盖顺序退出 | `192-205` | `218-225` |
| Ctrl/Cmd + `J` | 打开/收起 Agent | **未在 `use-canvas-keyboard.ts` 接线**（仅声明，接线状态未验证） | — | `canvas-shortcuts.ts:45-51` |
| 空格 + 左键拖动 / 中键拖动 | 平移视图 | 空格按下期间 | `canvas-viewport.tsx:187-198` | `canvas-shortcuts.ts:69-75` |
| Ctrl + 滚轮 | 等比调整选中图片显示尺寸（不改原图像素） | 单选未锁定图片；触控板捏合仍缩放画布 | 未在键盘控制器内（视图/媒体工具处理） | `canvas-shortcuts.ts:85-91` |

> 输入框/文本域/下拉/可编辑区域内，画布快捷键与缩放被豁免（`use-canvas-keyboard.ts:95,129-131`；`canvas-viewport.tsx:35` 选择器）。

---

## 6. 状态表达（空 / 加载 / 失败 / 占位）

### 6.1 驱动字段

| 态 | 驱动字段 | 判定/分派 | 证据 |
| --- | --- | --- | --- |
| 空（占位提示） | 无 `content` / `storageKey` / `previewContent` | 文本空态显示"双击编辑文字"；媒体空态由对应内容组件给上传/打开入口 | `canvas-node-content.tsx:260,264,295`；`builtin-nodes.tsx:76,84` |
| 加载中 | `metadata.status="loading"`（任务字段：`taskStatus/taskStage/taskMediaStage/taskProgress/taskCreatedAt/taskCompletedAt`） | 渲染 `LoadingContent`：阶段标题、进度百分比、已用时、三段步骤、不确定态告警；无 taskId 一律按"提交中" | `types/canvas.ts:418`；`canvas-node-content.tsx:100`；`canvas-node-status-content.tsx:72-125` |
| 失败 | `metadata.status="error"`（`errorDetails/generationErrorCode/taskCanRecoverMedia/resourceReloadAvailable`） | 渲染 `ErrorContent`，按"用户下一步"分五类：提交待确认 / 审核拦截 / 保存未完成（重新保存）/ 载入失败或同步中断（重新获取 ± 重新生成）/ 真失败（重新生成） | `canvas-node-content.tsx:101`；`canvas-node-status-content.tsx:138-204` |
| 上传态 | `metadata.fileUpload="uploading"|"error"`（`fileUploadProgress`） | 走 `CanvasFileUploadContent`，**不**叠加生成态徽章 | `types/canvas.ts:420-421`；`canvas-node-content.tsx:87`；`canvas-node-status-content.tsx:78` |
| 未知/兜底 | 注册表无对应 renderer | `UnknownNodeContent` 显示"未知节点" | `canvas-node-content.tsx:106,206-212` |
| 状态自渲染豁免 | `canvasNodeRendersStatusContent` | 自定义渲染节点自行展示状态；外层不重复叠徽章，避免同一状态两遍 | `canvas-node-content.tsx:75-84` |

### 6.2 失败分类与动作映射（`canvas-node-status-content.tsx:138-154`）

| 失败视图 | 触发条件 | 主动作 |
| --- | --- | --- |
| `uncertain` 提交待确认 | 任务提交结果未确认（防重复扣费） | 无自动重试，查看详情 |
| `moderation` 未过审核 | `generationErrorCode=CONTENT_MODERATION_ERROR_CODE` 或审核错误 | 无重试动作，提示修改提示词 |
| `recover-media` 保存未完成 | 作品已生成、`taskCanRecoverMedia` | 重新保存（不重新生成） |
| `resync` 载入/同步中断 | `canvasNodeCanResyncTask`；分 `resourceReloadAvailable` 两种文案 | 重新获取（± 重新生成） |
| `failed` 生成失败 | 其余 error | 重新生成 |

### 6.3 LOD 与冷/热壳

- 内容按 `renderLOD` 分派：`shell` 只渲染类型图标+标题；`preview` 缓存图片/视频首帧；`full` 完整内容（`canvas-node-content.tsx:90-94,109-151`）。
- 图片在非 full LOD 仍保留解码图，只减轻周边控件与批次预览（`canvas-node-content.tsx:90-92`）。

---

## 7. 与 canvas2 首批 8 类节点的对应 + 缺口清单

### 7.1 对应表（老类型 → 新首批类型）

新首批：`text / draw / image / video / audio / convert / frame / submap`（简报 §2.1）。

| 新首批类型 | 老节点类型 | 对应关系 | 落点建议 | 证据 |
| --- | --- | --- | --- | --- |
| `text` | `text` | 直接对应；角色卡是文本上的 `workflowKind` variant，不单独成类型 | `modules/canvas/node` 声明 text 字段集与文本生成模式；variant 由 `workflowKind` 字段表达 | 枚举 `types/canvas.ts:30`；variant `67,519,551` |
| `draw` | `drawing` | 直接对应；手绘板产出，素材按图片计 | 声明 draw 类型 + 绘图项目引用字段；产出素材经 `resourceKind` 归 image | `builtin-nodes.tsx:88-95`；`generated.json:64-81` |
| `image` | `image` | 直接对应 | 声明 image 字段集、参考绑定、尺寸/比例参数 | `types/canvas.ts:29`；`builtin-nodes.tsx:71-79` |
| `video` | `video` | 直接对应 | 声明 video 字段集、时长/分辨率/是否生成音频、音画参考绑定 | `types/canvas.ts:33`；`builtin-nodes.tsx:110-118` |
| `audio` | `audio` | 直接对应 | 声明 audio 字段集、音色/格式/语速/指令、角色卡单绑 | `types/canvas.ts:34`；`builtin-nodes.tsx:119-126`；容量 `policy:48-56` |
| `convert` | `media-conversion` | 直接对应；非生成类处理，接受 image/video 输入、单输入 | 声明 convert 类型 + 输入槽位（image/video，1 个）；产出结果挂节点 outputs | `builtin-nodes.tsx:167-178`；`generated.json:160-180` |
| `frame` | `frame`（含文件夹变体） | 直接对应；视觉容器/分组，非素材、不计数 | 声明 frame 容器语义与子级归属 `scopeId`；文件夹作为容器变体字段表达 | `builtin-nodes.tsx:127-134`；`generated.json:82-99` |
| `submap` | `submap` | 直接对应；嵌套容器，不输出连线 | 声明 submap 容器语义；与 frame 互斥不嵌套，单 `scopeId` | `builtin-nodes.tsx:96-101`；`generated.json:219-235` |

### 7.2 老有而新首批没有的在测类型（缺口判断用，不代表要做）

| 老类型 | 用途 | 新框架处置口径 | 证据 |
| --- | --- | --- | --- |
| `markdown` | Markdown 展示 | 首批不做展示类扩展节点；是否保留为纯文本展示位待裁定 | `generated.json:142-159` |
| `svg` | SVG 展示 | 首批不做；同上 | `generated.json:237-256` |
| `html` | HTML 展示 | 首批不做；同上 | `generated.json:100-119` |
| `panorama` | 全景查看器 | 首批不做；属媒体查看器，非基础素材类型 | `generated.json:181-200`；`builtin-nodes.tsx:159-165` |
| `character`（variant，非枚举） | 角色卡 | 不独立成类型；作为文本/图片节点的 `workflowKind` + `characterAssetId` 表达，后续角色能力域再定 | `generated.json:46-63`；`builtin-nodes.tsx:31`；`types/canvas.ts:551` |

> 退役类（`script`、`batch-table`、previs 预演系）见 §2.4，不计入本缺口表。

### 7.3 新框架落点汇总

- **`modules/canvas/node`（后端声明表）**：每类型一条记录——类型 id、中文名、默认尺寸、最小尺寸、是否锁比例、`generationMode`、`inputKind`、接受的参考类别与数量上限、可编辑字段清单与读写面归属。默认尺寸/输入类别/连线策略从能力声明派生，不在域内写第二份等价清单。
- **`features/canvas/model`（前端注册表）**：节点定义门面（label/icon/resourceKind/默认 metadata 种子）、内容 renderer 分派表、四态与 LOD 分派；工具注册表只持有工具面与可见性谓词，不持有业务规则。
- **投影边界**：连线/对齐线/选中态是本地投影，不入库；参考物化为槽位 `refs`；画布不进提交写路径。

---

## 8. 可测断言清单（≥20 条，每条一句话 + 证据行号）

1. 枚举恰好覆盖 14 个 `CanvasNodeType` 值，且 manifest 中 `character` 不作为独立持久化类型存在。`types/canvas.ts:28-42`；`generated.json:46-63`。
2. 每个内置类型的默认尺寸与 `generated.json` 的 `defaultSize` 一致，常量层不得写字面量兜底。`constant/canvas.ts:22-27`；`canvas-node-spec.ts:57-60`。
3. 图片节点未开 `freeResize` 时锁宽高比例；开 `freeResize` 解除比例且最小尺寸降到 80×80。`builtin-nodes.tsx:74`；`node-registry.ts:86`。
4. 视频节点恒锁宽高比例，不受自由拉伸开关影响。`builtin-nodes.tsx:113`。
5. 非媒体节点拉伸下限为 220×160；媒体节点下限为 420×236。`builtin-nodes.tsx:12`；`canvas-node-size.ts:5`。
6. 锁定节点可被选中，但不能被拖拽、不能被缩放。`use-canvas-selection-controller.ts:200-204`；`use-canvas-node-resize.ts:12,20`。
7. 缩放系数任何入口都被夹取在 [0.05, 2]，不会越界。`canvas-viewport.ts:77`；`canvas-zoom-controls.tsx:121`。
8. 滑杆精确缩放在 5%–200% 之间，步长 1%。`canvas-zoom-controls.tsx:193-199`。
9. 适应内容时缩放不超过 100%；适应选择时不超过 125%。`use-canvas-viewport-controller.ts:222-231`。
10. 网格只有点阵/网格线/空白三态；点阵基准 24px、网格线基准 32px。`canvas-theme.ts:2`；`canvas-viewport.tsx:567,572`。
11. 拖动阈值 3px：位移不超过 3px 视为点击，不产生拖拽预览。`use-canvas-selection-controller.ts:298`。
12. 框选世界阈值为 4/k；阈值随缩放反向换算。`use-canvas-selection-controller.ts:332-333`。
13. 选择策略优先级：Alt 移除 > Ctrl/Cmd 切换 > Shift 追加 > 无修饰替换。`canvas-selection.ts:63-67`。
14. 向右框选用包含命中，向左框选用相交命中。`canvas-selection.ts:70-91`。
15. 拖动对齐吸附容差为 7/k 世界像素。`use-canvas-selection-controller.ts:251,304`。
16. 连线起点与终点为同一节点时禁止创建。`use-canvas-connection-controller.ts:229,760`。
17. 重复连线（同 from/to/handle）不新增，只更新锚点。`use-canvas-connection-controller.ts:253-255`。
18. 连线吸附半径为 56 屏幕像素，世界半径随 1/k 换算。`use-canvas-connection-controller.ts:60,496`。
19. 连线拾取线宽 16px 且不随缩放变粗（non-scaling-stroke）。`canvas-connections.tsx:67-68`。
20. 目标节点的 `acceptedInputKinds` 不含源类别时拒绝连线并给出分类化提示。`canvas-connection-policy.ts:17-27`。
21. 图片生成节点不能连接参考视频或参考音频；文本节点不能连接参考音频；音频节点不能连接图片/视频。`canvas-connection-policy.ts:39-41,47,51`。
22. 音频节点角色卡参考最多 1 个。`canvas-connection-policy.ts:52`。
23. 短按连线（≤5px 松手）打开新建节点菜单，不创建空连线。`use-canvas-connection-controller.ts:848-857`。
24. 删除连线不级联删除两端节点；删除节点时其连线随节点清理。`use-canvas-keyboard.ts:188-191`；`canvas-context-menu.tsx:354`。
25. 切模型时旧模型专属档位参数清空回落全局配置，拆单数 `count` 保留不清。`canvas-project-domain.ts:266-280,294-303`。
26. 生成合同不含种子（seed）字段；参考绑定角色仅限 reference/source-text/first-frame/last-frame/mask。`generation-contract.generated.ts:23-32`；全文无 `seed`。
27. 上传态（`fileUpload`）与生成态（`status`）分派到不同内容组件，不叠加重复状态徽章。`canvas-node-content.tsx:87,100-101`；`canvas-node-status-content.tsx:75-84`。
28. 失败视图按五类分派：待确认/审核/保存未完成/载入中断/真失败，动作分别对应查看详情/无重试/重新保存/重新获取±重新生成/重新生成。`canvas-node-status-content.tsx:138-204`。
29. 键盘快捷键在文本输入/编辑区域内豁免，不触发画布缩放与选择。`use-canvas-keyboard.ts:95,129-131`。
30. Esc 优先关闭浮层/菜单；专注模式下无选中且无浮层时才退出专注。`use-canvas-keyboard.ts:192-205`。
31. 小地图 240×160，导航点击/拖动保留当前缩放系数，只平移视口。`canvas-mini-map.tsx:11-12,112`。
32. 注册表同名工具 id 重复注册时覆盖而非追加；`applicable` 谓词返回 false 的工具不渲染且不受显隐偏好影响。`tool-registry.ts:15-23,92-95`。

---

## 9. 证据索引（按主题分组）

### 9.1 类型与节点注册表

- `web/src/types/canvas.ts:28-42` — `CanvasNodeType` 14 个枚举值。
- `web/src/types/canvas.ts:53` — `CanvasNodeStatus` 四态。
- `web/src/types/canvas.ts:367-707` — `CanvasNodeMetadata` 全字段（含 371 `inputBindings`、418 `status`、420 `fileUpload`、422 `locked`、443-449 生成参数、519 `workflowKind`、539 `referenceNodeIds`、639 字幕、643 转换）。
- `web/src/types/canvas.ts:729-753` — `CanvasNodeData` 几何/归属/关系字段。
- `web/src/lib/canvas/canvas-node-spec.generated.json:5-298` — 各类型 label/defaultSize/inputKind/connection 策略投影。
- `web/src/lib/canvas/canvas-node-spec.ts:52-70` — 小表门面读取（默认尺寸/标签/输入类别）。
- `web/src/constant/canvas.ts:22-44` — 默认尺寸经小表派生，缺条目抛错。
- `web/src/constant/canvas.ts:46-121` — 各类型初始 metadata 种子。
- `web/src/lib/canvas/node-registry/definitions/builtin-nodes.tsx:70-179` — 内置 trait：minSize/keepAspectRatio/resourceKind/generationMode/inputKind/acceptsInputKind/maxInputCount。
- `web/src/lib/canvas/node-registry/definitions/builtin-nodes.tsx:12,31` — 非媒体下限 220×160；character 有意回落。
- `web/src/lib/canvas/node-registry/node-registry.ts:79-126` — 最小尺寸/锁比例/素材类别/生成模式/输入类别/上限读取门面。
- `web/src/lib/canvas/canvas-node-size.ts:5-7` — 媒体最小 420×236；图片/视频最大 720×520。

### 9.2 内容分派与状态

- `web/src/components/canvas/canvas-node-content.tsx:60-68` — 自定义渲染判定（character/story_input/styleboard/previs）。
- `web/src/components/canvas/canvas-node-content.tsx:75-84` — 状态自渲染豁免。
- `web/src/components/canvas/canvas-node-content.tsx:87,90-106` — 上传态/LOD/加载/失败/插件/兜底分派。
- `web/src/components/canvas/canvas-node-content.tsx:184-196` — 类型 → renderer 映射表。
- `web/src/components/canvas/canvas-node-content.tsx:198-300` — Drawing/Text 内容实现与空态文案。
- `web/src/components/canvas/canvas-node-status-content.tsx:72-125` — `LoadingContent` 加载态。
- `web/src/components/canvas/canvas-node-status-content.tsx:138-204` — 失败五分类与动作。
- `web/src/components/canvas/canvas-node-status-content.tsx:206-212` — 未知节点兜底。

### 9.3 生成合同与切模型

- `web/src/lib/canvas/generation-contract.generated.ts:3` — 合同上限（标题 240 / 提示词 16000 / 操作 20）。
- `web/src/lib/canvas/generation-contract.generated.ts:5` — `ModelSelection` 逻辑/渠道二选一。
- `web/src/lib/canvas/generation-contract.generated.ts:7-21` — `Options` 全部参数。
- `web/src/lib/canvas/generation-contract.generated.ts:23-32` — `ReferenceBinding` 角色与版本解析。
- `web/src/lib/canvas/generation-contract.generated.ts:34-42` — `GenerationSettings` 形状。
- `web/src/lib/canvas/canvas-project-domain.ts:266-280` — 切模型重置参数清单（count 保留）。
- `web/src/lib/canvas/canvas-project-domain.ts:282-303` — patch 应用、清空回落、尺寸反算与居中。

### 9.4 工具注册表

- `web/src/lib/canvas/tool-registry/tool-definition.ts:9,14,17-108` — 工具栏 id / 分类 / 回调聚合。
- `web/src/lib/canvas/tool-registry/tool-definition.ts:166-214` — `ToolDefinition` / `AddNodeMenuCommand` 形状。
- `web/src/lib/canvas/tool-registry/tool-registry.ts:15-23,35-43,81-117,123-136` — 注册、排序、显隐、分隔符与危险隔离。
- `web/src/lib/canvas/tool-registry/definitions/main-toolbar-tools.tsx:12-130` — 主工具条 11 项。
- `web/src/lib/canvas/tool-registry/definitions/add-node-menu-tools.tsx:12-33` — 添加菜单命令与分区（退役类命令见 §2.4）。
- `web/src/lib/canvas/tool-registry/definitions/selection-toolbar-tools.tsx:6-33` — 多选工具条与数量条件。
- `web/src/lib/canvas/tool-registry/definitions/node-hover-tools.tsx:85-431` — 节点悬停工具与可见性谓词。

### 9.5 视口 / 选择 / 连线 / 快捷键

- `web/src/lib/canvas/canvas-viewport.ts:57-77` — 适配包络（padding/minScale/maxScale）与缩放夹取 [0.05,2]。
- `web/src/lib/canvas/canvas-live-viewport.ts:45-56` — 网格间距翻倍/折半与偏移包裹。
- `web/src/lib/canvas-theme.ts:2,4` — 背景三态枚举；连线可见线宽常量。
- `web/src/lib/canvas/canvas-appearance.ts:217-223` — 网格颜色按 appearance/主题解析。
- `web/src/components/canvas/canvas-viewport.tsx:38-39,187-198,300,413,567,572` — 滚轮阈值、空格平移、背景点击、平移阈值、网格基准与三态。
- `web/src/pages/canvas/use-canvas-viewport-controller.ts:222-231,296-297` — 适配内容/选择、步进缩放。
- `web/src/lib/canvas/canvas-selection.ts:63-91,96-130` — 选择策略、命中模式、集合运算。
- `web/src/pages/canvas/use-canvas-selection-controller.ts:178-216,251,268-304,332-333` — 修饰键、锁定豁免、成组拖拽、吸附、落放、阈值。
- `web/src/components/canvas/use-canvas-node-resize.ts:12,18-35` — 缩放禁用条件与快照。
- `web/src/lib/canvas/node-resize-geometry.ts:15-34` — 尺寸解算、比例联动、对角锚点。
- `web/src/lib/canvas/canvas-connection-policy.ts:17-57,78-103` — 类型/数量/模型容量校验与输入计数。
- `web/src/lib/canvas/canvas-connection-hit.ts:35-60` — 候选排除、主体/端口命中、被拒目标回传。
- `web/src/pages/canvas/use-canvas-connection-controller.ts:60,229,253-255,496,760,848-857` — 吸附半径、自连禁止、去重、短按菜单。
- `web/src/components/canvas/canvas-connections.tsx:63-101,162-164,188-198` — 拾取线、贝塞尔曲率、端口 Y。
- `web/src/components/canvas/canvas-mini-map.tsx:11-12,34,45-51,107-115` — 小地图尺寸/包络/导航。
- `web/src/components/canvas/canvas-zoom-controls.tsx:28,121,142,157,193-199` — 快捷档位、夹取、步长、滑杆。
- `web/src/lib/canvas/canvas-shortcuts.ts:27-234` — 快捷键声明全集与分组。
- `web/src/pages/canvas/use-canvas-keyboard.ts:97-205` — 已接线快捷键与豁免条件。
- `web/src/components/canvas/canvas-context-menu.tsx:246-355` — 四类右键菜单条目与谓词。
