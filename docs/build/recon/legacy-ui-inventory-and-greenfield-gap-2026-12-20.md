# Legacy Main 全量 UI 可达功能文档与 Greenfield 缺口对照

- **日期**：2026-12-20
- **实时勘察站点**：`https://192.168.90.204/`（品牌名 `ArrowFX`，构建 `v1.8.3(1b6d378)`，Go `go1.25.14`，DB schema `117/117`，已登录 `admin` 管理员账号；说明：原地址 `http://192.168.90.200:3289/` 已按用户指令切换为 `https://192.168.90.204/`）
- **Legacy 源码参照**：`origin/legacy/main`（只读侦察，遵循 `AGENTS.md` 硬边界，不迁入老代码与结构）
- **Greenfield 审计基线**：原勘察基于 `legacy_ui_documentation_gap`（HEAD `b6512c6d2`，PR #29 / #32 合入前）；合入 `main` 后，PR #29 / #32 已补齐部分能力包（`audit`/`billing`/`channeladmin`/`drama`/`logicalmodel`/`policysettings`）、`admin`/`drama` 端口接线与 legacy 顶部导航视觉框架，阅读缺口表时请以该基线为参照。
- **勘察方式**：浏览器只读实测（不删除数据、不提交计费生成、不改配置）+ `origin/legacy/main` 路由/组件静态核对 + Greenfield `web/`、`backend/`、`agent/` 源码逐项审计。

> **口径说明**：本文严格区分三类事实，避免把“源码里存在但当前未开放”或“仅 UI 占位壳”误写为已实现：
> - **Legacy 可达性**：`实时可见`（在 `https://192.168.90.204/` 实测点击打开）｜`条件门控`（受登录态、功能开关、插件启停或部署配置控制，源码核实）｜`重定向/404/DEV`（非正常业务页）。
> - **Greenfield 状态**：
>   - **已接通**：真实后端 HTTP 接线，或完整纯前端交互能力。
>   - **部分接通**：部分接口/功能已接通，其余轴、按钮或环境（如 DEV mock / prod uninjected）未接通。
>   - **UI 壳 / 未接端口**：页面/表单/弹窗已搭出，但未注入端口（回落 `createUnavailable*Ports()`）、按钮 `disabled` 或仅展示缺口提示（**注**：当前 `web/src/` 已无路由渲染 `ComingSoon` 组件）。
>   - **缺失**：无对应路由、模块或后端 HTTP 面。

---

## 执行摘要

| 维度 | Legacy Main（`https://192.168.90.204/` + `origin/legacy/main`） | Greenfield（HEAD `b6512c6d2`） | 核心缺口 |
| --- | --- | --- | --- |
| **路由守卫** | `RequireAuth` + `RequireFeature`（13 个功能开关均已实测启用） | `RequireAuth`/`RequireFeature` 存在但为透传空实现，且未挂载到 `router.tsx` | 缺登录鉴权与功能开关门控 |
| **前端能力客户端** | 完整 `services/api/*` | `web/src/capabilities/` 仅 **`identity`、`assets` 2 个** | 缺 `billing`、`audit`、`policysettings`、`channeladmin`、`logicalmodel`、`agent`、`project`、`drama`、`workbench` 客户端 |
| **业务路由 UI** | 创作首页、画布、短剧制作台、短剧工作台、电商 Agent、图片/视频工作台、技能库/IDE、插件/Eagle、素材库、任务、设置、推广、文档、钱包弹窗、全局 Agent | 12 个 `features/*` 与 `app/auth-scene/` 路由壳均已建好 | 除 `auth-scene` 部分、`account` 读 profile + 语言切换、`assets` 4 个接口轴、`canvas` prod 编辑器外，其余几乎全未接端口 |
| **画布内置节点** | `CanvasNodeType` **20 个枚举值**（实时添加菜单 16 项 + 工作流/上传/素材库/姿势库） | `node-declarations.json` 声明 **7 个类型**（`audio`/`draw`/`frame`/`image`/`submap`/`text`/`video`） | 缺 13 个内置节点类型声明与渲染，以及生成提交、搜索、资产视图、分享、导入、Previs、CLI 等 |
| **用户设置** | 声明 **11 个分区**（实时可见 9 个，`runninghub`/`ark-assets` 因未启用隐藏） | 11 个分区 UI 壳 | 仅 `profile` 读接口 + `preferences` 本地语言切换可用；其余 9 项 + 全部写操作为禁用壳 |
| **全局 Agent 面板** | 跨路由常驻（`⌘J`），支持会话历史、轨迹、附件、模型切换、审批、队列、设置、Live2D/语音等 | `AgentPanelMount` 完整 UI 壳（DEV `?agentDemo=1` 可载入演示数据） | 生产无端口注入；Node Agent Worker 已挂大部分管理 HTTP，但缺 `Sessions.List/Get/History/Rename` |
| **管理后台 `/admin/*`** | **6 组 38 个侧栏入口** + 技能编辑器/电商库子路由 + 若干旧址重定向 | `registry.ts` 声明 **41 条路由**（含 `overview`/`logs`/`form`/`list` 4 种通用渲染器） | 未注入端口，且 `ADMIN_CONFIGS` 中操作按钮硬编码 `disabled: true` |
| **后端 HTTP 面** | 完整 Go 后端 + Node Agent Worker + 117 迁移 | 已挂 HTTP：`identity`、`assets`（缺 list/folders/trash）、`audit`、`billing`（支付网关 `noGateway{}`）、`policysettings`、`channeladmin`、`logicalmodel`、`agentgateway`、`canvas`、`project`、`drama`、`workbench` | 完全缺模块：`ecommerce`、`skills`、`tools`、`plugins`、公告/常驻通知、反馈、姿势库、运营分析/请求/登录/邮件日志、方舟、Eagle、系统更新（`shortplay` 已确认退役，不建设） |

