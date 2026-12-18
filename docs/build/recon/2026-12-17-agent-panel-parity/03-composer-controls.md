# 老项目 → 新项目：Agent 面板输入器 / 待发队列 / 控件行 / 上下文预算环 / 审批卡 对齐规格

> 侦察日期 2026-12-17。只读范围：老仓库 `F:\Trae projects\open-ai-canvas-pr3\web\src`（未修改 / install / build）；新仓库 `F:\Trae projects\bashArt-greenfield\web\src`（只读分析，未改任何文件）。
> 证据口径：老实现 `老:<file>:<line>`，新实现 `新:<file>:<line>`；行号仅供追溯，符号名优先。色值只翻译为语义意图，不整段贴 CSS。
> 后端缺口：B-02 事件流 / B-03 模型目录与能力探测 / B-04 任务队列提交 / B-05 skills·tools 执行 / B-06 agent module + 会话·审批·运行合同。本次对齐**只做 UI 外壳与本地可验证交互**；需服务端的链路保持 `disabled` + 占位文案口径，不造假数据、不造假提交回执。
> 纪律基线：`AGENTS.md` §7 前端纪律、§7.10 一文件一职能、§7.11 浮层点外收起统一 hook、§7.12 域包间解耦、§7.13 前后端能力包对齐；新仓库已有侦察 `docs/build/recon/2026-12-16-page-recon/07-agent.md`。

## 0. 总览与现状基线

### 0.1 新项目已有底座（可直接复用，不要重造）

- 发送规则纯判定已在 model 层：`新:features/agent/model/send-mode.ts:21-33`（Shift+Enter 换行 / Ctrl·⌘+Enter 相反方式 / Enter 默认方式 / 空文本不提交），并有单测 `新:features/agent/model/send-mode.test.ts:15-32`。
- 输入框自适应高度 hook 已存在：`新:features/agent/hooks/use-agent-composer-height.ts:8-34`，区间 60–240px，按 `scrollHeight` 测量。
- 队列纯操作已在 model 层：`新:features/agent/model/queue.ts:8-69`（追加 / 移除 / 编辑 / 插队 / 重试 / 置状态），单测 `新:features/agent/model/queue.test.ts:16-45`。
- 预算环纯投影已在 model 层：`新:features/agent/model/context-usage.ts:9-58`（ratio / 角度 / 七档相位 / token 格式化），单测 `新:features/agent/model/context-usage.test.ts:24-63`。
- 点外收起统一 hook 已存在：`新:shared/hooks/use-dismiss-on-outside.ts`（捕获阶段 `pointerdown`、`inside` 走 `closest`、`RADIX_PORTAL_SELECTOR` 已导出）；Radix 自带 DismissableLayer 的浮层（Popover/Select/Dropdown）**禁止二次挂监听**。
- 共享原语：`新:shared/ui/` 下 `button / select / segmented / switch / tag / popover / dropdown / tooltip / dialog / input / textarea / input-number`；图标只用 `lucide-react`。
- 文案落点：`新:features/agent/messages/zh-CN.ts`（源语言）+ `en-US.ts`；新增 key 两语言同批补齐，注册表由 `web/scripts/gen-i18n.mjs` 生成，守卫 `web/scripts/guard.mjs` 做陈旧 / 裸 key / 硬编码中文检查。
- 缺口端口：`新:features/agent/api/unavailable-ports.ts:13-60`，`isUnavailableTransport` 判定 `connected`；未接入时主按钮与操作 disabled。

### 0.2 新仓库当前装配位置（`新:features/agent/ui/agent-panel.tsx`）

- 视图区：场景胶囊 → 消息列表 → 问题条（`:136-145`）；审批卡（`:175-181`）；预算环独立一行右对齐（`:183-187`）；控件行独立一块（`:189-204`）；输入器在最底（`:206-211`）。
- 老项目装配位置：预算环是输入器工具栏的 `submitAccessory`（老:`components/agent/agent-panel.tsx:1010`）；控件行是输入器工具栏的 `left`（老:`agent-panel.tsx:1012-1027`）；队列条是输入器外壳 `tray`（老:`agent-composer.tsx:503-515`）。**布局归属差异**在各节标注。

### 0.3 对齐禁区（落地建议统一遵守，各节不再重复）

- 禁 antd；禁 hex / rgb / hsl / oklab 色彩字面量；禁 Tailwind 调色板类与 `white/black` 单色系；禁硬编码字号（px、`text-sm` 等绕过 token 的写法），字号走 `--fs-*` 工具类；禁 CJK 字面量进入非 messages 文件。
- JSX 内禁全局事件监听 / IO / `create(`；监听进 hooks 层，纯计算进 model 层，ui 不 import model 写函数（守卫 `guard.mjs` `JSX_FORBIDDEN` / `MODEL_WRITE_FN`）。
- 动效统一 CSS / `motion`；`prefers-reduced-motion` 必须可降级。
- 样式落点：语义色 `--bc-*`、字号 `--fs-*`、圆角 `--r-*`、行高 `--lh-body`、z 序 `--z-panel-floating/--z-modal`（`新:styles.css:44-73,144-203`）。

---

## 1. 输入器 AgentComposer

### 1.1 老实现外观规格

**外壳与卡片**
- 外层 `.agent-composer-wrap`：纵向 padding（上 8 / 左右 12 / 下 12），无边距合成一张整卡（老:`agent-panel.css:3057-3059`）；内层 `.agent-composer-surface`：圆角 `--agent-radius-surface`（xl 级），raised 表面底色，内边距 12/12/8（老:`agent-panel.css:3060-3065`）。有 tray / footer 时外壳同圆角同底色托住队列条与输入卡（老:`agent-panel.css:3067-3071`）。
- 顶部调高把手 `.agent-composer-resize-handle`：通栏 12px 高，`ns-resize` 光标；中间握条 34×3px 圆角全圆，前景色 20% 透明；hover / active / focus-visible 时握条加宽到 46px、前景色 52%（老:`agent-composer.tsx:523-540`；老:`agent-panel.css:3103-3128`）。
- 输入滚动区 `.agent-composer-prompt-scroll`：min-height 60px，max-height `min(240px, 34vh)`，纵向滚动、`scrollbar-gutter: stable`，高度过渡 180ms ease-out；拖拽把手激活时关闭过渡；reduced-motion 下关闭过渡（老:`agent-panel.css:3081-3097`；老:`agent-composer.tsx:354-359`）。

**附件行**
- `.agent-attachments`：横向滚动、gap 8、下 padding 2；每张 `.agent-attachment` 宽 80px（老:`agent-panel.css:3256-3265`）。缩略图块可点放大预览；忙/失败态蒙层 `.agent-attachment-veil`：上传中转圈 LoaderCircle + 百分比 / “上传中 / 准备中”，失败三角告警；移除按钮叠右上角，hover / focus-within / 失败时常显；标签 chip 带 `@` 图标 + 截断文件名；失败行底部错误文案 + 重试按钮（老:`agent-composer.tsx:542-611`；老:`agent-panel.css:3263-3401`）。

**候选浮层（/ 技能菜单）**
- 绝对定位 `bottom-full left-0`，z 序 toolbar 档，`mb-2`，宽度 `max-w-xs`，圆角 2xl，padding 8，重阴影；行内 flex、gap 8、圆角 6、左右 padding 8、上下 8；悬停行 hover 底色；左侧 Blocks 图标 3.5 尺寸 70% 透明度；技能名 500 字重，描述次要色截断（老:`agent-composer.tsx:639-660`）。

