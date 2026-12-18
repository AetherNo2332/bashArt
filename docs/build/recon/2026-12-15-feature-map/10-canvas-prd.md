# 老项目画布域 PRD 功能地图（只读侦察，2026-12-15）

> 老仓库：`F:\Trae projects\open-ai-canvas-pr3`（只读，未写、未构建、未安装依赖）。
> 新仓库：`F:\Trae projects\bashcanvas-tmp`；目标态合同以 `docs/gen2/canvas2/` 为准。
> 外观/像素级测绘已由 `docs/build/recon/old-canvas-frontend-recon-2026-12-14.md` 覆盖，本文不重测配色/尺寸/间距，只取**功能、规则、数据链路与失败态**。
> 证据形式：`file:line`；静态阅读未跑通的条目标"未验证"，不把推测写成事实。

## 1. 范围与边界

### 1.1 本次读了什么

- 后端 `backend/internal/canvas/`：根包 + 子目录 `application/`、`agentadapter/`、`capability/`、`commands/`、`connection/`、`contract/`、`document/`、`fieldsource/`、`layout/`、`materializer/`、`mediaversions/`、`previs/`、`references/`、`relation/`、`snapshots/`、`storyboard/`、`submappreset/`、`submapworkflow/`。
- 后端 `backend/internal/canvascommand/`（命令编译/审批端口层，仅 `ports.go`）。
- 后端 handler：`canvas_events.go`、`canvas_history.go`、`canvas_realtime.go`、`canvas_share.go`、`canvas_storyboard.go`、`canvas_ports.go`、`user_data_canvas.go`、`user_data.go`、`agent_cli.go`、`user_submap_preset.go`、`api.go`。
- 后端模型：`model/models_project.go`、`models_canvas_commands.go`、`models_canvas_history.go`。
- 前端 `web/src/pages/canvas/`（控制器与页面装配）、`web/src/lib/canvas/`（纯函数与工具注册表）、`web/src/services/`（`canvas-*`、`user-data-sync.ts`、`api/user-data.ts`、`api/canvas-events.ts`、`api/canvas-share.ts`、`api/canvas-storyboard-split.ts`、`api/libtv.ts`、`api/tapnow.ts`）、`web/src/types/canvas.ts`。
- 旁证：`creationplatform` 只看画布提交一侧如何调用它（`application/task_submission.go`、`platform_submission.go`），不展开其内部实现。

### 1.2 没读 / 不测绘什么

- 生成任务执行、Agent 内核、戏剧/短剧、账号计费后台、admin：本次不展开（四路已撤销）。
- `previs/` 预演系节点、`script`/`batch-table` 行表节点：gen2 已裁决**不做**，本文只登记"老有、新不做"，不提炼功能需求。
- 像素外观：沿用旧 recon 文档结论，不重复。
- 老仓库其它业务域的表结构与路由：不读。

### 1.3 外部域交界（只记 canvas 侧）

| 交界 | canvas 侧做了什么 | 依赖对方的端点/字段/事件 |
| --- | --- | --- |
| 生成提交 | 前端冻结草稿 prompt/settings/引用/fingerprint，经提交视图交给任务侧；canvas 不认识 provider | `POST /tasks`（任务域）；提交快照只存引用身份，不回写画布生成结果 |
| 任务状态回写 | 节点 `metadata.status / taskId / taskStatus / errorDetails / outputs` 由任务回写作业更新 | 任务回写经 `Surface=program` 走同一写核（老实现里经 `application/emotion_output.go` 等回填） |
| 资产 | 节点持 `assetId` / `storageKey` / `assetBindings`；媒体定位符经资源服务换可访问地址 | 资源交付端点 `/resources/:id/file`、`/public/resources/:id/file`（`handler/user_data.go:227,241,250`） |
| 事件订阅 | WS 实时通道 + 事件分页追赶，前端据事件投影安装变更 | `GET /canvas-projects/:id/events`、`WS /canvas-projects/:id/realtime` |

## 2. 能力清单

成熟度取值：`完整可用 / 半成品 / 仅后端 / 仅前端壳 / 已废弃`。节点类型与字段声明以后端 `capability` 注册表为准，前端枚举为其投影。

### 2.1 节点类型与创建

| ID | 能力 | 用户可见行为与规则 | 入口 | 数据与接口 | 老代码落点 | 成熟度 |
| --- | --- | --- | --- | --- | --- | --- |
| N-01 | 文本节点 `text` | 承载正文/提示词草稿；可写 `content`（富文本 `richText`）、`listMode`、`prompt`、`assetTags`、`assetCategory`；几何与字号 | 创建菜单"文本"；右键菜单 | 节点 `metadata.prompt/content/richText` | `backend/internal/canvas/capability/editable.go:79-81`；`web/src/types/canvas.ts:30` | 完整可用 |
| N-02 | 绘图节点 `drawing` | 原生绘图记录；绘图引擎 `tldraw` / `excalidraw` 枚举；0..1 图片底图 | 创建菜单"绘图" | `metadata.drawingEngine`、笔画数据 | `capability/editable.go:109-110`；`types/canvas.ts:31` | 完整可用 |
| N-03 | 图片节点 `image` | 生成/编辑/承载静态画面；可写提示词、画幅、尺寸、质量、透明底、数量、自由缩放、批次展开、表情编辑区域、图层上下文 | 菜单"图片"；节点工具条"生成图片" | `metadata.prompt/size/quality/transparentBackground/count/freeResize/imageBatchExpanded/emotionEdit/imageTool*` | `capability/editable.go:131-137,194-223`；`types/canvas.ts:29` | 完整可用 |
| N-04 | 视频节点 `video` | 视频生成/编辑；操作枚举：文生/图生/参考生/续拍/局部重绘/换元素/运镜/风格迁移/音频生视频/版本对比/拼接/增强；字幕条目/重点/样式 | 菜单"视频"；节点媒体工具 | `metadata.videoEditOperation/subtitleEntries/subtitleHighlights/subtitleStyle` | `types/canvas.ts:33,68,146-148`；`capability/editable.go:145-149` | 完整可用 |
| N-05 | 音频节点 `audio` | 音频生成；可写音色/格式/语速/指令/情感系数 | 菜单"音频" | `metadata.audioVoice/audioFormat/audioSpeed/audioInstructions/audioEmotion*` | `capability/contract/generation.go:53-56`；`types/canvas.ts:34` | 完整可用 |
| N-06 | Markdown 节点 `markdown` | 富文本排版节点；前端枚举在册，后端能力表未见独立声明（未验证后端字段面） | 菜单"Markdown" | 前端 `metadata.content` | `types/canvas.ts:36` | 半成品 |
| N-07 | SVG 节点 `svg` | 编辑 SVG 源码并预览矢量图；可接收 `text` 输入连线 | 菜单"SVG" | `metadata.content` | `capability/editable.go:27`；`types/canvas.ts:37` | 完整可用 |
| N-08 | HTML 节点 `html` | 编辑 HTML 源码，隔离预览；可接收 `text` 输入连线 | 菜单"HTML" | `metadata.content` | `capability/editable.go:28`；`types/canvas.ts:38` | 完整可用 |
| N-09 | 全景节点 `panorama` | 查看上游全景图并配置投影（球面/柱面）、来源模式（AI/图片）、智能底座；最多 1 张图片输入 | 菜单"全景" | `metadata.panoramaConfig` | `capability/editable.go:29,105-106`；`types/canvas.ts:39` | 完整可用 |
| N-10 | 媒体转换节点 `media-conversion` | 选择转换操作：灰度/边缘线稿/线稿/深度/姿态/抠图；结果由转换服务管理；可接 1 图或 1 视频 | 菜单"转换" | `metadata.mediaConversion.operation`、`status=idle` | `capability/editable.go:30,107-108`；`types/canvas.ts:40` | 完整可用 |
| N-11 | 角色卡 `character` | 引用账号角色资产：设定/三视图/绑定声音；节点是 `text` + `workflowKind=character` 的变体；**不能凭空 add_node**，须经角色创建动作打包形象与声音；提交时校验版本 | 角色库弹窗/Agent 动作 | 角色资产 ID + 版本 ID + 声音 | `capability/builtin.go:126-142` | 完整可用 |
| N-12 | 背板/文件夹 `frame` | 视觉容器：子节点经 `parentId` 归属；折叠/展开尺寸；文件夹样式 6 种、主题 4 种；可挂项目素材文件夹；拖入按容纳规则校验 | 画布右键"新建文件夹"；菜单"背板" | `metadata.frame.collapsed/expandedWidth/expandedHeight`、`metadata.folder.style/theme/assetFolderId` | `web/src/lib/canvas/canvas-frame.ts:11-29,31-33`；`capability/editable.go:82-91` | 完整可用 |
| N-13 | 子画布 `submap` | 作用域命名空间容器（非视觉分区）：子节点仍在顶层数组，靠 `scopeId` 归属；v1 不允许嵌套；折叠只隐藏子节点；ID 带 `${scopeId}__` localId 前缀 | 菜单"子画布"；右键"切换子画布" | `metadata.scopeId` | `web/src/lib/canvas/canvas-submap.ts:4-6,13,21,26,39`；`types/canvas.ts:42` | 完整可用 |
| N-14 | 【不做】行表节点 `script` / `batch-table` | 老实现的分镜脚本行表、电商批量换装表；U3 已语义级退役，仅保留声明兼容旧画布 | 旧画布残留；Agent 可见面已移除 | `metadata.storyboard.rows` / `metadata.batchTable` | `capability/builtin.go:59-112`；`types/canvas.ts:32,41` | 已废弃 |
| N-15 | 【不做】previs 预演系 | 白膜/深度/法线/世界场景等 previs 节点与工作台 | previs 模板弹窗、预演台 | `metadata.previsSceneId/ShotId/...` | `backend/internal/canvas/previs/`（17 文件）；`types/canvas.ts:145-147` | 已废弃方向 |

