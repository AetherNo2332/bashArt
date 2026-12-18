# B 调研：节点 chrome + composer → 设置面板（2026-12-15）

> 只读调研：未改任何源码、未改 `docs/gen2/**`、未跑 build/test。
> 裁决口径（brief §1）：**新项目的节点设置面板 `node-panel-overlay.tsx` 就是老项目的 composer**；本轮把老 composer 的结构与视觉提取出来映射到现有设置面板，**不另建第二个提示词输入面**。
> 证据基准：老仓库 `F:\Trae projects\open-ai-canvas-pr3\web\src\`（下文简写 `old/`）；新仓库 `F:\Trae projects\bashcanvas-tmp\web\src\features\canvas\`（下文简写 `new/`）。所有"老项目如何"的结论带 `文件:行`；字面量（px、颜色、圆角、时长）原样抄录并标注 token / 硬编码。
> 线上站点 `https://yingce.tv/canvas/p9sHQ8rmDlC2fk1BAuV9A` 仅作视觉复核，不作为事实证据（brief §3）。

---

## 复用自 codemap

| 主题 | codemap 出处 | 复核后的事实（文件:行） |
| --- | --- | --- |
| 面板与浮层清单 | codemap §3.5（`12-canvas-frontend-codemap.md:229-241`）：节点属性/提示词面板挂 `CanvasNodePanelOverlay`；节点工具条 `canvas-node-toolbar.tsx` | 复核：老面板挂载 `old/pages/canvas/project.tsx:3393,3454`；工具条挂载 `project.tsx:3525`；浮层装配 `old/components/canvas/canvas-workspace-overlays.tsx:105-207`（`CanvasNodePanelOverlay`） |
| 工具注册表 / 分组 / 顺序 | codemap §3.3.4（`12-canvas-frontend-codemap.md:167-171`）：槽位 `main/selection/node-hover/add-node-menu`；分组 `primary/adjust/camera/sheet/process/workspace/utility/more`；先过 `applicable` 再排序 | 复核：分组定义 `old/lib/canvas/tool-registry/tool-definition.ts:11`；节点工具注册 `old/lib/canvas/tool-registry/definitions/node-hover-tools.tsx:433`；图片工具 `old/components/canvas/canvas-image-toolbar-tools.tsx:450-464` |
| 老文件 → 新落点 | codemap §5.2（`12-canvas-frontend-codemap.md:337,340`）：节点外框/头部/状态内容 → `ui/canvas-node.tsx`、`ui/node-header.tsx`、`ui/node-status-content.tsx`；提示词/属性面板 → `ui/node-prompt-panel.tsx`、`ui/node-field-form.tsx`、`ui/node-panel-overlay.tsx` | 复核：新仓库三面板与外壳文件均在，路径见「新项目落法」 |
| 设计 token 全表 | parity plan §2（`canvas-frontend-parity-plan-2026-12-14.md:78-85`）：阴影/面板/色板走 token | 复核：新仓库 `new/styles.css:101-105`（节点圆角/标题栏高/字号）、`:170-176` 与 `:236-242`（active 描边、明暗阴影）、`:65-71`（z 序） |
| 面板骨架口径 | parity plan §6（`canvas-frontend-parity-plan-2026-12-14.md:191-192`）：节点设置 = 浮动 overlay 320–640；提示词面板 = 文本域 + 数量 + 生成按钮（disabled + 缺口说明）；素材架/预设/润色为 G-05/G-01 | 复核：新面板现状 `new/ui/node-panel-overlay.tsx:15,72,96`（`clamp(320px,22vw,640px)`、`max-h min(70vh,560px)`）；`new/ui/node-prompt-panel.tsx:28-38`（缺口文案 + disabled 按钮）。**宽度口径存在冲突，见风险 R5，待用户裁决** |
| 节点尺寸 / 双击 / 选中 / 拖拽规格 | codemap §3.3.2（`12-canvas-frontend-codemap.md:152-158`）；`10b-canvas-node-and-interaction-spec.md` | 本次 B 不展开尺寸表，仅引用其结论 |

### codemap 已过期（以代码为准）

1. **工具条触发时机**：codemap §3.5 `:241` 称"节点悬停工具条"。代码复核：工具条由**单选非 frame** 触发，悬停不浮出——`old/pages/canvas/use-canvas-render-model.ts:238-240`（`selectedNodeIds.size === 1` 才取节点，frame 排除）；`project.tsx:2744-2752` 悬停只写 `hoveredNodeId` 与遗留 `toolbarNodeId`，渲染路径用 `toolbarNode`（`project.tsx:3525-3531`）。`toolbarNodeId` 状态在当前版本未被读取（声明 `project.tsx:426`，写入 `:1437,1445`），属遗留状态。
2. **已落地节点类型**：codemap §5.2 `:335` 称"仅 text 一种节点落地"。当前声明生成物已含 `audio/draw/frame/image/submap/text/video` 七类（`new/model/generated/node-declarations.json:3-1136`）。

---

## 本次新增或纠正

### 1. 节点 toolbar

#### 1.1 出现时机：悬停 / 选中 / 点击的优先级与互斥

- **触发条件**：画布上恰有一个被选中的、非 frame 节点时渲染；多选、frame、拖拽/图形预览期间不渲染（`old/pages/canvas/use-canvas-render-model.ts:238-240`；多选 `:259` 返回 `null`；拖拽中置 `null` 见 `project.tsx:3529`）。工具条自身兜底 `if (!node || !anchor) return null`（`old/components/canvas/canvas-node-toolbar.tsx:169`）。
- **悬停不触发浮出**：悬停只驱动连线 rail / 内容焦点；`onMouseEnter/onFocus` 调 `onKeep` 防止工具条被定时器收起，`onMouseLeave/onBlur`（无打开菜单时）调 `onLeave`（`canvas-node-toolbar.tsx:316-327,305-306`）。
- **互斥关系**：单选工具条与多选工具条互斥——多选时单选工具条 `null`，改由独立的 `CanvasProjectSelectionToolbar` 渲染（`old/components/canvas/canvas-workspace-overlays.tsx:25-56`）。frame/submap 不进任何节点工具条。
- **点击**：工具条内按钮点击不改变触发态；菜单打开期间 `onKeep` 保持工具条（`canvas-node-toolbar.tsx:305`）。

#### 1.2 定位与边界翻转

- **锚点**：水平居中于节点、底边贴节点上方；`top = viewport.y + nodeTop*k - 30`（`old/components/canvas/use-canvas-node-toolbar-position.ts:48-49`）；水平方向居中后 `avoidCanvasNodePanels` 避开左右侧栏面板，再 clamp 到浮层边界内（`use-canvas-node-toolbar-position.ts:51-59`；`old/lib/canvas/canvas-overlay-layout.ts:97-107`）。
- **翻转判据**：
  - **上下翻转**：节点工具条**不做上下翻转**，始终在节点上方；上下翻转只发生在多选工具条（`canvas-overlay-layout.ts:116-121`：默认下方 10px，下方溢出且上方可放才翻上方）。
  - **左右翻转/避让**：工具条水平居中后，若与侧栏面板重叠则左右避让（`canvas-overlay-layout.ts:100-106`）；边界 clamp 防出界。菜单项弹层由 Dropdown `autoAdjustOverflow` 自行上下左右避让（`canvas-node-toolbar.tsx:530-535`）。
  - **偏移量**：垂直偏移固定 `30px`（节点顶边向上 30，`:49`）；水平无固定偏移，纯居中 + 避让。
