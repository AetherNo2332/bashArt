# drama + shortplay 页面侦察（老项目只读）

> 负责域：`pages/projects/`（drama 短剧制作台）+ `pages/shortplays/`（shortplay 短剧工作台）+ 相关 services + canvas 侧栏一句带过
> 侦察日期：2026-12-16 / 老仓库只读，未写、未 build、未跑测试、未 git 操作；本报告是新前端施工输入，不迁移代码、不接未完成后端。
> 结论先行：**两条独立产品线，落位为两个 feature，不合并**。drama 有「项目→剧集→剧情段→镜头」四层树与生成流水线，shortplay 只有「作品→集（原文切片）」两层、集画布按需要建；数据模型层级不同，强行合域会把 shortplay 拖进 drama 的 stage/segment/take/budget 状态机。

---

## 1. 域概览与路由

| 产品线 | 路由 | 页面组件 | 开关 | 入口证据 |
| --- | --- | --- | --- | --- |
| drama | `/projects` | `DramaListPage`（default of `pages/projects/index.tsx`） | `shortDramaEnabled` | `web/src/router.tsx:197-203` |
| drama | `/projects/new` | `DramaCreatePage`（`pages/projects/create.tsx:65`） | `shortDramaEnabled` | `router.tsx:205-211` |
| drama | `/projects/:projectId` | `DramaStudioPage`（`pages/projects/detail.tsx:67`） | `shortDramaEnabled` | `router.tsx:213-219` |
| drama | `/projects/:projectId/e/:episodeId` | 同上，URL 带 episode 定位 | `shortDramaEnabled` | `router.tsx:221-227` |
| drama | `/projects/:projectId/*` | `Navigate to=".."`（兜底重定向） | — | `router.tsx:228` |
| shortplay | `/shortplays` | `ShortplayListPage`（`pages/shortplays/index.tsx:14`） | `shortplayEnabled` | `router.tsx:230-237` |
| shortplay | `/shortplays/new` | `ShortplayCreatePage`（`pages/shortplays/new.tsx:17`） | `shortplayEnabled` | `router.tsx:239-245` |
| shortplay | `/shortplays/:projectId` | `ShortplayDetailPage`（`pages/shortplays/detail.tsx:17`） | `shortplayEnabled` | `router.tsx:247-253` |

- 四条 drama 路由与三条 shortplay 路由都被 `RequireAuth` 包裹；路由注释明确「两条产品线，独立开关」（`router.tsx:229`）。开关键定义在 `components/*`：`components/layout/workspace-route-modules.ts:13-18`（懒加载映射）、`services/.../feature-availability-panel.tsx:17-18`（后台开关）、`lib/canvas/canvas-starter.ts:7-17`（drama 开关影响画布起手式）。
- 文件规模（仅观测，不作结构判据）：`pages/projects/` 顶层 12 个 `.tsx` + `drama.css`（约 168 KB）+ `studio/` 22 个文件；`pages/shortplays/` 6 个 `.tsx`。
- 两域共用 `/projects` 容器删除（`services/api/shortplay.ts:186` 的 `deleteShortplay` 走 `DELETE /projects/:id`）与 `/dramas/models` 模型目录（`shortplay-models.tsx:37`），但服务层明写「不复用对方的接口形状」（`shortplay.ts:4`）。
- 无关路由（wallet 等）与本域无关，不展开。

---

## 2. 用户可见功能清单

### 2.1 drama 主路径（`pages/projects/`）

**列表 / 建档入口**（`index.tsx`）
- 上传小说 / 粘贴正文起新剧：按钮跳 `/projects/new?paste=1` 与隐藏 file input（`index.tsx:103-112,188-198`）。
- 整页拖拽 TXT/Markdown 入列表即建档（`index.tsx:71-88,179-187`）；空态展示 5 步流水线引导（`PIPELINE`，`index.tsx:18,204-231`）。
- 作品卡片：封面（最多 4 张剧照缩略图，缺失显示首字 + 场记板）、状态徽标、风格/画幅/更新时间、`done/total 集成片` 进度（`index.tsx:233-310`）；草稿卡回到创建页（`index.tsx:258`）。
- 搜索 + 状态筛选（全部/制作中/已暂停/已完成/未开始，带计数）+ 分页（24/48/96）+ 制作中运行态 8s 轮询（`index.tsx:17-25,41-46,120-142,155-165`）。
- 删除作品：确认弹窗「小说原文、剧本、分镜与成片记录都会删除」（`index.tsx:60-70`）。