### 2.2 编排、选择与视口

| ID | 能力 | 用户可见行为与规则 | 入口 | 数据与接口 | 老代码落点 | 成熟度 |
| --- | --- | --- | --- | --- | --- | --- |
| O-01 | 创建菜单 | 主工具条"+"展开 420px 添加菜单；右键画布空处弹出上下文菜单；菜单项为扁平清单（文本/图片/视频/音频/绘图/SVG/HTML/Markdown/全景/转换/背板/子画布），分组顺序见注册表 | 主工具条 `Plus`；右键菜单 | 菜单工具由注册表解析 | `web/src/lib/canvas/tool-registry/definitions/add-node-menu-tools.tsx:18,33,46,58,71,85,98,112,126,138,152`；`pages/canvas/canvas-project-context-menu.tsx:17-23` | 完整可用 |
| O-02 | 多选与减选 | `shift/meta/ctrl` 点选累加；`alt` 点选减选；框选（box-select）；锁定节点排除拖移；父-子、批次子节点随父拖动 | 画布手势；工具条抓手/框选切换 | `selectedIds` 集合 | `pages/canvas/use-canvas-selection-controller.ts:178-179`；`tool-registry/definitions/main-toolbar-tools.tsx:7,14` | 完整可用 |
| O-03 | 对齐与分布 | 选中 ≥2：左/水平居中/右/上/垂直居中/下 6 种对齐；≥3：水平分布、垂直分布 | 选中工具条 | 节点 `position/width/height` | `tool-registry/definitions/selection-toolbar-tools.tsx:13,25,37,49` | 完整可用 |
| O-04 | 自动排列 | 选中 ≥2：行排/列排/网格/流式四种自动布局 | 选中工具条 | 重写子节点坐标 | `selection-toolbar-tools.tsx:61,73,85,97` | 完整可用 |
| O-05 | 对齐辅助线与吸附 | 拖动时出对齐辅助线，阈值 7px 世界坐标（`7/k` 屏距）；锚点 X 左/中/右、Y 上/中/下 | 拖动手势 | 纯前端计算 | `pages/canvas/use-canvas-selection-controller.ts:251,304`（旧 recon §6 同向） | 完整可用 |
| O-06 | 复制粘贴 | 内部剪贴板优先；系统剪贴板（JSON）兜底；支持复制节点、复制生成副本、创建副本；粘贴按位置偏移 | `Mod+C` / `Mod+V`；右键菜单 | 剪贴板负载含节点/连线 | `pages/canvas/canvas-clipboard.ts:12,15,18,21,24,27,30,33`；右键 `onCopyNode/onCreateGenerationCopy/onDuplicate`（`canvas-project-context-menu.tsx:28-30,90-98`） | 完整可用 |
| O-07 | 撤销/重做 | 前端快照栈：past/future，past 上限 50；180ms 防抖提交；覆盖节点/连线/会话/外观/背景/显示信息；**不持久化到服务端** | `Mod+Z` / `Shift+Mod+Z` / `Mod+Y`；工具条撤销/重做 | 本地内存快照 | `pages/canvas/use-canvas-history.ts:179`；`main-toolbar-tools.tsx:29,40` | 完整可用 |
| O-08 | 缩放与平移 | 放大/缩小/1:1/适配内容/适配选中；抓手平移；小地图定位（外观见旧 recon §4） | `Mod+=` / `Mod+-` / `Mod+0/1/2/3`；缩放控件 | 视口变换 `{x,y,k}` | `pages/canvas/use-canvas-keyboard.ts:52-57,72-77`；`types/canvas.ts:20-24` | 完整可用 |
| O-09 | 节点锁定 | `locked` 标记：锁定节点不参与拖移；锁定是结构字段 | 节点工具条锁 | `metadata.locked` | `capability/editable.go:72`；旧 recon §6 | 完整可用 |
| O-10 | 节点搜索 | 按标题/内容检索画布节点，定位跳转 | `Mod+F`；顶栏搜索 | 本地节点过滤 | 旧 recon §2.1（`CanvasNodeSearchModal`，`project.tsx:3142`） | 完整可用 |
| O-11 | 专注模式 | 隐藏侧栏/顶栏的纯净编辑态 | `Shift+Mod+F`；顶栏 Focus | 本地 UI 态 | `use-canvas-keyboard.ts:63`；旧 recon §2.1 | 完整可用 |
| O-12 | 批量连线 | 选中多节点一键建立引用连线 | `Alt+L`；选中工具条 | 批量写 connection | `use-canvas-keyboard.ts:65`；`selection-toolbar-tools.tsx:109` | 完整可用 |
| O-13 | 参考组创建 | 选中 ≥2 创建参考分组 | 选中工具条 | 分组节点 + 连线 | `selection-toolbar-tools.tsx:85` | 完整可用 |
| O-14 | 合并视频 | 选中 ≥2 视频节点合并 | 选中工具条 | 生成合并任务 | `selection-toolbar-tools.tsx:97` | 半成品（执行细节未验证） |
| O-15 | 选中发送 Agent | 把选中节点上下文送交画布 Agent 面板 | 选中工具条/右键 | Agent 会话上下文 | `selection-toolbar-tools.tsx:109`；`canvas-project-context-menu.tsx:50` | 完整可用 |
| O-16 | 快捷键全集 | 缩放：`Mod+=/NumpadAdd`、`Mod+-/NumpadSubtract`、`Mod+0`、`Mod+1/2/3`；编辑：`Mod+S` 保存、`Mod+F` 搜索、`Shift+Mod+F` 专注、`Alt+L` 批量连线、`?` 快捷键面板；历史：`Mod+Z`、`Shift+Mod+Z`/`Mod+Y`；`Mod+A` 全选、`Mod+C/V`；`Delete/Backspace` 删节点/连线；`Esc` 取消/退出 | 画布快捷键；`CanvasShortcutsModal` | 输入框/工具栏内跳过 | `use-canvas-keyboard.ts:52-90`；旧 recon §6 | 完整可用 |

