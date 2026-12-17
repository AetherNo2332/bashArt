# agent 面板外壳 / 布局 / 头部 / 会话侧栏 / 设置 / 技能弹窗 / 轨迹视图 —— 老 → 新对齐规格

> 侦察日期：2026-12-17。老仓库只读（`F:\Trae projects\open-ai-canvas-pr3\web\src`），新仓库只读分析（`F:\Trae projects\bashArt-greenfield\web\src`）。本文不改任何仓库文件。
> 范围：面板外壳与三态布局、头部工具栏、会话侧栏 / 历史视图、欢迎空态、设置视图、技能库弹窗、轨迹视图、视图切换与主题映射。消息气泡 / 输入器 / 审批卡 / 队列 / 预算环本体不在本文件（另册），仅在头部与组装处引用。
> 证据口径：老实现 `老/<相对路径>:<行号>`；新实现 `新/<相对路径>:<行号>`。色值一律翻译为语义意图（主文字 / 次级文字 / 边框 / 浮层底 / 强调色 / 危险·警告·成功色），不贴整段 CSS。
> 后端缺口：B-02（事件流 / 订阅）、B-03（模型目录 / 能力探测）、B-04（任务 / 队列提交）、B-05（skills / tools 执行）、B-06（agent module + 会话 / 审批 / 运行合同）全缺。**本规格只对齐 UI 外壳与本地可验证交互**；凡需真实数据的控件一律 `disabled` + 缺口文案占位，保持老项目"能力未就绪先出空态外壳"的口径（老 `components/agent/agent-panel-host.tsx:72-131`）。

## 0. 结论速览

- 新项目已具备：全局宿主懒挂载、开合表面 + Ctrl/⌘+J、三态布局纯函数、面板根 `data-agent-*` 与 `inert/aria-hidden`、头部按钮组骨架、侧栏列表骨架、设置分段控件骨架、技能弹窗骨架、轨迹空态 + 骨架、i18n 双语言 key 注册表。
- 主要缺口：① 头部缺状态副标题、停靠切换按钮、视图返回入口；② 缺独立历史视图头与返回、侧栏工具条 / 置顶切换 / 删除确认抽屉、窄屏抽屉；③ 缺欢迎空态与起步卡片；④ 设置缺模型选择、技能勾选行、默认技能锁定行、能力只读明细、发送方式描述卡片；⑤ 技能弹窗缺三 tab / 分类导航 / 卡片网格 / 底部计数与加载更多 / 关闭按钮与 ESC；⑥ 轨迹缺统计卡四项、趋势分段与图表、明细表展开段；⑦ 拖拽缺浮动三向缩放与停靠左缘调宽的 DOM 手柄，键盘调宽只覆盖左右方向；⑧ 布局 / 停靠偏好无持久化（新仓有意延后到端口，见 `新/features/agent/model/store-layout.ts:7`）。

---

## 1. Host 外壳：入口状态壳与启动器（Launcher）

### 1.1 老实现外观规格

- **挂载方式**：`AgentPanelHost` 常驻布局层，无路由；未启用声明时直接返回 `null`（老 `components/agent/agent-panel-host.tsx:32,70`）。
- **能力未就绪状态壳**：六态各渲染一枚固定在右下的圆角按钮，替代完整面板——
  - `loading`：文案"正在加载 Agent 接入"，可点（老 `:72-78`）；
  - `error / 无 scope`：文案"当前页面 Agent 暂不可用"（或服务端 error），`disabled`（老 `:80-87`）；
  - 未注册配置：`disabled` 按钮，文案含配置 id（老 `:105-112`）；
  - 适配器未加载：`disabled`，"正在加载业务 Agent 适配器"（老 `:113-120`）；
  - 能力校验中："正在校验 Agent 能力"（老 `:121-128`）；
  - 能力错误：按钮可点重试，文案"{error}，点击重试"（老 `:129-131`）。
  - 按钮形态：固定右下、圆形（`rounded-full`）、浮层白底、次级文字、大阴影、`disabled` 降透明度；层级高于 toast（老 `:192-198`，CSS 层级口径 `老/components/agent/agent-panel.css:13-16`）。
- **启动器（面板关闭态唯一入口）**：
  - 定位：固定右下，贴边距 `--canvas-inset-x / --canvas-inset-y`；层级 `--z-agent-panel`（老 `agent-panel-chrome.tsx:68-71`，CSS `agent-panel.css:1205-1217`）。
  - 尺寸：无形象资源时 64×64 圆形按钮；有 live2d / 视频形象时按形象比例放大，高度夹取在 `[40, min(形象高, 视口高-60, (视口宽-40)/比例)]`（老 `chrome.tsx:59-62`）。
  - 构成：圆形浮层底 + 1px 内边框（当前文字色 10% 混合）+ 毛玻璃背景（背景 82% + blur 12px）+ 大投影；内部为 Orb / 形象视频；下方挂一枚胶囊标签（文字色 72%、背景 92%、blur 10px、10px 字重 680）（老 `chrome.tsx:89`，CSS `agent-panel.css:1228-1255`）。
  - 状态点：右上 10px 圆点，2px 背景色描边，默认成功绿；待审批态换成强调警告色并带 4px 同色 20% 晕圈（老 `chrome.tsx:90`，CSS `:1306-1321`）。
  - 待审批徽标：状态点左侧一枚胶囊"待审批"，浮层底 + 细边框 + 投影（老 `chrome.tsx:91`，CSS `:1323-1337`）。
  - 动效：hover 放大 1.035、tap 缩放 0.96，时长 0.18s；`prefers-reduced-motion` 下关闭（老 `chrome.tsx:73-75`）。
  - 可达性：`aria-label="打开{agentName}"`、`title` 随审批态切换（"Agent 等待你的审批" / "打开 Agent 助手"）、`focus-visible` 2px 当前色 35% 描边（老 `chrome.tsx:66-69`）。
- **跨页预演入口**（`AgentPendingDirectorEntry`）：右下偏上一枚琥珀色浮层卡片，5s 轮询 + 可见性刷新；属业务提示位，**本次外壳对齐可延后**（老 `:149-190`）。

### 1.2 老实现点击 / 键盘 / 拖拽交互行为（可测断言）

1. 声明未启用（`declaration.enabled=false`）→ 宿主不渲染任何入口节点（纯前端可验证）。
2. 视口内按 `Ctrl/⌘+J`（`!altKey`、`key==='j'`）→ `preventDefault` 并打开面板；监听仅在声明启用且账号未变更时挂载（老 `host.tsx:60-69`）。
3. 账号切换（user store / storage 变化）→ 面板关闭并清状态；打开态下账号变更立即 `closeAgentPanelSurface()`（老 `:35-39,57-59`）。
4. 点击启动器 → 打开面板；启动器仅在面板关闭时存在（老 `panel.tsx:1084`）。
5. 点击能力错误态按钮 → 触发能力重试回调（老 `:130`）。
6. 点击预演卡片 → 跳转 `/canvas/{id}?agent=1`（延后项）。

### 1.3 新项目现状与差距

| 项 | 现状（新） | 判定 |
| --- | --- | --- |
| 宿主懒挂载 | `AgentPanelHost` 经 `app/layout/app-shell.tsx:21-24` 懒加载，画布 / 工作区两分支均挂载（`:87-89,:121-123`）；挂载时注册内置 config / adapter（`新/features/agent/ui/agent-panel-host.tsx:36-39`） | 已有 |
| 声明解析 / 适配器 / 状态 | `useAgentPanelConfig` + `getAgentPanelAdapter` + `describeConfigStatus`（`host.tsx:54-57`）；未接端口回退 `createUnavailableAgentPorts()`（`:32`） | 已有骨架；六态入口按钮未实现 |
| 启动器 | 一枚强调色胶囊按钮：`fixed bottom-4 right-4`、`rounded-full`、`bg-accent`、`h-control`、Sparkles 图标 + 文案，hover 换强调色（`host.tsx:61-71`） | 不一致：缺状态点 / 标签胶囊 / 徽标 / 形象位；无 hover/tap 缩放动效；位置用固定间距而非贴边距 token |
| 能力状态壳 | 面板内部 `undeclared` 时居中两行占位（`新/features/agent/ui/agent-panel.tsx:116-120`）；无独立右下状态按钮、无重试位 | 缺失：loading / error / 未注册 / 适配器 / 校验中 / 错误重试六态外壳 |
| 快捷键 | `Ctrl/⌘+J` 切换开合，监听挂在 `useAgentPanelSurface`（`新/features/agent/hooks/use-agent-panel-surface.ts:35-45`）；账号 scope 变更关闭并重置会话（`:27-33`） | 已有 |
| 预演跨页入口 | 无 | 缺失（延后，不阻塞外壳验收） |

### 1.4 对齐落地建议