- **与节点尺寸/缩放的关系**：工具条带 `data-canvas-no-zoom`（`canvas-node-toolbar.tsx:322`），**不随节点缩放放大**，保持屏显尺寸；`width: max-content`，受容器宽约束（`:315`）。布局三档 `layoutLevel` 0/1/2 按可用宽降级（`use-canvas-node-toolbar-position.ts:75-80`）：
  - 0 完整；1（compact）把 adjust/camera/sheet 并入"图片/视频/音频/文本工具"菜单；2（narrow）把 workspace/utility 并入"更多"，primary 只留首尾与旋转（`canvas-node-toolbar.tsx:289-301`）。

#### 1.3 按钮清单、分组与"更多"菜单

**容器与控件尺寸**

| 项 | 值 | 来源 |
| --- | --- | --- |
| 工具条 dock 高 | `h-11`（44px），圆角 `var(--dock-radius-tight)`，`px-2`，`backdrop-blur-2xl`，1px 边框 | `canvas-node-toolbar.tsx:332`；圆角 token `old/styles/globals.css:1248` |
| 按钮 | `h-8`（32px），图标 `size-3.5`（14px），文字 `var(--fs-label)`；图标-only `w-8 px-0`，带文字 `px-2` | `canvas-node-toolbar.tsx:374-381` |
| 菜单触发按钮 | 同高；`iconOnly` 仅图标 + ChevronDown `size-3` | `canvas-node-toolbar.tsx:582-604` |
| 分组分隔符 | 1px 竖线、`h-5`、`mx-1` | `canvas-node-toolbar.tsx:339,354,358` |
| 主题色 | dock 背景/边框/项 hover/active 来自 `theme.toolbar.{panel,border,itemHover,activeBg,activeText}` | `canvas-node-toolbar.tsx:308`；`old/lib/canvas-theme.ts:40-47`（light）、`:111-118`（dark） |

**分组落位**（`NodeToolbarGroup`，`tool-definition.ts:11`）：`primary` 平铺最前；其后 `adjust`（画面调整）、`camera`（镜头）、`sheet`（宫格与设定）、`process`（图片/视频/音频/文本工具）、`workspace`（短剧/版本/剪辑）、`utility`（下载等）、`more`（更多菜单，Ellipsis 图标，placement `topRight`）（`canvas-node-toolbar.tsx:292-362`）。菜单项按 `section` 分组渲染，危险操作排最前（`canvas-node-toolbar.tsx:467-473`）。

**工具来源**：注册表 `resolveToolbarTools("node-hover", ctx, null)`（`canvas-node-toolbar.tsx:271`）+ 图片工具 `buildImageToolbarTools`（`:183-205`）；仅当 `hasImage && !simpleMode` 才追加图片工具（`:288`）。

#### 1.4 可达矩阵（按钮 × 节点类型 × 新仓库可达性）

类型图例：I=Image、V=Video、A=Audio、T=Text、D=Draw、F=Frame。
类型可达性：✓ 默认可达；◐ 条件可达（需有内容 / 非 simple 模式 / handler 存在）；— 不适用。
新仓库可达性：**[可达]** 现有回调已接；**[改 X]** 需先改指定文件/补命令；**[缺口]** 依赖未接能力 → 本轮 disabled + 缺口文案；**[债务]** 本轮不做，登记到「债务登记建议」。

**注册表工具（`node-hover-tools.tsx`）**

| 工具 id / 文案 | 分组 | 类型条件（行号） | I | V | A | T | D | F | 新仓库可达性 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `info` 节点信息 | primary/more | 无条件 `:122-136` | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | [改 `new/ui/node-toolbar.tsx`（新建）] 信息展示无后端依赖，壳内可做 |
| `delete` 移除节点 | more / 危险 | 无条件 `:138-149` | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | [可达] 右键菜单 `onDelete` 已接（`new/ui/context-menu.tsx:98-104`；命令 `new/hooks/use-canvas-commands.ts:157-161`）；迁到工具条复用同一命令 |
| `retry` 重新生成 | primary | `canRetry` `:78-83`，定义 `:152-163` | ◐ | ◐ | ◐ | ◐ | — | — | [缺口] 命令骨架存在 `use-canvas-commands.ts:167`，生成链路未接 → disabled + 缺口文案（D-B01） |
| `extractFrames` 提取画面 | process | `hasVideo && !simpleMode` `:174` | — | ◐ | — | — | — | — | [债务] D-B01（视频处理/生成链路） |
| `extractAudio` 提取音频 | process | `hasVideo` `:188` | — | ◐ | — | — | — | — | [债务] D-B01 |
| `trimRegenerate` 截取片段 | primary | `hasVideo` `:202` | — | ◐ | — | — | — | — | [债务] D-B01 |
| `enhanceVideo` 画质增强 | process | `hasVideo && handler && status!=='loading'` `:216` | — | ◐ | — | — | — | — | [债务] D-B01 + D-B02（模型目录） |
| `saveAsset` 加入素材 | more | `hasImage||hasVideo||editableText` `:230` | ◐ | ◐ | — | ◐ | — | — | [债务] D-B03（assets 引用归一） |
| `download` 下载 | utility | `hasImage||hasVideo||hasAudio` `:243` | ◐ | ◐ | ◐ | — | — | — | [缺口] 媒体 URL/资产未接 → disabled + 缺口文案（D-B03） |
| `edit` 生成设置/文本生成 | primary/more | `canOpenDialog` `:69-71`，定义 `:247-258` | ◐ | ◐ | — | ◐ | — | — | [改 `new/ui/node-panel-overlay.tsx`] 编辑入口进设置面板；提交动作 [缺口] D-B01 |
| `editText` 放大编辑 | primary | `editableText` `:269` | — | — | — | ✓ | — | — | [债务] D-B05（放大编辑 Dialog，依赖 A 域文本编辑器） |
| `generateImage` 用文本生图 | primary | `editableText` `:282` | — | — | — | ✓ | — | — | [缺口] 提交链路未接 → disabled（D-B01） |
| `decreaseFont` 缩小字号 | process | `editableText && !simpleMode` `:295` | — | — | — | ◐ | — | — | [改 `new/ui/node-field-form.tsx`] 字号规则回 model/声明；无后端依赖可做 |
| `increaseFont` 放大字号 | process | `editableText && !simpleMode` `:308` | — | — | — | ◐ | — | — | [改 `new/ui/node-field-form.tsx`] 同上 |
| `uploadImage` 上传图片 | primary | `Image && !hasImage` `:321` | ✓ | — | — | — | — | — | [债务] D-B03（上传/资产入口） |
| `uploadVideo` 上传/替换视频 | primary/more | `isVideo` `:334` | — | ✓ | — | — | — | — | [债务] D-B03 |
| `subtitles` 编辑字幕 | primary | `hasVideo` `:347` | — | ◐ | — | — | — | — | [债务] D-B01 |
| `adoptToDrama` 采用到短剧 | workspace | `handler && (hasImage||hasVideo) && !batchRoot` `:361` | ◐ | ◐ | — | — | — | — | [债务] D-B01（短剧域未接） |
| `refreshFromDrama` 同步短剧 | workspace | handler 存在即可 `:374` | ◐ | ◐ | ◐ | ◐ | ◐ | ◐ | [债务] D-B01 |
| `mediaVersions` 版本历史 | workspace | `handler && hasMediaVersionHistory` `:388` | ◐ | ◐ | — | — | — | — | [债务] D-B01（媒体版本归 `outputs[]` 字段 + 提交链路） |
| `timeline` 进入剪辑 | workspace | `hasVideo || hasAudio` `:401` | — | ◐ | ◐ | — | — | — | [债务] D-B01（剪辑域未接） |
| `uploadAudio` 上传/替换音频 | primary/more | `isAudio` `:414` | — | — | ✓ | — | — | — | [债务] D-B03 |
| `node-lock` 锁定/解锁 | more | 无条件 `:419-430`，active 态 `:428` | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | [改 `new/hooks/use-canvas-commands.ts`] 当前 `locked` 只读（`new/hooks/use-node-drag.ts:34`），需补 toggleLock 命令；手柄已尊重 locked（`new/ui/resize-handles.tsx:13-30`） |
| `createEditCopy` 创建编辑副本 | process | `hasImage && 非图层/拆解` `:96` | ◐ | — | — | — | — | — | [债务] D-B01 |
| `rotateClockwise` / `rotateCounterclockwise` / `restoreImageOrientation` | primary/process | `hasImage && 非图层` `:116`；disabled 谓词 `:117` | ◐ | — | — | — | — | — | [改 `new/ui/node-field-form.tsx`] 旋转角度走字段声明；无后端依赖可做 |

