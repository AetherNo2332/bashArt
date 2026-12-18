# agent（横切）页面侦察（老项目只读）

> 负责域：`agent` 横切能力域（`components/agent/` 28 文件 + `services/agent/` 17 文件 + `components/conversation/` 6 文件 + 两个 store + 三套 configs/adapters）；侦察日期 2026-12-16。
> 只读声明：全程静态阅读 `F:\Trae projects\open-ai-canvas-pr3` 项目 `open-ai-canvas-pr3`，未写、未 install、未 build、未跑测试、未 git 操作；新仓库只写本文件。证据 `file:line`，行号仅供追溯、符号名优先。
> 核心不变量：**一套完整 UI + 多适配器**，被 canvas/drama/creation/ecommerce 注入；禁止各域复制消息列表/输入器/历史/队列。本报告聚焦"这套 UI 长什么样、适配器怎么声明差异、如何做成门面边由 `app/` 注入"。

---

## 1. 域概览与路由

`agent` **不是一个独立路由页面**，而是全局挂载的浮动/可停靠面板，由各业务页"声明"后注入同一套 UI。这是与新架构"横切能力域"最吻合的一点：老项目已经把 UI 与业务域解耦。

- **全局入口**：`components/agent/agent-panel-host.tsx:32` `AgentPanelHost({userId})`——由布局层常驻挂载；它读 `useAgentPageContext()`（:33）与 `useAgentPanelSurface()`（:34），账号切换即关闭（:35-59），`Ctrl/⌘+J` 开面板（:60-69）。无路由、`RequireFeature` 开关；启用与否由页面声明的 `declaration.enabled` 决定（`services/agent/business-context.ts:5` `AgentPageDeclaration`）。
- **注入合同 = 页面声明**：各业务页调用 `useAgentPageDeclaration(...)` 发布一个 route-scoped 声明（owner 校验清理，`business-context.ts:82-95`）。三种声明来源：
  - platform：`pages/create/index.tsx:133` 用 `platformAgentPageContext()`（`platform-context.ts:3-10`，`kind:"platform"`、`scope={type:"platform",id:"self"}`、`definitionId="platform.default"`）。
  - canvas：`pages/canvas/project.tsx:600-603` 声明 `kind:"business",businessType:"canvas",definitionId:"canvas.default"`；同文件 `:336` `registerAgentPanelAdapter("canvas", canvasAgentPanelAdapter)` 在模块加载时注册 canvas 适配器。
  - drama：`pages/projects/detail.tsx:121-124` 声明 `businessType:"drama",definitionId:"drama.analysis"`，`scope={type:"drama",id:projectId}`。
- **声明 → 配置/适配器解析**：`agent-panel-host.tsx:96-104` `DeclaredAgentPanel`：把 `declaration` 映射为 `configId`（`platform`/业务 `businessType`），经 `resolveAgentPanelConfig(configId)` 取配置、`useAgentPanelAdapter`/`dramaAgentPanelAdapter`/`platformAgentPanelAdapter` 取适配器，再 `createAgentClient` + `useAgentCapabilities` 探测服务端能力、`agentPanelConfigWithCapabilities` 覆盖静态配置（:104），最终渲染唯一 `AgentPanel`（:132-146）。
- **能力未就绪的状态外壳**（纯 UI，可独立复刻）：加载/错误/未注册配置/无适配器/能力校验中各有一枚圆角按钮态 `AgentEntryStatus`（`agent-panel-host.tsx:192-198`）；跨页"预演待录制"入口 `AgentPendingDirectorEntry`（:149-190，轮询 5s）。
- 三类业务域（canvas/drama/platform）就是"适配器声明差异"的具体形态；**ecommerce/creation 未见前端声明**（`grep businessType:"ecommerce"` 无命中），但老后端有 `backend/cmd/server/bootstrap/ecommerce_agent_runtime.go`——即 ecommerce 适配器是"后端有运行时、前端未接"的空位，见 §6/§7。

---

## 2. 用户可见功能清单

按"一套 UI 的能力面"组织（所有业务域共享，差异由 config/extensions/bindings 决定）。