- 状态壳按老口径在 `host.tsx` 内分态渲染；统一复用 `shared/ui/button`（variant=ghost / outline），层级用 `z-panel-floating`；六态文案进 `messages`（见 §10）。
- 启动器视觉对齐：圆形浮层底 + 细边框 + 次级文字标签胶囊；状态点用 `--bc-success / --bc-warning` 语义色；徽标位预留；形象资源位（orb / live2d / 视频）因资产管线缺口保留占位，不接真实资源。
- 动效只用 CSS / motion：hover 缩放 1.035、tap 0.96，`reduced-motion` 关闭；禁止第二套动效库。
- 启动器与面板互斥渲染沿用老口径：`!open → launcher`，`open → panel`。
- 禁止：antd 组件、hex/rgb/hsl 字面色值、Tailwind 调色板类（zinc/neutral 等）、硬编码字号（px / 内联 `fontSize` / 默认 `text-sm`）、JSX 内全局监听与 IO、`create(` 仓建。

---

## 2. 面板根元素与三态布局（compact / docked / floating）

### 2.1 老实现外观规格

- **根元素**：`motion.aside.canvas-agent-panel`，`fixed`、纵向 flex、`overflow-hidden`；同时挂 `data-agent-panel` / `data-agent-open` / `data-agent-docked` / `data-agent-compact`（老 `panel.tsx:1086-1113`）。
- **外观 token**（老 `agent-panel.css:1-26`）：
  - 浮层底：主文字色 3% 混合在表面底上（实色，不做毛玻璃，避免画布反复模糊掉帧）；
  - 边框：主文字色 10% 混合 1px 线；
  - 圆角：浮层圆角 token；
  - 阴影：阴影色 32% 混合的大投影；
  - 文字：主文字色；次级 / 弱化文字 = 主文字 62% 混合表面底；
  - 层级：`--z-agent-panel`；`overscroll-behavior: contain`、`isolation: isolate`、`container-type: inline-size`（`:15-19`）。
- **关闭态**：`pointer-events: none` + `aria-hidden=true` + `inert`；动画 `opacity 0, y 12`（0.26s，缓动 `cubic-bezier(0.16,1,0.3,1)`）；打开 `opacity 1, x/y 0`（老 `panel.tsx:1089-1090`，CSS `:28-30`）。
- **三态几何**（老 `use-agent-panel-layout.ts:101`，`lib/agent/agent-panel-layout.ts`、`lib/agent/agent-panel-dock.ts`）：
  - **compact**（视口 < 640px）：`left:0; top:8px; width:100%; height:calc(100dvh - 8px)`；禁用移动 / 缩放；根元素底部圆角清零（CSS `:40-43`）。
  - **docked**（停靠右侧，仅 `docking:"floating-and-docked"` 的配置可用）：`top:0; right:0; width:dock.width; height:100dvh`；只留左侧 1px 栏间分隔线，面向画布一侧保留浮层圆角、贴视口一侧圆角清零，无阴影（CSS `:33-38`）。默认宽 420px；夹取区间 `[360, min(720, floor(视口宽/2))]`（老 `agent-panel-dock.ts:11-24`）；视口 < 960px 自动回到浮动（`:10`）。
  - **floating**：持久化的 `{left, top, width, height}`；边距 12px；默认顶栏下方 72px 起、宽 420、右对齐；宽夹取 `[min(360,maxW), maxW]`、高夹取 `[min(420,maxH), maxH]`，位置夹在边距内（老 `agent-panel-layout.ts:7-23,39-43`）。
- **缩放手柄**（老 `panel.tsx:1114-1135`，CSS `:96-171`）：
  - 停靠：左缘一条 6px 命中热区，`col-resize`；分隔线默认透明，hover / focus-visible 调亮为强调色 70% 混合；`focus-visible` 2px 描边；`role="separator"`、`tabIndex=0`、垂直方向、`aria-valuenow/min/max`。
  - 浮动：上缘横条（`n-resize`）、左缘竖条（`w-resize`）、左上 20×20 圆角按钮（`nw-resize`，opacity 0.6，hover / focus 1.0）；手柄 `touch-action: none`。
- **拖拽手柄**：标题栏 `[data-agent-drag-handle]`，`cursor: grab` / `active: grabbing`、`touch-action: none`、`user-select: none`；compact 下恢复默认光标与选择（CSS `:80-94`）。
- **偏好持久化**：浮动布局存 `canvas:agent-panel-layout:v2`（120ms 防抖）；停靠偏好存 `canvas:agent-panel-dock:v1`（150ms 防抖，含旧键一次性迁移）；偏好损坏回退默认窗口，不影响对话（老 `use-agent-panel-layout.ts:14-21,38-48`，`agent-panel-dock.ts:26-56`，`stores/use-global-agent-store.ts:66-79,115-128`）。

### 2.2 老实现点击 / 键盘 / 拖拽交互行为（可测断言）

1. 视口宽 < 640px 打开面板 → 根元素带 `data-agent-compact`，宽 100%、铺满视口；标题栏不可拖拽，无缩放手柄。
2. 停靠态拖左缘向右 → 变窄，向左 → 变宽；宽度夹取 `[360, min(720, 视口宽/2)]`；松手后防抖写入本地偏好。
3. 浮动态在标题栏按下左键（`button===0`、`isPrimary`）→ 捕获指针并拖动移动；点击落在 `button/input/textarea/a/[role=button]` 上不触发拖拽。
4. 浮动态拖上缘 / 左缘 / 左上角 → 分别纵向 / 横向 / 双向缩放；夹取区间同上。
5. 停靠 / 浮动手柄聚焦后按方向键：`←/→/↑/↓` 单次 ±10px，`Shift` ±40px；`preventDefault + stopPropagation`（老 `use-agent-panel-layout.ts:82-93`）。
6. 面板收起 → 释放进行中拖拽与指针捕获，避免残留在隐藏面板上（老 `:95-99`）。
7. 视口从 < 640 拉回 ≥ 640 → 布局重新夹取回视口内（老 `:25-32`）。
8. 重置（头部"恢复默认"）：停靠态回默认宽，浮动态回默认窗口几何（老 `:106`）。

### 2.3 新项目现状与差距

| 项 | 现状（新） | 判定 |
| --- | --- | --- |
| 根元素与属性 | `aside` + `data-agent-panel / data-agent-open / data-agent-docked / data-agent-compact` + `inert/aria-hidden`（`新/features/agent/ui/agent-panel.tsx:83-97`）；类名 `fixed flex flex-col border border-line bg-raised shadow-xl`，三态 z 序 `z-panel-floating`（`:90-95`） | 已有；缺关闭态动画（无 `motion` / 渐隐位移）、缺 `overscroll-behavior` 与隔离 |
| 三态几何 | 纯函数 `resolveLayoutKind / clampPanelWidth / clampFloatingPosition`（`新/features/agent/model/layout.ts:27-59`）；compact 阈值 640（`:7`）；默认宽 420（`:11`）；停靠宽夹取 `[320, 640]`（`:12-13,33-35`） | 不一致：夹取区间与老口径不同（老 360–720/半视口）；浮动无高度维度（老有高夹取与默认高）；compact 为 `inset-0`（老 `top:8px`、高 `calc(100dvh-8px)`） |
| 拖拽移动 | 标题栏 `onTitlePointerDown` → 浮动态记录起点，window `pointermove` 改位置（`新/features/agent/hooks/use-agent-panel-layout.ts:70-95,114-123`）；位置夹取 `clampFloatingPosition` | 已有移动；缺点击控件不触发拖拽的排除规则；指针捕获未使用（老用 `setPointerCapture`） |
| 缩放手柄 | hook 预留 `onResizePointerDown`（`:125-134`），但面板 JSX **未渲染任何停靠 / 浮动缩放手柄**（`新/features/agent/ui/agent-panel.tsx:83-97`） | 缺失：停靠左缘热区、浮动上缘 / 左缘 / 角部手柄与对应 `data-agent-resize` 标记、`role=separator` 可达性 |
| 键盘调宽 | 仅 `←/→`，±10 / Shift ±40；输入框 / 文本域 / contentEditable 内不接管（`use-agent-panel-layout.ts:98-112`，`model/layout.ts:38-44`） | 不一致：缺 `↑/↓` 与浮动高度维度；监听挂 window（合规：在 hooks 层），但未挂到手柄聚焦态 |
| 偏好持久化 | 布局切片纯内存态，注释明确延后到端口 / 后续批次（`新/features/agent/model/store-layout.ts:7,20-24`） | 有意延后；本次可保留内存态，不写 localStorage（与 G4 一致） |
| 视口订阅 | 经 `foundation/device` 视口端口订阅 resize，热路径不直读 window（`use-agent-panel-layout.ts:51-61`） | 已有 |

### 2.4 对齐落地建议

- 几何口径对齐老值：停靠宽 `[360, min(720, 视口宽/2)]`；浮动补高度维度与默认高（视口高 − 72 − 边距）；compact 顶部留 8px、高 `calc(100dvh - 8px)`。
- 缩放手柄 DOM 落在 `ui/` 根元素内：停靠 `role="separator"` 左缘热区；浮动上缘 / 左缘 / 角部按钮；`data-agent-resize` 取值对齐老 `dock / north / west / northwest`。手柄样式用 `border-line-subtle` 与 `focus-visible` 描边 token，不写色值。
- 拖拽排除规则补齐：目标命中 `button, input, textarea, a, [role=button]` 不启动移动；用 `setPointerCapture`；收起时释放捕获（老 `:50-65,95-99`）。
- 键盘调宽补 `↑/↓` 与浮动高度；监听仍只在 hooks 层。
- 关闭 / 打开动画用 CSS 过渡或 `motion`（0.26s、同一缓动），`reduced-motion` 关闭；不引第二套动效库。
- 持久化本轮不接；在 model 切片注释里保留"偏好经端口落本地"的延后口径。