**图片工具（`canvas-image-toolbar-tools.tsx:126-447`，组装 `:450-464`）——全部仅 Image ◐**

| 分组 | 工具（行号） | 新仓库可达性 |
| --- | --- | --- |
| `primary` | `regionEdit` 局部编辑 `:129`、`textEdit` 文字编辑 `:137` | [缺口] 依赖生成/模型能力 → disabled（D-B01/D-B02） |
| `adjust` | `emotion` 表情 `:148`、`portraitTexture` 肤质 `:157`、`lighting` 灯光 `:166`、`cinematicLightCorrection` 电影光校 `:175`、`removeBackground` 抠图 `:184`、`layerDecomposition` 分层 `:196` | [债务] D-B01/D-B02 |
| `camera` | `angle` 角度 `:210`、`panorama` 全景 `:219`、`projectionBefore` 前 5s 投影 `:229`、`projectionAfter` 后 3s 投影 `:238`、`previs` 预演（需 handler `:452`）` :248` | [债务] D-B01 |
| `sheet` | `storyboard` 分镜 `:263`、`blockingStoryboard` 调度分镜 `:275`、`multiCameraNineGrid` 多机位九宫格 `:287`、`storyPitchFourGrid` 提案四格 `:300`、`storyboard25Grid` 25 宫格 `:313`、`characterThreeView` 角色三视图 `:324`、`characterFaceThreeView` 面部三视图 `:335`、`productThreeView` 产品三视图 `:347` | [债务] D-B01（工具目录/素材模板未接） |
| `process` | `crop` 裁剪 `:354`、`upscale` 放大 `:365`、`annotation` 标注 `:375`、`annotationEdit` 标注编辑 `:384`、`split` 切图 `:393` | [缺口] crop/resize 可走字段；upscale/annotation/split 依赖生成链路（D-B01） |
| `utility` | `view` 查看 `:404` | [改 `new/ui/node-toolbar.tsx`] 媒体预览壳，无后端依赖 |
| `more` | `replace` 替换 `:412`、`copyPrompt` 复制提示词 `:421`、`reversePrompt` 反推提示词 `:430`、`resize` 尺寸调整 `:439` | `copyPrompt` [改 `new/ui/node-prompt-panel.tsx`]（读提示词字段，无后端依赖）；其余 [债务] D-B01/D-B03 |

> 老仓库另有"副本/复制文本"动作在多选工具条与右键菜单，不在注册表工具 id 内；新仓库 `onDuplicate`/`onCopyText` 已接（`context-menu.tsx:83-97`）。

#### 1.5 新项目现状对照（toolbar）

- 新仓库**无节点级工具条**：只有右键菜单（`new/ui/context-menu.tsx:83-104`：副本 / 复制文本 / 删除）与四角调整手柄（`new/ui/resize-handles.tsx:13-30`，locked 隐藏）。
- 无工具注册表对应物；分组/顺序/显隐/紧凑降级均未建（codemap §5.2 `:336` 同口径；债务 D-B04）。

---

### 2. composer → 设置面板结构映射

#### 2.1 老 composer 区块拆解（`old/components/canvas/canvas-node-prompt-panel.tsx`）

| 区块 | 结构要点 | 证据（文件:行） |
| --- | --- | --- |
| 外层容器 | `.canvas-node-composer`；`onMouseDown/onPointerDown/onWheel` 全部 `stopPropagation` | `canvas-node-prompt-panel.tsx:696` |
| 头部 `renderComposerHeader` | 模式图标 + 标题 + 参考计数；右侧动作链 | `:404-500` |
| 编辑区 `renderPromptEditor` | 参考素材架 + mention 文本域；非展开高 `composerHeight`，展开高 `expandedComposerHeight`；底部 `PromptResizeHandle` | `:637-680`（架 `:643-652`，文本域 `:653-675`，占位 `:673`，手柄 `:677`） |
| 参数区（折叠手风琴） | 仅 `hasVideoPromptTools` 渲染；toggle 折叠/展开，`ChevronDown` 旋转 180°、`duration-200`；展开内 `CanvasVideoPromptTools` | `:701-722`（toggle `:704-715`，旋转 `:714`，内容 `:716-720`） |
| 底部 `renderComposerControls` | simpleMode 简版；普通版：模型选择器 + 参考工具弹层 + 按模式切换参数控件 + 提交按钮 | `:535-635`（简版 `:536-543`，模型 `:547-560`，参考工具 `:563-570`，text `:571-611`，image `:613-626`，video `:627-628`，audio `:629-630`） |
| 提交按钮 `renderSubmitButton` | 文案含积分/预估；`disabled` 于运行中或不可提交；图标 `ArrowUp` / `LoaderCircle`（旋转） | `:502-533`（文案 `:505`，disabled `:510`，图标 `:529`） |
| 放大编辑 Modal | 独立 `Modal`；宽 `PROMPT_EDITOR_MODAL_WIDTH`，`maxWidth: calc(100vw - margin)`；圆角 `--canvas-composer-radius`；内部复渲染 header/editor/params/controls；`PromptModalResizeHandle` | `:726-762`（宽 `:732-733`，圆角 `:741`，复渲染 `:750-758`，手柄 `:760`） |
| 润色抽屉 | `CanvasPromptOptimizerDrawer` 包外层，`onApply` 回写提示词 | `:682-695` |

**头部动作链（顺序）**：字号控制 `CanvasPromptFontSizeControl` `:429` → image/video 风格/九宫格 或 特效/运镜 picker `:430-470` → 预设 `CanvasPresetPicker` `:471-473` → 润色 `:474-481` → 分隔符 `:483` → 放大 `:484-490` → 关闭 `:491-497`。头部本身是节点拖拽柄（`data-canvas-node-drag-handle` `:407`）。

#### 2.2 CSS 块 → 新面板落点映射表（逐块）

> 不变量保留：新面板字段**只从 `declarationsFor(nodeType)` 派生**，按 `content / setting / structural` 三段分组；运行域字段不渲染（`new/ui/node-panel-overlay.tsx:30-37,53`；`new/ui/node-field-form.tsx:53-58`）。老 composer 的分区（header / editor / references / params / footer）是**呈现分区**，与声明三段（content/setting/structural）**正交共存**：呈现分区决定控件排在哪一块视觉区，声明三段决定字段能不能出现、归哪段。映射不新增声明外字段。