### 2.3 引用、连线与资产绑定

| ID | 能力 | 用户可见行为与规则 | 入口 | 数据与接口 | 老代码落点 | 成熟度 |
| --- | --- | --- | --- | --- | --- | --- |
| R-01 | 连线落库 | 节点端口拖线创建 connection，`fromNodeId/toNodeId` 持久化在文档；连线有自己的增/改/删操作与期望基线 | 端口拖拽；连线菜单 | `connections[]` | `backend/internal/canvas/operations.go:33-43`（connection op 形状）；`web/src/types/canvas.ts` `CanvasConnection` | 完整可用 |
| R-02 | @mention 槽位 | 提示词内 `@` 选择参考节点/角色/技能/工具；生成一条受管连线；成环拒绝；锁定节点不可被引用 | 提示词编辑器 mention 菜单 | `metadata.referenceNodeIds` + managed connection | `web/src/lib/canvas/canvas-text-mention.ts:14,18,21`；`backend/internal/canvas/references/reconcile.go:93-125,148` | 完整可用 |
| R-03 | 资产绑定 | 节点可绑定账号资产：`assetId`、`storageKey`、`assetBindings`（角色 + 优先级）；角色引用带请求版本 ID | 资产选择器弹窗 | `metadata.assetId/storageKey/assetBindings/characterReferences` | `web/src/lib/canvas/canvas-node-asset.ts:14,17,21`；`types/canvas.ts:92-104,117-172` | 完整可用 |
| R-04 | 引用标签与计数 | 引用槽位按角色出标签：图片/角色/绘图/视频/音频/文本/技能/工具；槽位计数显示在连线上 | 连线/参考架渲染 | 槽位标签 | `web/src/lib/canvas/canvas-reference-slots.ts:9,13,16` | 完整可用 |
| R-05 | 提示词句柄解析 | 提示词内 `{{ref:bindingID}}` 句柄在提交时解析为 provider 媒体槽位；文本绑定无媒体槽；句柄缺失/残留 → 整体失败 | 提交前解析 | `ReferenceBinding{ID,NodeID,MediaType,Role,Resolution}` | `backend/internal/canvas/references/prompt.go:10,13,17,30,36-38`；`references/resolve.go:107` | 完整可用 |
| R-06 | 角色一致性引用 | 角色引用解析到具体形象图/声音版本；版本缺失时对应引用不可用 | 角色引用弹窗 | `resolvedCharacterVersions/resolvedCharacterVoices` | `types/canvas.ts:167-168`；`capability/builtin.go:129-137` | 完整可用 |

### 2.4 生成、任务与媒体工具

| ID | 能力 | 用户可见行为与规则 | 入口 | 数据与接口 | 老代码落点 | 成熟度 |
| --- | --- | --- | --- | --- | --- | --- |
| G-01 | 单节点生成 | 按节点类型出文/图/视频/音频；人选提示词、模型、数量、比例、时长、质量等；提交前冻结 | 节点"生成"按钮；提示词面板生成 | 冻结提交：`frozenPrompt/settings/count/references/fingerprint` | `web/src/lib/canvas/canvas-generation-submission.ts:40-47,54,66-68` | 完整可用 |
| G-02 | 提交冻结与两层分离 | 画布只存带 @ 槽位的草稿 prompt；技能/风格处理后的模型提示词只进生成请求与任务快照，不回写草稿 | 提交函数内 | `canvasGenerationPromptMetadata` 只回存草稿 | `canvas-generation-submission.ts:30-35` | 完整可用 |
| G-03 | 活跃任务面板 | 面板列出进行中任务：阶段、进度、积分预估、取消；折叠/展开；部分失败状态 | 左侧任务 tab / 浮动面板 | 任务域状态订阅 | `components/canvas/canvas-active-task-panel.tsx:41,85,189,229` | 完整可用 |
| G-04 | 节点失败态与重试 | 节点 `status: idle/success/loading/error`；`errorDetails`；失败可重试；批次根/子状态独立 | 节点工具条 retry | `metadata.status/errorDetails/taskStatus/taskStage` | `types/canvas.ts:53`；`commands/editor_image_batch.go:65-68` | 完整可用 |
| G-05 | 媒体版本 | 节点保留多版本 `mediaVersions[]` + `currentMediaVersionId`；采纳/回退受纪元/代际双守卫；版本标签 | 版本弹窗/工具条 | `metadata.mediaVersions/currentMediaVersionId/versionOfNodeId/versionLabel/versionPrimary` | `backend/internal/canvas/mediaversions/`；`commands/media_versions.go` | 完整可用 |
| G-06 | 节点存为资产 / 下载 / 查看 | 媒体或文本节点可存入账号资产库；可下载内容；可查看大图/视频预览 | 右键菜单；节点工具条 | 资产新建条目 | `canvas-node-asset.ts:14-70`；`canvas-project-context-menu.tsx:33-34` | 完整可用 |
| G-07 | 图片裁剪 | 本地框选裁剪后上传为新结果 | 媒体对话框 | 裁剪后 dataUrl → 上传 | `pages/canvas/use-canvas-media-tools.ts:270-278`；旧 recon §8.2 `canvas-node-crop-dialog.tsx` | 完整可用 |
| G-08 | 区域编辑 / 抠图 | mask 选区局部重绘；图层分解；抠图转换；表情编辑区域 | 媒体对话框 | 区域坐标 + 源节点 + 图层索引 | `capability/editable.go:136-137,183-191`；旧 recon §8.2 图层分解/区域编辑弹窗 | 完整可用 |
| G-09 | 放大 / 超分 | 本地放大（`upscaleDataUrl`）与后端视频增强两条路径；结果落回节点 | 媒体对话框/状态对话框 | 结果资源 | `use-canvas-media-tools.ts:22,1772-1780,2088`；旧 recon §8.2 AI 超分 | 半成品（双路径并存，边界未核实） |
| G-10 | 抽帧 / 抽音频 | 视频节点抽取关键帧为图片节点；抽取音轨为音频节点 | 节点工具条 | 新节点 + 引用源 | `use-canvas-media-tools.ts:354,404,443` | 完整可用 |
| G-11 | 剪辑 / 片段 / 增强 / 拼接 | 视频片段选择、续拍、增强、多视频合并 | 视频对话框 | 视频编辑操作枚举 | `types/canvas.ts:68`；`use-canvas-media-tools.ts:57,526,625` | 完整可用 |
| G-12 | 字幕 | 视频节点字幕条目、重点高亮、样式编辑 | 字幕对话框 | `metadata.subtitleEntries/Highlights/Style` | `capability/editable.go:146-148`；旧 recon §8.2 `CanvasSubtitleDialog` | 完整可用 |
| G-13 | 图片批次 | 批次根 + 子节点；根可展开/收起；子节点随根拖动；失败重试按批次归并 | 批量设置弹窗 | `metadata.isBatchRoot/batchRootId/batchChildIds/primaryImageId/imageBatchExpanded` | `capability/editable.go:132-133`；`editor_image_batch.go:65-68` | 完整可用 |

### 2.5 画布级：列表、导入导出、分享、历史、预设、协同