---

## 3. 头部工具栏（标题 / 状态行 / 按钮组 / 更多下拉 / 停靠切换）

### 3.1 老实现外观规格

- **容器**：`header.agent-panel-header`，纵向 flex、`shrink-0`；对话头最小高 64px、内边距上下 12px；通用头最小高 60px（老 `agent-panel-chrome.tsx:139`，CSS `agent-panel.css:199-207`）。
- **标题区**：左侧 `min-w-0 flex-1`，两行——
  - 标题：标题字号、字重 600、字距 -0.02em、截断（CSS `:209-213`）；
  - 状态副标题：标签字号，颜色随运行状态（成功绿 / 警告黄 / 失败红 / 次级灰）；"待命"且无消息时显示"新对话"（老 `chrome.tsx:141-145`）。
- **按钮组**：`ml-auto`、次级文字色、按钮间距 0.5（老 `chrome.tsx:146`）；按钮为文本型圆形图标按钮，`size-4` 图标。顺序：停靠切换 → Skills → 新建 → 历史 → 轨迹 → 更多（下拉）→ 关闭（老 `:147-186`）。
- **停靠切换**：图标 `PanelRight`（未停靠）/ `PictureInPicture2`（已停靠）；`aria-pressed`；`aria-label="停靠到画布右侧"`；title 双态说明（老 `:147-157`）。
- **Skills 按钮**：Sparkles 图标；未开放时 `disabled`；已选技能数或弹窗打开时图标变强调色；`aria-expanded` + `aria-haspopup="dialog"`；title 双态（老 `:158-170`）。
- **新建 / 历史 / 轨迹**：MessageSquarePlus / History / Activity 图标，各带 `aria-label` 与 title（老 `:171-173`）。
- **更多下拉**：Ellipsis 触发；菜单项——设置（Settings2）、恢复默认（RotateCcw，仅在提供重置回调时）、导出 Agent 调试记录（Download，导出中 disabled，菜单条目带隐私提示 title）（老 `:174-185`）。
- **关闭**：X 图标，`aria-label="收起 Agent"`（老 `:186`）。
- **状态色口径**（老 `panel.tsx:343`）：失败 = 危险红；拒绝 / 取消 = 次级灰；等待审批 = 警告黄；运行 / 排队 = 成功绿；其余 = 次级灰。

### 3.2 老实现点击 / 键盘 / 拖拽交互行为（可测断言）

1. 点击新建 → 开新会话并回对话视图；点击历史 → 切历史视图；点击轨迹 → 切轨迹视图（仅提供回调时渲染）。
2. 点击 Skills → 打开技能库弹窗；`capabilities.skills=false` 时按钮 disabled，点击不弹。
3. 点击停靠切换 → 停靠态 ⇄ 浮动态；`compact` 或配置不支持停靠时该按钮不渲染（老 `panel.tsx:893`）。
4. 更多下拉 → 设置项切设置视图；恢复默认项重置布局 / 窗口；导出项触发调试 JSON 导出（导出中禁用）。
5. 点击关闭 → 收起面板（走宿主 `onClose`）。
6. 头部标题栏在浮动态承担拖拽手柄（见 §2.2）；停靠 / compact 不拖。

### 3.3 新项目现状与差距

| 项 | 现状（新） | 判定 |
| --- | --- | --- |
| 头容器 | `header` 横向 flex、`h-control`、下边框 `border-line-subtle`、`px-2`（`新/features/agent/ui/agent-panel-chrome.tsx:46`） | 已有；高度 / 内边距口径与老 60/64px 不完全一致，无标题字号层级 |
| 标题 | 单行截断、`text-ui font-medium text-fg`（`chrome.tsx:47-57`）；标题经 `titleKey` 走 i18n（`新/features/agent/ui/agent-panel.tsx:99`） | 已有；**缺状态副标题行**（无运行状态文案 / 状态色） |
| 按钮顺序与骨架 | 新建 → 历史 → Skills → 轨迹 → 更多（设置 / 恢复默认 / 导出）→ 关闭（`chrome.tsx:59-127`） | 已有骨架；**缺停靠切换按钮**；Skills 禁用条件为 `skills.length===0`（`agent-panel.tsx:102`），轨迹禁用条件为 `!context.measured`（`:103`） |
| 按钮可达性 | 每按钮 `aria-label` + Tooltip；历史 / 轨迹激活态 `variant="subtle"`（`chrome.tsx:65-74,88-98`） | 已有；缺 `aria-pressed`（停靠）、`aria-expanded/haspopup`（Skills） |
| 更多下拉 | `Dropdown` + 三项（设置 / 恢复默认 / 导出）（`chrome.tsx:100-121`） | 已有；恢复默认当前接 `resetConversation`（`agent-panel.tsx:112`），老口径为重置布局 / 窗口 |
| 关闭 | X 按钮 → `onClose`（`chrome.tsx:123-127`，`agent-panel.tsx:105`） | 已有 |
| 状态色 | 无状态行；`context` / `capabilities` 在 store 但未上头部 | 缺失 |

### 3.4 对齐落地建议

- 头部补副标题行：状态文案经 `messages`（§10），状态色映射 `--bc-success / --bc-warning / --bc-danger / --bc-fg-muted`；"待命 + 无消息 → 新对话"规则进 model 纯函数。
- 补停靠切换按钮：图标 `PanelRight / PictureInPicture2`（lucide-react），`aria-pressed`；仅 `docking==="floating-and-docked"` 且非 compact 时渲染；点击走 `layout.setDockMode`（hook 已暴露，`use-agent-panel-layout.ts:37,47`）。
- Skills 按钮禁用条件对齐"能力未开放"口径（端口 `capabilities.skills`），而非本地列表长度；补 `aria-expanded/haspopup`。
- 恢复默认拆成两个语义：布局重置（几何回默认）与会话重置，不要混用；本轮无持久化时布局重置回默认几何即可。
- 头部按钮统一走 `shared/ui/button`（ghost / icon-sm）+ `shared/ui/tooltip`；图标只用 lucide-react。

---

## 4. 会话侧栏与历史视图

### 4.1 老实现外观规格

- **两种落点**（老 `panel.tsx:339-340,1136-1143`）：
  - **宽屏内联**：非窄屏且面板宽 ≥ 720px → `aside.canvas-agent-session` 常驻对话区左侧，宽 192px，右侧 1px 分隔线，浮层底（CSS `agent-panel.css:45-50`）。
  - **窄屏抽屉**：视口 < 1024px → 左向右覆盖抽屉，`size="min(280px, 85%)"`，定位 absolute，无标题栏、不可点 X 关闭（由视图返回关闭）（老 `agent-session-sidebar.tsx:11,141-161`）。
- **工具条**：最小高 40px，下边框；左侧"会话"标题（标题字号、截断），右侧新建按钮 + 关闭按钮（仅内联 / 抽屉提供 `onClose` 时）（老 `:64-68`）。
- **列表**：纵向滚动，条目间距 1；条目为整行可点，圆角，hover 浮层 hover 底；激活行浮层 hover 底背景（老 `:77-91`，CSS `:76-78`）。
  - 行内：左侧无图标圆底（次级文字）+ 标题（13px 字重 500 截断）+ 预览（11px 弱化、单行截断、title 全文）+ 右侧时间（10px、35% 透明度；今天显示时分，否则月-日）（老 `chrome.tsx:226-242`）。
  - 操作：置顶 / 取消置顶（Pin / PinOff，`aria-pressed`，双态 aria-label）；删除（Trash2，危险色，`Popconfirm` 二次确认）（老 `sidebar.tsx:92-113`）。
- **排序**：置顶优先；有 run 的按末次 run 时间倒序，无 run 按创建时间升序稳定排列（老 `:31-42`）。
- **历史视图**（独立全屏视图，非侧栏）：头部返回箭头 + "历史对话"标题 + 副标题"保存在当前账号与业务范围下" + 新建按钮；列表条目同上述结构；空态：History 图标 + "还没有历史对话" + "发送第一条消息后会自动保存"（老 `agent-panel-chrome.tsx:192-269`）。
- **删除确认**：`Popconfirm` 标题"删除这条会话？"，描述"会话及其消息将从当前业务范围移除，此操作不可撤销。"，确认按钮危险色，文案"删除 / 取消"；弹层容器挂在面板内（老 `sidebar.tsx:103-113`）。

### 4.2 老实现点击 / 键盘 / 拖拽交互行为（可测断言）