| 老 CSS 选择器（`old/styles/globals.css`） | 老几何 / 视觉 | 新面板落点（文件:段） | 本轮是否画 |
| --- | --- | --- | --- |
| `.canvas-node-composer` `:11664-11673` | relative、overflow hidden、圆角 `--canvas-composer-radius`、底 `--canvas-composer-surface`、色 `--cn-text`、阴影 `--canvas-composer-shadow`、`padding: var(--space-3)` | `new/ui/node-panel-overlay.tsx:70-97`（壳：`surface-float`、圆角、边框、阴影、padding） | **画**；圆角/阴影走新 token（见 W4 清单） |
| `.canvas-node-composer.has-camera-panel` `:11676-11679` | overflow visible、z-index 20（相机面板覆盖编辑区上方） | 无对应物 | **不画**（相机面板 D-B03） |
| `.canvas-node-composer-header` `:12745-12753` | min-height 28px、flex align center、gap `--space-1` | `new/ui/node-panel-overlay.tsx:80-94`（header 段：标题 + 类型标签 + 关闭） | **画**骨架；模式图标/标题/参考计数待补（见下） |
| `.canvas-node-composer-mode` `:12753-12761` | flex align center、gap `--space-1` | header 段内（待补模式区） | **画**结构；模式图标取 `nodeIcon`（`new/ui/node-icon.tsx`） |
| `.canvas-node-composer-mode-icon` `:12762-12770` | 20px 见方、圆角 `--r-sm`、底 `--canvas-composer-control-surface`；`> svg` 12px | header 段模式图标容器 | **画**；底色/图标尺寸走 token（W4 清单） |
| `.canvas-node-composer-mode-title` `:12777-12781` | `--fs-caption`、600 | header 段标题（`node-panel-overlay.tsx:82-84`） | **画**；文案 = 节点标题/类型名 |
| `.canvas-node-composer-header-action` `:12783-12824` | 高 `calc(space-6 + space-1)`、圆角 `--r-md`、`--fs-label` 500；labeled `px-2`、icon 等宽；hover/`aria-expanded` 底 `--canvas-composer-control-hover`；focus-visible 描边 | 仅关闭按钮 `node-panel-overlay.tsx:85-93`；其余动作无落点 | **只画关闭**；字号/风格/九宫格/特效/运镜/预设/润色/放大 [债务 D-B03/D-B05] |
| `.canvas-node-composer-header-divider` `:12825-12832` | 1px 竖线、`h-5` | 无 | **不画**（动作链未接） |
| `.canvas-node-composer-reference-heading` `:12845-12859` | `--fs-tiny` 500、muted、padding（参考计数胶囊标题） | 无；参考计数占位待 D-B03 | **不画** |
| `.canvas-node-composer-editor` `:12866-12879` | 圆角 `--r-md`、`margin-top: var(--space-1)`；focus-within 描边 | `new/ui/node-field-form.tsx:115-128`（StringField multiline，prompt/content 多行 `h-24`） | **画**；占位/字号行高走 token |
| `.canvas-node-composer-camera-panel` `:12880-12927` | 覆盖编辑区上方的相机工具面板，响应式收窄 | 无 | **不画**（D-B02/D-B03） |
| `.canvas-node-composer-references` / `-references-track` `:12929-12943` | 素材架横排轨道 | 无 | **不画**（D-B03：assets 引用归一） |
| `.canvas-node-composer-parameters` `:13137-13140` | `margin-top: 0`、`padding-top: var(--space-1)` | `new/ui/node-field-form.tsx:147-228`（NumberField/EnumField）+ overlay setting 段 `node-panel-overlay.tsx:110-113` | **画**；老视频提示工具弹层 [债务 D-B02/D-B03] |
| `.canvas-node-composer-footer` `:13142-13150` | flex space-between、gap `--space-1`、`margin-top: --space-1`、`padding-top: --space-2` | `new/ui/node-prompt-panel.tsx:20-39`（底部段：缺口文案 + disabled 生成按钮） | **画**骨架；模型/设置/参考工具按钮 [缺口/债务] |
| `.canvas-node-composer-model` `:13152-13156` | min-width 148px、max-width 220px、`flex: 1 1 220px` | 模型选择器缺口文案 `node-prompt-panel.tsx:36-38` | **不画控件**（D-B02 模型目录）；宽度字面量进 W4 清单，不直接抄 |
| `.canvas-node-composer-model-trigger` `:13160-13163` | 圆角 `--button-radius`、`padding-inline: space-1 space-2` | 无 | **不画**（D-B02） |
| `.canvas-node-composer-settings-trigger` `:13165-13175` | 高 `--space-8`、宽 `--canvas-composer-settings-width`(138px)、`--fs-tiny` 400、圆角 `--button-radius` | 无 | **不画**（D-B02 参数弹层） |
| `.canvas-node-composer-reference-tools-trigger` `:13177-13186` | min-width 28px；compact 宽 `--space-8` | 无 | **不画**（D-B03） |
| `.canvas-node-composer-submit` `:13205-13230` | 高 `--space-8`、圆角 `--button-radius`、底 `--canvas-composer-control-surface`、`--fs-tiny`、`line-height: 1`；`has-cost` 左 padding `--space-2`；hover 底 `--canvas-composer-control-hover` | disabled 生成按钮 `node-prompt-panel.tsx:32-34` | **画** disabled 骨架；提交/计费 [债务 D-B01]；积分/预估文案不实现 |
| `.canvas-node-composer-submit-cost` `:13231-13243` | 行内 flex、tabular-nums、`--fs-label` | 无 | **不画**（D-B01 计费） |
| `.canvas-node-composer-submit-action` `:13245-13259` | 内键 `space-8 - space-1` 见方、圆角 `button-radius - 2px`、底 `--canvas-composer-submit-action`、fg `--canvas-composer-submit-action-fg`、主按钮阴影；disabled 去阴影 | 按钮内图标区（待主按钮件提供） | **骨架**；主按钮 token 进 W4 清单 |
| `.canvas-node-composer-submit-canvas` `:13261-13275` | 宽 `--space-8`、gap `--space-2`、padding `--space-half`、`--fs-caption` | 无 | **不画**（提交形态待 D-B01 定） |
| `.canvas-node-composer-resize-handle` `:13344-13384` | 通栏高 `--space-2`、`cursor: row-resize`；横线 `space-8` 宽、`--stroke-3` 高、`r-full`、foreground 12%；hover 宽 `space-12`、foreground 40%；reduced-motion 去过渡 | 无 | **不画**（D-B05 关联：编辑区高度拖动手柄） |

#### 2.3 不同节点上的字段差异（对照新声明生成物）

| 模式 / 类型 | content 域字段 | setting 域字段 | structural 域 | 老底部参数控件 |
| --- | --- | --- | --- | --- |
| `text` | `content`（正文） | 无 | x/y/width/height/locked | 文本/列表切换 + 份数（`node-prompt-panel.tsx:571-611`） |
| `image` | `prompt`、`count` | `model`、`ratio`(enum 1:1/16:9/9:16/4:3/3:4)、`size`、`seed` | x/y/width/height/locked | 相机控制 + 图片设置弹层（`:613-626`） |
| `video` | `prompt`、`count` | `model`、`ratio`、`seed`、`duration`、`size` | x/y/width/height/locked | 视频设置弹层（`:627-628`）+ 参数区视频提示工具（`:701-722`） |
| `audio` | `prompt`、`count` | `model`、`seed`、`duration` | x/y/width/height/locked | 音频设置弹层（`:629-630`） |
| `draw` | `drawing` | 无 | x/y/width/height/locked | 无底部生成区 |
| `frame`（容器） | `title` | 无 | x/y/width/height/locked | 无生成区 |
| `submap`（容器） | 无 | 无 | x/y/width/height/locked | 无生成区 |