**主路径 — 对话与消息**
- 双向对话：用户气泡右对齐深色、助手 Markdown 正文左对齐，流式逐字揭示（`agent-panel.tsx:152-203` 简易 `MessageList`；正式列表 `agent-chat-ui.tsx:478-536` `AgentMessageList` + `:240-326` `AgentChatMessage`，`memo` + 稳定引用表使流式只重渲染当前消息）。
- 消息分型渲染：正文/思考过程折叠（`ReasoningGroup` `agent-panel.tsx:113-134`；`AgentReasoningFeed` `agent-chat-ui.tsx:555-583`）、工具调用卡（`:724-926` ToolMessage/AgentToolCard）、操作段聚合折一行（`AgentOperationFeed :937-1010`）、错误卡带诊断号/Run ID/重试（`:385-431`）、上下文压缩提示（`:1210-1234`）、记忆更新卡（`agent-memory-cards.tsx`）、图片附件网格 + 预览（`:1291-1305`）、复制按钮（`:356-383`）。
- 场景起步胶囊 `AgentSceneCapsules`（`agent-composer.tsx:83`，配方组 + 常用技能组）。
- 快捷选项：把助手末尾 1–4 行编号变成可点卡片（`extractCloudAgentQuickActions` `agent-chat-ui.tsx:64-78`；`AgentReplyOptionCards` `agent-reply-options.tsx`）。

**主路径 — 输入器与发送**
- 自适应高度 textarea（60–240px，`agent-composer.tsx:50-55`），`@` 引用节点/素材/技能、`/` 技能候选（`:636-652`）、附件拖拽/粘贴/上传 + 进度/失败重试（`:543-598` 及 `agent-panel.tsx:473-532` addAttachments）。
- 发送方式：`queue` 排队 / `interject` 插队；Enter 用默认、Ctrl/⌘+Enter 用相反方式、Shift+Enter 换行（`agent-composer.tsx:3,336-351`；设置持久化 `client.getUISettings/updateUISettings` `agent-panel.tsx:378-396,566-599`）。发送模式按钮 `AgentSendModeButton`（`agent-message-queue.tsx:6-14`）。
- 待发队列 `AgentMessageQueueList`：编辑/插队/移除/暂停续发/重试、`dispatching` 态（`agent-message-queue.tsx:16-127`）；发送结果待确认"重试发送"（`agent-panel.tsx:866-873`）。
- 提问条 `AgentQuestionBar`：选项卡 + 自由输入（`agent-chat-ui.tsx:1054-1091`；表单 `agent-question-form.tsx`）。
- 执行计划条 `AgentPlanBar`（done/doing/pending + "本轮已结束未完成项已停止"，`:1016-1052`）；停止本轮 `stop`（`agent-panel.tsx:736-746`）；运行中插话状态标签 `AGENT_INTERJECTION_LABELS`（`:1103-1110`）。

**主路径 — 能力与设置**
- 模型选择 `ModelPicker`（`agent-panel-controls.tsx:77-90`；默认模型/路由 `panel-model-selection.ts:5-24`），推理强度 `ThinkingLevelSlider`（`agent-panel-controls.tsx:92-111`），执行权限 request_approval/auto 切换（`:15-37,112-122`）。
- **上下文预算环** `AgentContextRing`：conic-gradient 环 + 百分比/phase，Popover 明细（已用/预算/剩余 Token、输入预算占用 progressbar、缓存命中率、分段 breakdown、查看完整轨迹），7 个 phase（idle/unknown/ok/watch/compress/compacting/stale，`agent-panel-controls.tsx:127-258`）。完整轨迹页 `AgentContextTraceView`：统计卡 + Recharts 趋势图（综合/缓存/输入构成）+ 请求明细表展开段（`agent-trace-view.tsx:75-217`）。
- **审批流** `AgentApprovalCard`：标题/徽标/对象清单（每项可定位业务对象、逐项"允许/跳过" opId）、拒绝理由 textarea、同意/暂不执行；画布还注入图片审批设置 `AgentImageApprovalSettings`（`agent-panel-controls.tsx:260-413`；`agent-panel.tsx:759-775,934-955`）。
- 设置页 `AgentPanelSettings`：默认发送方式、推理、对话模型、执行权限、技能勾选（默认技能锁定）、能力与范围只读说明、域扩展槽（`agent-panel-settings.tsx:16-229`）。
- 会话历史：侧栏 `AgentSessionSidebar`/抽屉 `AgentSessionDrawer`（置顶/删除确认/预览/时间，`agent-session-sidebar.tsx:60-161`），宽屏内联（面板 ≥720px，`agent-panel.tsx:339-340`）；独立历史视图 `AgentHistoryView`（`agent-panel-chrome.tsx:192-269`）。
- 技能库弹窗 `AgentSkillLibraryModal`（`agent-skill-library-modal.tsx`，搜索/tag/分类/分页/安装）。
- 头部工具栏：新建/历史/Skills/轨迹/更多（设置、恢复默认、导出调试 JSON）/关闭（`agent-panel-chrome.tsx:96-190`；导出 `agent-panel.tsx:788-812`）。