1. 宽屏面板宽 ≥ 720 → 内联侧栏可见；< 720 或视口 < 1024 → 走抽屉，抽屉仅在历史视图打开（老 `panel.tsx:1143`）。
2. 点击条目 → 打开该会话；激活条目带 `aria-current="page"`。
3. 点击置顶 → 切换置顶；排序即时刷新；置顶态图标 / `aria-pressed` 同步。
4. 点击删除 → 弹确认；确认 → 删除；取消 → 不动作。
5. 点击工具条新建 → 开新会话；点击关闭 → 收起侧栏抽屉回对话视图。
6. 历史视图点返回箭头 → 回对话视图。
7. 预览 / 时间纯展示；条目键盘可达（按钮原生 Enter 触发）。

### 4.3 新项目现状与差距

| 项 | 现状（新） | 判定 |
| --- | --- | --- |
| 内联侧栏 | 宽屏条件 `shouldInlineSidebar(viewport.width)` ≥ 720（`新/features/agent/hooks/use-agent-panel-layout.ts:141`，`model/layout.ts:47-49`）；内联时 `w-60` + 右分隔线（`新/features/agent/ui/agent-panel.tsx:123-131`） | 不一致：老条件是**面板宽** ≥ 720，新为视口宽；侧栏宽 240px（老 192px） |
| 抽屉 | 无抽屉组件；历史视图直接渲染同一侧栏列表（`agent-panel.tsx:148-154`） | 缺失：窄屏左抽屉、`min(280px,85%)`、视图联动开关 |
| 工具条 | 无；列表直接铺开（`新/features/agent/ui/agent-session-sidebar.tsx:31-32`） | 缺失：标题、新建、关闭按钮 |
| 条目结构 | 行：标题 + 置顶 Tag + 删除按钮；预览两行截断；时间 `formatDateTime`（`sidebar.tsx:34-60`） | 骨架已有；缺图标圆底、时间格式（今天时分 / 否则月-日）、激活态背景与 `aria-current`；置顶仅展示 Tag，**无置顶切换按钮** |
| 删除确认 | 删除按钮直接调 `onDelete`，无确认弹层（`sidebar.tsx:47-57`） | 缺失：二次确认对话框 |
| 历史视图头 | 无独立历史头与返回箭头；头部工具栏无"回对话"入口 | 缺失（见 §3.3） |
| 空态 | History 图标 + "暂无历史会话"（`sidebar.tsx:22-29`） | 已有；缺副文案"发送第一条消息后会自动保存" |
| 排序 | 无排序逻辑（数据缺口 B-06，列表为空） | 延后；端口数据到位后补置顶优先 + 时间倒序纯函数 |

### 4.4 对齐落地建议

- 内联 / 抽屉双落点：抽屉复用 `shared/ui/dialog` 或既有 AppDrawer 等价原语（左 placement），宽 `min(280px, 85%)`；打开条件对齐老口径（窄屏 + 历史视图）。
- 侧栏工具条补：标题、新建按钮（走 `conversation.resetConversation`）、关闭按钮（仅抽屉提供）。
- 条目补：激活态背景 `bg-control-selected-bg`、`aria-current`；置顶切换按钮（Pin / PinOff）；删除确认走 `shared/ui/dialog` 的确认形态，危险色确认按钮；确认文案进 messages。
- 排序纯函数进 `model/`（置顶优先 → 末次时间倒序 → 创建时间升序），UI 只读结果。
- 内联条件改为面板宽 ≥ 720（与老一致），抽屉断点 1024 进 model 常量。

---

## 5. 欢迎空态（AgentWelcome）

### 5.1 老实现外观规格

- **布局**：对话区居中纵向排列，纵向占满、上下留白；intro 区居中文字（老 `agent-welcome.tsx:21-27`，CSS `agent-panel.css:552-590`）。
- **品牌标**：52×52 居中，下方 20px 间距，contain（CSS `:567-573`）。
- **标题**：标题字号、字重 500、字距 -0.03em、行高 1.5、`text-wrap: balance`，主文字色（CSS `:575-583`）。
- **描述**：标签字号、行高 1.7、次级文字色，标题下 8px（CSS `:585-590`）。
- **起步卡片组**：单列网格，最大宽 360px，卡片间距 4px，组上间距 32px（CSS `:592-598`）；卡片横向 flex、间距 16px、内边距 12×16、无边框、圆角 16px、透明底、次级文字；hover 浮层软底 + 主文字；`focus-visible` 2px 焦点环；`disabled` 55% 透明度 + 禁止光标（CSS `:600-630`）。
- **卡片内容**：图标 20×20、描边 1.5；右侧主标题（正文字号、主文字）+ 副标题（标签字号、次级）；右上 ArrowUpRight 箭头 16px、60% 透明度（CSS `:632-665`）。
- **三张起步卡**（老 `welcome.tsx:13-17`）：构思故事（主题、人物与冲突）/ 规划一组镜头（景别、动作与节奏）/ 探索视觉风格（色彩、光线与影调）；每张带预置 prompt 文案。

### 5.2 老实现点击 / 键盘 / 拖拽交互行为（可测断言）

1. 无消息且会话就绪 → 渲染欢迎空态；非就绪态卡片 `disabled`。
2. 点击起步卡 → 把预置 prompt 回填草稿（`onDraftPrompt`），不直接提交。
3. 卡片 Enter / 空格触发同点击；focus 可见焦点环。

### 5.3 新项目现状与差距

| 项 | 现状（新） | 判定 |
| --- | --- | --- |
| 欢迎区 | 无 `AgentWelcome` 组件；对话视图仅渲染场景胶囊 + 消息列表（`新/features/agent/ui/agent-panel.tsx:136-143`）；`agent.welcome.title / welcome.empty` key 已存在但未接入（`新/features/agent/messages/zh-CN.ts:20-21`） | 缺失：品牌标、标题 / 描述居中区、起步卡片组 |
| 起步胶囊 | `AgentSceneCapsules`：有技能时渲染一行胶囊，点击回填草稿（`新/features/agent/ui/agent-scene-capsules.tsx:9-26`） | 已有简化版；老为三张带图标 / 副标题 / 箭头的整宽卡片 |
| 空态文案 | 消息空态 `agent.empty.messages`（`zh-CN.ts:22`） | 已有 |

### 5.4 对齐落地建议

- 补 `ui/agent-welcome.tsx`：品牌标位（资产缺口占位）、标题 / 描述走 config `welcomeKey`；三张起步卡数据进 `model/`（标题 / 副标题 / prompt），文案进 messages；点击回填草稿，不提交。
- 卡片样式复用 §5.1 语义：软底 hover、焦点环、disabled 透明度；图标与箭头只用 lucide-react。
- 场景胶囊保留为技能快捷位，与欢迎卡不重复渲染。

---

## 6. 设置视图（AgentPanelSettings）

### 6.1 老实现外观规格

- **根**：纵向 flex、浮层底、可收缩（老 `agent-panel-settings.tsx:75`，CSS `agent-panel.css:806-810`）。
- **视图头**：返回箭头 + 标题"Agent 设置" + 副标题"发送偏好与任务配置"；右侧一枚计数胶囊（已启用技能数，弱化底、10px 字、50% 透明度）（老 `:76-85`）。
- **滚动区**：纵向滚动、分段间距 24px、内边距 16px（老 `:86`）。各段结构：段标签（12px 字重 600）+ 右侧弱化 hint（10px、40% 透明度）（老 `:231-238`）。
- **默认发送方式**：两列等宽卡片网格，间距 8px；卡片内边距 12px、圆角 12px、浮层底；选中态 1px 强调色边框，未选中透明边框；禁用 50% 透明度。卡片：图标 + 模式名（12px 字重 600）+ 描述（12px 行高 1.55、次级）（老 `:87-114`）。下方脚注：Enter / 点击发送用默认方式，`Ctrl/⌘+Enter` 本次相反方式，`Shift+Enter` 换行（次级 12px）；保存失败显示错误 + 重试链接（老 `:115-125`）。
- **推理模式**：滑块档位（新运行生效 hint）（老 `:127-130`）。
- **对话模型**：选择器包在浮层底圆角容器内（新运行生效 hint）（老 `:131-149`）。
- **执行权限**：横向卡片浮层底、内边距 12px；权限图标 + 模式名（12px 中等）+ 可用模式列表（11px 次级）；右侧切换按钮组（老 `:150-170`）。
- **技能段**：
  - 默认技能行：锁定图标 + 技能名（13px 中等）+ "默认技能 · 自动生效，不可移除"（12px 次级），浮层底圆角卡片（老 `:174-184`）；
  - 自选技能行：Checkbox + 技能名 + 描述（两行截断、次级）；不可自选时整行 55% 透明度、Checkbox disabled（老 `:185-198`）；
  - 底部通栏按钮：打开技能库 / 未开放文案（老 `:199-202`）。
- **能力与范围**：圆角 1px 边框只读盒，12px 次级；行：模型要求（文本 / 工具调用 / 流式输出 / 图片输入，缺省"服务端未声明"）、用户自选技能（允许 / 不可用）、写入能力（已授权 / 只读）（老 `:205-224`）。
- **扩展槽**：`extension` 插槽节点尾部落入（老 `:225`）。