**工具栏（controls + submit）**
- `.agent-composer-toolbar`：flex、gap 8、align 居中；左区 `.agent-composer-controls` 弹性收缩不换行；右区 `.agent-composer-submit` 固定宽度、右对齐（老:`agent-panel.css:3129-3165`）。
- 「+」按钮 `.agent-composer-add`：28×28 全圆，soft 表面底、次要色图标；hover / 展开态换 hover 表面 + 主字色；disabled 0.5 透明度（老:`agent-composer.tsx:679-683`；老:`agent-panel.css:3222-3249`）。
- 停止按钮槽 `.agent-composer-stop-slot`：28×28 网格叠放；停止按钮 28×28 全圆描边 16% 前景、透明底、错误色图标；hover 描边与底色切错误色 45% / 8%；disabled 转 caption 色（老:`agent-composer.tsx:695-716`；老:`agent-panel.css:3167-3195`）。
- 发送按钮 `.agent-composer-send`：高 28、全圆、无边框；可提交 / 发送中时实底 accent + 反白字，否则 soft 表面 + 次要字色；内容行内 flex、gap 4、不换行；图标 3.5 尺寸；状态切换有 150ms 透明度动效（老:`agent-composer.tsx:717-744`；老:`agent-panel.css:3196-3208`）。
- 字数 `.agent-composer-count`：次要色、tabular-nums、不换行；超限态错误色 + 600 字重（老:`agent-composer.tsx:689-693`；老:`agent-panel.css:3431-3441`）。

**场景胶囊 AgentSceneCapsules**
- 容器 `mx-3 mb-2`，标题行 Blocks 图标 + “技能组合推荐”；横向滚动一排；场景分类胶囊带图标 + 标签 + `N 项` 计数；进入某场景后展示返回胶囊 + 配方卡（Layers3 图标 + 名称 + `N 技能 · M 待装` 元信息）+ 技能卡（Blocks 图标 + 名称 + 自建/已收藏/已装/待装 状态）；底部一行说明注脚（老:`agent-composer.tsx:83-205`）。

### 1.2 老实现点击 / 键盘 / 交互行为（可测断言）

**发送语义**（老:`agent-composer.tsx:334-351,613-637`；老:`agent-prompt-editor.tsx:27-35`）
- A1 `Enter` = 按当前默认发送方式提交；`Ctrl/⌘+Enter` = 相反方式（queue↔interject）；`Shift+Enter` = 换行，不提交。
- A2 不可提交（disabled / submitDisabled / blockReason / 发送中且 send 模式 / 文本与附件皆空）时：主按钮与普通 Enter 不可用；`Ctrl/⌘+Enter` 仍透传给调用方决定能否插话（`primaryDisabled` 只拦主按钮与普通 Enter，老:`agent-composer.tsx:270,335`）。
- A3 **IME 组合输入不触发发送**：编辑器内 `event.nativeEvent.isComposing` / `keyCode === 229` 直接放行（老:`agent-prompt-editor.tsx:29`；slash 捕获层同判 老:`agent-composer.tsx:427`）。
- A4 提交后清空草稿与否由 `preserveDraft` 控制；`sending` 态主请求进行中只拦“发送”，排队与保存不受影响（老:`agent-composer.tsx:257-258`；老:`agent-panel.tsx:653-657`）。
- A5 `Esc`（无弹菜单时）：取消编辑；输入框内连按两次 Esc 停止本轮（老:`agent-composer.tsx:269,626-630`）。

**候选浮层**（老:`agent-composer.tsx:402-445,646-658`）
- A6 触发：行首或空白后输入 `/`（中文输入法打成顿号 `、` 等价）+ 关键词；正则 `/(^|\s)[/、]([^\s/、]*)$/`；候选按名称 + 描述小写包含过滤。
- A7 键盘：`ArrowDown/ArrowUp` 移动高亮（capture 阶段拦截，stopPropagation）；`Enter/Tab` 选定写入稳定 token `@[skill:<id>] `；`Escape` 关闭菜单；高亮下标夹取在 `0..n-1`。
- A8 鼠标：`mouseEnter` 置高亮；菜单项 `onMouseDown preventDefault` 保持输入框焦点；点击选定后关闭菜单并回填。
- A9 外部点击收起：结构化编辑器 / 面板层各自管理；对齐新仓库时统一走 `useDismissOnOutside`，`inside` 用 `data-agent-composer` 标记（§7.11）。