**边缘功能**：断线重连横幅（`:900-909`）、能力未配置提示（`:910-914`）、历史不可用告警（`:916`）、调试导出（含对话/工具参数/审批，提示隐私）。

**三类适配器声明的差异**（"一套 UI + 多适配器"证据）：
- `AgentPanelConfig`（`panel-config.ts:5-16`）：`id/businessType/agentDefinitionId/title/placeholder/welcome/modelSource/controls{5}/extensions[]/docking`。三份声明 `configs/canvas.ts:3-14`（`docking:"floating-and-docked"`、extensions `canvas-context/canvas-approval/canvas-preview`）、`configs/drama.ts:3-14`（`docking:"floating"`、`extensions:["episode-target"]`、`modelSource:"project-text"`）、`configs/platform.ts:3-14`（`docking:"floating"`、`modelSource:"user-text"`）。控件开关由 `controls` 决定（`agentPanelControlEnabled :28-30`），且可被服务端 `capabilities.panel` 覆盖（`panel-capabilities.ts:10-28`）。
- `AgentPanelAdapter`（`panel-adapters.ts:73-78`）：`configId/owner/buildRequest/useBindings?`。`buildRequest` 把统一 `selection` 翻译为业务 `AgentRunRequest`：platform（`adapters/platform.ts:6-19` 固定 scope=platform、budget=20/12）、drama（`adapters/drama.ts:6-24` 必填 episodeId、scope=drama、budget 取 selection）、canvas（`canvas-agent-adapter.tsx:137-156` scope=canvas、contextScope=["canvas"]、focusNodeIds≤8、budget 随 writeTools 变化）。`useBindings` 是"业务域往统一 UI 插槽塞内容"的口子（`panel-adapters.ts:42-71`：references/selection/focusReference/附件/dock/prefill/onEvent/各 Accessory/promptEditor 等），仅 canvas 实现（`canvas-agent-adapter.tsx:23-131`），drama/platform 只用 buildRequest。
- 注册表 + 订阅：`registerAgentPanelAdapter`/`getAgentPanelAdapter`/`useAgentPanelAdapter`（`panel-adapters.ts:80-115`）、`registerAgentPanelConfig`/`resolveAgentPanelConfig`（`panel-config.ts:18-30`）；`configs/index.ts:6-8` 模块加载即注册三份 config。

**components/conversation（交界，仅记依赖）**：`AudioWaveform`/`VoiceRecordingButton`/`VoiceRecordingInline` 是**通用语音录入 UI**（浏览器 Web Speech API，无后端，`voice-recording-inline.tsx:22-25`），与 agent 面板无直接 import 关系；属 creation/account 诊断可复用件，本域不展开。

---

## 3. 代码地图