### 6.2 老实现点击 / 键盘 / 拖拽交互行为（可测断言）

1. 返回箭头 → 回对话视图。
2. 点发送方式卡片 → 切换默认发送方式；保存中禁用切换；失败 → 错误 + 重试。
3. 推理档位 / 模型选择 / 权限切换 → 写对应偏好（本轮生效口径：新运行生效）。
4. 勾选技能 → 加入 / 移出已选；默认技能不可移除；不可自选时勾选禁用。
5. 点"打开技能库" → 弹技能弹窗；未开放时按钮 disabled。
6. 能力与范围纯只读，无交互。

### 6.3 新项目现状与差距

| 项 | 现状（新） | 判定 |
| --- | --- | --- |
| 视图头 | 无返回箭头 / 标题 / 副标题 / 计数胶囊；直接滚动区（`新/features/agent/ui/agent-panel-settings.tsx:52-53`） | 缺失：返回入口（与 §3.3 同源缺口）、标题副标题、已启用计数 |
| 发送方式 | `Segmented` 队列 / 插话（`settings.tsx:56-64`） | 不一致：老为双卡片带图标 + 描述 + 脚注；新为分段器；缺描述、脚注、保存失败重试位 |
| 推理模式 | `Segmented` 精简 / 均衡 / 深入（`:65-74`） | 已有简化；老为档位滑块；hint"新运行生效"缺失 |
| 对话模型 | 无模型选择段（模型目录缺口 B-03） | 缺失：模型选择容器；本轮应 disabled + "模型目录未就绪"占位（`agent.control.modelUnavailable` key 已存在，`zh-CN.ts:108`） |
| 执行权限 | `Segmented` 需确认 / 自动执行（`:75-83`） | 已有简化；老为图标 + 模式名 + 可用模式列表卡片 |
| 技能段 | 无技能勾选行 / 默认锁定行 / 打开库按钮；技能以 Tag 形式出现在能力段（`:112-116`） | 缺失：技能行结构、锁定行、库入口按钮 |
| 控件开关清单 | 按 `config.controls` 过滤后渲染 Tag（`:43-45,86-99`） | 已有；老设置段由 controls 决定可见性，口径一致 |
| 能力只读明细 | 可用性 Tag + 权限模式 Tag + 技能 Tag（`:101-118`） | 不一致：缺模型要求四项、自选技能 / 写入能力只读行 |
| 扩展槽 | 合并 `config.extensions` 与 `bindings.extensions` 渲染 Tag（`:47-50,120-133`） | 已有 |

### 6.4 对齐落地建议

- 补视图头：返回箭头（回 chat）、标题 / 副标题、已启用计数胶囊；返回回调经 `conversation.setActiveView('chat')`。
- 发送方式改双卡片：图标 + 名称 + 描述 + 选中边框；脚注与重试位预留；保存中禁用。
- 模型选择段补 disabled 占位（B-03）；权限段补图标与可用模式列表；技能段补默认锁定行 + 勾选行 + 库入口（B-05 未接时整段 disabled）。
- 能力只读明细补三行：模型要求（四项布尔 → 文案）、自选技能允许与否、写入能力授权与否；纯展示。
- 段标签 / hint 文案进 messages；控件可见性继续由 `controlEnabled(config, key)` 单点判定。

---

## 7. 技能库弹窗（AgentSkillLibraryModal）

### 7.1 老实现外观规格

- **弹层**：居中模态，宽 `min(1180px, 66vw)`；容器无外边线、大圆角、浮层底、大投影（老 `agent-skill-library-modal.tsx:115-123`，CSS `agent-panel.css:1857-1867`）。
- **框架与关闭钮**：相对定位框架；关闭钮在弹层外上方左侧，圆角小按钮，内含 `ESC` kbd 徽章 + "关闭"文字（老 `:124-128`，CSS `:1869-1897`）。
- **壳布局**：网格 `176px minmax(0,1fr)`；高 `min(700px, 66dvh)`，最大 `calc(100dvh - 88px)`；溢出隐藏、圆角继承（CSS `:1899-1906`）。
- **侧栏**：纵向、间距 20px、上下外边距 24px、右边线、内边距 0 12px（CSS `:1908-1917`）。
  - 搜索框：自适应高 48px、无边框、全圆角、软底、前缀搜索图标（CSS `:1919-1929`）。
  - 分类导航：纵向滚动、间距 4px；条目最小高 48px、圆角 12px、左内边距 12px；前置 4px 圆点（40% 透明度，激活 100%）；右侧计数（标签字号、等宽数字）；hover 软底 + 主文字；激活主文字 + 字重 650（CSS `:1933-1990`）。
  - 三枚视图 tab：全部（market）/ 我的技能（installed，计数）/ 已启用（enabled，计数）；其后为业务分类项（老 `:146-164`）。
- **内容区**：纵向 flex。
  - 头部：左右分布、间距 16px、内边距 20×24；标题标题字号字重 650；右侧计数胶囊（软底、全圆角、标签字号、等宽数字），hover 软底加深；文案"默认 {n} 个 · 本会话已启用 {n} 个"，有待启用时追加"· 待启用 {n} 个"（老 `:168-176`，CSS `:2000-2033`）。
  - 列表：三列网格、行高自适应、间距 24×16、纵向滚动、稳定滚动条槽（CSS `:2035-2047`）。
  - 状态位：最小高 260px 整列居中，图标 + 文案；加载中旋转图标（老 `:197-202`，CSS `:2049-2059`）。
- **技能卡片**（老 `:253-363`，CSS `:2061-2230`）：
  - 封面 16:9、大圆角；图 / 视频 cover；缺省占位图标；左下角分类徽章（深色 75% 底 + 模糊）；右上角选中圆形对勾徽章。
  - 主体：标题行（标题字号 650 截断）+ 右侧操作；元信息行：作者 · 版本 · 使用人数（标签字号、弱化）；描述两行截断。
  - 操作态：全局默认（只读文字）/ 只读（只读文字）/ 已加入（按钮：已启用 / 待启用 / 使用，选中态软底）/ 未加入（加入按钮 + 安装中 loading）；冻结技能按钮 disabled。
  - hover：卡片上浮 + 软底，封面图轻微放大。
- **底部栏**：最小高 48px、分隔线、左右分布；左侧计数文案（按 tab 不同）；右侧"加载更多"（加载中 disabled + loading）或"已加载全部 / 容量由运行时校验"（老 `:217-226`，CSS `:2232+`）。
- **空态文案**按 tab 区分（已启用 / 已加入 / 公开市场）；非市场空态带"浏览公开技能"按钮（老 `:107,207-211`）。

### 7.2 老实现点击 / 键盘 / 拖拽交互行为（可测断言）

1. 弹窗打开：首次打开默认"全部"tab；切分类 / 搜索 / tab 时列表回顶（老 `:66-73`）。
2. 搜索输入 → 按名称 / 描述 / 作者模糊过滤；分类 tab 单选过滤。
3. 点 tab / 分类 → 切换视图；市场 tab 下滚动到底部观察位 → 触发加载更多（IntersectionObserver，180px 根边距）（老 `:86-97`）。
4. 点已加入技能 → 勾选 / 取消勾选（不可自选时不动作）；点加入 → 安装（安装中防重入）。
5. 点关闭钮 / ESC / 弹层取消 → 关闭弹窗。
6. 冻结 / 默认技能不可移除，按钮 disabled。

### 7.3 新项目现状与差距

| 项 | 现状（新） | 判定 |
| --- | --- | --- |
| 弹层容器 | 复用 `shared/ui/dialog` 的 `ConfirmDialog`（标题 + 确认 / 取消按钮）（`新/features/agent/ui/agent-skill-library-modal.tsx:29-36`） | 不一致：老为居中大模态 + 自定义关闭钮；确认对话框的双按钮与技能库语义不符 |
| 尺寸 / 布局 | 无侧栏 + 内容区网格；单列纵向行列表（`:37-67`） | 缺失：176px 侧栏、三列卡片网格、高度 / 宽度约束 |
| 搜索 | 单输入框 + 前缀图标，按 label 过滤（`:38-47,24-26`） | 已有简化；缺作者 / 描述过滤、清除按钮 |
| 视图 tab / 分类 | 无 tab、无分类导航（`:55-67`） | 缺失：全部 / 我的技能 / 已启用 + 业务分类 |
| 头部计数 | 无 | 缺失：默认 / 已启用 / 待启用计数胶囊 |
| 卡片结构 | 单行：名称 + 描述 + 锁定 Tag + 安装按钮（disabled）（`:57-66`） | 缺失：封面 / 分类徽章 / 选中对勾 / 作者版本人数 / 操作四态 |
| 底部栏 | 无 | 缺失：计数文案 + 加载更多 / 已全部 |
| 空态 / 加载 | 空态图标 + "技能目录未就绪"（`:49-53`） | 已有；缺三 tab 分文案与"浏览公开技能"出口；无加载态 |
| 关闭交互 | 确认 / 取消按钮 → `onClose`（`:34-35`） | 不一致：缺自定义关闭钮与 ESC 口径（Dialog 原生 Esc 若具备可保留，需在验收时确认） |