> 老形态里参考素材经 mention token 写进提示词，不进字段声明；新架构引用归槽位/refs 归一（AGENTS §8.3），本轮不复制老 mention 镜像。

#### 2.4 宽度与锚点规则（老 → 新）

| 规则 | 老 composer | 新面板现状 | 口径 |
| --- | --- | --- | --- |
| 宽度 | `clamp(round(node.width*k*1.5), 680, 920)`（`old/components/canvas/canvas-workspace-overlays.tsx:210-213`） | `clamp(320px, 22vw, 640px)`（`new/ui/node-panel-overlay.tsx:15,72`） | **冲突待裁决**（见风险 R5）；parity plan §6 写 320–640 |
| 水平锚点 | 节点水平居中（`old/lib/canvas/canvas-overlay-layout.ts:113,120`） | 节点右上角，`anchor.x + 16`，右侧越界 clamp（`new/ui/node-panel-overlay.tsx:57-60`） | 新面板锚点右上；老居中仅参考 |
| 垂直锚点 / 翻转 | 默认节点下方 10px；下方溢出且上方可放则翻上方（`canvas-overlay-layout.ts:116-121`） | `top: anchor.y`，无翻转逻辑（`node-panel-overlay.tsx:75`）；`max-h min(70vh,560px)` 内容滚动（`:96`） | 本轮保留新锚点；翻转避让列为 W2 增强 |
| 最大高度 | `calc(100% - 84px)`（`canvas-workspace-overlays.tsx:198`） | `min(70vh,560px)`（`node-panel-overlay.tsx:96`） | 以新口径为准 |

#### 2.5 键盘与焦点行为（老 → 新）

| 行为 | 老项目证据 | 新仓库现状 |
| --- | --- | --- |
| 标题编辑 | input `autoFocus`；`onFocus` 全选；Enter 失焦提交；Esc 取消（`old/components/canvas/canvas-node.tsx:801-816`） | 新标题栏无编辑态（`new/ui/node-header.tsx:33`）；标题字段未进多数类型声明（D-B05） |
| 提示词文本域 | 焦点由 `actionsRef` 管理；内容尺寸回调驱动高度（`canvas-node-prompt-panel.tsx:664-665`） | 草稿→失焦提交（`new/ui/node-field-form.tsx:107-110`）；无独立焦点管理 |
| 菜单 Esc | 菜单内 Esc 关闭并把焦点还给触发按钮（`canvas-node-toolbar.tsx:556-563,592-596`） | 无菜单体系；面板 Esc 关闭在上层 hook（`new/ui/canvas-page.tsx:114-124`） |
| 面板 Esc | 老面板关闭由页面/hook 处理 | 同上 `canvas-page.tsx:114-124` |

---

### 3. 外部标题栏 / 状态徽章 / 尺寸标签

#### 3.1 外部标题栏（老 `old/components/canvas/canvas-node.tsx:747-842`）

- **位置**：`absolute bottom-full left-0`，`h-6`（24px），逆缩放 `scale(inverseScale)`、`transformOrigin: left bottom`（`:782-793`）；`scale < 0.35` 隐藏（`:775`，常量 `NODE_EXTERNAL_HEADER_MIN_SCALE = 0.35` `:738`）。
- **图标**：`size-3`（12px）、`strokeWidth 1.8`（`:800`）。
- **标题文字**：`text-xs`（12px）、`font-medium`（`:806,820,831`）；颜色：active → `theme.node.text`，非 active → `theme.node.label`（`:791`）；非 active 不透明度 `0.78`（`:821,831`）。
- **编辑态三态**：`editing` 输入框（`:801-816`）；`editable` 按钮 + `Pencil size-2.5`（`:817-829`）；不可编辑纯文本（`:830-834`）。
- **宽度约束**：`maxHeaderWidth = min(240, node.width*scale)`（`:778`）。

#### 3.2 尺寸标签（老 `canvas-node.tsx:740-745,836-840`）

- 内容：`naturalWidth*naturalHeight`（`formatMediaDimensionLabel`）；缺视觉媒体/尺寸非有限值返回 `null`（`:743`）。
- 位置：标题栏右侧 `ml-auto`；字号 `--fs-micro`，颜色 `theme.node.muted`，`tabular-nums`（`:837`）。

#### 3.3 状态徽章（老 `canvas-node.tsx:189-193,367,880-903`；CSS `old/styles/globals.css:14424-14463`）

- **出现条件**：`statusBadge` 派生 `:192`——`success` 仅在 `generationRevealing` 窗口内显示；`loading/error` 且内容体未渲染状态时显示；frame 不渲染（`:367`）。
- **形态**：角标 chip，`absolute top/left: var(--space-2)`，`gap: 4px`，圆角 `--r-full`，`padding: 4px 9px 4px 7px`，`fs-label`、500、`line-height: 1`；图标 12px（CSS `:14424-14443`）。
- **色调**：`loading/error` 16% 语义色底 + 语义色字（`:14444-14451`）；`success` 实心语义色底 + 阴影 + 2.4s 完成动画（`:14452-14457`）；loading 圆点 1.4s 脉冲（`:14458-14463`）。
- **文案**：loading「生成中」、error「生成失败」、success「已完成」（`:885,893,900`）。

#### 3.4 新仓库现状对照

| 项 | 老 | 新 | 差距 |
| --- | --- | --- | --- |
| 标题栏位置/逆缩放/阈值 | 上方外置、24px、逆缩放、`<0.35` 隐藏 | 同形：`h-6` 逆缩放、`<0.35` 隐藏（`new/ui/node-header.tsx:20,27-29`；阈值 `new/model/viewport.ts:42`） | 位置/阈值已对齐 |
| 标题内容 | 节点标题（可编辑） | 类型名 `t(labelKeyFor(type))`（`node-header.tsx:33`）；unknown 显示 `rawType` 徽章（`:35-39`） | 无节点标题、无编辑态（D-B05） |
| 标题字号/颜色 | 12px / active text、非 active label + 0.78 透明 | `--node-title-fs`（11px）；selected `text-node-text` 否则 `text-node-muted`（`node-header.tsx:24,32-34`；token `new/styles.css:103`） | 字号/颜色 token 已就位；非 active 0.78 透明未对齐 |
| 尺寸标签 | 右上 `naturalWidth*naturalHeight` | 无 | 缺（D-B05 关联） |
| 状态徽章 | 角标 chip（loading/error/success） | 状态是**全身体内容**：loading/error/moderation/offline/unknown/empty（`new/ui/node-status-content.tsx:16,32-36,64-164`）；失败动作本轮全 disabled（`:52`） | 无角标形态；全身体内容与角标并存与否需 W2 裁决（风险 R2） |

---

### 4. 选中态

#### 4.1 老项目选中描边 / 阴影 / 层级（`old/components/canvas/canvas-node.tsx:252,306-308`）

- **边框**：`border: 1px solid transparent`（`:306`，透明占位避免布局跳动）。
- **阴影**：选中 / 焦点相关 → `theme.node.hoverShadow`；否则 `theme.node.shadow`（`:307`）。
- **描边**：仅当 `!showChrome && isActive`（降级 LOD）时 `outline: 1px solid activeStroke`；近景完整 LOD 下不画描边，靠阴影抬升表达选中（`:308`）。
- **层级 z**：选中 / 焦点 / 连线目标 → `--z-node-active`（20）；否则 `--z-node`（10）；**选中 Video → `--z-node-toolbar`（50）**（`:252`）。
- **token 值（明暗两套，`old/lib/canvas-theme.ts`）**：