```
全局挂载 AgentPanelHost (agent-panel-host.tsx:32)
  ├─ useAgentPageContext / useAgentPanelSurface / 账号校验 / Ctrl+J   (:33-69)
  ├─ AgentPendingDirectorEntry (跨页预演提醒, :149-190)
  └─ DeclaredAgentPanel (:96-147)
       ├─ resolveAgentPanelConfig(configId)        → services/agent/panel-config.ts:24
       │    └─ configs/{canvas,drama,platform}.ts  (configs/index.ts:6-8 注册)
       ├─ useAgentPanelAdapter / drama|platform adapter → 适配器
       │    ├─ services/agent/adapters/{drama,platform}.ts (仅 buildRequest)
       │    └─ components/canvas/agent/canvas-agent-adapter.tsx (buildRequest + useBindings，跨域注入点)
       ├─ createAgentClient(transport, scope, definitionId) → sdk/agent/{client,transport,http-transport}.ts
       ├─ useAgentCapabilities → client.getCapabilities  → sdk/agent/contract.ts:229-256 AgentCapabilities
       └─ agentPanelConfigWithCapabilities(静态 config + 服务端 panel) → panel-capabilities.ts:10

AgentPanel (agent-panel.tsx:226) — 唯一 UI 实现
  ├─ useAgentConversation → AgentConversationController (use-agent-conversation.ts:9-81)
  │    └─ services/agent/conversation-controller.ts（状态仓 1023 行）
  │         methods: hydrate/refreshDirectory/reconnect/openConversation/openRun/
  │         newConversation/setDraft/setModel/setReasoningMode/setSkillIds/setSendMode/
  │         submit/retryPending/refreshQueue/editQueued/interjectQueued/cancelQueued/
  │         updateQueue/cancelRun/decideApproval/changePermission/setConversationPinned/
  │         archiveConversation/dispose/subscribe/subscribeEvent/getSnapshot (:126-739)
  │    └─ conversation-storage.ts（本地文档持久化 version:2）、conversation-types.ts
  ├─ useAgentPanelLayout（停靠/浮动/拖拽/键盘调宽/compact，use-agent-panel-layout.ts:12-119）
  ├─ useAgentTheme / canvasThemes（lib/agent/theme、lib/agent/use-agent-theme）
  ├─ UI 子组件：
  │    AgentPanelHeader / AgentLauncher / AgentHistoryView  (agent-panel-chrome.tsx)
  │    AgentMessageList / AgentChatMessage / AgentReasoningFeed /
  │    AgentOperationFeed / AgentToolCard / AgentPlanBar / AgentQuestionBar / Composer (agent-chat-ui.tsx)
  │    AgentChatComposer (上游实现 agent-composer.tsx:219) / AgentPromptEditor
  │    AgentComposerControls / AgentContextRing / AgentApprovalCard (agent-panel-controls.tsx)
  │    AgentContextTraceView (agent-trace-view.tsx) / AgentPanelSettings (agent-panel-settings.tsx)
  │    AgentSessionSidebar / AgentSessionDrawer (agent-session-sidebar.tsx)
  │    AgentMessageQueueList (agent-message-queue.tsx) / AgentSkillLibraryModal
  │    AgentImageApprovalSettings / AgentMemoryCards / AgentMediaBatchBar / AgentWelcome 等
  └─ 状态仓：
       stores/use-agent-panel-surface.ts（模块级 open + useSyncExternalStore，39 行）
       stores/use-global-agent-store.ts（Zustand：open/canvas/dock/prefill/panelUnavailable，232 行；
         requestAgentPrefill/takeAgentPrefill/settleAgentPrefill :210-232 为画布投递合同）
```

关键 store 语义：`use-global-agent-store.ts` 的 prefill 是"业务页向统一面板投递一次输入"的先到先得队列（id 跨实例单调、切号/切画布作废、面板加载失败 `markAgentPanelUnavailable` 立即拒绝，:130-232）；停靠偏好写 localStorage（150ms 合并，:115-128）。这些是"注入侧"合同，新架构需在 `app/` 装配层保留语义但换成端口注入。

---

## 4. 外观与交互规格（可测断言）

**布局骨架**
- A1 面板根元素 `motion.aside.canvas-agent-panel`，`data-agent-panel`/`data-agent-open={open}`/`data-agent-docked`/`data-agent-compact` 同时挂（`:1086-1112`）；关闭时 `inert`+`aria-hidden=true`+`opacity:0`（:1089,1102-1103）。
- A2 三态尺寸：`compact`（视口 <640px）铺满视口（left:0,width:100%,height:calc(100dvh - 8px)）；`docked`（右停靠）`{top:0,right:0,width:dock.width,height:100dvh}`；浮动用持久化 layout（`use-agent-panel-layout.ts:101`）。断言：视口 620px 打开面板 → `data-agent-compact` 存在且 width=calc(100dvh 对应全宽)。
- A3 默认停靠宽 420px（`configs/canvas.ts` + `agent-panel.tsx:336` `bindings.dock.width||420`）；停靠只能拖左缘调宽、浮动可移动+三向缩放、键盘方向键 ±10（Shift ±40，`use-agent-panel-layout.ts:82-93`）。
- A4 会话列表内联条件：`!narrow && width>=720`（`agent-panel.tsx:339-340`）；否则左侧抽屉 `size="min(280px,85%)"`（`agent-session-sidebar.tsx:147`）。

**消息与输入器**
- A5 用户气泡：`ml-auto max-w-[88%] rounded-2xl bg-neutral-900 text-white`（正式列表 `max-w-[82%] px-4 py-3`，`agent-panel.tsx:171` / `agent-chat-ui.tsx:295`）；助手消息 `.agent-panel-message`，流式带 `animate-pulse` 圆点（:188）。
- A6 思考/工具折叠行"思考过程/正在思考""N 步"，`aria-expanded` 存在、展开态持久化不受新一轮流式影响（`agent-chat-ui.tsx:555-583,937-1010`）。
- A7 输入 textarea 高度 60≤h≤240（`agent-composer.tsx:50-55,527`）；Enter 发送、Shift+Enter 换行、Ctrl/⌘+Enter 相反方式（:3,336-351）；`sendOnEnter=canSubmit?"both":false`（:620）。
- A8 发送按钮文案随状态变化：`发送/发送中/排队/插队/保存`（:340,720-741）；有 `blockReason` 时主按钮与 Enter 均禁用但 Ctrl/⌘+Enter 仍透传（:270,286）。