### 7.4 对齐落地建议

- 弹层换成大模态形态（`shared/ui/dialog` 提供大尺寸 variant 时复用；否则在 dialog 原语内补宽幅布局），不要套用确认对话框双按钮。
- 壳网格 `176px 1fr`；侧栏搜索 + 导航（tab + 分类）；内容头部计数胶囊；三列卡片网格；底部栏计数 + 加载更多。
- 卡片四态操作：默认 / 只读 / 待启用 / 加入；B-05 未接时列表空 + 安装按钮 disabled，保持缺口文案。
- 关闭钮 + ESC 走 dialog 原生层；自定义关闭钮仅在原生 Esc 不可用时补。
- 搜索 / 过滤 / tab / 加载更多的纯规则进 `model/`；IO（目录拉取）走端口，本轮不接。

---

## 8. 轨迹视图（AgentContextTraceView）

### 8.1 老实现外观规格

- **视图头**：返回箭头 + Activity 图标 + "上下文轨迹"标题 + 副标题"按模型请求查看缓存命中率、输入构成和测量阶段"（老 `agent-trace-view.tsx:95-104`）。
- **滚动区**：纵向滚动、分段间距 12px、内边距 12px（老 `:106`）。
- **统计卡**：网格 `grid-cols-2 xl:grid-cols-4`，间距 8px；四项——请求数 / 最近输入 Token / 最近缓存命中率（带 % 精度）/ 最近锚点增量（带正负号）（老 `:107-125`）。
- **趋势卡**：标题"请求趋势"；分段器三档——综合 / 缓存 / 输入构成；图表区高 256px；综合 / 缓存档画缓存命中率折线（警告色、2px、圆点）；非缓存档堆叠面积：系统提示 / 工具 Schema / 会话消息（老 `:127-167`）。
- **明细表**：标题"请求明细"；小表格，列——步骤（第 N 步）/ 阶段（请求后实测=成功 Tag / 请求前读数=默认 Tag）/ requestId（等宽 11px 截断）/ 缓存命中率 / 输入 Token / 锚点增量；横向滚动 700px；行可展开：描述项（运行 / requestId / 阶段 / 三类 Token / 总字节 / 外壳字节）+ 两段明细（系统提示分段 / 会话消息分段，行：标签 + Token + 字节）（老 `:48-73,179-213`）。
- **空态**：图标 + "收到模型请求后，这里会显示每一步的实测轨迹。"（老 `:170-175`）。
- **格式化**：Token 千分位；命中率百分比一位小数；增量带 `+`；无数据 `—` / "暂无数据"（老 `:10-23`）。

### 8.2 老实现点击 / 键盘 / 拖拽交互行为（可测断言）

1. 返回箭头 → 回对话视图。
2. 切换趋势分段 → 图表系列随之增减；空数据时不渲染图表，显示空态。
3. 展开表格行 → 显示描述项与分段明细；再点收起。
4. 图表 / 表格纯展示，无提交动作。

### 8.3 新项目现状与差距

| 项 | 现状（新） | 判定 |
| --- | --- | --- |
| 视图头 | 无返回箭头 / 标题 / 副标题（`新/features/agent/ui/agent-context-trace.tsx:12-24`） | 缺失（与 §3.3 同源） |
| 统计卡 | 三卡网格 `grid-cols-3`：已用 Token / 缓存命中 / 请求数（`:28-43`） | 不一致：老四项（多最近输入 Token、最近锚点增量）；布局 2→4 列响应式 |
| 趋势图表 | 无分段器、无图表（`:45-57`） | 缺失：三档分段与趋势图；B-02/B-03 未接时图表区留空态，不引入 recharts |
| 明细表 | 行列表：模型 ID + 已用 + 缓存 + 时间（`:45-57`） | 骨架已有；缺阶段 Tag、requestId、锚点增量、展开段与分段明细 |
| 空态 | 无统计 / 无行 → 图标 + "收到模型请求后显示轨迹"（`:17-24`） | 已有，文案口径一致 |
| 格式化 | `formatTokenCount` 纯函数（`新/features/agent/model/context-usage.ts` 导出） | 已有 |

### 8.4 对齐落地建议

- 补视图头返回入口；统计卡对齐四项与 2/4 列响应式；无数据项显示 `—`。
- 趋势分段器复用 `shared/ui/segmented`；图表本轮留空态占位（禁引 recharts），待 B-02/B-03 到位后用轻量 SVG 实现。
- 明细表补阶段 Tag、requestId 等宽截断、增量正负号；展开段结构进 `model/` 类型，UI 只读。
- 空态文案沿用现有 `agent.trace.empty`。

---

## 9. 视图切换动画与主题 token 映射

### 9.1 老实现规格

- **视图切换**：chat / settings / trace 各为 `motion.div`，切换时 0.18s 渐隐 + 横向位移（chat 向左 ±12，settings / trace 向右 18）；`AnimatePresence mode="wait"`；`reduced-motion` 时长归零（老 `panel.tsx:878,1047,1051,1139-1141`）。
- **主题材料变量**（老 `agent-panel.css:1-11`）：表面软底 = 主文字 4% 透明；hover 底 = 主文字 7% 透明；浮层抬起底 = 主文字 6% 混合实色；caption = 主文字 62% 混合表面；焦点环 = 强调色 65% 混合主文字。
- **主题来源**：`useAgentTheme()` 出 light/dark 双主题色板（老 `lib/agent/theme.ts:6-148`）；面板根把主题色注入 CSS 变量（surface-base / ink / accent / shadow-color）（老 `panel.tsx:1095-1099`）。

### 9.2 新项目现状与差距

| 项 | 现状（新） | 判定 |
| --- | --- | --- |
| 视图切换动画 | 无 `AnimatePresence` / 过渡；视图条件渲染直接替换（`agent-panel.tsx:134-170`） | 缺失：0.18s 渐隐位移；reduced-motion 口径 |
| 主题 token | 全应用单一 `styles.css` token：`--bc-*` 语义色 light/dark 双套（`新/styles.css:144-197,:238-260`）；工具类 `bg-raised/surface/sunken`、`text-fg/muted/faint`、`border-line/line-subtle`、`bg-accent` 等（`:346-353` 及 @utility 段） | 已有；新面板不再注入主题 CSS 变量，直接消费 token |
| 字号 / 圆角 / 间距 / z 序 | token 已备：`--fs-label/caption/ui/body/heading/title`（`:44-51`）、`--r-md/lg/2xl/full`（`:58-62`）、`--space-*`（`:28-39`）、`--z-panel-floating/modal`（`:69-72`）、动效 `--motion-dur-*`（`:76-81`） | 已有 |

### 9.3 对齐落地建议

- 视图切换补 CSS 过渡或 motion 轻量动画（0.18s、同一缓动），`reduced-motion` 关闭；不要在 JSX 内写动画时长字面量之外的色值。
- 颜色一律消费 `--bc-*` 派生类；材料软底 / hover 底 / 焦点环若 token 未覆盖，在 `styles.css` 既有语义组内补变量，不在组件内 `color-mix` 私搭。
- 深浅双主题由 `app/providers/theme-provider` 持有；agent 域不自建主题 store、不读 `classList`。

---

## 10. 需要新增 / 调整的 i18n key 清单

> 规则：文案只进 `features/agent/messages/zh-CN.ts` 与 `en-US.ts`，key 与占位符双语言一致；新增后运行 `node scripts/gen-i18n.mjs` 刷新注册表；JSX / hooks / model 内不出现 CJK 字面量。下列"已有"key 保留，"新增"key 需补双语言。

### 10.1 Host / Launcher / 状态壳

| key | zh-CN 建议 | en-US 建议 | 状态 |
| --- | --- | --- | --- |
| `agent.host.loading` | 正在加载 Agent 接入 | Loading Agent | 新增 |
| `agent.host.unavailable` | 当前页面 Agent 暂不可用 | Agent is unavailable on this page | 已有 `agent.host.unavailable`，口径对齐 |
| `agent.host.undeclared` | 当前业务未注册 Agent 配置：{id} | No Agent config registered for {id} | 新增（占位 {id}） |
| `agent.host.adapterLoading` | 正在加载业务 Agent 适配器 | Loading business Agent adapter | 新增 |
| `agent.host.capabilitiesLoading` | 正在校验 Agent 能力 | Checking Agent capabilities | 新增 |
| `agent.host.capabilitiesError` | {error}，点击重试 | {error}; click to retry | 新增（占位 {error}） |
| `agent.host.launcherTitle` | 打开 Agent 助手 | Open Agent assistant | 已有 `agent.host.launcher` |
| `agent.host.launcherApproval` | Agent 等待你的审批 | Agent awaiting your approval | 新增 |
| `agent.host.approvalBadge` | 待审批 | Approval pending | 新增 |
| `agent.host.pendingDirector.title` | 画布预演等待录制 | Rehearsal awaiting recording | 延后（跨页入口，可不入本轮） |
| `agent.host.pendingDirector.hint` | 返回画布处理这次预演请求 | Return to the canvas to handle this rehearsal | 延后 |