**新建页**（`create.tsx`）
- 三种素材类型：小说原文 / 剧本 / 分镜（台词逐字保留规则见 `drama-shared.tsx:49-68`，`SourceFormatPicker :96-110`）。
- 分集方式：按章分集（每 1–12 章一集，预留章节）/ 整本自动分集（`create.tsx:61-62,512-537`）；章节勾选与字数/集数实时换算（`chapter-pick-list.tsx`，`create.tsx:469-500`）。
- 三栏表单：左「原文与选章」、中「素材与分集 / 文字步骤 / 参考图 / 分镜规则 / 审阅方式 + 原文预览」、右「作品名/画幅(9:16·16:9·1:1)/单集时长/对白语言(16 档含「跟随原文」)/生成节奏/段落衔接(尾帧续接·并行)/制作模型/预算上限」（`create.tsx:457-726`；语言表 `drama-shared.tsx:34`，节奏/衔接文案 `:37-46`）。
- 报价预估（集/镜/图/视频/积分区间）随配置刷新（`create.tsx:176-181,727-748`）；三档审阅方式：先出样片 / 每集确认提示词 / 全自动（`create.tsx:53-56,569-586`）。
- 「开始改编剧本与分镜」或「开始自动制作」/「保存为草稿」（草稿回创建页续编，`create.tsx:288-317,727-759`）。
- 从画布「交给短剧自动制作」带预填与画布关联（`create.tsx:40,226`；`services/drama-canvas.ts:85`）。

**制作台详情**（`detail.tsx` + `studio/`）
- 顶栏：返回、剧名 + 状态徽标、成片进度条、四视图导航「制作/设定(计数)/待处理(告警计数)/设置」、资产包导入导出、精修画布、全部生成视频（带待生成集数）、暂停/继续（`detail.tsx:411-495`）。
- 剧集时间线/树：左侧 `EpisodeRail` 虚拟滚动集列表，集号、阶段文案、`StagePips` 四段进度点（剧本→提示词→视频→成片，状态色 tone=done/active/review/error/idle/ready），支持插入/追加/删除/重命名/搜索/切列表-网格视图（`studio/episode-rail.tsx:51`；`drama-shared.tsx:9-26,112-166`）。
- 单集工作区三标签：剧本（`ScriptView`：原文逐句核对、镜头增删改、重新改编）、分镜（默认，`Storyboard`：按剧情段的镜头卡 + 段提示词/视频/参考图）、成片（`FinalView`：播放器 + 胶片条 + 下载/画布精剪/导出剪映草稿）（`detail.tsx:608-747`，`script-view.tsx:45`，`storyboard.tsx:228`，`final-view.tsx:11-104`）。
- 段详情弹窗 `SegmentDialog`：段提示词改写、参考图/音色选择、按段生成视频、采用画布视频、镜头编辑、版本 take 列表（`detail.tsx:750-774`；`segment-dialog.tsx:80,718`）。
- 设定面板：角色/道具/场景设定、参考图、造型（按章节生效）、音色（声音库 + 录音/上传试听）、锁定；模型槽与分辨率（`studio/panels.tsx:72-467`；`cast-looks.tsx:75`；`cast-voice.tsx:84-216`）。
- 待处理收件箱：媒体就绪/审阅/集错误/暂停/选角失败/段失败分级，按组或全部重试（`panels.tsx:469-641`；`detail.tsx:513-525`）；设置面板可改全局配置（`panels.tsx:643`）。
- 剧集管理：追加/插入集、删除集（生成过视频须输入「第 N 集」确认）、预留章节加入制作（`studio/episode-source.tsx:150-232`，`episode-delete-modal.tsx:15`，`chapter-picker.tsx:21`；删除确认 `services/api/drama.ts:611-617`）。
- 底部任务队列条（状态图标/详情/重试/跳转，`studio/queue-bar.tsx:14`）；顶部「全部生成视频」「暂停/继续制作」「资产包导入导出」「精修画布」（`detail.tsx:459-494`）。
- 精修画布互操作：投送设定/段/集/成片到画布、画布视频采用回剧情段；投影纯函数在 `lib/canvas/drama-canvas-projection.ts:13-16,188,328,435`，跳转 DTO 在 `services/drama-canvas.ts:11-58`，采用回写在 `services/api/drama.ts:796-799`。