**预算环 / 审批卡**
- A9 预算环 `data-agent-context-ring`，背景 `conic-gradient(currentColor Xdeg, ...)`（X=`ring*360`，`agent-panel.tsx:81-110`）；正式环 `data-agent-context-ring`+`role=button`，aria-label 含 phase 中文标签，Popover 内 `role="progressbar" aria-valuenow=round(ratio*100)`（`agent-panel-controls.tsx:194,233-255`）。断言：ratio=0.6 → aria-valuenow=60、conic 角=216deg。
- A10 phase 7 档中文标签表 `CONTEXT_PHASE_LABEL`（`agent-panel-controls.tsx:127-135`）；token 格式化 ≥1M→M、≥1K→K（:137-142）。
- A11 审批卡 `section.canvas-agent-approval-card` 含"等待你的确认"徽标 + 对象清单；逐项 opId 未决时"同意"禁用（按钮文案变"执行已允许项"，`agent-panel-controls.tsx:306-410`）；拒绝理由 textarea maxLength=2000（:398）。
- A12 权限两态：request_approval（黄）/auto（绿），图标+色 token（`agent-panel-controls.tsx:15-27`）；`aria-label="执行权限：…，点击切换"`（:117）。

**主题/token（映射新项目）**：老项目用 antd（Alert/Button/InputNumber/Popover/Select/Dropdown/Tooltip）+ `canvasThemes`/`theme.node.*` + `--palette-status-*`/`--agent-surface-base` 等 CSS 变量（`agent-panel.tsx:1092-1100`）。**新项目一律映射到 `shared/ui/*` + `styles.css` 的 `--bc-*`/`--fs-*`/`--r-*`/`--z-*` + 深浅双主题**；禁引 antd、禁第二套主题、禁自建 theme store。关键映射：Panel→`shared/ui/popover`、按钮→`button`、下拉→`dropdown`、输入→`input/textarea`、分段→`segmented`、数字→`input-number`、状态色→`--bc-*` 语义 token；`z-index` 用 `--z-panel-floating/--z-modal`（新 `styles.css:66-73`）。

---

## 5. 新架构落位建议（features/agent 六层）

**门面边 = "一套 UI + 适配器声明"**，业务域（canvas/drama/creation/ecommerce）经 `app/` 注入，只 import `features/agent` 的窄接口；agent 不反向 import 业务域。