| ID | 能力 | 用户可见行为与规则 | 入口 | 数据与接口 | 老代码落点 | 成熟度 |
| --- | --- | --- | --- | --- | --- | --- |
| C-01 | 画布列表 / 新建 / 重命名 / 删除 | 分页列表、搜索、排序；新建即打开；标题行内编辑；删除确认 | 顶栏菜单；画布列表页 | `GET /canvas-projects`、`DELETE /canvas-projects/:id` | `web/src/services/api/user-data.ts:112,183,210`；`handler/user_data_canvas.go:18,134` | 完整可用 |
| C-02 | 本地存档导入 | 导入 ZIP：manifest v4，节点/连线按 id 去重合并，绑定资产，先落本地再同步远端 | 导入入口 | 存档 manifest | `web/src/lib/canvas/canvas-import-save.ts:20,34,41` | 完整可用 |
| C-03 | 第三方来源导入 | LibTV 按 uuid 导入；TapNow 按分享 id 导入 | 顶栏第三方导入下拉 | `POST /canvas-projects/:id/import/libtv`、`/import/tapnow` | `web/src/services/api/libtv.ts:74`；`api/tapnow.ts:56` | 完整可用 |
| C-04 | 导出 | 导出 ZIP：projects.json manifest + 引用文件 + 绘图；子画布可导出自包含工作流 | 菜单/右键子画布预设 | 导出打包 | `web/src/lib/canvas/canvas-export.ts:23,28,37,46,54` | 完整可用 |
| C-05 | 分享 | 生成分享 token：可选有效期天数、轮换 token；公开读投影走元数据白名单，剔除 `apiKey/storageKey/taskId/taskStatus/references` 等敏感键 | 顶栏分享按钮；分享弹窗 | `GET/POST/DELETE /canvas-projects/:id/share`；`/share/canvas/:token` | `handler/canvas_share.go:14,28,48,38-64`；`web/src/services/api/canvas-share.ts:18,22,26` | 完整可用 |
| C-06 | 历史版本回看与恢复 | 服务端快照列表（节点/连线数、字节、原因、时间）；查看快照投影；恢复须带当前 revision，基准不符 → 409 | 版本历史抽屉 | `GET /history`、`GET /history/:sid`、`POST /history/:sid/restore` | `handler/canvas_history.go:13,28,50`；`web/src/services/api/user-data.ts:96,100,104` | 完整可用 |
| C-07 | 子画布预设 | 用户私有 submap 预制件，上限 200 个；服务端持有 id/version/revision，覆盖客户端传入值 | 子画布右键"存为预设" | `GET/POST/PATCH/DELETE /user-submap-presets` | `backend/internal/canvas/user_submap_preset.go:17,25,29-47`；`handler/user_submap_preset.go:20,34,54,74` | 完整可用 |
| C-08 | 实时通道 | WS 推送光标/拖拽 presence；心跳；presence 消息限流 80 条/秒；断线/welcome/invalidate 触发保守核对 | 打开画布自动订阅 | `WS /canvas-projects/:id/realtime` | `handler/canvas_realtime.go:14`；`web/src/services/canvas-realtime-client.ts:25` | 半成品（presence 协同，gen2 不做） |
| C-09 | 编辑租约 | 节点级编辑租约：acquire/renew/release；前端 2s 心跳续期；租约冲突拒绝 | 编辑节点时 | `POST /canvas-projects/:id/edit-lease` | `backend/internal/canvas/edit_leases.go:14-17,43-69`；`web/src/services/api/user-data.ts:108` | 完整可用 |
| C-10 | 同步状态与事件追赶 | 六态：synced/pending_local/submitting/catching_up/resetting/conflict；事件分页追赶 + 水位核对；轮询间隔 30s（在线无 agent）/2s（agent 活跃） | 顶栏同步图标 | `GET /sync-status`、`GET /events` | `pages/canvas/use-canvas-project-lifecycle.ts:385,395-417`；旧 recon §9 | 完整可用 |
| C-11 | 预设/风格选择 | 节点预设选择器、风格选择器弹窗；提示词内 mention 风格/九宫格/特效/运镜 | 提示词面板头部 | 预设/风格条目 | `components/canvas/canvas-preset-picker.tsx:14`；旧 recon §7（`CanvasStylePickerModal`） | 半成品（条目来源与持久化未逐项核实） |

## 3. 代码地图（入口 → 子模块 → 数据结构）

> 后端行数为非测试 `.go` 粗略统计（`Measure-Object -Line`），只作形状判断，不作结构判据。

### 3.1 后端目录形状（`backend/internal/canvas/`）

| 子目录 | 文件数 / 非测试行 | 装了什么 | 结论级判断 |
| --- | --- | --- | --- |
| 根包 | 51 / 4685 | 旧操作集 `operations.go`/`operations_apply.go`、整文档服务 `Service`、历史 `canvas_history.go`、分享 `canvas_share.go`、租约 `edit_leases.go`、资产守卫 `canvas_asset_guard.go`、平台提交 `platform_submission.go`、用户预设 `user_submap_preset.go` | 旧写核 + 画布聚合根，直接持有 repository |
| `application/` | 20 / 1610 | 任务提交、输出处理、故事板编排、适配层 `adapters/` | 编排与能力调用混在一起；直接 import 了 assets/task 实现（见 §7） |
| `agentadapter/` | 348 / 47598 | Agent 媒体流、画布运行时、故事板适配、命令运行操作、鉴权、端口 | 占后端画布近 2/3 行；按媒体流程/agent 表面切分，未按不变量子包 |
| `commands/` | 92 / 12587 | 新命令核：`Service.Execute`、`Plan`、契约 `contracts.go`、字段持久化/合并、事件投影、历史回放、媒体版本、各编辑器动作、上游纯函数 `upstream_pure.go`（156KB） | 第二套写核与字段行存储；与根包旧操作集并存 |
| `capability/` | 34 / 4005 | 节点类型注册表、字段声明、连接策略、引用 admission | 唯一接近"字段声明真源"的位置，但被两套写核各自翻译 |
| `connection/` `relation/` | 4+3 / 234+173 | 连线策略、投影/迁移 | 连线是落库实体，另有 relation 投影层 |
| `references/` | 9 / 686 | 绑定解析、引用对账、提示词句柄、输出绑定 | 引用在连线/绑定/句柄/生成绑定之间多份派生 |
| `contract/` | 5 / 507 | 无凭证生成合同：模型选择、Options、引用绑定 | 设定域合同，与节点 metadata 平铺键并存 |
| `document/` | 10 / 1333 | node-json v1 文档解析/规范化/字段块 | 文档是一等 JSON 结构 |
| `fieldsource/` `layout/` `materializer/` `mediaversions/` `snapshots/` `storyboard/` `previs/` `submappreset/` `submapworkflow/` | 合计约 52 / 5200 | 字段行源、布局、物料化、版本、快照、分镜、预演、预设、子画布工作流 | 多数是老形状留下的独立专项包；gen2 计划把 materializer/mediaversions 并入字段与快照 |

### 3.2 三条写入链路（并存）

1. **用户/前端旧操作集**：`PATCH /canvas-projects/:id/operations`（`handler/user_data_canvas.go:111`）→ `Service.ApplyUserCanvasOperations`（`operations_apply.go:72`）→ 旧文档行 + mutation 回执。
2. **Agent 命令核**：`POST /agent/canvas-cli/execute`（`handler/agent_cli.go:19`）→ `canvascommand` 编译/审批端口（`canvascommand/ports.go:38,113,144,149`）→ `commands.Service.Execute`（`commands/service.go:465`）→ 字段行 + 实体版本 + 回执 + 事件 + actor 前向/逆向历史。
3. **任务回写**：任务结果经 `application/` 适配层回填节点运行态字段（如 `application/emotion_output.go:21-48`）。

### 3.3 持久化结构（`model/`）