**重要边缘/横切**
- 制作台挂了 drama agent 面板声明与 SDK 客户端（scope `type:"drama"`、`dramaAgentTextModel`），属 `agent` 横切域，本域只记依赖合同，不展开（`detail.tsx:51-55,100-121`）。
- 画布侧栏 `components/canvas/canvas-drama-sidebar.tsx` 只是只读展示 + 投送/定位回调，写入经画布节点「采用到短剧」（`canvas-drama-sidebar.tsx:12-13,29,84,216-252`）——一句带过，不展开。

### 2.2 shortplay 主路径（`pages/shortplays/`）

- 列表：作品卡片网格（名称、画幅·集数、「短剧」标签、相对时间），空态引导，删除确认「全部分集、资产与集画布记录都会删除」，复用 `/projects` 级联删除（`index.tsx:14-123`；`services/api/shortplay.ts:183-188`）。注意：与 drama 列表不同，**无搜索/状态/分页**。
- 新建：作品名 + 画幅（5 档 9:16/16:9/1:1/3:4/4:3）+ 多集原文（每集 ≤12000 字，集边界由用户切好，服务端只校验不分集）+ 视觉风格/对白语言；建档不建画布、不入队（`new.tsx:15-48,50-115`；`shortplay-shared.tsx:5`）。
- 详情三标签：分集（集号/标题/字数/原文预览/「进精修画布」按需建同一张集画布）、资产与提取（角色/道具/场景列表、提取资产、补缺图/重试失败图/补缺音、出图/出音、锁定/衍生造型、提取收件箱状态）、设置（画幅只读、风格、7 个模型槽、参考图方案；整份保存，回执为权威）（`detail.tsx:95-193`；`assets-panel.tsx:101-388`；`shortplay-models.tsx:18-26`）。
- 后台提取/出图/音色任务在途时详情 3s 轮询、job 签名变化即时失效资产（`detail.tsx:23-29`；`assets-panel.tsx:112-117`）。
- 集画布按需创建 + 按画布反查集归属（`services/api/shortplay.ts:221-229`）。

### 2.3 两域为何不合并（数据模型差异，证据）

| 维度 | drama（`services/api/drama.ts`） | shortplay（`services/api/shortplay.ts`） |
| --- | --- | --- |
| 层级 | 项目→剧集→剧情段→镜头四层（`DramaEpisodeRow:172-188`、`DramaSegment:325-355`、`DramaShot:213-235`） | 作品→集（原文切片）两层（`ShortplayEpisodeSummary:49-60`，仅 id/number/title/wordCount/scriptText/assetIds） |
| 集状态机 | `DramaEpisodeStage` 7 态 + 统计 + 审批 + 成片资源（`138-188`） | 无 stage，只有字数/资产绑定；画布按需建（`54-55,221-224`） |
| 生成单位 | 剧情段（一次视频调用）+ take 版本 + 尾帧续接（`DramaSegmentRequest:368-396`，`DramaTake:753-765`） | 无段/无 take；资产图/音是作品级队列（`119-137,212-218`） |
| 设置 | `DramaSettings` 含分镜规则/预算/并发/审阅/思考意图（`94-122`） | `ShortplaySettings` 仅画幅/风格/语言/资产方案/模型（`38-47`） |
| 来源 | 小说/剧本/分镜三种 + 分集方式（`132-136`） | 用户手切分集原文，服务端不切（`174-176`） |

结论：共享的只有「项目容器行」（`Project`，`services/api/projects.ts:6-23`）与模型目录读法；业务状态机完全不同，故分别落 `features/drama` 与 `features/shortplay`。

---

## 3. 代码地图（本域，入口→组件树→store→services）