- `features/agent/index.ts`（门面，只再导出窄接口）：导出 `AgentPanelHost`（供 `app/` 布局挂载）、`AgentSurface` 装配函数；导出类型 `AgentPanelConfig`/`AgentPanelAdapter`/`AgentPanelBindings`/`AgentPanelSelection`/`AgentCapabilities`/`AgentContextUsage`/`AgentApprovalSnapshot`；导出 `registerAgentPanelConfig`/`registerAgentPanelAdapter` 的**窄封装**（或改由 `app/` 传入，见端口边）。参照 `features/canvas/index.ts` 只导出 `CanvasPage`+端口类型+纯函数的写法。
- `ui/`（唯一完整 UI，禁止各域复制）：`agent-panel.tsx`（编排视图 chat/history/settings/trace + 组装子组件）、`agent-message-list.tsx`（含 user/assistant/tool/reasoning/error/plan/question 各气泡）、`agent-composer.tsx`、`agent-context-ring.tsx`、`agent-approval-card.tsx`、`agent-session-sidebar.tsx`、`agent-message-queue.tsx`、`agent-panel-chrome.tsx`（launcher/header）、`agent-context-trace.tsx`、`agent-panel-settings.tsx`。**消息列表/输入器/历史/队列各只此一份**；域差异靠下方 bindings 插槽，不复制。复用 `shared/ui` 全部相关原语 + token；无 antd/recharts 依赖（轨迹图可用轻量 SVG 或后置）。
- `hooks/`：`use-agent-panel-surface`（面板开合，跨路由）、`use-agent-panel-layout`（停靠/浮动/拖拽/键盘/compact）、`use-agent-capabilities`（能力探测，走 api 端口）、`use-agent-conversation`（controller 订阅）。全局监听仅在此层，JSX 内无 IO。
- `model/`（纯，不 import React/ui）：`panel-config.ts`/`panel-adapters.ts` 的类型与声明表；`configs/{canvas,drama,creation,ecommerce}.ts`（每域一份**声明**，含 title/placeholder/welcome/controls/extensions/docking/modelSource）；`context-usage.ts`（`presentAgentContextUsage` 的 phase/ring/breakdown 纯投影）；`model-selection.ts`（默认模型/路由纯函数）；`adapters/*.ts` 的 `buildRequest` 纯函数（selection+capabilities → DTO）。注意 `buildRequest` 保持纯，不放 React hook。
- `api/`（端口边）：声明 `AgentTransport`（`request(call)`/`openEvents(call)`）、`AgentCapabilitiesPort`（`getCapabilities`）、会话/审批/队列/预填的 DTO 与 `Reason` 联合；`services/api/agent.ts` 做 wire 适配（对齐 `services/api/canvas.ts` 信封解包 + `reason` 分支范式）。IO 只在此层。
- `messages/`：`zh-CN.ts`/`en-US.ts` 共置全部面板文案（状态 7 phase、权限、审批、错误、欢迎、占位符等），2 语言无 reload；禁止模块级 `translate()`。
- **业务域 bindings 的注入方式**：老项目 `useBindings` 内含 React hook（`canvas-agent-adapter.tsx:23-131`），在新架构应拆成"纯声明（进 model/）+ `app/` 装配层注入的插槽 props/端口"——canvas 的 references/selection/prefill/dock/onEvent/promptEditor 由 `app/routes/canvas-route` 组装后传入 `<AgentPanelHost bindings={...}/>`，agent 域不直接 import canvas。业务域只需 (1) 发布页面声明 `(declaration,scope,definitionId,target)`，(2) 提供本域 bindings 端口，(3) 注册/注入 config+adapter 声明；一句话交界，不展开对方域。
- 状态归属：面板开合/跨路由 UI 态→Zustand（单 store）；能力/会话/历史/队列等服务端态→TanStack Query（key 带 scope=userScope:scope:definitionId，对齐 controller 的 identity，`use-agent-conversation.ts:22`）；停靠/尺寸偏好→localStorage；大草稿/对话缓存→localforage（`conversation-storage.ts` 语义）。四者不互换。

---

## 6. 后端依赖标注（本次不接线）

对齐 `frontend-migration-backlog-2026-12-16.md` 的 B-01~B-08，及共享简报 "generation/task/eventbus/logicalmodel/provider/skills/tools 不存在" 的裁决。**agent 行在 backlog §2 标注 B-03/B-06/B-07**；本域细化如下。新后端 `backend/capability/` 仅 assets/audit/billing/identity/policysettings、`backend/modules/` 仅 canvas、无 agent module/socket handlers（`grep agent backend` 只命中 ARCHITECTURE、identity、toolapi、canvas 相关，无独立 agent handler），故所有需服务端的 agent 能力**本次先做 UI 外壳 + disabled 占位 + 缺口文案**。

| 功能点 | 前端独立性 | 后端合同 / 缺口 | 本次处理 |
| --- | --- | --- | --- |
| 面板外壳/开合/停靠拖拽/compact/三态尺寸（§4 A1-A4） | **纯 UI 可独立实现** | 无 | 直接实现 |
| 消息列表各气泡、输入器、预算环、审批卡、设置页、会话列表骨架（A5-A12） | **纯 UI 可独立实现**（用本地空态/示例数据渲染，不提交） | 无 | 直接实现；真实数据口 disabled |
| 模型选择/推理强度/默认模型路由 | 控件纯 UI | 模型目录 + 能力探测 `Capabilities(ctx,modelID)` → generation/logicalmodel/provider 缺 = **B-03** | 占位：选项空/禁用，文案"模型目录未就绪" |
| 能力探测 `getCapabilities`（availability/permissionModes/skills/writeTools/modelRequirements/panel） | 需后端 | agent module 能力探测合同（backend 无 agent module/handler）= **B-06**；`panel` 覆盖依赖同合同 | 占位：面板停在"正在校验 Agent 能力"/error 态外壳 |
| 上下文预算/轨迹真实 Token | 需后端 | 模型请求实测 usage/trajectory 回传（随 generation/eventbus）= **B-03 / B-02** | 占位：环显示"尚未测量"，轨迹显示"收到模型请求后显示" |
| 对话/会话历史、运行快照、事件流（SSE） | 需后端 | 会话/run/eventbus 订阅合同（ChangeSource 类）= **B-06 / B-02** | 占位：历史空态、发送按钮 disabled |
| 审批流（approve/reject/逐项 opId） | 需后端 | 审批请求/决定合同 = **B-06**（依赖 tool/skills 执行 = **B-05**） | 占位：审批卡仅在示例态展示，操作 disabled |
| 待发队列/插话/发送方式持久化 | 需后端 | 队列/发信合同 `POST /tasks` 类 = **B-04 / B-06** | 占位：队列 UI 空态，发送 disabled |
| 技能库/技能选择 | 需后端 | skill 目录 + 执行 = **B-05** | 占位：Skills 按钮 disabled，`capabilities.skills=false` 分支 |
| 画布注入（references/prefill/dock/onEvent/附件落画布） | 需后端（保存/订阅） | canvas 三端口 Store/Authorizer/ChangeSink + `Surface=program` 回写 = **B-01 / B-08**（本域只消费合同，不展开 canvas） | 占位：bindings 传空实现，prefill 投递立即返回 false |
| 调试导出 JSON（纯浏览器 file-saver） | **纯 UI 可独立实现** | 无 | 直接实现（导出本地示例 state） |