- `canvas_projects`：行级元数据 `ID/UserID/ProjectID/Title/Revision/时间戳`（`models_project.go:411-419`）。
- 新命令核表：`CanvasDocumentEpoch`（epoch + EventSeq + 删除标记）、`CanvasEntityVersion`（实体 version/generation）、`CanvasEntity`（生命周期）、`CanvasField`（叶子字段 JSON + CommitRevision + OperationID）、`CanvasCommandReceipt`（幂等回执）、`CanvasCommandEvent`（事件流）、`CanvasActorHistory`（forward/inverse/期望版本）、`CanvasCommandResource`、`CanvasCreateReceipt`（`models_canvas_commands.go:5-100`）。
- 快照：`CanvasSnapshot`（revision/节点连线数/字节/原因/`PayloadJSON` 兼容副本 + `BaselineJSON` 字段行基线）+ `CanvasSnapshotResource`（`models_canvas_history.go:7-29`）。

### 3.4 Handler 入口清单

| 路由 | 处理 | 落点 |
| --- | --- | --- |
| `GET /canvas-projects` | 分页列表 | `user_data_canvas.go:18` |
| `GET /canvas-projects/:id` | 取文档（ETag 304） | `user_data_canvas.go:45` |
| `GET /:id/sync-status` | revision/服务端时间/租约/agent 活跃 | `user_data_canvas.go:71`；`edit_leases.go:26-41` |
| `POST /:id/edit-lease` | 租约 acquire/renew/release | `user_data_canvas.go:88`；`edit_leases.go:43` |
| `PATCH /:id/operations` | 旧操作集提交 | `user_data_canvas.go:111` |
| `DELETE /:id` | 删除画布 | `user_data_canvas.go:134` |
| `GET /:id/events` | 事件分页读面 | `canvas_events.go:17` |
| `GET /:id/history` `/history/:sid` `/history/:sid/restore` | 快照列表/查看/恢复 | `canvas_history.go:13,28,50` |
| `WS /:id/realtime` | presence 实时通道 | `canvas_realtime.go:14` |
| `GET/POST/DELETE /:id/share` | 分享状态/创建/撤销 | `canvas_share.go:14,28,48` |
| `POST /:id/storyboard/split` | 分镜拆镜（退役方向） | `canvas_storyboard.go:14` |
| `POST /agent/canvas-cli/execute` | Agent 命令直执行 | `agent_cli.go:19` |
| `GET/POST/PATCH/DELETE /user-submap-presets` | 子画布预设 | `user_submap_preset.go:20,34,54,74` |

### 3.5 前端形状（不重测外观，只列职责）

- 页面装配：`pages/canvas/project.tsx`（3971 行，单文件混装装配/Provider/面板/视口/手势/取数，旧 recon §1 已点名）。
- 控制器：`use-canvas-*.ts` 一组（历史、选择、连接、视口、上传、媒体工具、节点操作、节点编辑器、生命周期、id 分配、项目生命周期等）。
- 纯规则：`lib/canvas/`（帧/子画布/引用槽位/文本 mention/节点资产/导出导入/剪贴板/生成提交/工具注册表定义）。
- 服务：`services/canvas-event-consumer.ts`（55KB 事件投影编排）、`canvas-generation-consumer.ts`（33KB 结果回填）、`canvas-edit-leases.ts`、`canvas-realtime-client.ts`、`canvas-event-sync/`、`canvas-image-*` 一组图层/裁剪/超分、`user-data-sync.ts`（本地落库 + 远端同步 + 操作差分构造）。
- API 薄壳：`services/api/user-data.ts`、`canvas-events.ts`、`canvas-share.ts`、`canvas-storyboard-split.ts`、`libtv.ts`、`tapnow.ts`。

## 4. 不变量与可测断言

> 只列老实现中**真实成立**的规则及其失败语义；能写成窄测试的标注断言方向。

1. **操作集白名单**：旧操作只认 `create_canvas/create_node/patch_node/remove_node/create_connection/update_connection/remove_connection/set_field`（`user-data.ts:47-60`）；未知类型应被拒。断言：非法 op → 错误分类，不落库。
2. **幂等回执**：同 `MutationID` 且请求体 digest 一致 → 返回原回执；同 ID 体不一致 → `canvas_mutation_id_reused`（`operations_apply.go:83,116,149-150`）。新命令核按 `OwnerID+CanvasID+Epoch+ActorID+ClientID+OperationID` 作回执键，体不一致 → `operation_id_reused`（`commands/service.go:486-493`）。
3. **版本基线冲突**：旧路径字段 `Before/Expected` 不匹配 → `ErrCanvasOperationConflict`（`operations.go:481-497`）；revision/租约错误在提交边界映射（`operations_apply.go:102-108`）；新路径 `BaseRevision != row.Revision` → `revision_conflict`（`commands/service.go:401-402,546-547`）；实体 generation 基线不符 → `entity_version_conflict`（`commands/service.go:529-533`）。
4. **文档世代**：恢复历史会换 epoch；命令携带的 `DocumentEpoch` 不符 → `document_epoch_mismatch`（`commands/service.go:483-485`）。
5. **已删目标**：写入已删节点/连线 → `entity_deleted`/对象缺失，不复活（`commands/service.go:497-515`）。
6. **引用成环**：对账阶段检测引用环，拒绝成环绑定（`references/reconcile.go`）。断言：A→B 再 B→A 引用 → 失败。
7. **句柄完整解析**：提示词 `{{ref:id}}` 必须全部解析到有效媒体槽位；残留句柄或缺失绑定 → `invalid_prompt_reference` / `prompt_reference_missing`，整体失败（`references/prompt.go:30,36-38`）。
8. **输入绑定策略**：节点连接策略 `MaxInputCount` / `AcceptedInputKinds` 在能力声明里（`capability/editable.go:29-30`）；超限/错类输入应被 admission 拒绝。
9. **分享投影脱敏**：公开投影只走白名单元数据；`apiKey/storageKey/taskId/taskStatus/...` 强制剔除（`canvas_share.go:38-64,302-311`）。
10. **快照恢复基准**：恢复历史必须带当前 revision；基准不符 → 409（`handler/canvas_history.go:109-115` 测试）。
11. **子画布不嵌套**：v1 只有一层 submap；子节点靠 `scopeId`，拖入背板不改作用域（`canvas-submap.ts:4-6`；`canvas-frame.ts:103-104`）。
12. **本地草稿与服务端事实分离**：编辑器保留未确认本地态；远端投影安装不回写本地 observed 基准（`use-canvas-project-lifecycle.ts:318-320,436-446`）。

## 5. 与 canvas2 / 新框架的对应关系

### 5.1 能力维度逐条差异表

> 性质：`冲突`（gen2 已定但老实现相反）/ `未覆盖`（老有而 gen2 未定，需补决策）/ `一致`（方向相同）。