**drama**
- 入口 `router.tsx:197-228` → `routes/workspace-route-modules.ts:13-15`（`projects`/`projectDetail`/`projectCreate` 懒加载）。
- 列表 `pages/projects/index.tsx` → `DramaCard/DramaCover/UploadHero`（:233-310）→ `drama-shared.tsx`（状态文案/缩略图/时间格式）→ `services/api/drama.ts:529-531`（`listDramas`）。
- 创建 `pages/projects/create.tsx:65` → 子组件 `asset-scheme.tsx:68`、`drama-model-picker.tsx:21`、`step-settings.tsx:57/117/183`、`storyboard-rules.tsx:229`、`style-picker.tsx:11`、`chapter-pick-list.tsx:26` → services `drama.ts:541-555`（estimate/create/draft）。
- 详情 `pages/projects/detail.tsx:67` → `studio/use-studio.ts:17-99`（`useDramaSummary`/`useDramaEpisode`/`useDramaCast`/`useDramaInvalidate`/`useOpenDramaCanvas`）→ `studio/panels.tsx:72/469/643`、`episode-rail.tsx:51`、`script-view.tsx:45`、`storyboard.tsx:228`、`final-view.tsx:12`、`segment-dialog.tsx:80`、`queue-bar.tsx:14`、`asset-transfer.tsx:13/100`、`episode-source.tsx:152`、`chapter-picker.tsx:21`、`episode-delete-modal.tsx:15` → services `services/api/drama.ts:562-799` + `services/api/projects.ts:333-636`。
- 查询键真源 `lib/drama/drama-query-keys.ts:1-17`（summary/episode/episodes/cast/jobs/takes/canvas/chapters），制作台与画布共用失效（`use-studio.ts:57-68`）。
- store/写边：`services/drama-canvas.ts:37-96`（画布侧：画布 store + 本地同步），`services/drama-export.ts:44-83`、`services/drama-asset-import.ts:60-174`（剪映草稿/资产包），`stores/use-config-store`、`stores/use-user-store`、`stores/use-agent-panel-surface`（`detail.tsx:51-55`、`segment-dialog.tsx:15-16`）。
- 画布投影：`lib/canvas/drama-canvas-projection.ts:13-435`（纯函数）；画布侧栏 `components/canvas/canvas-drama-sidebar.tsx:29`（只读 + 回调）。

**shortplay**
- 入口 `router.tsx:230-253` → `routes/workspace-route-modules.ts:16-18`。
- 列表 `pages/shortplays/index.tsx:14` → `services/api/shortplay.ts:167-169,186-188`。
- 新建 `pages/shortplays/new.tsx:17` → `shortplay-shared.tsx:24-33`、`services/api/shortplay.ts:174-176`。
- 详情 `pages/shortplays/detail.tsx:17` → `assets-panel.tsx:101`、`shortplay-models.tsx:36`（**读 drama 的 `getDramaModels` 目录**，跨域仅此门面边）→ `services/api/shortplay.ts:178-237`（含 `getShortplayCanvasBinding:227`）。
- 无本域自定义 store；服务端态全部 TanStack Query，`queryKey: ["shortplays"] / ["shortplay",id] / ["shortplay-assets",id]`（`index.tsx:21`、`detail.tsx:24`、`assets-panel.tsx:107`）。

---

## 4. 外观与交互规格（可测断言；一律映射到新项目 `shared/ui` + token）

> 老项目 AntD（`App/Button/Input/InputNumber/Segmented/Tabs/Tooltip/Dropdown/Select/Switch/Tag/Checkbox/Progress`）+ 自建 `drama.css`（约 508 个 `.drama-*` 类）+ 硬编码中文文案（两域 `.tsx` 内**无** `useTranslation`/`t()`，已 grep 验证）。新项目不引 AntD、不建第二套主题、不保留 `drama.css`；用 `shared/ui/*`（button/input/textarea/input-number/segmented/tag/select/switch/dropdown/tooltip/popover/dialog）+ `styles.css` token（`--space-*`、`--fs-*`、`--r-*`、`--bc-*` 语义色、`--z-*`）+ 深浅双主题（`html.dark` 唯一开关，`styles.css:5,18,236`）。