**缺口 ID 列表（本域相关）**：B-02（事件流/订阅）、B-03（模型目录/能力探测）、B-04（任务/队列提交）、B-05（skills/tools 执行）、B-06（agent module + 会话/审批/运行合同，主缺口）、B-01/B-08（仅 canvas 注入交界消费，非本域施工）。

---

## 7. 风险与避坑

1. **"agent UI 被多域复制"——新架构最大红线**。老项目靠单一 `AgentPanel` + bindings 插槽避免复制（`panel-adapters.ts:42-71`），但 `useBindings` 是 React hook（`canvas-agent-adapter.tsx:23`），若照搬会让每个业务域各自实现一整套 JSX 插槽、渐渐复制消息/输入/历史。新架构必须把"UI 插槽"收敛为 agent 域内的有限 extension 点（targetControl/approvalAccessory/settingsExtension/conversationFooter 等，且都是 data/props 而非域内 JSX），业务域只给纯声明 + 端口；`index.ts` 门面 + archGuard 禁止业务域 import `features/agent/ui/*` 深层路径。
2. **第二份 config 真源**。老项目静态 `configs/*.ts` 与服务端 `capabilities.panel` 双源，`agentPanelConfigWithCapabilities` 逐字段覆盖（`panel-capabilities.ts:10-28`，title/placeholder/welcome/controls/docking/extensions 都能被服务端改）——两处真源易漂移。新架构须裁决唯一真源（建议后端声明为真源、前端声明仅 fallback 且只含静态文案默认值），覆盖规则单点实现并加契约测试；不要让 `features/*/configs` 与后端各存一份 controls 表。
3. **能力/模型映射表分散**。`agentModelFilter`（`agent-panel.tsx:42,306`）、`modelCapabilityConfigFor`（`agent-panel-controls.tsx:6`）、`panel-model-selection.ts`、`lib/model-capabilities`、`lib/text-thinking`、`lib/drama/model-choice` 多处拼模型→能力/路由映射；`modelRequirements`（text/toolCalling/streamOutput/vision，`agent-panel-settings.tsx:209-219`）与 `controls` 又各一套。新架构把这些纯投影收敛到 `model/` 单一文件（model-selection + capability matrix），UI 只读结果；否则改一处漏三处。
4. **单文件多职能 / 巨型文件**。`agent-panel.tsx` 1172 行、`agent-chat-ui.tsx` 1321 行、`agent-panel.css` 3506 行、`conversation-controller.ts` 1023 行，且 JSX 内混 IO（getUISettings）、全局监听（window focus/`canvas-skills-changed` `agent-panel.tsx:420-426`）、store 创建（controller）。新架构按 §7.10 一文件一职能拆开：IO→api 端口、监听→hooks、状态仓→model/store、文案→messages、样式→token，避免体积与职责双膨胀。
5. **跨域深层 import**。`agent-panel.tsx` 直接 import `services/skill-runtime`、`services/api/skills`、`stores/use-config-store`、`lib/agent/*`（:15-45），agent 域与 skills/creation/config 强耦合。新架构统一经门面/端口：skills 走 `features/skills` 门面或 app 注入，配置走端口，agent 不直接 import 兄弟 feature 内部。
6. **切号/切画布竞态**。老项目用大量 owner-check + 单调 id + `AbortController` 兜底（`business-context.ts:82-95`、`use-global-agent-store.ts:130-232`、`agent-panel-host.tsx:35-59`）。新架构必须在端口层保留"账号切换即清状态、过期投递作废、请求取消"语义，否则会出现旧画布/旧账号的审批或消息串到新会话。
7. **ecommerce/creation 适配器空位**。老项目前端只有 canvas/drama/platform 三套声明，ecommerce 仅后端有 runtime。新落点若宣称"被 ecommerce 注入"却无声明/合同，会落空——需在 B-06 中明确 ecommerce 的 `definitionId`/scope/controls/扩展槽，再建前端 config 声明，不能先造 UI 再等合同。