| 能力维度 | 老实现行为（证据） | gen2 已裁决 | 差异性质 |
| --- | --- | --- | --- |
| 写入语义 | 两套写核并存：旧操作集 PATCH /operations + 新命令核 Execute；命令里可带整份 `Document` 快照与 Plan（`commands/contracts.go:33-52`）；前端由整份本地快照 diff 出操作数组（`user-data-sync.ts:1286`） | 唯一 `Command` = 一个 op = 一次 `Write.Apply`；无 Document 对象、无整份保存、无 planner；op 内只有 `set/unset`（AGENTS.md §8.1；`05-facades-and-consumers.md:24-36,42`） | 冲突 |
| 字段真源 | 节点 metadata 平铺大量键；能力声明、旧操作集、新命令合同、前端枚举四处翻译（`editable.go:153` 保留旧键快照；`contract/generation.go:59-60`） | 字段声明表是唯一真源；暴露扁平 key ↔ 存储路径映射表是正式合同（`02-node-model.md:37-73`） | 冲突 |
| 并发与冲突 | 乐观基线：revision/实体版本不符即**拒绝**（`revision_conflict` / `entity_version_conflict`）；前端另有编辑租约防同时编辑 | 字段级 LWW：同 `(nodeId,path)` 后到覆盖，不拒绝不合并；`BaseVersion` 不一致只回执 `superseded` 事后通知（`05-facades-and-consumers.md:55-63`） | 冲突 |
| 操作面 | user（旧操作集）/ agent（CLI 命令核）/ program（回写）三条路径；鉴权与面判断散在各写核；权限在域内自判（`commands/service.go:43-57`；`agentadapter/authz.go:33`） | 三面 `user/program/agent` 同级，同一写核、同一套字段声明校验与回执；`Surface` 只作来源标注不作权限依据；权限归 `Authorizer`（`05-facades-and-consumers.md:38,107`） | 冲突 |
| 引用归一 | 四份来源：连线 connection、`referenceNodeIds`/inputBindings、`generationSettings.referenceBindings`、提示词 `{{ref:}}` 句柄；各自去重与排序（`references/resolve.go:107`；`prompt.go:17`；`contract/generation.go` referenceBindings） | 唯一 `refs` 模块：槽位/@/资产绑定 → `ref1..N`；只读槽位不读 edge；排序全序、编号连续单调（`07-reference-resolution.md:5,17,31-57`） | 冲突 |
| 连线 | 连线落库为实体，有独立增改删 op 与投影/迁移包（`connection/`、`relation/`） | 连线只是槽位投影，无表无写入口；手工视觉边只存前端本地（`04-connection-projection.md:5,25-36`） | 冲突 |
| 提交路径 | 画布提交编排走 `application/task_submission.go` + `platform_submission.go`；画布侧自己解析模型/渠道可用态、拼提交指纹与绑定键；输出处理在 `application/emotion_output.go` 直接改 task.ResultJSON | 画布不在提交写路径：只出 `submission` 只读视图；冻结/fingerprint/wire 映射归 `generation`；task 只认泛化 Submission（`05-facades-and-consumers.md:126-151`） | 冲突 |
| 读权限 | 域内 inline 构造 Principal 并比对 OwnerID/Role（`operations_apply.go:122`；`agentadapter/authz.go:33`；`commands/service.go:56-57`） | 端口 `Authorizer.Authorize(action,target)`，fail-closed；越权读统一 404 + `entity_deleted`（`05-facades-and-consumers.md:117-118`；AGENTS.md §8.2） | 冲突 |
| 历史与订阅 | 服务端快照 20 条、5 分钟节流；actor forward/inverse 前向逆向历史；WS presence 光标/拖拽；事件分页追赶（`snapshots/history.go:41-47`；`models_canvas_commands.go:66-80`；`canvas_realtime.go:14`） | 订阅事件是安装唯一权威，回执 changes 只作 ACK；游标不透明、零事件 ≠ 追平；不做 presence/OT/CRDT（`05-facades-and-consumers.md:67-81`） | 部分冲突：事件权威分离与游标规则未定全量对齐；presence/协同编辑 gen2 不做 |
| 运行态字段 | `status/taskId/taskStatus/taskProgress/taskStage/errorDetails` 等平铺在节点 metadata，分享投影时剔除（`canvas_share.go:60-64`） | 运行域字段声明 `Domain=runtime`、`Writers=[program]`；人/Agent 只读；未声明面写入 → `invalid_command`（`02-node-model.md:28-30`） | 冲突 |
| 媒体版本 | 独立 `mediaversions` 包：版本列表 + 输出归属 + A→B→A 采用封锁 + 纪元/代际双守卫 | 退化为节点 `outputs[]` + `currentOutputId` 字段 + 一条 CAS 规则（`02-node-model.md:32-35`） | 冲突 |
| 素材/资产边界 | 画布侧存 storageKey 并在输出处理里直接调 `assets.FileURL`、算上传幂等键（`emotion_output.go:32,43`） | URL 签发/资源元数据/版本钉住归 `assets`+`storage` 能力包；画布只持引用身份（AGENTS.md §3.1 能力包表） | 冲突 |
| 模型能力 | 提交侧经端口读渠道/模型启用态，但 mediaflow 直接 import `generation/logicalmodel/providercatalog`（`agentadapter/mediaflow/model_query_rules.go:9-14`；`task_submission.go:207-220`） | 模型目录/渠道清单/能力探测归 `logicalmodel`+`provider`+`generation`；画布端口只收自有类型（`05-facades-and-consumers.md:111-119`） | 冲突 |
| 子画布/背板 | `frame`（parentId 视觉容器）与 `submap`（scopeId 作用域）两套归属；文件夹可挂素材库目录 | frame/submap 互斥不嵌套，一个节点最多一个 scopeId（`02-node-model.md:81-` 附近；AGENTS.md §8.3） | 未覆盖：老实现两套归属的交互细节，新合同需补帧内拖入规则 |
| 撤销重做 | 前端 50 条内存快照栈，含会话/外观等非节点态；不持久化（`use-canvas-history.ts:179`） | gen2 未定义前端 undo/redo 形态；服务端历史只作版本回看 | 未覆盖：需决策撤销是本地投影还是基于事件重放 |
| 导入导出 | ZIP manifest v4 + 引用文件 + 绘图；子画布自包含工作流导出；LibTV/TapNow 第三方导入 | gen2 未定导入导出合同 | 未覆盖：新框架是否保留存档格式与第三方入口需补决策 |
| 分享 | token + 有效期 + 轮换 + 白名单投影 | gen2 已裁决**不做**分享与协同编辑（brief §2.1） | 冲突（方向：不做） |
| 预设/模板 | 子画布预设 200 上限；节点预设/风格选择器 | gen2 未定预设归属（节点模板？角色/风格资产？） | 未覆盖 |
| 媒体本地工具 | 裁剪/放大在前端本地算完再上传；图层分解前端编排 | gen2 未定媒体编辑工具的前后端归属 | 未覆盖 |

### 5.2 老能力 → 新落点映射

| 老能力/老结构 | 新落点 | 理由 | 越界或冲突 |
| --- | --- | --- | --- |
| 节点类型注册表 + 字段声明 | `modules/canvas/node/` 字段声明表（唯一真源）；`web/src/features/canvas/model/` 只读投影 | 声明驱动，前后端从声明派生 | 老四处翻译需收敛 |
| 旧操作集 / 命令核 | `modules/canvas/write/`（Command 接收与编排）；`read/`、`view/` 装配读面 | 单一写核，三面同级 | 双写核必须合一 |
| connection 包 | 不落库；`modules/canvas/slot/` 声明槽位；边由 `view/` 投影 | 连线=槽位投影 | 老边表/边迁移逻辑不搬 |
| references 包 | `modules/canvas/refs/` 唯一归一模块 | 一份顺序、一份去重 | 四份引用来源收敛为槽位 |
| 提交冻结函数 | `generation` 能力包 `buildGenerationSubmission`；画布只出 `submission` 视图 | 归一在画布、映射在 generation | 老前端 `canvas-generation-submission.ts` 的冻结职责迁出画布 |
| mediaversions 包 | 节点 `outputs[]` + `currentOutputId` 字段 + CAS | 数组字段 + 一条规则即可 | 版本状态机不搬 |
| snapshots 历史 | `Read.History` 门面 + 事件游标 | 版本回看读面 | 老 20 条/5 分钟节流策略作为观测参数重估 |
| 编辑租约 | gen2 不做租约；LWW 覆盖 + superseded 通知 | 并发模型改为 LWW | 租约表与心跳不搬 |
| WS presence | 不做 | 无 presence 合同 | 老实时通道不搬 |
| 子画布预设 | 待定：若保留，归 `modules/canvas/` 节点模板能力或账号资产能力包 | 预设是模板复用，不是画布语义 | 上限/格式需新决策 |
| 前端控制器群 | `features/canvas/{ui,hooks,model,api}` 六层；页面只装配 | 单向依赖、单一职责 | 3971 行巨型文件拆分 |
| 事件消费编排 | `features/canvas/hooks/` 订阅安装 + `services/api` 薄壳；权威只认订阅事件 | 变更权威分离 | 老 55KB 消费管道按不变量拆 |