**drama 列表**
- 断言：空态显示「拖入一本小说，开始做短剧」+ 5 步流水线；有数据显示卡片网格 `sm:grid-cols-2 xl:grid-cols-3`；卡片角标随状态切换（制作中/已暂停/需要处理/已完成/未开始）。老证据 `index.tsx:18-25,204-231,254-310`。
- 交互：整页可拖拽（拖入出现全屏提示「松开即可开始新短剧」）；搜索用 `useDeferredValue` 防抖、切页用 `keepPreviousData`（`index.tsx:38-45,71-88,179-187`）。→ 新项目：拖拽用原生事件 + shared `button`；筛选/分页用 `segmented` + `select`。

**drama 创建页**
- 断言：三栏 `aside/main/aside`（左选章、中配置、右提交区），每个配置块有 `drama-section-title`（标题 + 说明副文案）；画幅是 3 个带长宽比形状的按钮（9:16/16:9/1:1，`create.tsx:608-618`）；审阅/节奏/衔接都是单选卡（`role="radiogroup"` + `aria-checked`）。
- 断言：报价区显示 `≈N 集`、积分区间；无可用模型时显示「联系管理员在后台开通」并禁用开工（`create.tsx:707-748`）；草稿态标题变「编辑草稿」。

**drama 制作台**
- 断言：顶栏四视图导航 `aria-current="page"`；剧集侧栏虚拟列表每项显示 4 个 `drama-pip`（`--pip` 进度 0–1 决定填充），tone 由 `episodeTone()` 计算（`drama-shared.tsx:114-166`）；单集头「第 N 集 · 阶段文案」+ 集标题行内重命名（回车保存/Esc 取消）；三标签（剧本/分镜/成片）`role="tab"` + `aria-selected`；状态横幅（暂停 / 剧本就绪待生成 / 审阅确认 / 样片确认 / 集错误）各带一个主操作按钮（`detail.tsx:568-698`）。
- 断言：移动端 `SegmentedControl` 在「剧集·N / 制作」间切换；成片页视频按 `aspectRatioValue` 定比例，胶片条点跳到对应秒（`final-view.tsx:36-76`）；所有图标按钮有 `aria-label`/`title`（`detail.tsx:474,490`）。
- token 映射：老 `--line-soft/--surface-1/--surface-2/--user-border/--workspace-accent/--danger/--fs-*` → 新 `--bc-*` 语义色 + `--fs-label/--fs-caption/--fs-ui` + `--r-*`，深浅主题自动切换。

**shortplay**
- 断言：列表空态虚线框 + Film 图标 + 「还没有短剧作品」；卡片 hover 才显示右下红色删除按钮（触屏常显，`index.tsx:80-119`）。
- 断言：新建页每集块含「第 N 集」标题、标题 Input、原文 TextArea（`minRows:4,maxRows:12`）、字数计数、删除按钮（仅 1 集时禁用）；「增加一集」为 block 按钮；提交按钮 `disabled` 条件为「无作品名 ∨ 所有集原文空 ∨ 提交中」（`new.tsx:45-48,69-115`）。
- 断言：详情用 Tabs 三段，分集项显示「第 N 集 · 标题」与字数/资产数，原文预览 `max-h-40 overflow-y-auto whitespace-pre-wrap`，首次「进精修画布」按钮带 Tooltip（`detail.tsx:99-127`）。
- 断言：资产面板角色/道具/场景分组卡片，缺图显示虚线 ImageIcon 占位；出图/出音按钮在 locked 或无条件时 disabled；收件箱 job 用 `Tag` 状态色（排队/执行中/已完成/失败/已取消，颜色 default/processing/success/error）；保存资产用 `AppModal`，衍生造型需填造型名才允许保存（`assets-panel.tsx:25-48,253-319,324-388`）。

---

## 5. 新架构落位建议（六层；两 feature 分别给）

### 5.1 `features/drama/`（六层）