### 10.2 头部 / 状态

| key | zh-CN 建议 | en-US 建议 | 状态 |
| --- | --- | --- | --- |
| `agent.header.dock` | 停靠到画布右侧 | Dock to the right of the canvas | 新增 |
| `agent.header.docked` | 已停靠到画布右侧，点击改为浮动窗口 | Docked; click to switch to floating | 新增 |
| `agent.header.float` | 停靠到画布右侧，画布让出位置不被遮挡 | Dock right; the canvas keeps clear space | 新增 |
| `agent.header.skillsUnavailable` | 当前业务未开放 Skills | Skills are not available for this context | 新增（老 title 双态） |
| `agent.header.resetLayout` | 恢复默认窗口 | Reset window layout | 拆分现有 `agent.header.resetDefaults`（会话重置另留） |
| `agent.header.exportPrivacy` | 含对话、工具参数和审批，分享前请检查隐私 | Contains messages, tool args and approvals; check privacy before sharing | 新增 |
| `agent.status.newChat` | 新对话 | New chat | 新增 |
| `agent.status.idle` | 待命 | Idle | 新增 |
| `agent.status.queued` | 排队中 | Queued | 新增（可带 waitReason 占位） |
| `agent.status.running` | 运行中 | Running | 新增 |
| `agent.status.waitingModel` | 等待模型响应 | Waiting for model | 新增 |
| `agent.status.waitingTool` | 等待工具结果 | Waiting for tool result | 新增 |
| `agent.status.waitingResource` | 等待运行容量 | Waiting for capacity | 新增 |
| `agent.status.waitingApproval` | 等待审批 | Waiting for approval | 新增 |
| `agent.status.completed` | 已完成 | Completed | 新增 |
| `agent.status.failed` | 异常 | Failed | 新增 |
| `agent.status.cancelled` | 已停止 | Stopped | 新增 |
| `agent.status.rejected` | 已拒绝 | Rejected | 新增 |
| `agent.status.compacting` | 压缩上下文 | Compacting context | 新增 |

### 10.3 会话侧栏 / 历史

| key | zh-CN 建议 | en-US 建议 | 状态 |
| --- | --- | --- | --- |
| `agent.history.back` | 返回对话 | Back to chat | 新增 |
| `agent.history.subtitle` | 保存在当前账号与业务范围下 | Saved under the current account and scope | 新增 |
| `agent.history.title` | 历史对话 | History | 已有 `agent.history.title` |
| `agent.history.emptyHint` | 发送第一条消息后会自动保存 | Your first message is saved automatically | 新增（补副文案） |
| `agent.session.title` | 会话 | Sessions | 新增 |
| `agent.session.close` | 关闭会话列表 | Close session list | 新增 |
| `agent.session.pin` | 置顶 {title} | Pin {title} | 新增（占位 {title}） |
| `agent.session.unpin` | 取消置顶 {title} | Unpin {title} | 新增 |
| `agent.session.deleteConfirmTitle` | 删除这条会话？ | Delete this session? | 已有 `agent.history.deleteConfirm`，口径对齐 |
| `agent.session.deleteConfirmDesc` | 会话及其消息将从当前业务范围移除，此操作不可撤销。 | The session and its messages are removed from this scope; this cannot be undone. | 新增 |
| `agent.session.cancel` | 取消 | Cancel | 新增（复用通用取消若已有则不重复） |

### 10.4 欢迎空态

| key | zh-CN 建议 | en-US 建议 | 状态 |
| --- | --- | --- | --- |
| `agent.welcome.prompt1.title` | 构思故事 | Develop the story | 新增 |
| `agent.welcome.prompt1.subtitle` | 主题、人物与冲突 | Theme, characters, conflict | 新增 |
| `agent.welcome.prompt2.title` | 规划一组镜头 | Plan a shot list | 新增 |
| `agent.welcome.prompt2.subtitle` | 景别、动作与节奏 | Framing, action, pacing | 新增 |
| `agent.welcome.prompt3.title` | 探索视觉风格 | Explore visual style | 新增 |
| `agent.welcome.prompt3.subtitle` | 色彩、光线与影调 | Color, lighting, tone | 新增 |
| 三条 prompt 文案 | （老 `welcome.tsx:14-16` 三段预置提问） | 同口径英译 | 新增（prompt 正文进 model 文案表，经 key 取） |

### 10.5 设置视图

| key | zh-CN 建议 | en-US 建议 | 状态 |
| --- | --- | --- | --- |
| `agent.settings.back` | 返回对话 | Back to chat | 新增 |
| `agent.settings.subtitle` | 发送偏好与任务配置 | Send preferences and task configuration | 新增 |
| `agent.settings.enabledCount` | {n} 已启用 | {n} enabled | 新增（占位 {n}） |
| `agent.settings.sendModeHint` | 账号同步 | Synced with account | 新增 |
| `agent.settings.sendModeSaving` | 保存中… | Saving… | 新增 |
| `agent.settings.sendModeInterject.desc` | 优先把新要求交给当前任务。 | Hand the new request to the current task first. | 新增 |
| `agent.settings.sendModeQueue.desc` | 等当前任务结束，再按顺序发送。 | Wait for the current task to finish, then send in order. | 新增 |
| `agent.settings.sendModeFootnote` | Enter 或点击发送使用默认方式；Ctrl/⌘+Enter 仅本次使用相反方式，Shift+Enter 换行。 | Enter or click to send with the default mode; Ctrl/⌘+Enter uses the opposite mode once; Shift+Enter for a new line. | 新增 |
| `agent.settings.sendModeError` | 发送方式加载失败，请重试 | Failed to load send mode; retry | 新增 |
| `agent.settings.reasoningHint` | 新运行生效 | Applies to new runs | 新增 |
| `agent.settings.modelHint` | 新运行生效 | Applies to new runs | 新增 |
| `agent.settings.permissionHint` | 由服务端能力限制 | Restricted by server capabilities | 新增 |
| `agent.settings.skillsHint.selectable` | 可选择已安装技能 | Installed skills are selectable | 新增 |
| `agent.settings.skillsHint.locked` | 仅默认技能可用 | Default skills only | 新增 |
| `agent.settings.defaultSkillNote` | 默认技能 · 自动生效，不可移除 | Default skill · active automatically, cannot be removed | 新增 |
| `agent.settings.skillEmptyDesc` | 暂无技能说明 | No skill description | 新增 |
| `agent.settings.openLibrary` | 打开 Skills 技能库 | Open skill library | 新增 |
| `agent.settings.capabilitiesTitle` | 能力与范围 | Capabilities and scope | 已有 `agent.settings.capabilities`，口径对齐 |
| `agent.settings.req.text` | 文本 | Text | 新增 |
| `agent.settings.req.toolCalling` | 工具调用 | Tool calling | 新增 |
| `agent.settings.req.streamOutput` | 流式输出 | Streaming output | 新增 |
| `agent.settings.req.vision` | 图片输入 | Image input | 新增 |
| `agent.settings.req.undeclared` | 服务端未声明 | Not declared by server | 新增 |
| `agent.settings.userSkills.allow` | 允许 | Allowed | 新增 |
| `agent.settings.userSkills.deny` | 不可用 | Unavailable | 新增 |
| `agent.settings.writeTools.granted` | 已授权 | Authorized | 新增 |
| `agent.settings.writeTools.readonly` | 只读 | Read-only | 新增 |

### 10.6 技能库弹窗

| key | zh-CN 建议 | en-US 建议 | 状态 |
| --- | --- | --- | --- |
| `agent.skills.dialogAria` | Agent Skills 技能库 | Agent Skills library | 新增 |
| `agent.skills.close` | 关闭 | Close | 复用 `agent.header.close` |
| `agent.skills.searchAria` | 搜索技能名称、说明或作者 | Search by name, description or author | 新增 |
| `agent.skills.tab.all` | 全部 | All | 新增 |
| `agent.skills.tab.installed` | 我的技能 | My skills | 新增 |
| `agent.skills.tab.enabled` | 已启用 | Enabled | 新增 |
| `agent.skills.header` | 技能商店 | Skill marketplace | 新增 |
| `agent.skills.countDefault` | 默认 {n} 个 | {n} default | 新增（占位 {n}） |
| `agent.skills.countEnabled` | 本会话已启用 {n} 个 | {n} enabled in this session | 新增 |
| `agent.skills.countPending` | 待启用 {n} 个 | {n} pending | 新增 |
| `agent.skills.loading` | 正在读取技能库… | Loading skill library… | 新增 |
| `agent.skills.empty.enabled` | 本轮还没有启用技能，可在"我的技能"中选择 | No enabled skills this round; pick from My skills | 新增 |
| `agent.skills.empty.installed` | 还没有匹配的已加入技能，可前往"全部"添加 | No installed skills match; browse All to add | 新增 |
| `agent.skills.empty.market` | 没有匹配的公开技能，换个关键词或分类试试 | No public skills match; try another keyword or category | 新增 |
| `agent.skills.browseMarket` | 浏览公开技能 | Browse public skills | 新增 |
| `agent.skills.footer.enabled` | {n} 个技能将在本轮生效 | {n} skills active this round | 新增 |
| `agent.skills.footer.installed` | {n} 个已加入技能 | {n} installed skills | 新增 |
| `agent.skills.footer.market` | 已加载 {n} 个公开技能 | {n} public skills loaded | 新增 |
| `agent.skills.loadMore` | 加载更多 | Load more | 新增 |
| `agent.skills.loadingMore` | 加载中 | Loading | 新增 |
| `agent.skills.allLoaded` | 已加载全部 | All loaded | 新增 |
| `agent.skills.capacityNote` | 容量由运行时校验 | Capacity verified at runtime | 新增 |
| `agent.skills.state.default` | 全局默认 | Global default | 新增 |
| `agent.skills.state.readonly` | 只读 | Read-only | 新增 |
| `agent.skills.state.enabled` | 已启用 | Enabled | 新增 |
| `agent.skills.state.pending` | 待启用 | Pending | 新增 |
| `agent.skills.state.use` | 使用 | Use | 新增 |
| `agent.skills.state.add` | 加入 | Add | 新增 |
| `agent.skills.defaultNote` | 全局默认 · 本会话自动生效，无需安装 | Global default · active for this session, no install needed | 新增 |
| `agent.skills.categoryOther` | 其他 | Other | 新增 |
| `agent.skills.authorFallback` | ArrowFX 创作者 | ArrowFX creator | 新增 |