| token | light | dark |
| --- | --- | --- |
| `node.shadow` | `0 6px 18px rgba(15,23,42,.08)`（`:25`） | `0 8px 24px rgba(0,0,0,.34)`（`:96`） |
| `node.hoverShadow` | `0 10px 24px rgba(15,23,42,.12)`（`:26`） | `0 12px 30px rgba(0,0,0,.46)`（`:97`） |
| `node.activeStroke` | `#111827`（`:27`） | `#f1f1f1`（`:98`） |

#### 4.2 与容器（frame/submap）的关系

- 容器走独立外壳，不套通用节点壳（老 `canvas-node.tsx` 容器分支；新 `new/ui/canvas-node.tsx:78-95`，frame/submap 早返回）。
- 新仓库容器层级为 `z-0` 体系；节点 `z-node`/`z-node-active`/`z-node-toolbar`（`new/styles.css:65-68`）。
- 老项目连线目标（`isConnectionTarget`）与选中同档抬升 z（`canvas-node.tsx:252`）；新仓库连线投影层在 W3 落地。

#### 4.3 新仓库现状对照

- 壳：`rounded-[var(--node-radius)] border bg-node text-node-text`，默认 `border-node-stroke` + `shadow-[var(--canvas-node-shadow)]`，hover `shadow-[var(--canvas-node-hover-shadow)]`；选中 `z-node-active border-node-active ring-1 ring-[var(--canvas-node-active-stroke)]`（`new/ui/canvas-node.tsx:101-107`）。
- token 已就位：active 描边 light `#111827` / dark `#f1f1f1`（`new/styles.css:170,236`）；明暗阴影（`:175-176,241-242`）。
- **差异**：新仓库近景就画 `ring-1` 描边；老项目近景靠 hoverShadow、描边只在降级 LOD。层级规则里"选中 Video → toolbar z"新仓库未区分。

---

## 新项目落法

### 现状文件与职责（新仓库）

| 文件 | 现状职责 | 证据 |
| --- | --- | --- |
| `new/ui/node-panel-overlay.tsx` | 浮动面板壳：锚点右上、宽高、header、三段域渲染；提示词面板挂 content 段 | `:14-18,57-60,62,72,80-94,96,105-117` |
| `new/ui/node-prompt-panel.tsx` | 生成节点提示词壳：content 域表单 + 缺口文案 + disabled 生成按钮 + 目录缺口文案 | `:20-39` |
| `new/ui/node-field-form.tsx` | 按声明生成表单：声明过滤、String/Number/Enum/Bool 控件、草稿→失焦提交 | `:47-74,76-88,107-110` |
| `new/ui/canvas-node.tsx` | 通用节点壳：几何、选中态、header、手柄、状态内容分派；容器早返回 | `:78-95,97-130` |
| `new/ui/node-header.tsx` | 外置标题栏：图标 + 类型名 + unknown 徽章；无编辑态 | `:13-42` |
| `new/ui/node-status-content.tsx` | 全身体状态内容（loading/error/moderation/offline/unknown/empty） | `:16,32-36,52,64-164` |
| `new/ui/context-menu.tsx` | 右键菜单：副本 / 复制文本 / 删除 | `:83-104` |
| `new/ui/resize-handles.tsx` | 四角手柄，28px 命中区，locked 隐藏 | `:13-30` |
| `new/model/field-declarations.ts` | 声明适配器：`declarationsFor`、容器判定、域分组；不手写第二份清单 | `:76-97,105-126` |
| `new/model/generated/node-declarations.json` | 字段声明生成物（七类节点） | `:3-1136` |
| `new/styles.css` | 节点 token、z 序、明暗阴影/描边 | `:65-71,101-105,170-176,236-242,353-376` |

### W2 改动顺序（按 brief §4，写域 `web/src/features/canvas/ui/**`、`model/theme.ts`）

1. **选中态对齐**（`new/ui/canvas-node.tsx:101-107` + `new/styles.css` token 复核）：确认近景描边/阴影口径；补"选中 Video → `z-node-toolbar`"层级规则；不硬编码颜色。
2. **标题栏对齐**（`new/ui/node-header.tsx`）：补节点标题呈现、非 active 0.78 透明；标题编辑态与尺寸标签待 D-B05（字段声明先行）。
3. **节点工具条壳**（新建 `new/ui/node-toolbar.tsx`，对应老 `canvas-node-toolbar.tsx`）：单选非 frame 触发、上方居中锚定、分组容器与紧凑降级骨架；按钮先接已落地能力（信息/锁定/副本/删除/查看/复制提示词），未接能力 disabled + 缺口文案。
4. **设置面板按老 composer 重构**（`node-panel-overlay.tsx` / `node-prompt-panel.tsx` / `node-field-form.tsx`）：头部模式图标 + 标题 + 参考计数占位；参数区按声明分组；底部模型/比例/生成区骨架（disabled + 缺口）；保留"字段按声明分组"不变量。
5. **状态徽章形态**：在角标 chip 与全身体内容之间定口径（风险 R2），落在 `node-status-content.tsx` 或新增 `ui/node-status-badge.tsx`。

### 必须保留的不变量

- 字段只从声明生成物派生，面板不维护第二份 key 清单（`node-field-form.tsx:53-58`；`field-declarations.ts:10-17`）。
- 运行域字段不渲染进面板（`node-panel-overlay.tsx:16,30-37`）。
- 写路径统一草稿 → 失焦/选择提交，不在面板复制 draft 逻辑（`node-field-form.tsx:18-20,107-110`）。
- 字体/字号/颜色/圆角/间距只走 token，不引入 antd、不引第二套动效库（AGENTS §7.5、§7.10）。

### W4 token 补齐清单（老值 → 建议 token → 用途；老项目无对应 token 的 px 不自己编值）

> 新仓库 `new/styles.css` 现有：`--fs-label: 11px`、`--fs-caption: 12px`、`--fs-body: 14px`、`--r-md: 8px`、`--r-lg: 12px`、`--r-full: 9999px`、`--space-1…24`（`:28-41,45-62`）。以下为补齐项，W4 落 token 时同时进 `:root`、`.dark`、`@theme`。