---

## 8. 证据索引

- 全局入口/声明解析：`components/agent/agent-panel-host.tsx:32`（AgentPanelHost）、`:96-104`（DeclaredAgentPanel 解析）、`:61-69`（Ctrl+J）、`:149-190`（预演入口）、`:192-198`（状态外壳）。
- 唯一 UI 编排：`components/agent/agent-panel.tsx:226`（AgentPanel）、`:49`（PanelView）、`:226-248`（props）、`:287-295`（controller+bindings）、`:603-694`（submitPrompt）、`:759-775`（decideApproval）、`:877-1030`（chat 视图）、`:1045-1080`（trace/settings 视图）、`:1086-1145`（aside 根 + data 属性）。
- 消息/输入/审批：`components/agent/agent-chat-ui.tsx:240`（AgentChatMessage）、`:478`（AgentMessageList）、`:555`（ReasoningFeed）、`:724`（PendingToolCard）、`:819`（ToolCard）、`:937`（OperationFeed）、`:1016`（PlanBar）、`:1054`（QuestionBar）、`:1112`（Composer 包装）；`agent-composer.tsx:50-55,219,336-351,620,720-741`；`agent-panel-controls.tsx:40`（ComposerControls）、`:144`（ContextRing）、`:260`（ApprovalCard）、`:15-37`（权限）。
- 适配器声明：`services/agent/panel-adapters.ts:42-78`（Bindings/Adapter 类型）、`:80-115`（注册表）；`panel-config.ts:5-30`（Config/controls）；`panel-capabilities.ts:10-28`（服务端覆盖）；`configs/{canvas,drama,platform}.ts:3-14`；`configs/index.ts:6-8`；`adapters/{platform,drama}.ts`；`components/canvas/agent/canvas-agent-adapter.tsx:23-157`（canvas 注入 + buildRequest）。
- 上下文/能力：`agent-panel-controls.tsx:127-258`（phase/ring/popover）；`agent-trace-view.tsx:75-217`；`sdk/agent/contract.ts:229-256`（AgentCapabilities）；`panel-model-selection.ts:5-24`。
- 会话/历史/队列/技能：`components/agent/use-agent-conversation.ts:9-81`；`agent-session-sidebar.tsx:60-161`；`agent-message-queue.tsx:6-127`；`agent-panel-chrome.tsx:16-190`（launcher/header）、`:192-269`（历史）；`agent-panel-settings.tsx:16-229`；`agent-skill-library-modal.tsx`。
- store：`stores/use-agent-panel-surface.ts:3-39`；`stores/use-global-agent-store.ts:43-64,115-128,130-232,192-204`（含 prefill 合同与 markUnavailable）。
- 服务/控制器：`services/agent/conversation-controller.ts:126-739`（方法表）、`conversation-storage.ts`（version:2 持久化）、`conversation-types.ts:12-40`（Record/Document）；`business-context.ts:5,82-95`（声明合同）；`platform-context.ts:3-10`。
- 页面注入点：`pages/create/index.tsx:133`（platform）、`pages/canvas/project.tsx:336,600-603`（canvas）、`pages/projects/detail.tsx:121-124`（drama）。
- 新项目对照：`features/canvas/index.ts`（门面范式）、`shared/ui/*`（button/input/textarea/popover/dropdown/segmented/select/tag/input-number/tooltip/dialog/switch）、`styles.css:18-85`（token 与 z-index）。
- 后端缺口对照：`docs/build/frontend-migration-backlog-2026-12-16.md:48`（agent 行 B-03/B-06/B-07）、`:69-74`（B-01~B-08 逐条）；新后端 `backend/capability/`（5 包）、`backend/modules/`（仅 canvas）——agent module/socket handler 不存在（本域后端全缺，UI 先占位）。