```
features/drama/
  ui/        collection/DramaCard、CreateCompose（三栏表单）、StudioTopbar、
             EpisodeRail、StagePips、ScriptView、Storyboard、SegmentDialog、
             FinalView、CastPanel/InboxPanel/SettingsPanel、各 Modal
  hooks/     useDramaSummary/useDramaEpisode/useDramaCast/useDramaInvalidate/
             useDramaCanvas（搬 use-studio 的职责，Query key 带 scope）
  model/     纯类型与态机：DramaSettings/EpisodeStage/Segment/Shot/Cast/Take/
             DramaCanvasFocus、EpicTone 映射（对应 services/api/drama.ts:94-426）
  api/       端口声明 + wire：list/get/create/draft/settings/episode/cast/segment/
             take 请求压成 DTO；只在此层出现 fetch（对应 services/api/drama.ts:527-799）
  messages/  zh-CN.ts / en-US.ts：全部硬编码中文搬来（2 语言、无 reload）
  lib/       纯函数：分章/分集换算、阶段文案、时长/字数格式、段提示词拼装
             （由老 lib/drama/* + drama-shared 纯函数部分迁入）
  index.ts   门面：只再导出窄 DTO/类型/常量给兄弟域
```
- 页面装配（`app/router` + `app/providers`）只做编排：路由、`RequireFeature("shortDramaEnabled")`、`QueryClient` 作用域、布局槽位；业务规则不进装配层。
- 复用：`shared/ui` 的 button/input/textarea/input-number/segmented/tag/select/switch/dropdown/tooltip/popover/dialog；token 见 §4；主题只走 `styles.css`。
- 门面边：分镜投射到 canvas 是**门面边**——投影纯函数产出 `CanvasNodeData[]/连线/时间线` DTO（老 `lib/canvas/drama-canvas-projection.ts`），drama 只经 `features/canvas/index.ts` 的窄 DTO 对接，不直接 import canvas 内部 store/节点类型；跳转 DTO `DramaCanvasFocus`（`services/drama-canvas.ts:11`）进 `model/`。素材登记/采用回写属于**端口边**（IO 由 `app/` 注入）。
- 状态口径：服务端态 TanStack Query（key `["drama", scope, projectId, ...]`，对齐 `drama-query-keys.ts`）；跨 feature UI 态（如打开哪个段/视图）用 Zustand 或 URL 参数（老项目把 tab/view/segment 放 `useSearchParams`，`detail.tsx:69-75,165`，建议保留 URL 可分享语义）；草稿大对象用 localforage；不建 feature 自有主题 store。

### 5.2 `features/shortplay/`（六层）

```
features/shortplay/
  ui/        ShortplayCard、CreateChaptersForm、EpisodesTab、AssetsPanel、
             ModelPickers、SettingsTab、AssetEditorModal
  hooks/     useShortplayList/useShortplayDetail/useShortplayAssets/useSaveSettings/
             useOpenEpisodeCanvas（搬 index/detail/assets-panel 的 Query 职责）
  model/     纯类型：ShortplaySettings/EpisodeSummary/AssetSummary/Job/ModelChoice/
             ASSET_MODES、默认值与 dirty 解析（搬 shortplay-shared.tsx:5-69）
  api/       端口声明 + wire：list/create/get/deleteShortplay、assets CRUD、extract/
             images/audio 入队、ensureEpisodeCanvas、by-canvas 反查、settings PATCH
             （对应 services/api/shortplay.ts:167-237）
  messages/  zh-CN.ts / en-US.ts
  lib/       settingsJson 解析/脏检查、assetId 序号、job 状态文案（纯函数）
  index.ts   门面：导出窄 DTO
```
- 页面装配同样只编排（路由/`RequireFeature("shortplayEnabled")`/布局）；无本部 store。
- 复用同一批 `shared/ui` + token + 双主题。模型槽 `ModelPickers` 读目录：新项目里改成**门面边**——从 `features/drama/index.ts` 只导入「模型目录 DTO + 能力键」常量，不反向依赖 drama 的 ui/hooks/api（老 `shortplay-models.tsx:4,37` 直接 import `services/api/drama`，新架构禁止）。
- 集画布「进精修画布」是**门面边**：shortplay 只产出 `canvasId` DTO，跳转由 `app/` 装配到 canvas feature。

### 5.3 两域关系
- 只共享：`Project` 容器 DTO、模型目录 DTO（经门面）、`shared/ui`/token/i18n 基建；**不共享**业务状态机、不互相 import 内部层。删除入口两域都指向 projects 容器端口（由 `app/` 装配），不各写一份级联逻辑（老项目已在服务层归一，`shortplay.ts:183-188`）。

---

## 6. 后端依赖标注（本次不接线；对齐 `frontend-migration-backlog-2026-12-16.md` B-01~B-08）