| 老值（证据） | 建议 token 名 | 用在哪 | 备注 |
| --- | --- | --- | --- |
| `--fs-tiny: var(--fs-label)`（`old/styles/globals.css:92`） | `--fs-tiny: var(--fs-label)` | header-action、reference-heading、settings-trigger、submit 文字 | 新仓库缺此别名 |
| `--fs-micro: var(--fs-label)`（`globals.css:91`） | `--fs-micro: var(--fs-label)` | 节点尺寸标签 | 新仓库缺此别名 |
| `--space-half: 2px`（`globals.css:71`） | `--space-half: 2px` | submit-canvas 内边距 | 老注释：仅 1–2px 视觉微调，不作常规间距 |
| `--stroke-3: 3px`（`globals.css:302`） | `--stroke-3: 3px` | resize-handle 横线高 | 新仓库缺 stroke 刻度 |
| `--button-radius: 8px`（`globals.css:336`） | 复用 `--r-md: 8px`（`new/styles.css:59`） | footer 模型/设置/提交按钮圆角 | 不新增 token |
| `--canvas-composer-surface`（`globals.css:1281`，`workspace-surface-strong`） | 对齐新仓库浮层面 token（`--surface-float` 系列） | 面板底色 | 落地时核对新仓库浮层面变量名 |
| `--canvas-composer-control-surface`（foreground 5%，`globals.css:1282`） | `--bg-control-subtle`（新仓库若无则补） | header-action / 提交底 | color-mix 口径沿用 |
| `--canvas-composer-control-hover`（foreground 8%，`globals.css:1283`） | `--bg-control-hover` | 动作 hover / 提交 hover | 同上 |
| `--canvas-composer-shadow`（`elevation-card`，`globals.css:1284`） | 对齐 `--canvas-node-shadow`（`new/styles.css:175`） | 面板阴影 | 复用现有节点阴影档 |
| `--canvas-composer-settings-width: 138px`（`globals.css:1285`） | `--panel-settings-trigger-w: 138px`（W4 复核） | 设置触发按钮宽 | 组件固定值还是 token 待 W4 定 |
| `--canvas-composer-submit-action / -fg`（`globals.css:1282` 附近） | 主按钮底/前景 token（按钮件提供） | 提交内键 | 新仓库主按钮件落地时补齐 |
| 模型宽 `min 148 / max 220 / flex 1 1 220`（`globals.css:13153-13155`） | **不抄 px**；W4 按新面板 320–640 宽档复核 | 模型触发按钮宽 | 硬编码字面量，进 W4 复核 |
| 参考工具按钮 `min-width 28px`（`globals.css:13179`） | 不抄 px；复用 `--space-7: 28px`（`new/styles.css:35`） | 参考工具触发 | 对齐现有 space 刻度 |
| header 高 `min-height 28px`（`globals.css:12745`） | 对齐 `--node-header-height: 24px`（`new/styles.css:102`）还是 28px，W4 复核 | 面板头部高 | 老节点标题栏 24px、composer 头部 28px，二者口径需统一 |
| resize 手柄 hover 宽 `48px`（`globals.css:13370`） | 复用 `--space-12: 48px`（`new/styles.css:38`） | 手柄横线 hover 宽 | 对齐现有 space 刻度 |

---

## 差距清单

### Top 5 差距

1. **无节点级工具条**：新仓库只有右键菜单与四角手柄；老工具条的分组动作、紧凑降级、信息弹窗整套未建（老 `canvas-node-toolbar.tsx`；新 `context-menu.tsx` / `resize-handles.tsx`）。
2. **设置面板缺 composer 头部 / 参数折叠区 / 底部生成区**：新面板只有三段声明表单 + disabled 按钮；老头部的模式图标/标题/参考计数/工具动作、参数手风琴、底部模型/比例/提交区均未对齐（老 `canvas-node-prompt-panel.tsx:404-500,701-722,535-635`；新 `node-panel-overlay.tsx:80-117`、`node-prompt-panel.tsx:20-39`）。
3. **标题栏无节点标题编辑态、无尺寸标签；状态是全身体而非角标**：老标题栏可编辑 + 右上尺寸标签；老状态为角标 chip（loading/error/success）。新标题栏只显示类型名，状态铺满节点内容体（老 `canvas-node.tsx:747-842,880-903`；新 `node-header.tsx:33`、`node-status-content.tsx:16,64-164`）。
4. **选中态口径不一致**：老近景靠 hoverShadow 抬升、描边仅降级 LOD；新近景即 `ring-1` activeStroke；"选中 Video → toolbar z"层级规则未补（老 `canvas-node.tsx:252,306-308`；新 `canvas-node.tsx:103-105`）。
5. **锚点与宽度口径不同**：老 composer 水平居中、默认下方可翻转、宽 680–920；新面板锚右上、宽 320–640。**冲突待裁决（R5）**；老位置数据仅作视觉参考。

### 清单①：可复用的老项目事实（带证据）

| # | 事实 | 证据 | 来源 |
| --- | --- | --- | --- |
| F1 | 工具条单选非 frame 触发；多选/frame/拖拽中不渲染 | `old/pages/canvas/use-canvas-render-model.ts:238-240,259`；`project.tsx:3529` | 本次新查 |
| F2 | 工具条锚节点上方 30px、水平居中、避开侧栏；不上/下翻转；`data-canvas-no-zoom` 不随缩放放大 | `old/components/canvas/use-canvas-node-toolbar-position.ts:48-59`；`canvas-node-toolbar.tsx:314,322` | 本次新查 |
| F3 | 工具条分组 primary/adjust/camera/sheet/process/workspace/utility/more；compact/narrow 两档降级 | `old/lib/canvas/tool-registry/tool-definition.ts:11`；`canvas-node-toolbar.tsx:289-301` | 复用 codemap §3.3.4，代码复核 |
| F4 | 工具条 dock 44px 高、按钮 32px 高、图标 14px、文字 `fs-label`；主题色走 `theme.toolbar.*` | `canvas-node-toolbar.tsx:332,374-381,308`；`old/lib/canvas-theme.ts:40-47,111-118` | 本次新查 |
| F5 | composer 头部：模式图标 20px 容器 + 标题（`fs-caption` 600）+ 参考计数胶囊；右侧动作依次字号/风格/九宫格/特效/运镜/预设/润色/放大/关闭 | `old/components/canvas/canvas-node-prompt-panel.tsx:421-497`；CSS `old/styles/globals.css:12762-12859` | 本次新查 |
| F6 | composer 编辑区 = 参考素材架 + mention 文本域；占位按模式；底部可拖高度手柄 | `canvas-node-prompt-panel.tsx:637-680` | 本次新查 |
| F7 | composer 参数区为视频提示工具折叠手风琴，Chevron 旋转 200ms | `canvas-node-prompt-panel.tsx:701-722` | 本次新查 |
| F8 | composer 底部：模型选择器 + 参考工具 + 按模式参数控件 + 提交按钮（积分/预估/生成中） | `canvas-node-prompt-panel.tsx:535-635,502-533` | 本次新查 |
| F9 | 面板宽 `clamp(node.width*k*1.5,680,920)`；居中下方 10px，溢出翻上方；maxHeight `calc(100% - 84px)` | `old/components/canvas/canvas-workspace-overlays.tsx:198,210-213`；`old/lib/canvas/canvas-overlay-layout.ts:116-121` | 本次新查（宽度口径不沿用，见 R5） |
| F10 | 标题栏：上方外置 24px、逆缩放、`<0.35` 隐藏；图标 12px/1.8；标题 12px/medium；active text、非 active label + 0.78 透明；三态编辑 | `old/components/canvas/canvas-node.tsx:738,775,782-834` | 本次新查 |
| F11 | 尺寸标签 `naturalWidth*naturalHeight`，右上 `fs-micro` muted | `canvas-node.tsx:740-745,836-840` | 本次新查 |
| F12 | 状态角标 chip：左上 8px 内缩、gap 4px、圆角 full、padding `4px 9px 4px 7px`、`fs-label`、图标 12px；loading/error 16% 底；success 实心 + 2.4s 动画 | `canvas-node.tsx:192,367,880-903`；CSS `globals.css:14424-14463` | 本次新查 |
| F13 | 选中态：边框 1px 透明；选中 hoverShadow / 否则 shadow；描边仅降级 LOD 1px activeStroke；选中 Video 抬到 toolbar z | `canvas-node.tsx:252,306-308`；`old/lib/canvas-theme.ts:25-27,96-98` | 本次新查 |
| F14 | 七类节点声明字段差异（content/setting/structural） | `new/model/generated/node-declarations.json:3-1136` | 本次新查（codemap §5.2 类型清单已过期） |

### 清单②：新项目必须改的文件（按 W2 顺序）