### 10.7 轨迹视图

| key | zh-CN 建议 | en-US 建议 | 状态 |
| --- | --- | --- | --- |
| `agent.trace.back` | 返回对话 | Back to chat | 新增 |
| `agent.trace.subtitle` | 按模型请求查看缓存命中率、输入构成和测量阶段 | View cache hit rate, input breakdown and measurement phase per model request | 新增 |
| `agent.trace.stat.requests` | 请求数 | Requests | 新增 |
| `agent.trace.stat.inputTokens` | 最近输入 Token | Recent input tokens | 新增 |
| `agent.trace.stat.cacheHit` | 最近缓存命中率 | Recent cache hit rate | 已有 `agent.trace.stats.cache`，口径对齐 |
| `agent.trace.stat.delta` | 最近锚点增量 | Recent anchor delta | 新增 |
| `agent.trace.chart.title` | 请求趋势 | Request trend | 新增 |
| `agent.trace.chart.all` | 综合 | Overview | 新增 |
| `agent.trace.chart.cache` | 缓存 | Cache | 新增 |
| `agent.trace.chart.tokens` | 输入构成 | Input breakdown | 新增 |
| `agent.trace.detail.title` | 请求明细 | Request details | 已有 `agent.trace.requests`，口径对齐 |
| `agent.trace.col.step` | 步骤 | Step | 新增 |
| `agent.trace.col.phase` | 阶段 | Phase | 新增 |
| `agent.trace.col.requestId` | requestId | requestId | 新增 |
| `agent.trace.col.cacheHit` | 缓存命中率 | Cache hit rate | 新增 |
| `agent.trace.col.inputTokens` | 输入 Token | Input tokens | 新增 |
| `agent.trace.col.delta` | 锚点增量 | Anchor delta | 新增 |
| `agent.trace.phase.after` | 请求后实测 | Measured after request | 新增 |
| `agent.trace.phase.before` | 请求前读数 | Reading before request | 新增 |
| `agent.trace.detail.empty` | 还没有可显示的请求记录。 | No request records to show yet. | 新增 |
| `agent.trace.segments.system` | 系统提示分段 | System prompt segments | 新增 |
| `agent.trace.segments.messages` | 会话消息分段 | Message segments | 新增 |
| `agent.trace.segments.empty` | 这一步没有可拆分的明细。 | No breakdown for this step. | 新增 |
| `agent.trace.desc.run` | 运行 | Run | 新增 |
| `agent.trace.desc.systemTokens` | 系统提示 Token | System prompt tokens | 新增 |
| `agent.trace.desc.toolTokens` | 工具 Schema Token | Tool schema tokens | 新增 |
| `agent.trace.desc.messageTokens` | 会话消息 Token | Message tokens | 新增 |
| `agent.trace.desc.totalBytes` | 请求总字节 | Total bytes | 新增 |
| `agent.trace.desc.envelopeBytes` | 协议外壳字节 | Envelope bytes | 新增 |

---

## 11. 需要新增 / 调整的测试断言

> 落点：`新/features/agent/ui/agent-panel.mount.test.tsx`（既有宿主挂载回归）+ 新增 `agent-panel-layout.test.ts`（model 纯函数）+ 各视图窄测。happy-dom 环境；不跑全量、不做 E2E。

### 11.1 宿主 / 开合 / 快捷键

1. 初始关闭态：渲染 launcher；面板根存在且 `aria-hidden="true"`、`inert`（既有 `:70-82`，补 `inert` 断言）。
2. 点击 launcher → `data-agent-open="true"`；launcher 消失。
3. 派发 `Ctrl+J` / `⌘+J` keydown → 开合切换；`Alt+J` 不触发；输入框聚焦时 `Ctrl+J` 仍应触发（老口径：全局快捷键，不排除输入框）。
4. `accountScope` 变化 → 面板关闭、会话态重置（messages / queue / approval / draft 清空）。
5. 无 declaration / 未接端口 → 外壳完整渲染，输入框 disabled，不产生提交调用（既有 `:84-100`）。
6. 六态状态壳：loading / error / undeclared / adapterLoading / capabilitiesLoading / capabilitiesError 各渲染对应按钮文案；错误态可点重试，其余 disabled（补齐后）。

### 11.2 三态布局纯函数（`model/layout.ts`）

7. 视口宽 < 640 → `resolveLayoutKind` 返回 `compact`；≥ 640 且 floating → `floating`；≥ 640 且 docked → `docked`。
8. `clampPanelWidth`：低于下限回下限、高于上限回上限；边界值稳定。
9. `keyboardWidthDelta`：方向 ×（Shift 40 / 常规 10）；`applyWidthDelta` 串联夹取。
10. `shouldInlineSidebar`：面板宽 ≥ 720 内联，否则抽屉。
11. `clampFloatingPosition`：左右 / 上下夹在视口内；负坐标 / 越界坐标回夹取边界。
12. 停靠宽夹取：`[360, min(720, 视口宽/2)]`（对齐老口径后补）。

### 11.3 头部与视图切换

13. 打开面板默认 `chat` 视图；点历史 → `history`；点轨迹 → `trace`；更多 → 设置 → `settings`；各视图返回入口 → 回 `chat`。
14. 历史 / 轨迹激活态按钮 `variant="subtle"`；Skills 未开放时 disabled 且点击不弹弹窗。
15. 停靠切换按钮仅 `docking==="floating-and-docked"` 且非 compact 渲染；点击切换 dockMode；`aria-pressed` 同步。
16. 头部状态副标题：待命 + 无消息 → "新对话"；各 run status 映射对应状态文案（§10.2 表）。
17. 导出按钮：点击收集本地 state 生成调试 JSON（不调端口）；导出中按钮 disabled。

### 11.4 侧栏 / 历史

18. 宽屏内联侧栏可见；窄屏走抽屉；抽屉仅历史视图打开。
19. 条目点击 → `onSelect(sessionId)`；激活条目 `aria-current="page"`。
20. 置顶按钮切换 pinned；删除按钮先弹确认，确认后才调 `onDelete`；取消不调。
21. 空态展示空态文案 + 副文案。

### 11.5 设置

22. 发送方式卡片选中态边框；保存中禁用；错误态显示重试入口。
23. 模型选择段在 B-03 缺口下 disabled + 占位文案；技能段在 B-05 缺口下 disabled。
24. 默认技能行无勾选框、不可移除；自选技能行勾选回调切换 skillIds。
25. 能力只读明细三项按 capabilities 布尔出文案；扩展槽按声明渲染。

### 11.6 技能弹窗

26. 打开弹窗：默认"全部"tab；三 tab / 分类切换过滤；搜索按名称 / 描述 / 作者过滤。
27. 各 tab 空态文案正确；市场 tab 底部计数与"加载更多"位；非市场空态带"浏览公开技能"出口。
28. 安装按钮在缺口下 disabled；冻结 / 默认技能不可移除。
29. 关闭钮 / Esc / 取消 → 弹窗关闭；打开后列表回顶。

### 11.7 轨迹

30. 无统计无行 → 空态文案；有行 → 统计卡四项 + 明细行字段完整。
31. 分段器三档切换（图表未接时分段器可切换，图表区留空态）。
32. 格式化：Token 千分位、命中率一位小数 + %、增量带 `+`、无数据 `—`。

### 11.8 纪律守卫（随既有 CI 守卫补夹具）

33. `features/agent/ui/**` 无全局监听（`addEventListener`）、无 IO（`fetch/localStorage/localforage`）、无 `create(` 仓建；监听只在 hooks。
34. UI 内无 hex/rgb/hsl 字面色值、无 Tailwind 调色板类、无硬编码字号；文案 key 双语言齐全。
35. 图标全部来自 lucide-react；无 antd / recharts 引入。