## 6. 反推待办（新框架里应长成什么样）

> 每条写清新框架落点，不写"迁移/复刻/兼容"。

1. **字段声明表落地**：在 `modules/canvas/node/` 建立节点类型 → 扁平 key → 存储路径 → `Readers/Writers` → 作用域/槽位声明的唯一表；`web/src/features/canvas/model/` 从该声明派生类型与候选枚举。老 capability 注册表里的节点字段作为输入清单，不作为代码搬运来源。
2. **单一写核 Command**：`modules/canvas/write/` 接收 `Command{Surface, OpID, BaseRevision, Creates, Deletes, FieldWrites, Slots}`；字段路径查声明，未声明面写入 → `invalid_command`；不接整份 Document、不接 planner。
3. **读面装配**：`modules/canvas/view/` 由字段行装配节点视图（所有 UI 读方共用）；`modules/canvas/submission/` 单独装配提交视图（只给 generation 读）。
4. **槽位与引用归一**：`modules/canvas/slot/` 定槽位四字段（Kind/Label/Role/Source）；`modules/canvas/refs/` 只读槽位，输出连续 `ref1..N` + 解析后文本 + 内部 Trace；出画布结构不含 nodeId/slotId。
5. **引用写入校验**：`write/` 在写入槽位时校验目标存在、成环拒绝、角色/种类符合声明；坏引用写入即失败，不留到提交阶段。
6. **运行态字段归声明**：`node/` 声明 `Domain=runtime` 字段，`Writers=[program]`；回写经 `Surface=program` 的 Command 追加 outputs、更新 `currentOutputId`（CAS）；人/Agent 面只读。
7. **端口声明**：`modules/canvas/api/deps.go` 声明 `ModelCatalog / ChangeSink / AssetResolver / Authorizer / Store` 窄端口，参数只收画布自有类型；装配层注入适配器。
8. **提交视图**：`submission/` 输出草稿意图（参考哪个节点/哪版资产、prompt、ratio）；冻结、fingerprint、wire payload 由 generation 能力包完成，画布不保存冻结结果。
9. **事件与游标**：`Subscribe.Changes` 出不透明游标；前端 `features/canvas/hooks/` 只据订阅事件安装变更，回执 changes 仅作水位；零事件必须核对权威 head。
10. **历史读面**：`Read.History` 按游标分页回看快照；前端 `features/canvas/ui/` 版本抽屉只消费该读面；恢复动作走新 Command 而非整文档替换。
11. **节点基线清单**：首批 `text/draw/image/video/audio/convert/frame/submap`；每类型的可编辑字段、可生成字段、槽位种类在声明表内列出；previs/行表不进声明。
12. **前端六层收敛**：页面装配进 `features/canvas/index.ts` 与 `app/`；手势/选择/连接/视口归 `hooks/`；纯规则归 `model/` 或 `lib/`；HTTP 调用归 `api/` → `services/api`；文案进 `messages/`。
13. **撤销行为决策**：在 `features/canvas/hooks/` 明确 undo/redo 是本地投影操作栈还是基于事件重放；服务端不承担前端历史栈；决策前先写清丢失语义。
14. **导入导出决策**：若保留存档，格式与第三方来源入口在 `services/api` 与 `modules/canvas` 之间定合同；manifest 版本、引用文件、绘图笔画的归属逐项落声明。
15. **媒体工具归属**：裁剪/放大/图层分解等前端本地能力归 `features/canvas/hooks` 或独立工具能力包；后端只接收产物资源；本地算完再上传的边界写成端口合同。
16. **能力包边界收口**：计价/配额、幂等键、租约、URL 签发、权限判定、模型能力探测一律移出 `modules/canvas`；画布只编排顺序与补偿。

## 7. 老实现反模式（会出事的做法 + 证据 + 正确形态）

| 反模式 | 证据 | 会出什么事 | 正确形态 |
| --- | --- | --- | --- |
| 双写核并存 | 用户走 `ApplyUserCanvasOperations`（`operations_apply.go:72`），Agent 走 `commands.Service.Execute`（`service.go:465`）；两套 op 集、两套回执、两套版本基线 | 同一字段在两条路径上校验与冲突语义不一致；前端要为两套形状各写一份适配 | 唯一 `Write.Apply(Command)`；三面同路径 |
| 整份文档 diff 提交 | 前端由整份本地快照构造操作数组（`user-data-sync.ts:1286`）；新命令合同仍带 `Snapshot.Document`（`commands/contracts.go:33-43`） | 本地未确认态整份回写放大冲突面；文档 JSON 成为双真相 | 字段级 FieldWrites；画布只存意图字段 |
| 域内自判权限 | inline Principal 构造（`operations_apply.go:122`）；OwnerID 直接比对（`agentadapter/authz.go:33`）；role 分支写在写核（`commands/service.go:43-57`） | 授权规则散落，fail-open 风险；读判定/写判定两套口径 | `Authorizer` 单一授权轴；越权读 404 + `entity_deleted` |
| 配额/计价编排内联在提交路径 | 提交事务内联 `ValidateTaskQuota`（`application/task_submission.go:185`）；价格签名经 `CreationPriceSignature` 端口回读（`storyboard_contract.go:30`；`task_submission.go:58,69`）；画布提交器持有渠道/模型启用态判断（`task_submission.go:207-220`） | 额度门槛、计价签名时点与画布编排耦合；能力包规则变更要改画布提交链 | 准入与计价归 billing/quota 能力包端口；画布只传提交意图，不判额度、不读价格签名 |
| 域内拼资源 URL / 自造上传幂等键 | `application/emotion_output.go:13` import assets 实现；`:32` 自造 `canvas-emotion-result:`+task.ID 上传键；`:43` 调 `assets.FileURL`；绑定幂等键 `canvas-task:`+task.ID（`platform_submission.go:21,24`） | 资源定位规则第二份实现；换存储实现要改画布；幂等键归属不清 | 引用身份进画布，URL 签发与上传键归 assets/storage 能力包 |
| 跨域直读实现 | `mediaflow/model_query_rules.go:9-14` 直接 import `generation/logicalmodel/providercatalog`；`emotion_output.go:16` import `task/canvasbinding` | 画布认识 provider 与任务内部；能力包泛化时画布被迫跟改 | 端口边：`ModelCatalog` 等窄接口，装配层适配 |
| 四份引用真源 | connection 实体、`referenceNodeIds`、`referenceBindings`、`{{ref:}}` 句柄各自解析（§5.1） | 同一张图在两条通道顺序/去重不同；重试时"参考图1"可能换人 | `refs` 唯一一站，槽位为唯一输入 |
| 连线落库长出第二套生命周期 | 连线有独立 op、投影包、relation 迁移 | 边上长出字段/权限/历史，成本滚雪球 | 边纯投影；需要分组语义走 scopeId |
| 前端巨型文件混装职能 | `project.tsx` 3971 行：装配/Provider/面板/手势/取数同文件（旧 recon §1） | 改一处视图拉动取数与手势；单测无法伪造边界 | 六层单向；页面只装配 |
| 本地 undo 栈混入非节点态 | 历史快照覆盖聊天会话/外观/背景（`use-canvas-history.ts` 快照项） | 撤销把外观/会话与节点编辑耦合回滚；内存态不跨设备 | 本地投影与服务端事实分层；撤销范围显式声明 |
| 乐观冲突即拒绝 + 租约 | 基线不符直接 `revision_conflict`；节点租约心跳（`edit_leases.go:43`） | 两人同改必撞车；离线编辑恢复困难；租约泄漏要兜底 | LWW 覆盖 + `superseded` 事后通知；不做租约 |
| 运行态平铺元数据 | taskId/status/errorDetails 平铺 metadata，靠分享黑名单剔除（`canvas_share.go:60-64`） | 新增运行态键容易漏剔；人和 Agent 可误写运行态 | 运行域字段声明归属，写面受限 |