> 新后端只有 5 个 capability（assets/audit/billing/identity/policysettings）+ canvas 域内核；generation/task/eventbus/logicalmodel/provider/skills/tools **不存在**（backlog §0）。两域**全部业务读模型无合同**（无 `modules/drama`、`modules/shortplay`）。因此本次前端一律：先做外壳 + `disabled` 占位 + 缺口文案；**不设计本地假数据提交链路**。

| 功能点 | 依赖 | 本次处理 | 缺口 ID |
| --- | --- | --- | --- |
| drama/shortplay 项目·剧集·资产·设置的增删改查读模型 | 业务域 module | 外壳 + disabled；标注「读模型合同未定」 | **B-06**（业务域 module/合同缺失） |
| 模型目录（`getDramaModels`/7 槽选择/报价能力探测） | generation + logicalmodel/provider | 模型选择器置灰 + 「模型能力待后端」文案 | **B-03** |
| 生成按钮：写剧本/写段提示词/出参考图/出段视频/合成成片/全部生成/暂停继续/重试 | task 提交·进度·取消 | 全部 disabled 占位，不接假进度 | **B-04** |
| 资产提取、补缺图/音（shortplay 提取队列） | task + generation | disabled 占位 | **B-04**（+ B-03） |
| 配音（选角音色、录音/上传试听） | generation/audio + assets | 设置项可编辑，生成/提交 disabled | **B-04**（assets 面已建） |
| 写作技能（bibleSkill/promptSkill/extractSkill/sourceSkillId） | skills/tools | 技能选择 disabled + 「技能库未开通」 | **B-05** |
| 精修画布：投送设定/段/集/成片、画布视频采用回短剧 | canvas 三端口 + submission + Surface=program 回写 | 按钮 disabled；只留 DTO/门面形状 | **B-01 / B-07 / B-08** |
| 待处理收件箱实时唤醒、断线续读 | eventbus / SSE changes | 先不接订阅，静态读模型占位 | **B-02** |
| 资产缩略图/媒体播放/剪映草稿与资产包导入导出 | assets capability + 本地文件 | assets 面存在但需经新 `shared` 端口装配；导出先 disabled | 非缺口（装配）+ 成本地 IO 端口 |
| 路由开关 / 登录态 | identity + policysettings（已建） | 正常接 `RequireAuth`/`RequireFeature` | 非缺口 |

- 缺口文案建议（新 `messages/`）：B-06「作品数据服务尚未接入，现为预览外壳」；B-03/B-04/B-05「生成能力未开通，相关操作暂不可用」；B-01/B-08「精修画布联动待后端就绪」。
- 对齐 backlog §2：drama 行依赖 B-03/B-04/B-05，shortplay 行依赖 B-04/B-05；本域额外暴露的**业务域模块缺口**按 §3 定义登记为 **B-06**，画布联动按 B-01/B-07/B-08。

---

## 7. 风险与避坑（老做法在新架构会出事）

1. **单文件多职能**：`pages/projects/create.tsx`、`detail.tsx`（各 ~800 行）、`studio/panels.tsx`（984 行）、`segment-dialog.tsx`（820 行）把布局、IO、状态仓访问、校验、文案揉在一起。新架构按 §5 拆到 ui/hooks/model/api/messages；一文件一职能，禁把 z.object 校验/全局监听/文案表塞进 JSX（`AGENTS §7.10`）。
2. **第二份真源**：老项目查询键真源 `lib/drama/drama-query-keys.ts`（`use-studio.ts:10` 再导出）与散落的 `["dramas"...]`/`["drama-draft"...]` 键并存（`create.tsx:176,242`、`index.tsx:42`）；新项目 Query key 统一带 scope、集中声明，禁止键字符串漂移。
3. **跨域深层 import**：`shortplay-models.tsx:4,37` 直接 import `services/api/drama`；`detail.tsx:51-55` 把 agent SDK 塞进页面；`services/drama-canvas.ts:3-4` 直接读 canvas store 与 user-data-sync。新架构这些都必须走门面边（纯 DTO）或端口边（`app/` 注入 IO），禁 capability 域互 import。
4. **主题/控件第二套**：`drama.css` 508 个自制类 + 自定义 `--drama-*`/`--workspace-accent` token + 全量 AntD；新项目禁引入，全部映射 §4；否则深浅双主题失效、体积失控。
5. **i18n 缺失**：两域文案全中文硬编码（grep 无 `useTranslation`/`t()`）；新项目 2 语言 + 无 reload，文案必须随 feature 共置 `messages/`，禁模块级 `translate()`。
6. **数据模型误合并**：把 shortplay 塞进 drama 会引入不存在的 episode stage/segment/take/budget 状态；务必两 feature 独立（§2.3 证据表）。
7. **本地假数据/同步副作用**：老 `services/drama-canvas.ts:40-47,85-95` 在画布侧做「本地先建 + 云端稍后重试」并容忍同步失败；新架构不推广 dev mock 式提交链路，画布联动在后端合同（B-01/B-08）到位前只留占位。
8. **轮询风暴**：老详情按状态 2.5s/3s/4s/8s/20s 多档轮询（`detail.tsx:45`、`use-studio.ts:22,37,47`、`shortplay/detail.tsx:28`）；新项目统一由 Query 层管理并在后端 eventbus（B-02）到位后替换订阅，禁组件内散落 `setInterval`。