> **关键发现**：Greenfield **后端完成度明显高于前端接线度**，也明显超前于部分既有 `docs/build/` 文档（详见文末[文档陈旧度修正](#d-既有文档陈旧度修正)）。最大的近期瓶颈不是“再搭 UI”，而是补齐前端 `capabilities/` 客户端与 `app/routes/route-modules.ts` 端口注入。

---

## A. Legacy Main 全部 UI 可达功能清单

### A.0 部署快照与开关状态（`https://192.168.90.204/`）

- **版本与运行态**：`ArrowFX` `v1.8.3(1b6d378)`，Go `go1.25.14`，PostgreSQL `17.11`（schema `117/117`），Redis `7.4.11`。
- **当前账号**：`admin`（`@admin`，管理员，可用积分 `92.458158`，存储 `1.7 GB / 20 GB`）。
- **常驻横幅**：`当前为架构转型期，部分功能可能出现回归（之前能用的现在用不了）`。
- **功能开关（`/admin/settings/features`，13/13 全部开启）**：
  - `短剧创作` (`shortDramaEnabled`)、`短剧工作台` (`shortplayEnabled`)、`图片生成` (`imageWorkbenchEnabled`)、`视频生成` (`videoWorkbenchEnabled`)、`电商 Agent` (`ecommerceEnabled`)、`商品视频` (`ecommerceVideoEnabled`)、`插件中心` (`pluginCenterEnabled`)、`系统插件可见`、`任务中心` (`taskCenterEnabled`)、`自定义渠道` (`customChannelsEnabled`)、`积分计费` (`creditsEnabled`)、`素材来源署名` (`inspirationSourcesVisible`)、`灵感上新`（已同步 417 条提示词）。
- **实时实例中虽路由存在但未启用/未配置项**：
  - `/referral`：后台 `/admin/referral` 为 `已关闭`，访问自动重定向至 `/`。
  - 钱包弹窗在线充值与存储套餐：`暂未上架存储空间套餐` / `在线充值暂不可用`；仅`兑换`与`积分消耗历史`可用。
  - 注册/每日签到赠送：均配置为 `0` 积分。
  - `/ecommerce`：前台可见，但后台 Stage 1 / Stage 2 主文本模型尚缺配置（`还差 1 项`）。
  - 官方应用插件（`/plugins`）：仅 `媒体转换节点`、`意见与问题反馈` 已启用；`Eagle 素材库`、`AI 提示词优化器`、`RunningHub 工作流`、`AI 审美批改`、`剪辑工作台` 为停用状态。访问 `/plugins/eagle` 提示“先启用 Eagle 素材来源”。
  - 后台其他未配置项：Tavily 联网搜索未填 Key（停用）、LibTV Token 未配置、模型响应拦截停用、姿势库 0 条、前台模型目录 0 条（模型直接来自系统渠道）、Host Updater 不支持。
  - `/skills/workbench` 返回 `404`（正确路径为 `/skills/:skillId/edit`）。

### A.1 全局外壳、导航、浮层与跨路由能力

| 入口 / 组件 | 可达性 | UI 功能与交互 |
| --- | --- | --- |
| **顶部导航 `StudioNavigation`**（首页/工作区） | 实时可见 | 品牌 Logo（`ArrowFX` → `/`）；主导航 4 组下拉：**创作**（自由画布 `/canvas`、短剧创作 `/projects`、短剧工作台 `/shortplays`）、**工具**（电商 Agent `/ecommerce`、图片生成 `/toolbox/image`、视频生成 `/toolbox/video`）、**资源**（技能 `/skills`、插件 `/plugins`、资产 `/assets`）、**历史**（创作历史 `/tasks`、会话历史） |
| **侧栏导航 `WorkspaceSidebarNav`**（内页） | 源码核实 | 可折叠/移动端抽屉；分组同上（创作/工具/资源/资产与历史），底部为账户入口 |
| **存储配额指示器** | 实时可见 | Popover 展示已用/百分比/剩余/总量，直跳 `/assets` |
| **帮助与反馈菜单** | 实时可见 | `文档`（`/docs` 新窗口）、`反馈`（打开意见反馈弹窗） |
| **系统公告弹窗** | 实时可见 | 自动弹出/手动打开站点公告列表，支持关闭 |
| **常驻通知横幅** | 实时可见 | 顶部滚动/轮播横幅公告（由 `/admin/banner-announcements` 控制） |
| **语言切换菜单** | 实时可见 | `简体中文`、`English`、`Français`、`Deutsch`、`日本語`、`한국어` |
| **账户菜单** | 实时可见 | 身份与角色标签、用户组徽章、可用积分、`充值 / 兑换`（打开钱包弹窗）、每日签到（受开关与奖励控制）、`账户与设置`（`/settings?section=profile`）、`推广中心`（开启时显示）、`管理员后台`（管理员可见）、`退出登录`、`查看更新日志`（`v1.8.3(1b6d378)`） |
| **命令面板 `⌘K`** | 实时可见 | 模糊搜索并跳转：首页、短剧创作、画布、任务、素材、技能库、积分中心、设置、打开 Agent（`⌘/Ctrl+J`，仅声明接入 Agent 的页面显示） |
| **全局 Agent 面板 `⌘J`** | 实时可见 | 跨路由不卸载；平台对话/新对话、快捷起步（`构思故事`/`规划一组镜头`/`探索视觉风格`）、文本模型切换、历史对话侧栏、上下文轨迹、上下文用量 Popover、更多操作、附件上传、消息队列、图片审批设置、Live2D/视频形象、**设置子视图**（返回对话、默认发送方式插队/排队、推理模式、对话模型、执行权限请求审批、技能状态、写入能力只读） |
| **钱包弹窗（`/wallet` → 弹窗）** | 实时可见 | `/wallet` 重定向至 `/` 并打开弹窗；头部展示可用积分、冻结积分、存储容量；3 个 Tab：**充值**（存储空间套餐与在线充值）、**兑换**（兑换码输入与提交）、**积分消耗历史**（分页账本，实测 246 页，支持刷新） |
| **意见反馈弹窗** | 实时可见 | 提交 Bug / 功能建议，含模板、附件与诊断信息 |
| **更新日志弹窗** | 实时可见 | 按版本展示更新记录 |
| **页尾 `SiteComplianceFooter`** | 实时可见 | 导航链接（`/`、`/canvas`、`/projects`、`/shortplays`、`/skills`、`/plugins`、`/assets`、`/tasks`、`/docs`）、GitHub 链接与备案信息 |

### A.2 认证、公开页与特殊路由

| 路由 | 可达性 | UI 功能说明 |
| --- | --- | --- |
| `/login` | 条件门控（未登录态；源码核实） | 账号密码登录、验证码登录、OAuth（如 Linux.do）入口 |
| `/register` | 条件门控（未登录态；源码核实） | 注册、邮箱验证/验证码、服务协议（受 `/admin/settings/access` 控制） |
| `/forgot-password` | 条件门控（未登录态；源码核实） | 邮箱验证码重置密码 |
| `/welcome` | 条件门控（`welcomeEnabled`；独立入口 `welcome-application.tsx`） | 公开欢迎页、故事卷轴、贡献者卡片 |
| `/share/canvas/:token` | 条件门控（由画布分享链接访问；源码核实） | 只读分享画布浏览页 |
| `/ark-portrait/result` | 条件门控（H5 认证回跳；源码核实） | 火山方舟真人认证结果页 |
| `/test-voice-recording` | 源码存在但无导航入口 | 语音录制测试页 |
| `/dev/folders`、`/dev/previs-repro` | 仅 DEV | 开发期实验室路由（生产构建摇树移除） |

### A.3 创作首页与灵感模板（`/`、`/create`）

- **Hero 创作器（`开始创作`）**：时段问候、提示词输入、`实时对话` 语音按钮、发送按钮。
- **4 种创作模式**：
  1. `图片生成`：模型选择（如 `qwen-image-2.1`、`moss-image-sft`、`GPT image`、`Nano banana` 多渠道聚合），参数配置。
  2. `视频镜头`：模型选择（`Seedance`、`Seedance 2.5`、`Seedance 2.0 Mini`、`Magi 2`、`Vidu Q4`、`Wan3.0 Video`、`MiniMax-H3`），显示积分单价与参考上限。
  3. `剧本文本`：文本模型选择（`qwen3.8-27b-awq-int4`、`大肥鱼 deepseek-v4-pro`、`GLM glm-5.3-flash`），支持图片理解与思考等级。
  4. `导演 Agent`：切换为 `CANVAS AGENT` 卡片（`新建画布，与 Agent 创作`、`在已有画布中继续`、`返回提示词输入`）。
- **参考素材选择弹窗**：按媒体类型与业务分类（`全部素材 815` / `角色 37` / `场景` / `道具` / `素材 730` / `其他` / `方舟认证` / `回收站`）选取。
- **快捷示例**：`雨夜霓虹首镜`、`黑色电影定妆`、`赛博街头跟拍`、`短剧反转对白`、`换一批示例`。
- **模板库（`从模板开始创作`）**：分类筛选（`影视镜头`、`分镜画面`、`风格样片`、`剧本故事`）、`浏览全部`（展开 24 条）、收藏；**模板详情弹窗**（来源署名如 `YouMind`、上游原页链接、完整提示词复制、`用这个创意创作`）。
- **对话工作区与历史抽屉**（`/create` 会话态）：消息流、结果同步、转入画布继续创作、历史会话管理、插件提示词优化接入。

### A.4 自由画布（`/canvas`、`/canvas/:id`）

- **画布列表（`/canvas`）**：实测 34 个画布；`新建画布`、`导入`（ZIP/JSON）、搜索、按所属项目筛选（全部/自由画布/具体项目）、排序（最近更新/名称/节点数）、批量删除、历史抽屉、跳转`创作历史`。
- **画布编辑器（`/canvas/:id`）**：
  - **专注模式**：退出专注、已同步状态、工具、缩放（`Shift+Ctrl/Cmd+F`）。
  - **顶栏左侧**：画布菜单（`切换到资产视图`、`主页`、`画布`、`新建画布`、`删除当前画布`、`保存 ⌘S`、`版本历史`、`导入素材`、`搜索节点 ⌘F`、撤销/重做）、行内重命名、同步状态。
  - **顶栏中间**：画布视图 / 资产视图切换（宽屏）。
  - **顶栏右侧**：导入第三方画布（`导入 LibTV 画布`、`导入 TapNow 画布`）、积分余额直开钱包、专注模式、短剧流程导引（关联短剧时）、分享画布弹窗（有效期如长期有效、创建并复制链接）。
  - **左侧导轨面板**：`主页`、`节点`（节点列表检索定位）、`素材库`（730 项按分类插入）、`任务`（本画布运行中任务）、`历史`（最近 30 条含 Agent）、展开/收起。
  - **底部主工具栏**：`区域选择`/`抓手`、撤销/重做、`添加节点`、`素材库`、`姿势库`、`工作区`、`画布外观`（主题/外观控件）、`工具栏设置`、`清空画布`。
  - **右下视图控制**：小地图、适应画布、自动整理节点、显示全部连线、缩小/精确缩放（25%/50%/100%/200%）/放大、**画布快捷键弹窗**（24 项：常用 5、视图与导航 6、选择与连接 6、编辑与文件 7）。
  - **左下调试终端**：`Canvas CLI` 面板（调试用，按画布分区）。
  - **添加节点菜单（实时可见）**：`项目画风`；节点网格 16 项（`文本`、`绘图` Excalidraw/tldraw、`分镜脚本(核心)`、`子画布`、`背板 Frame`、`文件夹(6款)`、`图片`、`角色卡`、`视频`、`转换(本地)`、`批量创作表`、`世界引擎(3D Previs)`、`音频`、`短剧角色卡`、`短剧道具卡`、`短剧场景卡`）；底部入口（`工作流`、`上传文件`、`素材库`、`姿势库`）。
  - **源码 `CanvasNodeType` 全量 20 个枚举值**：`image`、`text`、`drawing`、`script`、`skill`、`config`、`video`、`audio`、`frame`、`markdown`、`svg`、`html`、`panorama`、`compare`、`chart`、`colorgrade`、`media-conversion`、`batch-table`、`submap`、`shortplay-asset`（另支持插件贡献自定义节点类型）。
  - **节点悬浮工具栏与编辑弹窗（选中图片节点实测 + 源码核实）**：
    - 图片：`区域标注`、`文字编辑`、`画面调整`、`镜头`/`多角度`、`宫格与设定`/`拆分`、`图片工具`（裁剪、局部重绘、图层拆解、打光、超分、AI 审美批改、绘图编辑）、`预览`、`下载`、`更多`（节点信息）。
    - 视频（源码核实）：增强、抽帧、分段/剪辑时间轴、字幕叠加、版本历史。
    - 节点底部生成面板：字号滑块、风格、预设、展开提示词编辑器（`@` 引用节点/资源）、模型选择、智能引用、摄像机控制、图像/视频/音频参数设置。
  - **右键菜单（节点/画布/多选）**：进入全景预览、版本历史、设置资产分类、上传到方舟素材库、发送到 Agent、复制节点/图片/地址、创建生成副本、创建参数变体 `⌘D`、删除；短剧关联时另有“采用到短剧”“分镜转短剧自动制作”；多选支持分散排列、复制、下载、删除、发送到 Agent。
  - **画布 Agent 面板**：支持停靠右侧、`Skills` 技能库弹窗、新建/历史对话、上下文轨迹、镜头跟随 Agent、`@` 节点引用与 `/` 技能引用、文本模型切换、规则/工作区/审批设置。
  - **3D Previs 世界引擎（源码核实）**：视口、迷你视口、道具库、摄像机运镜/路径、序列器、模板弹窗、保存协调、缩略图捕获。

### A.5 短剧制作台 Drama Studio（`/projects`、`/projects/new`、`/projects/:id`、`/projects/:id/e/:episodeId`）

- **项目列表（`/projects`）**：实测 2 个项目（《重返2008年》860 集、《超级科学家》455 集）；搜索、状态筛选（全部/制作中/已暂停）、`粘贴正文`、`上传小说`。
- **新建短剧（`/projects/new`）**：素材类型（`小说原文`/`剧本`/`分镜`）、正文粘贴、`解析正文`、分集与模型/风格/规则设置。
- **制作工作区（`/projects/:id`）**：
  - 顶部：`制作` / `设定` / `待处理` / `设置` 视图切换；`资产包`（导入/导出）、`精修画布`、`全部生成视频`、`暂停`、`短剧 Agent`（选集 + 积分上限）。
  - 左侧集列表：状态筛选（全部/待生成/待处理/制作中/已完成）、`原著章节`、`矩阵视图`、`添加一集`。
  - **制作子 Tab**：
    - `剧本`：梗概、开场钩子、结尾悬念、`重新改编`、原著对白匹配校验、场/镜头拆解。
    - `分镜`：段落卡片与镜头；**段详情弹窗**（视频模型、时长/画幅/分辨率、重新撰写提示词、复制发送全文、生成本段视频、画布精修、`@参考图` 提示词编辑、管理参考资产/素材库/上传、角色/道具/场景引用与音色开关）。
    - `成片`：分段状态、`下载成片`、`到画布精剪`、`导出剪映草稿`。
  - **`设定` 视图**：角色 / 道具 / 场景三类（实测 980 项）、状态筛选、批量生成参考图、单资产编辑（锁定开关、别名、视觉描述、音色样本、造型/换装、上传/素材库/重生成/画布精修）。
  - **`待处理` 视图**：失败项重试、待审阅批量开始生成。
  - **`设置` 视图**：分集方式、分镜规则（时长/拆分/节奏/对白密度/表演强度/运镜/转场）、文字步骤模型与 Skill 与思考等级、参考图方案、生产模型、画幅/风格/语言、审阅门禁。
  - **底部队列条**：运行中/排队/已完成/待重试计数、全部重试、已用/预估积分、展开队列详情。

### A.6 短剧工作台 Shortplay（`/shortplays`、`/shortplays/new`、`/shortplays/:id`）— **已退役**

> **产品裁决（2026-12-20 确认）**：`shortplay` 已退役，不纳入 Greenfield 迁入与缺口补齐范围；以下仅作 legacy 历史记录。

- 列表（`/shortplays`）：空态与`新建短剧`。
- 创建（`/shortplays/new`）：作品名、画幅（`9:16`/`16:9`/`1:1`/`3:4`/`4:3`）、多集剧本输入框（`增加一集`）、视觉风格、对白语言。
- 详情（`/shortplays/:id`，源码核实）：分集、资产面板（`assets-panel.tsx`）、模型配置、跳转关联画布。

### A.7 电商 Agent（`/ecommerce`）

- 顶部：`方案与作品`、完成张数、导出（单图/长图/ZIP）、5 步流程条（`准备素材 → 选视觉方向 → 确认方案 → 生成图片 → 导出交付`）、历史项目抽屉（20/50/100 分页）。
- 双 Tab：`商品图片` / `商品视频`。
- 6 种交付类型：`白底图`、`单图`、`主副图`、`产品套图`、`策划整套详情图`、`策划整套营销物料`。
- 表单控件：商品素材上传、商品名称、参考方式（如商品自主策划）、画面描述 + 短语芯片（叙事/背景/光线/风格）、**投放平台弹窗**（国内 13 平台：淘宝/京东/拼多多/1688/小红书/抖音/唯品会/得物/爱库存/国铁商城/天猫/快手/微信小店/视频号小店；跨境 18+ 平台：Amazon/Temu/SHEIN/Shopee/TikTok Shop/AliExpress/国际站/Ozon/Lazada/DHgate/Coupang/11Street/Wayfair/Etsy/Noon/eBay/WBPartners/Mercado Libre/eMAG/Shopify/Walmart/Rakuten；输出语言与目标地区）、模型与规格（11 画幅、清晰度、智能模特、1–20 张）、文案与视觉 6 下拉（图中文字/文案风格/字体风格/色彩节奏/信息密度/排版方向）、`跳过选方向` / `开始创作`。

### A.8 图片与视频生成工作台（`/toolbox/image`、`/toolbox/video`）

- **共用场景目录**：实测 49 个场景（推荐 1、电商 22、场景 2、短视频 5、短剧角色 4、短剧场景 4、短剧分镜 12）+ `自由创作` + 6 快捷模板。
- **`/toolbox/image`**：`商品素材`（0/10，上传/素材库）、提示词（`0/32,000`，`@` 引用 + 灵感芯片）、模型与规格（`1K`/`2K`/自动尺寸，10 画幅）、数量（最多 12）、作品流。
- **`/toolbox/video`**：`参考素材`（0/50 图片/视频/音频，首尾帧）、提示词（`0/16,000`，`@` 引用 + 运镜/节奏/光影芯片）、模型与规格（时长、6 画幅、`720p`/`480p`、生成音频开关）、数量（最多 5）、积分预估、作品流（全部/进行中/已完成/失败筛选）。

### A.9 技能库与技能工作台（`/skills`、`/skills/:id/edit`）

- **`/skills`**：4 个作用域（`技能广场 77`、`我的技能 8`、`我创建的 1`、`我的收藏 0`）；个人页含自定义文件夹侧栏（新建分类/整理技能）；品类筛选（全部/短剧影视/电商营销/创意设计/社媒内容/其他）、搜索、排序、分页（20/页）；`技能转换指南`弹窗、`按行业推荐`弹窗（整包安装）、`安装技能`弹窗（Markdown / ZIP / GitHub / 空白单文件）；**详情弹窗**（元数据、收藏、加入/移除、文件树、`SKILL.md` 预览/源码、原始文件、跳转工作台）。
- **`/skills/:id/edit`（IDE）**：资源管理器文件树、快速打开（`Ctrl+P`）、`编辑`/`分栏`/`预览` Markdown 模式、状态栏（版本、行列号、大小、编码、语言）。

### A.10 插件中心（`/plugins`、`/plugins/eagle`）

- **`/plugins`**：实测 120 个插件（文本协议 34、图片协议 31、视频协议 39、音频协议 3、支付协议 5、应用插件 9）；分类/状态/来源筛选、刷新、跳 `/admin/plugins`。官方应用插件：`Eagle 素材库`、`AI 提示词优化器`、`RunningHub 工作流`、`AI 审美批改`、`媒体转换节点`（已启）、`剪辑工作台`、`意见与问题反馈`（已启）。
- **`/plugins/eagle`**：Eagle 素材库浏览与导入（依赖插件启用）。

### A.11 素材库（`/assets`）

- 实测 815 个素材；顶部配额条与`购买空间`；`新增素材`弹窗（类型/分类/标题/封面/标签/方舟 ID/来源/备注/文本）、`上传图片`、`更多操作`（Eagle、导入素材包、上传 3D 模型、导出全部素材）；搜索、密度切换、批量选择。
- 左侧筛选：素材类型（全部/文本/图片/视频/音频/3D 模型/资产设定）、业务分类（全部分类/角色/场景/道具/素材/其他/方舟认证）、自定义分类（新建/重命名/归档）、回收站（还原/彻底删除）。

### A.12 任务中心 / 创作历史（`/tasks`）

- 实测 30 个任务；统计（总数/今日生成）、`新建任务`、状态 Tab（全部/运行中/已完成/失败或取消）、`按画布分组`、筛选（画布/类型/模型）、网格/列表切换、任务详情弹窗、媒体预览、重试/取消/删除（源码核实）。

### A.13 文档门户（`/docs`）

- 独立文档站点，支持 `Ctrl+K` 搜索与分区导航（普通用户指南、管理员指南、概览、开发文档、画布、插件、进度与验收）。

### A.14 用户设置（`/settings?section=...`）与推广中心（`/referral`）

- **实时可见 9 个分区**：
  1. `profile` 个人信息：刷新、换头像、改密码、换邮箱与验证、订阅消费日报。
  2. `preferences` 偏好设置：深/浅主题、UI 语言、完成通知+提示音试听、默认出图数、Agent 输出偏好（语言/语气/详略/格式）。
  3. `models` 模型选择：图片/视频/文本/音频默认模型。
  4. `prompts` 提示词偏好：按模板覆盖系统基线提示词。
  5. `agent-memory` Agent 记忆：自动生效/需确认开关、编辑、字数额度（5,000 字）。
  6. `channels` 个人渠道：拉取全部、新增个人模型渠道。
  7. `storage` 我的对象存储：OSS/S3/COS/TOS 配置、CDN 鉴权、回源与代理策略、测试连接与保存。
  8. `feedbacks` 我的反馈：刷新、新建、列表。
  9. `diagnostics` 问题诊断：时间范围（≤24h）、脱敏事件/任务/上游数量、描述、导出诊断 ZIP。
- **源码声明但当前实例条件隐藏的 2 个分区**：
  10. `runninghub` RunningHub 工作流设置（需启用 RunningHub 插件）。
  11. `ark-assets` 方舟私有素材库认证与资产组管理（需启用 Ark 能力）。
- **`/referral` 推广中心**：邀请码/链接、佣金比例与返佣记录（当前实例关闭并重定向至 `/`）。

### A.15 管理后台（`/admin/*`，6 组 38 个侧栏项 + 子路由）

| 分组 | 路由 | 名称与核心 UI 能力 |
| --- | --- | --- |
| **运营监控** | `/admin` | 运行总览（日期筛选、CSV 导出、8 KPI、趋势图、异常列表、模型/用户/异常 3 深度分析 Tab） |
| | `/admin/logs` | 请求明细（多维筛选、排障/计费/全字段视图、恢复任务、CSV 导出） |
| | `/admin/login-logs` | 登录日志（事件/方式/结果筛选、IP/OS/浏览器/详情抽屉） |
| | `/admin/email-logs` | 邮件记录（24h 统计 + 90 天明细） |
| | `/admin/settings/system-performance` | 系统性能（15s 自动刷新、CPU/内存/盘、Go/PG/Redis、白名单清理运行时缓存） |
| **用户与运营** | `/admin/users` | 用户管理（列表、添加、列设置、详情/编辑/调积分/停用） |
| | `/admin/user-groups` | 用户分组（倍率、汇率折算、可用渠道） |
| | `/admin/credit-operations` | 积分运营（冻结自动退回、注册/签到赠送、人工调账、待核对队列） |
| | `/admin/payments` | 支付充值（支付渠道/充值商品/支付订单/支付对账 4 Tab，查单/关单/对账） |
| | `/admin/redemption-codes` | 兑换码（批次生成与核销跟踪） |
| | `/admin/referral` | 推广中心（开关、模式、佣金比例、返佣账本） |
| | `/admin/announcements` | 系统公告（发布/置顶/编辑/关闭） |
| | `/admin/banner-announcements` | 常驻通知（顶部警告横幅 CRUD） |
| | `/admin/feedbacks` | 用户反馈收件箱（待处理/处理中/已解决/归档） |
| | `/admin/agent-lessons` | Agent 记忆（只读查看用户长期记忆文件） |
| **模型与渠道** | `/admin/channels` | 渠道与模型（按渠道/全部模型双视图、导入导出、拉取/新增模型、定价与协议） |
| | `/admin/models` | 前台模型（逻辑模型目录与路由/能力配置） |
| **创作与扩展** | `/admin/workbench-tools` | 工作台工具（图片/视频场景预设 CRUD） |
| | `/admin/prompt-templates` | 提示词模板（版本化系统模板编辑；旧址 `/admin/storyboard-prompts` 重定向） |
| | `/admin/pose-library` | 姿势库（元数据导入、图片同步） |
| | `/admin/settings/drawing-engine` | 绘图工具（Excalidraw vs tldraw 及授权） |
| | `/admin/settings/agent` | Agent（beta）（工具数、Worker 集群、并发/会话上限、Tavily 搜索、默认技能） |
| | `/admin/plugins` | 插件管理（120 插件清单、上传、详情、全站启停） |
| | `/admin/skills` + `/admin/skills/:skillId/edit` | 技能管理与后台技能工作台 IDE |
| | `/admin/skill-curation` | 技能分类（平台策展模式、分类树、技能归属） |
| | `/admin/resources` | 存储资源（全站资源列表、预览/下载/删除） |
| **电商 Agent** | `/admin/ecommerce/agent` | 电商 Agent 配置（上线检查表、Stage 1/2 主备模型与思考等级；旧址 `/admin/ecommerce` 重定向） |
| | `/admin/ecommerce/library`（含 `/skills`、`/categories` 子路由） | 知识与技能（视觉知识库 79,475 条、创作 Skills、Shopify 行业品类） |
| **系统设置** | `/admin/settings/appearance` | 站点及外观（8 Tab：品牌识别/登录页/欢迎页/SEO/页尾与备案/皮肤主题/画布配置/更新公告） |
| | `/admin/settings/features` | 功能开放（13 项功能开关） |
| | `/admin/settings/access` | 登录与注册（开放注册、邮箱必填、验证码、OAuth、服务协议） |
| | `/admin/settings/email` | 邮件服务（SMTP、安全邮件开关、邮箱域名白名单） |
| | `/admin/settings/storage` | 存储服务（七牛/Local/OSS/COS/TOS/S3、CDN 鉴权、代理策略、用户自建 S3 开关） |
| | `/admin/settings/runtime-policy` | 资源与策略（配额、超时、Worker/渠道并发、Agent 限额、限流；旧址 `/concurrency` 重定向） |
| | `/admin/settings/ark-private-assets` | 方舟素材库（凭证、资产组、上传审核队列） |
| | `/admin/settings/third-party` | 第三方参数配置（LibTV 代理等；旧址 `/libtv` 重定向） |
| | `/admin/settings/response-interception` | 模型响应拦截（上游错误改写规则） |
| | `/admin/settings/system-update` | 系统更新（GitHub Release、备份/回滚） |

---

## B. Greenfield 对照缺口矩阵

### B.1 前端逐域对照表

| 业务域 / 路由 | Legacy | Greenfield 前端状态 | Greenfield 后端/Agent 状态 | 主要缺口 | 关键代码路径 |
| --- | --- | --- | --- | --- | --- |
| **外壳与守卫** | 顶栏/侧栏/`⌘K`/公告/横幅/反馈/帮助/更新日志/存储条/守卫 | **部分接通**（有简版左栏、主题、语言、预取） | `policysettings`、`assets` 配额已挂 | 缺 `RequireAuth`/`RequireFeature` 真实实现、`⌘K` 命令面板、公告/横幅/反馈/更新日志弹窗、存储条与钱包入口 | `web/src/app/layout/app-shell.tsx`、`web/src/app/routes/route-guards.tsx` |
| **认证 `/login` `/register` `/forgot-password` `/share/canvas/:token`** | 完整登录/注册/重置/分享浏览 | **部分接通** | `identity` 已挂完整 HTTP；无公开 AuthSettings、无分享画布读端点 | 注册表单仍走 `login` 未接 `/identity/register`；`loadSettings` 与 `loadSharedCanvas` 仍为 fallback；`/share/canvas/:token` 为占位壳 | `web/src/app/adapters/identity-auth-ports.ts`、`web/src/app/auth-scene/ui/share-canvas-scene.tsx` |
| **钱包 `/wallet` 弹窗** | 充值/兑换/积分账本/存储套餐 | **缺失**（无路由、无弹窗） | `billing` 已挂 HTTP，但支付网关为 `noGateway{}` 占位 | 无钱包弹窗与 `capabilities/billing`；缺真实支付网关 | `backend/assembly/slice1.go:549,661` |
| **首页与创作 `/`, `/create`, `/welcome`** | 4 模式创作器、灵感库、模板弹窗、历史抽屉、欢迎页 | **UI 壳 / 未接端口** | 无独立 creation/inspiration 模块（可用 `logicalmodel` + `task` + `canvas` 承接） | 全量 ports 未注入，`onContinue` 为 no-op；`/welcome` 展示与贡献者为空框 | `web/src/features/creation/ui/*.tsx`、`web/src/app/routes/route-modules.ts:24-26` |
| **自由画布 `/canvas`, `/canvas/:id`** | 列表+完整编辑器+20 节点+Agent+CLI+Previs+导入+分享 | **部分接通**（DEV 默认 mock；prod 仅编辑器通） | `canvas` 已挂 HTTP（含 SSE `/changes`、`/history`、`/submissions`） | prod 未传 `library` 端口导致 `/canvas` 列表/新建/删除不可用；节点底栏生成按钮/模型/相机禁用；顶栏资产视图/搜索/积分/分享禁用；缺 13 个节点类型声明（详见 B.2） | `web/src/app/providers/canvas-session.tsx:65-92`、`web/src/features/canvas/model/generated/node-declarations.json` |
| **全局 Agent 面板 `⌘J`** | 跨路由常驻、会话/队列/审批/轨迹/模型/技能/记忆/Live2D | **UI 壳 / 未接端口**（DEV `?agentDemo=1` 可演示） | `agentgateway` + Node Worker 已挂消息/队列/撤回/归档/删除/运行/取消/SSE/审批 | 生产未注入端口；Worker 缺 `Sessions.List/Get/History/Rename` 路由 | `web/src/app/layout/agent-panel-mount.tsx`、`agent/src/management/handler.ts` |
| **素材库 `/assets` & `/plugins/eagle`** | 815 级列表、文件夹、回收站、上传、3D、导入导出、ARK | **部分接通**（仅 4 轴接通，`available=false` 整体禁用） | `assets` 已挂配额/resolve/上传/register/probe/admin 轴 | 缺 `GET` 资源列表、文件夹列表、回收站/还原/彻底删除端点；前端 `catalog`/`ingest.chunk/complete`/`deletion.restore/purge`/`probe`/`ark`/`external` 全未接；copy/download/move/export/import/3D 为 no-op | `web/src/app/adapters/assets-capability-ports.ts`、`web/src/features/assets/ui/assets-page.tsx:105-135` |
| **任务中心 `/tasks`** | 筛选、分组、网格/列表、预览、详情、重试/取消 | **UI 壳 / 未接端口** | `task` 能力包已存在（仅内部控制面，无独立公网 HTTP） | 缺前端端口与公网 task 列表/详情/控制 HTTP 面（或经域接口聚合） | `web/src/features/tasks/ui/tasks-page.tsx` |
| **图片/视频工作台 `/toolbox/image`, `/toolbox/video`** | 49 场景目录、参考槽位、首尾帧、计价、作品流 | **UI 壳 / 未接端口** | `workbench` + `logicalmodel` + `channeladmin` 已挂 HTTP | 前端 7 个端口全未注入，缺 `capabilities/workbench` 与 `logicalmodel` 接线 | `web/src/features/workbench/ui/workbench-page.tsx`、`backend/assembly/workbench.go:284` |
| **短剧制作台 `/projects/**`** | 完整制作流/剧本/分镜/成片/设定/待处理/设置/队列/Agent | **UI 壳 / 未接端口** | `project` + `drama` 已挂完整 HTTP 面 | 前端未注入 `projectRead`/`projectCommand`/`modelCatalog`/`quote`/`DramaWorkspacePorts`/`onHandoff` | `web/src/features/drama/ui/*.tsx`、`backend/assembly/platform.go:161-164` |
| **短剧工作台 `/shortplays/**`** | 列表/新建/3-Tab 详情/资产面板 | **UI 壳 / 待下线**（**已退役**） | **不建设**（2026-12-20 确认退役） | 无需补齐；Greenfield 现有 `features/shortplay` 与 `/shortplays` 路由壳后续按无存量口径清理 | `web/src/features/shortplay/ui/*.tsx` |
| **电商 Agent `/ecommerce`** | 5 步流程、6 交付、31+ 平台、文案视觉 6 维、知识与技能 | **UI 壳 / 未接端口** | **缺失**（无 `ecommerce` 后端模块） | 前后端均待建；后台知识库/品类/阶段模型亦缺失 | `web/src/features/ecommerce/ui/ecommerce-page.tsx` |
| **技能库与插件 `/skills`, `/skills/:id/edit`, `/plugins`** | 77 广场/IDE/120 插件/7 应用插件 | **UI 壳 / 未接端口** | **缺失**（无 `skills`/`tools`/`plugins` 后端模块） | 全链路缺失；IDE 文件 CRUD 为 no-op | `web/src/features/skills/ui/*.tsx` |
| **用户设置 `/settings` & `/referral`** | 11 分区 + 推广中心 | **部分接通**（仅读 `profile` + 切换语言） | `identity` 已挂；`billing` 有 `referral/bind` 但无统计 GET | 其余 10 个分区与全部写操作为禁用壳；`/referral` 不可用 | `web/src/app/adapters/account-capability-ports.ts`、`web/src/features/account/ui/settings-page.tsx` |
| **帮助文档 `/docs`** | 独立文档站点 + `Ctrl+K` 搜索 | **缺失** | 无 | 需确认文档站点是否单独构建/挂载 | — |
| **管理后台 `/admin/*`** | 6 组 38 入口 + 子路由 | **UI 壳 / 未接端口**（41 条声明式路由，按钮全 `disabled`） | 部分已挂：`audit`、`policysettings`、`channeladmin`、`logicalmodel`、`billing` admin、`assets` admin、`workbench` admin、`project` summary | 缺后台端口注入；缺后端：users/login-logs/email-logs/analytics/announcements/banners/feedbacks/pose-library/skills/plugins/ecommerce/ark/system-update | `web/src/features/admin/model/configs/registry.ts` |
| **语音测试 `/test-voice-recording`** | 源码内未挂导航页 | **缺失** | 无 | 属开发/诊断页，不建议迁移 | — |

### B.2 画布专项缺口（节点类型 & 工具能力）

1. **节点类型（Legacy 20 枚举 vs Greenfield 7 声明）**：
   - Greenfield 已声明（`web/src/features/canvas/model/generated/node-declarations.json`）：`audio`(18 字段)、`draw`(8)、`frame`(6)、`image`(19)、`submap`(5)、`text`(7)、`video`(20)。
   - Greenfield **缺失 13 类内置节点**：`script`（分镜脚本）、`skill`、`config`、`markdown`、`svg`、`html`、`panorama`、`compare`、`chart`、`colorgrade`、`media-conversion`、`batch-table`、`shortplay-asset`（`shortplay` 已退役，不迁移；另：实时菜单中的“角色卡”“文件夹 6 款”“世界引擎 3D Previs”均未单列）。
   - 注意：`AGENTS.md §2.1` 要求跨端节点字段走三件套（唯一真源 → 稳定生成 → 陈旧守卫），扩节点必须先扩声明再生成。
2. **编辑器交互与子系统缺口**：
   - **当前阻塞**：`/canvas` 库页在生产无 `library` 端口；节点底栏生成提交/模型/相机按钮禁用；顶栏资产视图/搜索/积分/分享按钮禁用。
   - **工具弹窗族**：标注、裁剪、局部重绘、文字编辑、图层拆解、打光、超分、多角度、宫格拆分、AI 审美批改、视频增强/抽帧/分段/时间轴/字幕、媒体版本历史、风格/角色/姿势库弹窗、批量生成设置、节点搜索、快捷键弹窗。
   - **扩展能力**：3D Previs 世界引擎、LibTV/TapNow 导入、画布分享链接、Canvas CLI 调试终端、短剧流程导引与“采用到短剧”。

### B.3 后端缺口汇总

- **已挂 HTTP，仅缺前端接线（立即可接）**：
  - `identity`（登录/注册/登出/密码/邮箱/验证码/资料/头像/OAuth）
  - `assets`（配额/resolve/上传 reserve·chunk·complete/删除/register/probe/admin）
  - `audit`（`/admin/audit`）
  - `policysettings`（`/admin/settings`）
  - `channeladmin`（`/admin/channels`、`/admin/channel-models`、`/admin/price-tiers`）
  - `logicalmodel`（`/api/models`、`/admin/logical-models`、`/routes`、`/price-skus`、`/user-groups`）
  - `workbench`（`/api/workbench/tools`、`/presets`、`/tasks`、`/admin/*`）
  - `project`（`/api/projects/**`、`/api/admin/projects/summary`）
  - `drama`（`/api/drama/works/**` 完整流水线）
  - `canvas`（`/api/canvases/**` 含 SSE 与 submissions）
  - `agentgateway` + Node Worker（消息/队列/撤回/归档/删除/运行/取消/SSE/审批）
- **已有包或部分端点，但存在能力缺口**：
  - `assets`：缺 `GET` 列表（资源与文件夹）、回收站/还原/彻底删除。
  - `billing`：支付网关为 `noGateway{}`；缺推广总览/统计 `GET`。
  - `task` / `generation` / `provider` / `protocol` / `eventbus`：仅内部包，缺供 `/tasks` 使用的公网只读/控制面。
  - Node `agent/` Worker：注释标明 `Sessions.List`、`Sessions.Get`、`Sessions.History`、`Sessions.Rename` 未挂载。
  - `identity` / `canvas`：缺公开 `AuthSettings` 端点、只读分享画布端点。
- **完全缺失（无包无 HTTP）**：
  - `ecommerce`、`skills`、`tools`、`plugins`、`announcements` / `banner-announcements`、`feedbacks`、`pose-library`、`analytics` / 请求明细 / 登录日志 / 邮件日志查询、`users` 管理员列表、`ark-private-assets`、`eagle` 外部源、`system-update`。
- **已退役（不建设）**：
  - `shortplay`（2026-12-20 用户确认退役，统一由 `drama` 承担短剧能力）。

---

## C. 分优先级补齐建议

> 遵循 `AGENTS.md §1` 禁令：不做菜单式迁移。每项落地前先确认它属于哪条域不变量或能力包。

- **P0 — 已有后端 HTTP，优先补前端接线形成闭环**
  1. 补齐 `web/src/capabilities/` 对应客户端：`billing`、`logicalmodel`、`channeladmin`、`workbench`、`project`、`drama`、`agent`、`policysettings`、`audit`。
  2. 接通 `route-modules.ts` 与 `CanvasSessionProvider`：补 `/canvas` 的 `library` 端口、`/toolbox/*`、`/projects/**`、`/admin` 已具备后端的页面（渠道/模型/用户组/设置/审计/项目总览/工作台工具）。
  3. 修正 `auth-scene` 注册表单走 `/identity/register`；激活 `RequireAuth` / `RequireFeature`（由 `policysettings` + `identity` 驱动）。
  4. 接通全局 Agent 面板与 `agentgateway`，同时在 Node Worker 补齐 `Sessions.List/Get/History/Rename`。
- **P1 — 核心创作路径的契约与后端小缺口**
  1. `assets` 能力包补资源/文件夹列表与回收站/还原/彻底删除，前端把 `ports.available` 置为真实可用。
  2. `canvas` 补节点底栏生成提交/模型/相机端口接线，开放顶栏搜索/分享/资产视图；按 `node-declarations.json` 三件套分批扩充高价值节点（建议先评估 `script`、`markdown`、`compare`、`batch-table`；`shortplay-asset` 随 `shortplay` 退役不迁入）。
  3. 补公网 `/tasks` 只读与取消/重试入口（归口 `task` 能力包）。
  4. `billing` 落地钱包弹窗、接入真实支付网关与推广统计 `GET`。
- **P2 — 业务域与生态能力决策/建设**
  1. ~~`shortplay` 去留决策~~：**已裁决退役（2026-12-20）**，后续清理现有 `web/src/features/shortplay/` 与 `/shortplays` 路由壳（含 nav/prefetch 引用）。
  2. 按能力包边界建设：`skills` + `tools` + `plugins`、`ecommerce`、公告/常驻通知/反馈/姿势库、运营分析与日志查询（`users`/`login-logs`/`email-logs`/`analytics`）。
- **P3 — 低优先级 / 部署专属 / 可裁剪项**
  - `ark-private-assets`、`eagle`、LibTV/TapNow 导入、3D Previs、Canvas CLI、`system-update`、`/test-voice-recording`、`/dev/*`。

---

## D. 既有文档陈旧度修正

本次代码核对发现以下既有文档已落后于当前 HEAD `b6512c6d2`：

1. **`docs/build/frontend-page-replay-plan-2026-12-16.md`**：称“前端只有 `canvas/`”。现状：12 个 `features/*` 目录与 `app/auth-scene/` 路由壳已全部建立，且无路由再使用 `ComingSoon`。
2. **`docs/build/frontend-decoupling-debt-ledger-2026-12-17.md`（FE713-02）**：称 `task`、`channeladmin`、`logicalmodel` 缺失或无 HTTP 面。现状：`channeladmin`、`logicalmodel`、`workbench`、`project`、`drama`、`agentgateway` **均已挂载 HTTP 面**，`task`/`generation`/`provider`/`protocol`/`eventbus` 均已在内部实现并接入。
3. **`docs/build/frontend-decoupling-debt-ledger-2026-12-17.md`（§5.1）**：关于 `web/src/capabilities/` 仅含 `identity`/`assets` 的结论**仍然准确**。

---

## 附：勘察证据

- 实时浏览器最新截图：`browser_evidence/185951c7-b86f-4ce3-a4ca-6d924ca5a392/final_step_189.png`（会话 Artifact 目录下）
- Legacy 关键入口：`origin/legacy/main:web/src/router.tsx`、`web/src/components/layout/studio-navigation-items.ts`、`web/src/pages/admin/components/admin-shell.tsx`、`web/src/pages/settings/index.tsx`、`web/src/types/canvas.ts`
- Greenfield 关键入口：`web/src/app/router.tsx`、`web/src/app/routes/route-modules.ts`、`web/src/app/routes/route-guards.tsx`、`web/src/features/*/ui/*`、`web/src/features/canvas/model/generated/node-declarations.json`、`web/src/features/admin/model/configs/registry.ts`、`backend/assembly/{slice1,workbench,platform,agentworker_wiring}.go`、`agent/src/management/handler.ts`