## 8. 证据索引

### 8.1 后端写核与契约

- `backend/internal/canvas/operations.go:18-29`：旧请求 MutationID 与错误分类。
- `backend/internal/canvas/operations.go:46`：操作集 digest。
- `backend/internal/canvas/operations_apply.go:72`：旧操作集入口 `ApplyUserCanvasOperations`。
- `backend/internal/canvas/operations_apply.go:83,116,149-150`：幂等回执与复用冲突。
- `backend/internal/canvas/operations_apply.go:122`：inline Principal 构造。
- `backend/internal/canvas/operations_apply.go:134`：整文档 `existing.Document.Raw`。
- `backend/internal/canvas/commands/contracts.go:33-52`：Command/Snapshot/Operation 形状。
- `backend/internal/canvas/commands/contracts.go:70`：新命令 op 类型清单。
- `backend/internal/canvas/commands/service.go:42-60`：域内授权与 owner 比对。
- `backend/internal/canvas/commands/service.go:120`：创建回执键。
- `backend/internal/canvas/commands/service.go:401-402,546-547`：BaseRevision 冲突。
- `backend/internal/canvas/commands/service.go:483-485`：document epoch 不匹配。
- `backend/internal/canvas/commands/service.go:486-493`：幂等回执键与体不一致拒绝。
- `backend/internal/canvas/commands/service.go:529-533`：实体 generation 基线冲突。
- `backend/internal/canvas/commands/service.go:566`：AbandonRedo。
- `backend/internal/canvas/commands/service.go:575-579`：revision++ / EventSeq++。

### 8.2 历史、快照、租约、分享

- `backend/internal/canvas/canvas_history.go:14-18`：历史服务方法。
- `backend/internal/canvas/snapshots/history.go:41-47`：快照上限与节流。
- `backend/internal/canvas/snapshots/history.go:58-62`：恢复整文档替换但保留归属。
- `backend/internal/canvas/edit_leases.go:14-17,43-69`：租约请求与 acquire/renew/release。
- `backend/internal/canvas/canvas_share.go:21-31`：分享请求与状态。
- `backend/internal/canvas/canvas_share.go:38-64`：公开投影白名单/脱敏键。
- `backend/internal/model/models_canvas_commands.go:5-100`：epoch/实体/字段/回执/事件/actor 历史表。
- `backend/internal/model/models_canvas_history.go:7-29`：快照与快照资源表。

### 8.3 引用与提交

- `backend/internal/canvas/references/resolve.go:107`：ReferenceBinding 身份解析。
- `backend/internal/canvas/references/prompt.go:10,13,17,30,36-38`：`{{ref:}}` 句柄与失败语义。
- `backend/internal/canvas/references/reconcile.go`：输入绑定对账与成环校验。
- `backend/internal/canvas/application/task_submission.go:55-71,185,207-220`：提交端口、配额校验、渠道/模型读取。
- `backend/internal/canvas/platform_submission.go:24`：画布侧自造提交绑定幂等键。
- `backend/internal/canvas/application/emotion_output.go:13-16,32,43`：直 import assets/task、上传键、FileURL。
- `backend/internal/canvas/agentadapter/authz.go:33`：owner 自判。
- `backend/internal/canvas/agentadapter/mediaflow/model_query_rules.go:9-14`：直 import 生成/模型目录实现。
- `backend/internal/canvas/capability/editable.go:27-30,72,79-91,105-110,131-137,143,146-149,194-223`：节点字段与连接策略声明。
- `backend/internal/canvas/capability/builtin.go:59-112,126-142`：退役行表与角色卡变体。
- `backend/internal/canvas/user_submap_preset.go:17,25,29-47`：预设上限与服务端持有身份。

### 8.4 Handler 与前端 API

- `backend/internal/handler/user_data_canvas.go:18,45,71,88,111,134`：画布 CRUD/状态/租约/操作/删除路由。
- `backend/internal/handler/canvas_events.go:17`：事件读面路由。
- `backend/internal/handler/canvas_history.go:13,28,50`：历史路由。
- `backend/internal/handler/canvas_realtime.go:14`：WS 通道。
- `backend/internal/handler/canvas_share.go:14,28,48`：分享路由。
- `backend/internal/handler/agent_cli.go:19,39`：Agent CLI 执行端点。
- `backend/internal/handler/user_submap_preset.go:20,34,54,74`：预设 CRUD 路由。
- `web/src/services/api/user-data.ts:47-60`：前端操作集白名单。
- `web/src/services/api/user-data.ts:92,96,100,104,108,112,119,187,202,210`：状态/历史/租约/列表/读取/操作/删除端点。
- `web/src/services/user-data-sync.ts:1220,1276,1286`：远端保存入口、字段白名单、整快照 diff 构造。

### 8.5 前端规则与控制器

- `web/src/types/canvas.ts:28-43`：前端节点类型枚举。
- `web/src/types/canvas.ts:53,63-68`：节点状态、批次模式、视频编辑操作。
- `web/src/pages/canvas/use-canvas-keyboard.ts:52-90`：快捷键全集。
- `web/src/pages/canvas/canvas-clipboard.ts:12-33`：剪贴板双来源。
- `web/src/pages/canvas/use-canvas-history.ts:179`：undo 栈上限与防抖。
- `web/src/lib/canvas/canvas-frame.ts:11-29,31-33,98-107`：背板/文件夹容纳规则。
- `web/src/lib/canvas/canvas-submap.ts:4-6,13,21,26,39`：子画布作用域规则。
- `web/src/lib/canvas/canvas-reference-slots.ts:9,13,16`：引用标签与计数。
- `web/src/lib/canvas/canvas-text-mention.ts:14,18,21`：@mention 受管连线。
- `web/src/lib/canvas/canvas-node-asset.ts:14,17,21,33-70`：节点转资产规则。
- `web/src/lib/canvas/canvas-generation-submission.ts:30-35,40-47,54,66-68`：冻结提交与指纹。
- `web/src/lib/canvas/tool-registry/definitions/add-node-menu-tools.tsx:18-152`：创建菜单项。
- `web/src/lib/canvas/tool-registry/definitions/selection-toolbar-tools.tsx:13-109`：选中工具动作。
- `web/src/lib/canvas/tool-registry/definitions/main-toolbar-tools.tsx:7,14,29,40,51`：主工具条条目。
- `web/src/lib/canvas/canvas-export.ts:23-54`：导出 ZIP 结构。
- `web/src/lib/canvas/canvas-import-save.ts:20,34,41`：导入合并规则。
- `web/src/pages/canvas/use-canvas-project-lifecycle.ts:385,395-417,436-446,503-548`：租约心跳、事件订阅/核对、本地持久化与保存。

### 8.6 已有外观测绘引用

- `docs/build/recon/old-canvas-frontend-recon-2026-12-14.md`：路由入口（§1）、顶栏/侧栏/停靠面板（§2）、工具条浮层（§3）、视口缩放网格小地图连线（§4）、节点外观与类型枚举（§5）、选择手势（§6）、属性面板（§7）、弹窗清单（§8）、同步态与任务面板（§9）、设计 token/i18n/动效（§10）。本文不重复其像素结论。