---

## 8. 证据索引（符号名优先，行号仅追溯）

- 路由与开关：`router.tsx:197-253`；`routes/workspace-route-modules.ts:13-18`；`components/auth/require-feature.tsx:10-14`；`components/layout/studio-navigation-items.ts:14-15`；`lib/canvas/canvas-starter.ts:7-17`。
- drama 列表：`pages/projects/index.tsx:18-25,41-70,103-112,204-310`；`drama-shared.tsx:9-26,112-166,200-264`。
- drama 创建：`pages/projects/create.tsx:53-65,176,242,288-317,457-759`；`asset-scheme.tsx:18,68`；`drama-model-picker.tsx:11,21`；`step-settings.tsx:57,117,183`；`storyboard-rules.tsx:34,229`；`style-picker.tsx:11`；`chapter-pick-list.tsx:26`。
- drama 详情：`pages/projects/detail.tsx:67-105,183-335,408-825`；`studio/use-studio.ts:17-99`；`studio/episode-rail.tsx:51`；`studio/panels.tsx:72,469,643`；`studio/script-view.tsx:45`；`studio/storyboard.tsx:228`；`studio/final-view.tsx:11-104`；`studio/segment-dialog.tsx:80,718`；`studio/queue-bar.tsx:14`；`studio/asset-transfer.tsx:13,100,297`；`studio/episode-source.tsx:150,232`；`studio/chapter-picker.tsx:21`；`studio/episode-delete-modal.tsx:15`；`studio/cast-looks.tsx:75`；`studio/cast-voice.tsx:84`；`studio/job-detail.tsx:66`。
- drama 服务/投影：`services/api/drama.ts:94-122,138-188,204-235,325-426,527-799`；`services/api/projects.ts:6-23,249-264,333-636`；`services/drama-canvas.ts:7-96`；`lib/canvas/drama-canvas-projection.ts:13-16,33,188,328,435`；`lib/drama/drama-query-keys.ts:1-17`；`components/canvas/canvas-drama-sidebar.tsx:12-13,29`。
- shortplay：`pages/shortplays/index.tsx:14-123`；`new.tsx:17-117`；`detail.tsx:17-197`；`shortplay-shared.tsx:5-69`；`shortplay-models.tsx:18-37`；`assets-panel.tsx:25-48,101-388`；`services/api/shortplay.ts:6-165,167-237`。
- 样式与主题：老 `pages/projects/drama.css`（~168 KB，508 个 `.drama-*` 类）；新 `bashArt-greenfield/web/src/styles.css:5,18,236,338`（`html.dark` 唯一开关 / 语义 `--bc-*` / `@theme`）。
- 后端缺口：`docs/build/frontend-migration-backlog-2026-12-16.md` §0/§2/§3（B-01~B-08 定义）；§2 drama=B-03/B-04/B-05、shortplay=B-04/B-05。

**未验证项**：老项目后端 `/dramas`、`/shortplays` 的具体 handler 实现与字段落库形状（本次只读前端，未侦察后端）；新后端 `modules/drama`、`modules/shortplay` 是否存在（按 backlog §0 记为不存在，未二次核代码）。