**附件**（老:`agent-composer.tsx:449-498,542-611`；老:`agent-panel.tsx:473-532`）
- A10 粘贴：capture 阶段读 `clipboardData.items` 与 `.files`，匹配 image/* 与 heic/heif；纯图片粘贴拦截默认行为，图文混排时文字照常进输入框；从访达复制文件（text/plain 为文件名）不当成文本粘贴；超长文本走 `onLongTextPaste` 回调。
- A11 拖拽：`dragover` 仅当 `types` 含 `Files` 时 preventDefault，`dropEffect` 按 visible/disabled 置 copy/none；`drop` 取 `dataTransfer.files` 交 `onAddFiles`。
- A12 文件选择：隐藏 `<input type=file accept="image/png,image/jpeg,image/webp,image/gif" multiple>`；「+」下拉三项：上传图片 / 从素材库选择 / 引用选中的 N 个节点；`disabledReason` 存在时菜单只显示该禁用项（老:`agent-composer.tsx:475-481,667-677`）。
- A13 附件条目：缩略图点击预览大图；移除按钮移除引用（保留画布节点）；失败可重试（用原文件重传）；标签 chip 点击在输入框插入 `@[attachment:<id>]` 提及。
- A14 校验：单文件 50MB 上限；同名同大小同修改时间去重；问题项 `message.warning` 汇总提示（老:`agent-panel.tsx:477-488`）。

**发送按钮状态文案与图标**（老:`agent-composer.tsx:339-341,730-743`）
- A15 文案随 `submitMode`/状态切换：`发送`（ArrowUp 图标）/ `发送中`（LoaderCircle 转圈）/ `排队`（ListPlus 图标）/ `插队` / `保存`（Check 图标，编辑排队消息态）；`aria-busy` 在 sending 态为 true；`aria-label` 与 `title` 带快捷键说明（老:`agent-composer.tsx:341-351,717-724`）。
- A16 停止按钮：仅 `running && onStop` 时出现（AnimatePresence 0.15s 透明度入场）；`stopping` 态转圈；`aria-label="停止本轮"`，title 说明“已提交的生成任务会继续完成”（老:`agent-composer.tsx:328,695-716`）。
- A17 字数：超过 `charLimit` 80% 才显示 `n / limit`；超限不可发送，提示可删减或转文本节点（老:`agent-composer.tsx:330-332,690`）。

**发送方式**（老:`agent-message-queue.tsx:6-14`；老:`agent-panel.tsx:378-396,566-599`）
- A18 `AgentSendModeButton`：28×28 图标钮，文案 `默认排队 · Ctrl/⌘+Enter 本次插队`（反之亦然）；保存中转圈；点击打开 Agent 设置页；`aria-label` / `title` 同文案。
- A19 默认发送方式持久化：进入面板 `getUISettings()` 拉取并写入 controller；切换 `updateUISettings`，失败回滚到服务端值并记录错误；保存中锁防抖（老:`agent-panel.tsx:566-599`）。

**场景胶囊**（老:`agent-composer.tsx:98-201`）
- A20 一排内就地切换：默认展示场景分类；点分类进入该场景配方/技能列表，可点“全部场景”返回；配方卡元信息显示技能总数与待装数；技能卡显示归属状态；`disabled` 时全部胶囊禁用；`onMouseDown/onPointerDown` stopPropagation 不触发面板拖拽。

### 1.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 自适应高度 60–240 | **已有** | `新:hooks/use-agent-composer-height.ts:8-34` | 区间与测量方式一致；无手动拖拽调高把手。 |
| Enter / Ctrl·⌘+Enter / Shift+Enter 规则 | **已有（纯判定）** | `新:model/send-mode.ts:21-28`；接线 `新:ui/agent-composer.tsx:55-69` | 纯函数已测；接线处**缺 IME composition 守卫**（未读 `nativeEvent.isComposing`）。 |
| 空文本不提交 | **已有** | `新:model/send-mode.ts:31-33` | 仅 trim 判定；无附件可提交、无 blockReason 概念。 |
| 候选浮层 | **不一致** | `新:ui/agent-composer.tsx:36-53,91-111` | 触发按 `startsWith('/'|'@')` 整草稿判断，非光标处 token；`/`→技能、`@`→模型（老 `@` 对应节点/素材/提及，模型不进 @）；无关键词过滤；无键盘导航（↑↓/Enter/Tab/Esc）；鼠标悬停不移动高亮；选定后**整段草稿被替换为 label**，未在光标处插入 token；`useDismissOnOutside` 已挂但 `onDismiss` 为空函数。 |
| 发送按钮文案 / 图标 / aria-busy | **缺失部分** | `新:ui/agent-composer.tsx:71-76,160-168` | 文案仅 blocked / 排队 / 插话；`发送`「发送中」`保存` key 已在 messages 但未使用；图标固定 Send；无 `aria-busy`；无快捷键 title；无 save 模式。 |
| 停止按钮 | **缺失** | — | 新仓库 composer / controls 无停止槽位、无停止按钮、无 `stopping` 态。 |
| 附件上传 / 粘贴 / 拖拽 / 附件行 | **缺失** | `新:ui/agent-composer.tsx:131-138` | 仅一枚 disabled 回形针按钮；无隐藏 file input、无 paste capture、无 dragover/drop、无附件缩略图行、无失败重试 / 本地态展示。 |
| 「+」菜单（素材库 / 选区引用） | **缺失** | — | 老菜单三项（上传 / 素材库 / 引用选中节点）新项目无对应入口。 |
| 字数统计 / 超限拦截 | **缺失** | — | 无 `charLimit`、无 `n / limit` 显示、无超限错误色。 |
| 手动调高把手（拖拽 / 键盘 ±20） | **缺失** | — | 仅自动高度；无 separator 把手、无 `aria-valuenow` 高度语义。 |
| 发送方式切换按钮 | **不一致** | `新:ui/agent-composer.tsx:139-155` | 老为图标钮打开设置；新为内联双钮 Segmented 样式；**未按 `controls.sendMode` 开关**；无持久化端口、无保存中转圈 / 失败回滚。 |
| 场景胶囊 | **不一致** | `新:ui/agent-scene-capsules.tsx:9-27` | 老为两级桶（分类 → 配方 / 技能）+ 元信息 + 返回 + 注脚；新为扁平技能 chip 列表，无配方组 / 归属状态 / 计数。 |
| 块发送原因（附件上传中阻塞） | **缺失** | `新:model/send-mode.ts:31-33` | 老 `blockReason`（附件保存中 / 超限）使主按钮与 Enter 禁用、Ctrl+Enter 仍可插话；新模型未建模。 |

### 1.4 对齐落地建议

**纯前端可独立对齐**（不依赖后端）：
1. **键盘语义补齐**：`onKeyDown` 先判 `event.nativeEvent.isComposing`，组合期间直接 return；`resolveSendAction` 保持纯判定不动。补充 blockReason 输入参数（纯函数可测）：`blocked` 时主按钮与普通 Enter 禁用，`Ctrl/⌘+Enter` 仍回调 alternate。
2. **候选浮层补齐**：
   - 触发改为光标前 token 解析（`/`、`、`、`@` 各一类）；`@` 候选类型为 node/asset/mention（目录缺口时为空态“无候选”），`/` 为技能；模型不进 @。
   - 候选态管理（`activeIndex`、query 过滤）进 hooks；菜单 JSX 留在 ui；键盘导航（↑↓ / Enter / Tab / Esc）在 capture 阶段；`mouseEnter` 置下标；`onMouseDown preventDefault` 保焦点。
   - 收起走 `useDismissOnOutside({ active, inside: '[data-agent-composer]', onDismiss })`；`inside` 常量稳定、`onDismiss` 用 `useCallback`；菜单容器补 `data-agent-slash-menu` 标记。
   - 选定后在光标处插入 token（参照老 `@[skill:<id>] ` 形态），不要整段替换草稿。
3. **发送按钮状态机**：按 `sendMode × sending × submitMode(save)` 映射文案 / 图标；`aria-busy`、`aria-label`、`title` 对齐 A15；`发送 / 发送中 / 保存` 文案复用已存在 key，缺的补 key（§1.5）。
4. **停止槽位**：`running` 由会话快照 / 事件流驱动，缺口态不渲染；预留 `onStop` / `stopping` props 与槽位 DOM；按钮样式用 outline 幽灵钮 + `text-danger` 图标，28px 全圆；入场动效 150ms 透明度，reduced-motion 关闭。
5. **附件外壳占位**：本轮不接上传链路，附件行、「+」菜单、粘贴 / 拖拽处理器可先建 UI 壳：按钮 disabled + 缺口文案；文件选择 input、paste/drop 处理器挂 hooks 层，端口待 B-01/B-04 接通；附件数据形状复用 `MediaAttachment`（`新:model/types.ts:103-108`）。
6. **字数统计**：`charLimit` 作为 config / props 注入；80% 阈值显示 `n / limit`，超限错误色；纯计算（长度、阈值）进 model。
7. **发送方式持久化**：本地态先留 `setSendMode`；持久化经后续端口（UISettings 端口）注入，feature 内禁 localStorage；开关受 `controls.sendMode` 门控（对齐 `controlEnabled`）。
8. **场景胶囊**：先保留扁平 chip；两级桶 / 配方元信息待技能目录（B-05）到位后接，不在 UI 内造配方数据。

**样式映射**（老 token → 新 token 意图）：
- 卡片 raised 底 → `bg-raised`；内软底 → `bg-sunken`/`bg-control-surface`；描边 → `border-line` / `border-line-subtle`。
- 圆角：卡片 xl → `--r-lg/--r-2xl`；按钮全圆 → `--r-full`；菜单项 → `--r-md`。
- 字色：主字 `text-fg`、次要 `text-muted`、弱化 `text-faint`；错误 `text-danger`、成功 `text-success`、警告 `text-warning`。
- 高度 / 间距走 `--control-h-sm(30px)`、`gap-1/2`、`p-2/3`；不写 px 字号。

### 1.5 需要新增 / 调整的 i18n key 与测试断言

**新增 key**（zh-CN / en-US 同批；现有可复用见 §0.1）：

| key | zh-CN | en-US |
| --- | --- | --- |
| `agent.composer.stop` | 停止本轮 | Stop run |
| `agent.composer.stopTitle` | 停止本轮（输入框里连按两次 Esc 也可以）：Agent 不再继续操作；已提交的生成任务会继续完成 | Stop this run (double Esc in the input works too): the Agent stops acting; submitted generation tasks keep running |
| `agent.composer.menu.upload` | 上传图片 | Upload image |
| `agent.composer.menu.assets` | 从素材库选择 | Pick from assets |
| `agent.composer.menu.selection` | 引用选中的 {count} 个节点 | Reference {count} selected node(s) |
| `agent.composer.count` | {used} / {limit} | {used} / {limit} |
| `agent.composer.count.over` | 已超出字数限制 | Over the character limit |
| `agent.composer.attachment.preview` | 预览附件 | Preview attachment |
| `agent.composer.attachment.remove` | 移除附件 | Remove attachment |
| `agent.composer.attachment.retry` | 重试 | Retry |
| `agent.composer.attachment.uploading` | 上传中 | Uploading |
| `agent.composer.attachment.pending` | 准备中 | Preparing |
| `agent.composer.attachment.localOnly` | 只存在本机，Agent 看不到 | Local only; the Agent cannot see it |
| `agent.composer.attachment.missing` | 已从画布删除 | Removed from canvas |
| `agent.composer.attachment.error` | 上传失败 | Upload failed |
| `agent.composer.slash.confirm` | 选定该技能 | Confirm skill |
| `agent.scene.back` | 全部场景 | All scenes |
| `agent.scene.note` | 仅本会话生效 · 缺失技能将加入技能库 · Agent 按任务调用 | This session only · missing skills are added to the library · the Agent calls them per task |
| `agent.scene.count` | {count} 项 | {count} items |
| `agent.scene.meta.missing` | {total} 技能 · {missing} 待装 | {total} skills · {missing} to install |
| `agent.scene.skill.owned` | 自建 | Owned |
| `agent.scene.skill.collected` | 已收藏 | Collected |
| `agent.scene.skill.installed` | 已装 | Installed |
| `agent.scene.skill.pending` | 待装 | To install |

> 已存在但未接线：`agent.composer.send`（发送 / Send）、`agent.composer.sending`（发送中 / Sending）；`agent.composer.save` 需新增：保存 / Save。

**测试断言（新增 / 补强）**：
- 纯函数：`resolveSendAction` 补充 blockReason 用例（blocked 时普通 Enter 不提交、Ctrl+Enter 仍返回 alternate）；`canSubmitText` 已有。
- Composer 挂载测试（happy-dom，参照 `新:ui/agent-panel.mount.test.tsx` 宿主装配方式）：
  - 初始 textarea 高度 = 60；输入长文后高度 ≤ 240。
  - 空草稿按 Enter 不触发 send；`Shift+Enter` 换行；`Enter` 发当前方式；`Ctrl+Enter` / `metaKey` 发相反方式。
  - 派发 `isComposing=true` 的 Enter：不 preventDefault、不调用 send。
  - 输入 `/` 出现候选浮层；`ArrowDown` 移动下标，`Enter` 选定并插入 token；`Escape` 关闭；点浮层外部（`data-agent-composer` 之外）关闭。
  - `running` 态停止按钮出现；`stopping` 态按钮禁用并转圈；非运行态不渲染停止槽。
  - 发送按钮文案按状态：默认发送 / 发送中 / 排队 / 插话 / 保存；disabled 态 `aria-disabled` 或 `disabled` 属性成立。
  - 缺口端口下：textarea、附件钮、发送钮 disabled，展示缺口文案，不调用 transport。

---

## 2. 待发队列 AgentMessageQueue

### 2.1 老实现外观规格

- 容器 `.agent-message-queue`：无边框、透明底，caption 色 12px；落在输入外壳 tray 内、与输入卡合成一张整卡（老:`agent-message-queue.css:17-26`）。
- 头部：展开钮 `.agent-message-queue-expand`（ListOrdered 图标 + `待发 N` + ChevronUp/Down）；状态徽章 `.agent-message-queue-status`（等待回答 / 已暂停）；暂停时右侧 Play 续发钮（老:`agent-message-queue.tsx:40-57`）。
- 错误条：`role="alert"`，错误文案 + RotateCw 重试钮（老:`agent-message-queue.tsx:59-66`）。
- 列表 `ol`：max-height `min(240px, 30dvh)`，纵向滚动、`overscroll-behavior: contain`；`li` flex、gap 8、纵向 padding 4、首项无上边框，其余上边框 8% 前景分隔线（老:`agent-message-queue.css:45-60`）。
- 序号 `.agent-message-queue-index`：tabular-nums、0.5 透明度；单条时退化为 ListOrdered 图标（老:`agent-message-queue.tsx:71`；老:css:61-67）。
- 内容网格 `minmax(0,1fr) auto`；段落单行截断（展开态两行）、`white-space: pre-wrap`、行高 1.6（老:css:68-90,98-100）。
- 操作钮：28×28 最小命中区、圆角按钮、hover soft 底；`focus-visible` 2px ring；disabled 0.45 透明度 + not-allowed（老:css:101-137）。
- 编辑态：textarea min-height 80、纵向可resize、1px 边框、输入表面底；操作行右侧对齐，保存 Check / 取消 X（老:`agent-message-queue.tsx:73-94`；老:css:112-122,94-97）。

### 2.2 老实现点击 / 交互行为（可测断言）

- B1 **可见性**：无条目且未暂停且无错误时不渲染（老:`agent-message-queue.tsx:37`）。
- B2 **展开 / 收起**：条目 >1、暂停中或等待回答时才显示头部；收起只渲染首条，展开渲染全部（老:`agent-message-queue.tsx:40,69`）；`aria-expanded` 跟随 `expanded`。
- B3 **条目操作**：编辑（进入行内编辑态，保存需文本非空白，保存成功才退出）、插队（移到队首并发插话请求）、移除；`dispatching` 态显示“发送中…”且不显示操作钮；失败条目显示错误文案（老:`agent-message-queue.tsx:95-119`）。
- B4 **暂停 / 续发**：暂停态显示“已暂停”+ 续发钮；`busy` 时全部操作钮禁用；暂停原因文案单独一行（老:`agent-message-queue.tsx:48-58`）。
- B5 **错误重试**：队列错误条重试钮调 `refreshQueue`；`pending`（结果待确认）独立横幅“发送结果待确认”+ 重试发送（老:`agent-panel.tsx:866-873`）。
- B6 编辑 / 插队 / 移除 / 续发均为异步 Promise 布尔结果；保存成功才退出编辑态（老:`agent-message-queue.tsx:82-86`）。

### 2.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 队列条目渲染 / 模式与状态 Tag | **已有** | `新:ui/agent-message-queue.tsx:57-79`；状态映射 `:13-23` | 条目文本截断、模式 Tag（interject=info）、状态 Tag（pending/sending/failed）齐备。 |
| 插队 / 移除 / 失败重试 | **已有（本地态）** | `新:ui/agent-message-queue.tsx:67-77`；纯操作 `新:model/queue.ts:31-48` | 插队队首、移除、失败回 pending 已测。 |
| 暂停 / 续发 | **已有** | `新:ui/agent-message-queue.tsx:47-54`；`toggleQueuePaused` | 图标 Play/Pause + aria-label；无暂停原因文案。 |
| 行内编辑 | **缺失 UI** | `新:hooks/use-agent-conversation.ts:131`（`queueEdit` 已接）；`新:model/queue.ts:22-28` | 模型与动作门面齐备，但行内无编辑钮、无编辑 textarea、无保存 / 取消。 |
| 展开 / 收起 | **缺失** | `新:ui/agent-message-queue.tsx:38` | 有条目即全量渲染；无头部展开钮、无 `aria-expanded`、无 max-height 滚动区。 |
| 序号 | **缺失** | — | 老有序号 / 列表图标；新条目无序号。 |
| 等待回答状态 | **缺失** | `新:model/types.ts:145`（无 `awaitingQuestionId`） | 老队列可挂 `awaitingQuestionId` 徽章；新类型未建模。 |
| 队列错误条 / 失败项错误文案 | **缺失** | — | 无 `role=alert` 错误条、无条目级 error 展示。 |
| 结果待确认横幅 | **缺失** | — | 老 `pending` 请求“重试发送”横幅；新无对应状态。 |
| busy 禁用 | **缺失** | — | 老 `busy` 时全部操作钮禁用；新无 busy 入参。 |
| 列表滚动高度 | **不一致** | `新:ui/agent-message-queue.tsx:41` | 老 `min(240px,30dvh)` 滚动；新无高度约束。 |

### 2.4 对齐落地建议

1. **行内编辑补齐**：条目行加 Pencil 编辑钮 → 切编辑态（本地 `editing` 状态归 hooks/组件内 useState）；编辑 textarea + 保存（文本 trim 非空白才可存）/ 取消；保存调 `queueEdit`。编辑态纯判定已在 `editQueueEntry`。
2. **展开收起**：条目 >1 / 暂停 / 等待回答时显示头部；`expanded` 本地态；收起只显首条；`aria-expanded` 同步。
3. **状态与错误展示**：`AgentQueueEntry` 增补 `error?: string`、`awaitingQuestion?: boolean`（纯类型，不引线格式承诺）；失败项错误文案行内展示；错误条 `role="alert"` + 重试钮；busy 态禁用全部操作钮。
4. **滚动约束**：列表区 max-height `min(240px, 30dvh)` + 纵向滚动；用 token / 现有滚动类，不写内联高度字面量。
5. **缺口口径**：队列提交 / 插话 / 续发真实链路缺口 B-04/B-06；本轮 UI 操作为本地态，未接 transport 时队列入口与按钮保持 disabled 占位。

### 2.5 需要新增 / 调整的 i18n key 与测试断言

**新增 key**：

| key | zh-CN | en-US |
| --- | --- | --- |
| `agent.queue.expand` | 展开待发队列 | Expand queue |
| `agent.queue.collapse` | 收起队列 | Collapse queue |
| `agent.queue.awaitingQuestion` | 等待回答 | Awaiting answer |
| `agent.queue.error` | 队列出错 | Queue error |
| `agent.queue.retryPending` | 重试发送 | Resend |
| `agent.queue.editing.save` | 保存待发消息 | Save queued message |
| `agent.queue.editing.cancel` | 取消编辑 | Cancel edit |
| `agent.queue.dispatching` | 发送中… | Sending… |

> 已存在：`agent.queue.edit / promote / remove / retry / paused / resume / status.*`。

**测试断言**：
- 模型层已有：追加 / 移除 / 编辑 / 插队 / 重试 / 置状态（`queue.test.ts`）。
- UI 层：空队列不渲染；多条目默认收起只显首条，点展开显全部；编辑钮进入编辑态，清空文本时保存钮禁用，保存后退出并更新文本；取消不改动；失败条目显重试钮与错误文案；暂停态显续发钮；busy 态所有操作钮 disabled。

---

## 3. 控件行 AgentComposerControls（模型选择 / 推理强度 / 执行权限 / 技能勾选）

### 3.1 老实现外观规格

**行容器**：`.agent-composer-selection` flex、不换行、溢出隐藏、gap 2（老:`agent-panel.css:3141-3155`）；模型触发器全宽、max-w 13rem（老:css:3147-3151）。

**模型选择 ModelPicker**
- 触发器高 8（32px）、无边框透明底、左右 padding 6；占位“选择文本模型”；弹窗内选项带价格展示，触发器不显示价格（老:`agent-panel-controls.tsx:77-90`）。目录与能力过滤在 controller / config 层（老:`agent-panel.tsx:306-313`）。

**推理强度 ThinkingLevelSlider**
- 触发器 `.agent-thinking-trigger`：高 28、圆角全圆、前景 5% 软底、caption 字色、gap 4、左右 8 padding；hover / 展开态 9% 底 + 主字色；右侧 ChevronDown 3 尺寸（老:`agent-panel.css:3403-3422`；老:`agent-panel-controls.tsx:106-109`）。
- Popover：top 向、无箭头、宽度 `min(260px, 100vw-64px)`、padding 4（老:`agent-panel-controls.tsx:93-105`；老:css:3427-3430）。
- 滑杆本体：容器高 28、gap 10；轨道 rail 高 14px 全圆软底；fill 按 tone 上色——off 透明；on 蓝色横向渐变 + 流光；max 靛→紫渐变流光；圆点刻度 3px、已填充点亮；range 输入全透明覆盖轨道，thumb 22px 全圆白底 1px 边；右侧值标签 11px 次要色（老:`thinking-level-slider.tsx:35-98`；老:`thinking-level-slider.css:8-159`）。
- 动效：on/max fill 5s 流光循环 + 4s 火花漂移；`prefers-reduced-motion` 与 disabled 关闭 / 暂停动画（老:css:46-84）。

**执行权限两态**
- 选项表：`request_approval` = ShieldCheck 图标 + 警告色，文案“请求审批”，描述“写入和生成前确认”；`auto` = Sparkles 图标 + 成功色，文案“自动执行”，描述“预算内执行已授权工具”（老:`agent-panel-controls.tsx:15-18`）。
- 触发钮：32×32 圆角 6、透明底、次要色；Dropdown topLeft；菜单行图标按当前态打 Check 彩色勾（老:`agent-panel-controls.tsx:29-38,112-122`）。
- 可视化辅助：`agentPermissionVisual` 返回 `{color, soft, icon}`，色值为状态语义色（老:`agent-panel-controls.tsx:24-27`）。

**技能勾选**：在设置页与控件行均可出现；默认技能锁定不可切换（老:`agent-panel.tsx:1067-1071`；新仓库对应 `locked` 字段 `新:model/types.ts:191-196`）。

### 3.2 老实现点击 / 交互行为（可测断言）

- C1 **模型选择**：打开下拉 → 选项按文本能力过滤；选中回调 `onModelChange`；目录缺口 / 无可用选项时占位提示。
- C2 **推理强度**：触发器点击开 Popover；滑杆拖动中只更新本地 draft 预览，**松手才提交** `onChange`；键盘 Home/End 跳两端，ArrowRight/Up 增、ArrowLeft/Down 减；`aria-label="思考等级"` + `aria-valuetext` 为档位文案；disabled 0.5 透明度、not-allowed。
- C3 **权限切换**：Dropdown 列出当前 `permissionModes` 支持的态；点击项回调 `onPermissionChange`；`aria-label` / `title` = `执行权限：<文案>，点击切换`；运行中切换若未生效，提示“将从下一次运行生效”（老:`agent-panel.tsx:748-756`）。
- C4 控件可见性由 config `controls` 开关（model / reasoning / skills / contextUsage / sendMode，老:`services/agent/panel-config.ts:1,28-30`），服务端 capabilities 可覆盖。

### 3.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 控件开关门控 | **已有** | `新:ui/agent-controls.tsx:49-50`；`新:model/panel-config.ts:71-76` | 按 `modelPicker / reasoning / permissions / skills` 显隐。 |
| 模型选择 | **不一致** | `新:ui/agent-controls.tsx:59-71` | 用 `Select` 原语；无价格展示 / 能力过滤 UI；目录空时占位“模型目录未就绪”。 |
| 推理强度 | **不一致** | `新:ui/agent-controls.tsx:73-86`；档位 `:21-25` | 用 Segmented 三档（精简/均衡/深入）；老为 Popover 内滑杆，档位含 默认/关/低/均衡/高/深入/极限，拖动草稿、松手提交，带 tone 流光。 |
| 执行权限 | **不一致** | `新:ui/agent-controls.tsx:88-114` | 用 Segmented 两态 + 右侧 ShieldCheck/ShieldAlert 图标（success/warning）；老为 Dropdown 菜单（图标 + 描述 + 当前态勾）；无描述文案；aria-label 未带“点击切换”。 |
| 权限可用态过滤 | **已有** | `新:ui/agent-controls.tsx:53-55,99-103` | 按 `capabilities.permissionModes` 过滤，空则全禁用。 |
| 技能勾选 | **已有雏形** | `新:ui/agent-controls.tsx:116-142` | Switch chip + 锁定 Tag；锁定项 disabled。 |

### 3.4 对齐落地建议

1. **模型选择**：保留 `Select`；选项 label 用 `ModelOption.label`；价格 / 能力徽标待 B-03 目录到位后补；过滤纯函数已在 `新:model/model-selection.ts:8-35`，UI 只消费结果。
2. **推理强度**（二选一，建议先 Segmented 保位、滑杆后置）：
   - 本轮：维持 Segmented，但档位键对齐老语义（默认 / 精简 / 均衡 / 深入）；滑杆 + Popover 待能力目录到位后作为增强。
   - 若对齐滑杆：Popover 用 `shared/ui/popover`；轨道 / fill / 刻度用 CSS 变量 + token；拖动 draft 态进 hooks，提交回调在松手；键盘 Home/End/方向键补齐；动画走 CSS `@keyframes`，reduced-motion 关闭。**不得**在组件内写蓝 / 紫裸色，渐变色相需先在 `styles.css` 登记语义 token。
3. **权限切换**：触发器图标色保留 success/warning；补 `aria-label="执行权限：<文案>，点击切换"`；描述文案进 messages；菜单形态可维持 Segmented（比 antd Dropdown 更贴合新仓库原语），当前态勾选态由 Segmented `aria-pressed` 承担。
4. **运行中权限变更提示**：提示文案待 B-06 合同；本轮不接变更回执。

### 3.5 需要新增 / 调整的 i18n key 与测试断言

**新增 key**：

| key | zh-CN | en-US |
| --- | --- | --- |
| `agent.permission.description.requestApproval` | 写入和生成前确认 | Confirm before writes and generation |
| `agent.permission.description.auto` | 预算内执行已授权工具 | Run authorized tools within budget |
| `agent.control.modelPlaceholder` | 选择文本模型 | Select text model |
| `agent.reasoning.auto` | 默认 | Default |
| `agent.reasoning.off` | 关闭 | Off |
| `agent.reasoning.deep` | 深入 | Deep |
| `agent.reasoning.max` | 极限 | Max |

> 已存在：`agent.control.model / modelUnavailable / reasoning / permission / permission.requestApproval / permission.auto`、`agent.reasoning.low/balanced/high`。

**测试断言**：
- 控件行按 config `controls` 显隐（modelPicker / reasoning / permissions / skills 各一项）。
- 权限选项被 `capabilities.permissionModes` 过滤；空列表时两项禁用。
- 锁定技能 Switch disabled；非锁定可切换。
- （滑杆增强后）拖动中不触发 onChange，松手提交；键盘 Home/End/方向键步进；`aria-valuetext` 等于档位文案。

---

## 4. 上下文预算环 AgentContextRing

### 4.1 老实现外观规格

**触发器**
- 按钮 `.agent-context-ring`：inline-flex、min-width 64px、高 30px、padding `2px 7px 2px 3px`、全圆、无边框；前景 5% 软底、caption 字色；hover / 展开态 9% 底 + 主字色；160ms 背景 / 字色过渡；`focus-visible` 2px ring + 2px 偏移（老:`agent-panel.css:219-237,263-272`）。
- 环体 `.agent-context-ring-visual`：26×26 全圆、overflow hidden；`conic-gradient(from -90deg, 主色 0 进度%, 11% 前景 进度% 100%)`；`::after` 内孔 inset 5px、raised 92% 底（老:css:274-291）。
- 文案 `.agent-context-meter-copy`：strong 11px 700 tabular-nums；small 9px caption、上间距 2px、“上下文”（老:css:310-329）。

**相位配色与动效**（老:`agent-panel.css:293-308`）
- watch（偏高）环色琥珀；compress / compacting（即将压缩 / 压缩中）环色红；compacting 环体 1.4s 无限旋转；unknown / stale 环体 0.72 透明度。

**Popover 明细**（topRight、无箭头、portal 到 body；老:`agent-panel-controls.tsx:159-230`）
- eyebrow：`最近模型请求` / `上下文估算`。
- 头部：标题 strong（`上下文已用 N%` / 空态文案）+ 非 ok 相位徽章 `.agent-context-phase`。
- 摘要：已用 strong / 预算 Token / 剩余 em。
- 进度头：`输入预算占用` + 百分比；进度条 `role="progressbar"`，`aria-valuemin=0 max=100 valuenow=round(ratio*100)`，填充宽度按比例。
- 底部：来源标签（模型实测 / 本地估算 · 不是计费 Token）+ 缓存命中率（一位小数 %，无数据显“暂无数据”）。
- 分段 breakdown 列表（label + token 千分位）；最近压缩注记；`查看完整轨迹` 文本钮（Activity 图标），点击先关 Popover 再跳轨迹视图。

**相位标签七档**（老:`agent-panel-controls.tsx:127-135`）：idle 尚未测量 / unknown 窗口未知 / ok 上下文充足 / watch 用量较高 / compress 即将压缩 / compacting 正在压缩 / stale 压缩后待刷新。
**Token 格式化**（老:`agent-panel-controls.tsx:137-142`）：≥1M 折一位小数 M；≥1K 折一位小数 K；否则千分位整数。

### 4.2 老实现点击 / 交互行为（可测断言）

- D1 触发器 `role=button`、`aria-expanded` 跟随 Popover 开合、`aria-label` = `标题，相位标签。点击查看明细`；`onPointerDown` stopPropagation 不触发面板拖拽（老:`agent-panel-controls.tsx:233-240`）。
- D2 点击触发器开 / 关 Popover；Popover 为 Radix/antd DismissableLayer 语义，点外部与 Esc 自关闭，不另挂 window 监听。
- D3 进度条 `aria-valuenow` = 百分比整数；无读数时 valuenow 为 undefined、文案显 `—`。
- D4 轨迹链接：点击关闭 Popover 并跳转完整轨迹视图（老:`agent-panel-controls.tsx:215-228`）。
- D5 相位来源：老 `compress / compacting / stale` 由事件状态驱动（`compactionPending` / `readingStale`），`watch` 阈值 0.72；`ok` 为其余有预算读数（老:`lib/agent/context-usage.ts` `presentAgentContextUsage`）。

### 4.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 环体 conic-gradient 角度 | **已有** | `新:ui/agent-context-ring.tsx:42`；纯函数 `新:model/context-usage.ts:15-18` | ratio→角度 0..360 已测（0.25→90、0.999→360）。 |
| 七档相位纯投影 | **已有** | `新:model/context-usage.ts:25-45`；单测 `context-usage.test.ts:37-49` | 档位齐全；**阈值语义与老不同**：新按比例 0.6/0.8/0.95/1.0 分档，老 watch=0.72 且 compress/compacting/stale 为事件驱动。 |
| Token 格式化 | **已有** | `新:model/context-usage.ts:48-54`；单测 `:52-63` | M/K 折算一致；负值按绝对值。 |
| Popover 明细骨架 | **已有部分** | `新:ui/agent-context-ring.tsx:50-90` | 已用 / 预算 / 剩余 / 进度条 / 缓存命中率 / breakdown / 未测量占位。 |
| 进度条 aria | **已有部分** | `新:ui/agent-context-ring.tsx:63-69` | 有 `role=progressbar` + `aria-valuenow`；缺 `aria-label`、min/max。 |
| 环体相位配色 / 动效 | **缺失** | `新:ui/agent-context-ring.tsx:42,44` | 老 watch 琥珀、compress/compacting 红、compacting 旋转、unknown/stale 降透明度；新统一 accent 色，无相位视觉区分。 |
| 环内副文案“上下文” | **缺失** | `新:ui/agent-context-ring.tsx:44-46` | 老 meter strong + small“上下文”；新仅百分比 / `–`。 |
| Popover eyebrow / 来源标签 | **缺失** | — | 老“最近模型请求 / 上下文估算”“模型实测·最近一次模型输入 / 本地估算·不是计费 Token”；新无。 |
| 相位徽章（非 ok） | **缺失** | — | 老头部非 ok 显相位徽章；新 Popover 内无相位徽标。 |
| 压缩注记 | **缺失** | — | 老 `lastCompaction` 注记行；新类型未带该字段。 |
| 查看完整轨迹链接 | **缺失** | — | 老轨迹文本钮；新 `AgentContextTrace` 视图存在但环上无入口。 |
| 缓存命中率格式 | **不一致** | `新:ui/agent-context-ring.tsx:74` | 新整数百分比；老一位小数；无数据显“暂无数据”（新显 `–`）。 |

### 4.4 对齐落地建议

1. **相位视觉**：在 `styles.css` 登记相位语义色（watch=warning、compress/compacting=danger、idle/unknown/ok=accent）；环体 `data-phase` 属性驱动 class；compacting 旋转动画 CSS keyframes，reduced-motion 关闭；unknown/stale 降透明度。**不在组件内写裸色值**。
2. **Popover 补齐**：eyebrow 按 `tokenSource` 出“最近模型请求 / 上下文估算”；头部非 ok 显相位 Tag；底部来源行 + 缓存命中率一位小数；`lastCompaction` 注记；轨迹链接钮（文本钮，点击关 Popover → 切 trace 视图；视图切换走 conversation 动作门面）。
3. **ARIA 补齐**：进度条补 `aria-label` / `aria-valuemin=0` / `aria-valuemax=100`；触发器 `aria-expanded` 由 Popover 状态透传（当前 trigger 为裸 button，需接 Popover 开合态）。
4. **相位阈值**：本轮保留新仓库比例分档；待 B-02/B-03 事件读数到位后，再按老口径把 compress/compacting/stale 改为事件驱动；差异在 model 注释标注，不双份清单。
5. **缺口口径**：未实测时环显 `–` + “尚未测量”占位；不造假 usage。

### 4.5 需要新增 / 调整的 i18n key 与测试断言

**新增 key**：

| key | zh-CN | en-US |
| --- | --- | --- |
| `agent.ring.eyebrow.provider` | 最近模型请求 | Latest model request |
| `agent.ring.eyebrow.estimate` | 上下文估算 | Context estimate |
| `agent.ring.source.provider` | 模型实测 · 最近一次模型输入 | Model measured · latest model input |
| `agent.ring.source.estimate` | 本地估算 · 不是计费 Token | Local estimate · not billing tokens |
| `agent.ring.cache.none` | 暂无数据 | No data |
| `agent.ring.compactedNote` | 本轮已完成一次上下文压缩，下一次读数会刷新。 | Context compacted this run; the next reading refreshes. |
| `agent.ring.traceLink` | 查看完整轨迹 | View full trace |
| `agent.ring.meterSuffix` | 上下文 | context |

> 已存在：`agent.ring.aria / measured / used / budget / remaining / cacheHit / breakdown / phase.*`。

**测试断言**：
- 模型层已有：ratio 夹取、角度折算、七档相位、格式化（`context-usage.test.ts`）。
- UI 层：未实测环显 `–`、Popover 显占位文案；ratio=0.6 时 `aria-valuenow=60`、conic 角 216deg（model 层 `contextRingDeg` 覆盖）；Popover 内含已用 / 预算 / 剩余 / 进度条 / 命中率 / breakdown；compacting 相位环体带旋转 class；点轨迹链接触发视图切换回调。

---

## 5. 审批卡 AgentApprovalCard（含图片审批设置附件）

### 5.1 老实现外观规格

**卡片骨架**（老:`agent-panel-controls.tsx:306-411`；老:`agent-panel.css:1551-1825`）
- `section.canvas-agent-approval-card`：raised 表面底、圆角 xl、padding 20；无外边框。
- 头部：图标块 30×30、圆角 9、蓝色 12% 软底 + 蓝色图标；`h3` 14px / 650 / 20px 行高、弹性收缩；徽章 `.canvas-agent-approval-badge` 全圆、蓝色 10% 软底、蓝色 11px 600、padding 4/8。
- 描述段：13px / 20px、次要色，12px 上间距。
- 对象列表：grid gap 8、max-height `min(360px, 42vh)` 纵向滚动、右 padding 2；条目 `.canvas-agent-approval-item` 圆角 10、前景 3% 软底、padding 9/10、grid gap 6。
- 操作标签 `.canvas-agent-approval-operation`：圆角 5、padding 2/6、10px 700；按操作类型着色（新增=绿、修改=蓝、连接=琥珀、整理=青、生成媒体=紫，老:css:1641-1660）。
- 对象摘要：标题 600 截断省略；类型小标签圆角 4、前景 8% 底、10px；结果标题蓝色 12px；字段 / 明细 chip 组 11px、圆角 4、前景 7% 底、gap 5。
- 理由区：折叠触发链接（蓝色 12px）；展开后 TextArea 2–3 行自适应、maxLength 2000、disabled 跟随 submitting。
- 操作行：右对齐、gap 8、12px 上间距；拒绝钮透明描边；同意钮蓝色实底、白字、min-width 116、圆角 9、13px 600；hover 深蓝 + 蓝色 25% 阴影；disabled 0.6 透明度。

**图片审批设置附件**（老:`agent-image-approval-settings.tsx:36-66`）
- fieldset 整体 disabled；生成模型 ModelPicker；模型可用时挂 ImageSettingsPanel（尺寸 / 质量等）；不可用模型提示可重选；底部两行规格说明与费用提示。

### 5.2 老实现点击 / 交互行为（可测断言）

- E1 **逐项决定**：每个带 `opId` 的未决对象显“允许此项 / 跳过此项”小钮；决定后行内显“已允许 / 已跳过”，不再显按钮（老:`agent-panel-controls.tsx:360-374`）。
- E2 **主同意按钮禁用条件**：`submitting` 或**任一带 opId 的对象尚未决定**时禁用；文案随状态：提交中转圈 + “正在提交”；有 opId 对象时“执行已允许项”，否则“同意执行”（老:`agent-panel-controls.tsx:406-409`）。
- E3 **理由**：可选；折叠触发切换 `aria-expanded`；提交时仅在 trim 非空时带上理由（老:`agent-panel.tsx:765`；老:controls.tsx:388-401）。
- E4 **整体拒绝**：“暂不执行”钮提交 reject；逐项 `onDecideOp(opId, approve|reject)`；批准前先走 `prepareSubmission`（老:`agent-panel.tsx:759-775`）。
- E5 **定位业务对象**：对象标题可点按钮，`onFocusNode(nodeId)` 定位到画布对象（老:`agent-panel-controls.tsx:329-333`）。
- E6 操作标签表 `APPROVAL_OPERATION_LABELS` 把 operation 枚举翻成中文（新增节点 / 修改节点 / …，老:`agent-panel-controls.tsx:415-441`）；未知操作回落“业务操作”。

### 5.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 卡片 / 徽章 / 标题 | **已有雏形** | `新:ui/agent-approval-card.tsx:64-71` | 用 warning-soft 底色 + warning 徽章；老为 raised 底 + 蓝色徽章 / 图标块。 |
| 对象清单逐项允许 / 跳过 | **已有** | `新:ui/agent-approval-card.tsx:36-55,75-83` | 每行 allow/skip 钮 + 状态 Tag（pending/allow/skip）。 |
| 理由 textarea maxLength=2000 | **已有** | `新:ui/agent-approval-card.tsx:15,88-95` | 长度限制一致；理由常显，老为折叠。 |
| 主按钮文案切换 | **已有部分** | `新:ui/agent-approval-card.tsx:61,105-107` | 有决定项时“执行已允许项”，否则“同意”；缺“正在提交”态。 |
| 主按钮禁用条件 | **不一致** | `新:ui/agent-approval-card.tsx:105` | 新仅 `!connected` 禁用；老还要求所有 opId 对象已决定。 |
| 逐项决定后行内态 | **已有** | `新:ui/agent-approval-card.tsx:38-44` | Tag 展示已允许 / 已跳过。 |
| 操作类型标签 / 着色 | **缺失** | — | 老 operation 枚举标签 + 彩色 chip；新对象行无操作类型。 |
| 定位业务对象钮 | **缺失** | — | 老 `onFocusNode` 跳转；新无 focus 端口。 |
| 字段 / 明细 / 结果标题 | **缺失** | — | 老 fields / details / resultTitle 展示；新类型 `ApprovalObject` 仅 label/decision。 |
| 描述段 | **缺失** | — | 老“批准后才会执行本次业务写入。”；新无描述行。 |
| 理由折叠 | **不一致** | `新:ui/agent-approval-card.tsx:86-96` | 常显；老为“填写拒绝理由（可选）”链接折叠。 |
| 提交中 spinner / 禁用 | **缺失** | — | 老 `submitting` 态转圈 + 禁用全部；新 `connected` 单一开关。 |
| 图片审批设置附件 | **缺失** | — | 老 generate_media 审批可改模型 / 尺寸 / 质量；新无 accessory 插槽。 |
| 操作标签纯映射 | **缺失** | — | 老 `approvalOperationLabel` 枚举表；新 model 层无对应纯函数。 |

### 5.4 对齐落地建议

1. **主按钮禁用口径**：`disabled = !connected || submitting || objects.some(o => o.opId && o.decision === 'pending')`；纯判定可进 model（`approvalCanApprove(objects)`）并单测。
2. **理由折叠**：补 toggle 链接 + `aria-expanded`；展开才渲染 textarea；理由 trim 非空才随决定提交。
3. **对象行信息补全**：`ApprovalObject` 增补 `operation? / nodeTypeLabel? / fields? / details? / resultTitle?`（纯类型，缺口态为空）；操作标签映射做成 model 纯函数，文案 key 进 messages；定位钮经端口回调（`onFocusNode` 由 `app/` 注入），agent 域不直连 canvas。
4. **卡片视觉**：对齐 token 体系——图标块用 `info-soft` 底 + `text-info`（老蓝色语义）；徽章同色系；对象行 `bg-sunken`；拒绝钮 outline、同意钮 default；不在组件内写蓝色 / 绿色裸值。
5. **图片审批附件**：预留 `accessory` 插槽（props 传入 ReactNode / 声明数据），本轮不渲染；generate_media 规格修改依赖 B-03/B-05，保持占位。
6. **缺口口径**：审批合同 B-06 未接时，卡片仅示例 / 空态展示，所有操作 disabled + “审批服务未就绪”文案（已有 `agent.approval.disabled`）。

### 5.5 需要新增 / 调整的 i18n key 与测试断言

**新增 key**：

| key | zh-CN | en-US |
| --- | --- | --- |
| `agent.approval.description` | 批准后才会执行本次业务写入。 | Business writes run only after approval. |
| `agent.approval.allowItem` | 允许此项 | Allow this item |
| `agent.approval.skipItem` | 跳过此项 | Skip this item |
| `agent.approval.decided.allow` | 已允许 | Allowed |
| `agent.approval.decided.skip` | 已跳过 | Skipped |
| `agent.approval.reasonToggle.show` | 填写拒绝理由（可选） | Add rejection reason (optional) |
| `agent.approval.reasonToggle.hide` | 收起拒绝理由 | Hide rejection reason |
| `agent.approval.submitting` | 正在提交 | Submitting |
| `agent.approval.focusNode` | 定位到业务对象 | Locate business object |
| `agent.approval.op.unknown` | 业务操作 | Business action |

> 操作枚举标签建议按 `agent.approval.op.<operation>` 展开（`add_node / update_node / delete_node / duplicate_node / connect_nodes / delete_connection / update_connection / set_parent / replace_text / reorder_nodes / reorder_rows / arrange_nodes / generate_media / create_storyboard / edit_storyboard / edit_drawing / bind_asset / create_character / plan_step / director_read / director_preview`），zh 对齐老 `APPROVAL_OPERATION_LABELS`，en 给对等英文短语；未知 op 回落 `agent.approval.op.unknown`。

**测试断言**：
- 模型层：`approvalCanApprove`——存在 pending opId 对象时 false；全部决定 / 无 opId 时 true。
- UI 层：pending 对象行显允许 / 跳过钮；决定后显状态 Tag；任一未决时主同意钮 disabled；全部决定后文案切“执行已允许项”；理由 textarea `maxLength=2000`；理由折叠 toggle `aria-expanded` 同步；`!connected` 时全部操作 disabled 并显缺口文案；submitting 态按钮禁用 + 转圈。

---

## 6. 跨组件接线与面板级交互补充

### 6.1 老面板接线要点（对齐时参考，不在本轮实现）

- **停止本轮**：`running = runRunning(state.run)`；`onStop` 仅在有 run id 且运行中传入；`stopping` 态防重入；失败 `message.error`（老:`agent-panel.tsx:736-746,1002-1003`）。
- **发送提交**：`submitPrompt` 前置校验 controller / 非空 / sending / busy / ready / 能力 configured；技能提及解析并入 skillIds；幂等键 `createClientUUID()`；adapter `buildRequest` 翻译选择形状；模式 = 指定模式 / oppositeMode 取反 / 默认；运行中强制带 mode（老:`agent-panel.tsx:603-666`）。
- **附件阻塞发送**：附件 uploading/pending 或 bindings `attachmentBlockReason` 存在时 `blockReason` 阻塞（老:`agent-panel.tsx:987`）。
- **面板开合快捷键**：`Ctrl/⌘+J` 打开面板（老:`agent-panel-host.tsx:60-69`）；新仓库快捷键归属待 `app/` 装配，feature 内不挂全局监听。
- **插话状态标签**：`sent 插话·等待送达 / delivered 插话已送达 / undelivered 插话未送达 / withdrawn 插话已撤回`（老:`agent-chat-ui.tsx:1103-1110`）；属消息气泡展示，不在本批 composer/controls 对齐范围。

### 6.2 新仓库接线现状核对

- 发送动作门面 `新:hooks/use-agent-conversation.ts:100-121`：connected + 非空才提交，构造 `AgentSelection` → adapter `buildRequest` → `transport.sendMessage`；失败 catch 空转（端口未接时本就 disabled）。
- 审批决定 `新:hooks/use-agent-conversation.ts:136-144`：connected + 快照存在才调 `decideApproval`。
- 数据装载 `新:hooks/use-agent-data.ts:35-68`：openSession / listModels / listSkills / listSessions 缺口回退空数组，不造伪数据。
- 门面导出 `新:features/agent/index.ts:6-105`：仅窄接口；跨域只走门面边 / 端口边。

### 6.3 守卫与施工提醒

- 新增浮层一律 `useDismissOnOutside`；Radix Popover/Select/Dropdown 自带 DismissableLayer，**禁止**二次挂监听（§7.11；`popover.tsx:16-23` 注释口径）。
- 文案 key 新增后跑 `node scripts/gen-i18n.mjs` 刷新注册表；两语言 key 集合必须一致，裸 key / 模块级 `translate()` / 硬编码 CJK 由 `guard.mjs` 判红。
- 纯计算（发送规则、队列操作、相位 / 角度 / 格式化、审批可提交判定、操作标签映射）落 `model/`；事件监听 / 端口编排落 `hooks/`；JSX 只消费 props 与 hook 动作。
- 本批不接 B-02~B-06 链路：所有服务端态入口保持 disabled + 占位文案；测试只断言本地可验证行为，不把未接通项写成“已通过”。

---

## 7. 证据索引（老 → 新对照）

| 主题 | 老证据 | 新证据 |
| --- | --- | --- |
| 输入器外壳 / 高度 / 把手 | `老:components/agent/agent-composer.tsx:50-56,354-400,516-540`；`老:agent-panel.css:3057-3128` | `新:features/agent/ui/agent-composer.tsx:79-128`；`新:hooks/use-agent-composer-height.ts:8-34` |
| 发送语义 / 按钮状态 | `老:agent-composer.tsx:334-351,613-637,717-744`；`老:agent-prompt-editor.tsx:27-35` | `新:model/send-mode.ts:21-38`；`新:ui/agent-composer.tsx:55-69,160-168`；`新:model/send-mode.test.ts` |
| 候选浮层 | `老:agent-composer.tsx:402-445,639-660` | `新:ui/agent-composer.tsx:36-53,91-111` |
| 附件 / 粘贴 / 拖拽 | `老:agent-composer.tsx:449-498,542-611,665-677`；`老:agent-panel.tsx:473-532` | 缺口（无对应实现）；类型 `新:model/types.ts:103-108` |
| 队列 | `老:agent-message-queue.tsx:16-127`；`老:agent-message-queue.css:19-137`；`老:agent-panel.tsx:852-873` | `新:ui/agent-message-queue.tsx:35-81`；`新:model/queue.ts:8-69`；`新:model/queue.test.ts` |
| 控件行 / 权限 | `老:agent-panel-controls.tsx:15-38,75-125` | `新:ui/agent-controls.tsx:47-145` |
| 推理滑杆 | `老:components/thinking-level-slider.tsx:13-100`；`老:thinking-level-slider.css:8-159` | `新:ui/agent-controls.tsx:21-25,73-86`（Segmented 替代） |
| 预算环 | `老:agent-panel-controls.tsx:127-156,159-258`；`老:agent-panel.css:219-332`；`老:lib/agent/context-usage.ts` | `新:ui/agent-context-ring.tsx:18-94`；`新:model/context-usage.ts:9-75`；`新:model/context-usage.test.ts` |
| 审批卡 | `老:agent-panel-controls.tsx:260-413`；`老:agent-panel.css:1551-1825`；`老:agent-panel.tsx:759-775` | `新:ui/agent-approval-card.tsx:57-111` |
| 图片审批附件 | `老:agent-image-approval-settings.tsx:11-68`；`老:lib/agent/agent-media-approval.ts` | 缺口（无 accessory 插槽） |
| 发送方式持久化 | `老:agent-panel.tsx:378-396,566-599`；`老:agent-message-queue.tsx:6-14` | `新:hooks/use-agent-conversation.ts:84,131`；本地态，无持久化端口 |
| 面板配置开关 | `老:services/agent/panel-config.ts:1-30` | `新:model/panel-config.ts:42-76`；`新:model/types.ts:24-31` |
| 端口 / 缺口回退 | — | `新:api/ports.ts:51-81`；`新:api/unavailable-ports.ts:13-60` |