| 顺序 | 文件 | 改什么 |
| --- | --- | --- |
| 1 | `new/ui/canvas-node.tsx`（`:101-107`） | 对齐选中阴影/描边口径；补"选中 Video → `z-node-toolbar`"层级；颜色只走 token |
| 2 | `new/ui/node-header.tsx` | 补节点标题呈现、非 active 0.78 透明；标题编辑态/尺寸标签待 D-B05 字段落地后接入 |
| 3 | 新建 `new/ui/node-toolbar.tsx` | 单选非 frame 触发；上方居中锚定；分组容器 + compact/narrow 降级骨架；已落地能力接按钮，未接能力 disabled + 缺口文案 |
| 4 | `new/ui/node-panel-overlay.tsx`（`:80-117`） | 头部补模式图标 + 标题 + 参考计数占位；三段域与声明分组不变 |
| 5 | `new/ui/node-prompt-panel.tsx`（`:20-39`） | 底部模型/比例/生成区骨架（disabled + 缺口）；素材架/预设/润色留 D-B03 |
| 6 | `new/ui/node-field-form.tsx` | 控件呈现按老视觉微调（字号/行高/间距走 token）；不新增声明外字段 |
| 7 | `new/ui/node-status-content.tsx`（或新增 `ui/node-status-badge.tsx`） | 按 W2 裁决补角标 chip 形态；失败动作保持 disabled |
| 8 | `new/hooks/use-canvas-commands.ts` | 补 `toggleLock` 命令（锁定/解锁写路径）；工具条 `node-lock` 复用 |
| 9 | `new/model/theme.ts` / `new/styles.css` | 复核节点 token 齐全；W4 清单缺项同批进 `:root`、`.dark`、`@theme` |

---

## 风险

- **R1 老工具条 handler 强耦合装配层**：老 `canvas-node-toolbar.tsx` 注入 40+ 页面回调（生成/资产/短剧/版本/剪辑）。搬壳时不得把这些 handler 一并搬入；未接能力按 D-B01/D-B02/D-B03 落债务，按钮 disabled + 缺口文案。
- **R2 状态形态裁决**：老项目状态是角标 chip（内容体仍渲染媒体）；新仓库是全身体状态内容。二者并存会出现"角标 + 全身体遮罩"双层。W2 需先定：媒体节点用角标 chip、空态/失败用全身体，还是按老形态两者并存。本调研不代裁决。
- **R3 技术栈红线**：老 composer 用 antd Modal/Picker/InputNumber；新栈禁引 antd（AGENTS §7.5）。放大编辑用 `Dialog`，参数控件用 `shared/ui/*`；动效只用 `motion` + CSS，不引第二套动效库。
- **R4 硬编码红线**：选中/标题/徽章颜色必须走 token（`new/styles.css:170,236` 等）；不要在组件里抄老的 `#111827` / `#f1f1f1` / `rgba(...)` 字面量。字号只允许 `--fs-*` scale（brief §5.1）。
- **R5 宽度口径冲突（待用户裁决）**：
  - parity plan §6（`canvas-frontend-parity-plan-2026-12-14.md:191`）：节点设置 = 浮动 overlay **320–640** 宽；新面板现状即此口径（`new/ui/node-panel-overlay.tsx:15,72`）。
  - 老 composer 实测：`clamp(node.width*k*1.5, 680, 920)`（`old/components/canvas/canvas-workspace-overlays.tsx:210-213`），水平居中、默认下方可翻转。
  - 各自适用场景：老 680–920 是"编辑区 + 参数 + 底部一体"的密集工作台宽面板；新 320–640 是侧挂设置面板。
  - **建议**：设置面板保留 320–640 口径；老宽档仅用于"放大编辑"独立 Dialog（D-B05），不在侧挂面板复刻。**此口径未裁决前，不把 680–920 写进新 token 或设计定稿。**
- **R6 焦点与键盘**：老面板 Esc 关闭、菜单 Esc 回焦点；新仓库 Esc 关闭在 hook（`new/ui/canvas-page.tsx:114-124`）。菜单/工具条内焦点循环与触发按钮回焦点需补，避免焦点丢失。
- **R7 职能混用**：老 composer 49KB 把头部/编辑/参数/提交/优化器混在一文件；新实现按六层拆分，头部/编辑/控件/参数各归 `ui` 段，规则回 `model`/声明，不建 `components/helpers/part2` 碎片群（AGENTS §7.10）。
- **R8 线上站点仅视觉复核**：`https://yingce.tv/canvas/p9sHQ8rmDlC2fk1BAuV9A` 不作事实证据；所有结论以老仓库代码为准（brief §3）。

---

## 债务登记建议

| 债务 ID | 内容 | 证据（文件:行） | 退出条件 | 门禁 |
| --- | --- | --- | --- | --- |
| D-B01 | **生成提交链路**：提交按钮、重试/重新生成、下载、保存素材、抠图/分层/放大/字幕/时间线/短剧采用/版本历史等依赖提交或资产/模型目录的动作，本轮不接；按钮 disabled + 缺口文案 | `old/lib/canvas/tool-registry/definitions/node-hover-tools.tsx:152-430`；`old/components/canvas/canvas-image-toolbar-tools.tsx:126-447`；`new/ui/node-prompt-panel.tsx:28-34`；命令骨架 `new/hooks/use-canvas-commands.ts:167` | task / generation / assets 合同落地，工具按声明接入写路径 | 硬门禁：提交动作未接前不得开放可点状态 |
| D-B02 | **模型 / 比例 / 数量 / 尺寸候选目录**：ModelPicker、ratio/size 枚举候选未接 logicalmodel；面板只给缺口文案 | `new/ui/node-prompt-panel.tsx:36-38`；codemap §5.2 `:340`；声明 `new/model/generated/node-declarations.json:477-530,910-977` | 模型目录与能力枚举经后端合同下发 | 软门禁：候选未接前不画假下拉 |
| D-B03 | **参考素材架 / @mention / 上传 / 预设 / 润色**：`ConnectedReferenceShelf`、`ReferenceToolsPopover`、`PresetPicker`、`CanvasPromptOptimizerDrawer`、图片/视频/音频上传入口本轮不搬；面板无参考计数 | `old/components/canvas/canvas-node-prompt-panel.tsx:430-481,563-570,643-652,682-695`；注册表上传工具 `node-hover-tools.tsx:312-336,405-416` | assets 引用归一与 mention 输入面、上传入口落地（G-05） | 软门禁：不复制老 mention token 镜像 |
| D-B04 | **工具注册体系**：分组/顺序/显隐/用户排序隐藏持久化、compact/narrow 降级规则，新仓库无对应注册表 | codemap §3.3.4 `:165-172`；`old/components/canvas/canvas-node-toolbar.tsx:289-301` | 节点工具声明注册表落地（含 applicable 谓词、排序/隐藏） | 软门禁：W2 静态按钮组须标注"排序/隐藏/降级未做" |
| D-B05 | **节点标题字段与编辑态、尺寸标签、放大编辑 Dialog、编辑区高度手柄**：当前声明仅 frame 有 `title`；text/媒体节点标题编辑、Pencil 按钮、`naturalWidth*naturalHeight` 标签、Modal 放大、resize 手柄未建 | `new/model/generated/node-declarations.json:346-359`；`new/ui/node-header.tsx:33`；老 `canvas-node.tsx:801-840`、`canvas-node-prompt-panel.tsx:726-762,677` | 标题字段进后端声明表并重生成；写路径接入后补编辑态、尺寸标签、放大 Dialog 与高度手柄 | 软门禁：字段未进声明前不做面板标题编辑控件 |
