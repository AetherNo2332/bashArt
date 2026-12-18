# 02 · Agent 面板对话消息区：老项目 → 新项目 对齐规格

> 侦察日期：2026-12-17。只读声明：未修改 `open-ai-canvas-pr3` 与 `bashArt-greenfield` 任何源码；未 install / build / 跑测试 / git 操作。
> 证据口径：`file:line` 供追溯，符号名优先。色值一律翻译为语义意图（主文字 / 次级 / 弱化 / 浮层底 / 描边 / 危险 / 警告 / 成功 / 强调），不整段贴 CSS。
> 后端缺口标注：B-02（事件流/订阅）、B-03（模型目录/能力探测）、B-04（任务/队列提交）、B-05（skills/tools 执行）、B-06（agent module + 会话/审批/运行合同）。本规格只覆盖 **UI 外壳 + 本地可验证交互**（示例态 / 空态 / 本地消息），不接真实会话；凡依赖服务端状态的能力（真实流式、审批、队列、历史、轨迹）只做 disabled 占位。

---

## 0. 对照基线与语义 token 映射

### 0.1 老实现消息类型（`lib/agent/chat-types.ts:47-78`）

| 角色/分型 | 判据 | 落点 |
| --- | --- | --- |
| `user` | 气泡右对齐、反色底 | `agent-chat-ui.tsx:293-298` |
| `assistant` | 正文左对齐、Markdown 渲染 | `agent-chat-ui.tsx:304-312` |
| `system` | 旁注弱化行 + 时间线图标 | `agent-chat-ui.tsx:273-281` |
| `tool` | 待确认卡 / 工具卡 | `agent-chat-ui.tsx:283-290` |
| `error` | 错误卡（warning / error 双档） | `agent-chat-ui.tsx:291` |
| 推理 | `reasoning === true` → 思考折叠组 | `agent-chat-ui.tsx:265-267` |
| 上下文压缩 | `detail.eventType === "context_compaction"` | `agent-chat-ui.tsx:268-270` |
| 记忆更新 | `memoryUpdate` | `agent-chat-ui.tsx:271` |

### 0.2 老 → 新语义 token 映射（新仓库 `web/src/styles.css:143-203, 340-434`）

| 老语义 | 老来源（CSS/主题） | 新 Tailwind 语义类 |
| --- | --- | --- |
| 主文字 | `theme.node.text` | `text-fg` |
| 次级文字 | `theme.node.muted` | `text-muted` |
| 弱化文字 | `--agent-caption` / `--agent-ink 40%` | `text-faint` |
| 浅浮层底 | `--agent-surface-soft` | `bg-sunken` |
| 悬停浅底 | `--agent-surface-hover` | `bg-line-subtle` |
| 容器浮层底 | `--agent-surface-raised` / `background` | `bg-surface` |
| 描边 | `color-mix(foreground 9%)` | `border-line-subtle` |
| 危险 | `--palette-status-error` | `text-danger` / `bg-danger-soft` / `border-danger-soft` |
| 警告 | `--palette-status-warning` | `text-warning` / `bg-warning-soft` / `border-warning-soft` |
| 成功 | `--palette-status-success` | `text-success` / `bg-success-soft` |
| 强调 | `theme.accent.primary` | `text-accent` / `bg-accent-soft` |
| 圆角 | `--agent-radius-surface` / `--button-radius` / `--card-radius` | `rounded-2xl` / `rounded-md` / `rounded-lg`（`--r-2xl/--r-md/--r-lg`） |
| 字号层级 | `--fs-title/heading/body/ui/caption/label` | `text-title/heading/body/ui/caption/label` |
| 动效时长 | `--motion-instant/fast/state` | `duration-[var(--motion-dur-instant|fast|base)]` + `ease-out-soft` |

> 纪律：新组件内禁出现 hex / rgb / hsl 字面色值、Tailwind 调色板类（`zinc-500` 等）、裸 `px` 字号与内联 `fontSize`；CJK 字面量只进 `features/agent/messages/zh-CN.ts` / `en-US.ts`，key 同步注册表；JSX 内禁全局监听 / IO / `create(`；监听进 hooks、纯计算进 model、ui 不得 import 兄弟 model 写函数；图标只用 `lucide-react`；动效只用 CSS / `motion`。

---

## 1. 消息列表骨架与气泡（User / Assistant / System / Error 容器）

### 1.1 老实现外观规格

- **列表容器**：纵向滚动区 `div.agent-conversation`，内边距 `--space-3 --space-5 --space-5`，`scroll-padding-block: --space-5`（`agent-panel.css:514-517`）；消息列 `div.agent-conversation-messages`，`max-width: 60ch`、水平居中、`min-width: 0`（`agent-panel.css:519-526`）；相邻消息段间距 `margin-top: --space-4`（`agent-panel.css:532-534`）。
- **用户气泡**：行 `flex flex-col gap-1 items-end`，`data-agent-enter="user"`（`agent-chat-ui.tsx:293`）；气泡 `max-w-[82%] px-4 py-3`，圆角 `var(--agent-radius-surface) var(--agent-radius-surface) var(--space-2) var(--agent-radius-surface)`（左下圆角收窄），底为前景色低透明度混色（老 `--agent-message-user`，`agent-panel.css:547-550`），文字主色；正文 `text-sm leading-6`、左对齐（`agent-chat-ui.tsx:295-296`）。
- **助手正文**：行 `items-stretch`；正文 `max-w-full flex-1`，无独立卡片边框/底色，`overflow-wrap: anywhere`（`agent-panel.css:528-530`）；流式态加 `is-streaming`，`aria-busy`（`agent-chat-ui.tsx:295-298`）。
- **系统行**：`flex items-start gap-2 text-xs`，整行 `opacity: 0.78` 旁注弱化（`agent-chat-ui.tsx:274`；`agent-panel.css:543-545`）；左侧 20px 宽时间线标记圆块（`agent-chat-ui.tsx:275`；`.agent-timeline-marker` `agent-panel.css:1369-1375`），右侧 `min-w-0 flex-1 py-0.5 leading-5` 次级文字；`meta` 以 `ml-2 opacity-60` 弱字段追加（`agent-chat-ui.tsx:278`）。
- **错误行容器**：见 §5。
- **流式态视觉**：助手流式正文末尾 caret 闪烁（`.is-streaming .ai-message-markdown-streaming::after`，`animation: agent-chat-caret calc(motion-state*5) steps(1,end) infinite`，`agent-panel.css:2742-2744`）；简易版面板在正文前挂 `size-1.5 animate-pulse` 圆点（`agent-panel.tsx:188`）。
- **入场动画**：新消息 / 状态行 / 错误卡 `data-agent-enter` → `agent-chat-rise`（opacity 0→1、translateY 6px→0）；用户发言 `data-agent-enter="user"` → `agent-chat-slide-in`（translateX 8px→0）；缓动 `[0.16,1,0.3,1]`，时长取皮肤 `motionNormal`（`agent-panel.css:2716-2722`；keyframes `agent-chat-rise/slide-in` `agent-panel.css:2746-2766`）。`prefers-reduced-motion: reduce` 下全部动画关闭（`agent-panel.css:2796-2819`）。
- **插话标签**：助手气泡正文前可挂 `agent-interjection-tag`（`inline-flex`、`1px --space-2` 内边距、`--button-radius`、前景 10% 底、弱化字、`fs-label`）；`undelivered` 改危险色底/字；`withdrawn` 加删除线（`agent-chat-ui.tsx:299-303`；`agent-panel.css:674-693`）。四态文案：`sent` 插话 · 等待送达 / `delivered` 插话已送达 / `undelivered` 插话未送达 / `withdrawn` 插话已撤回（`agent-chat-ui.tsx:1105-1110`）。
- **meta 弱字段行**：正文下方 `mt-1 text-[var(--fs-label)] opacity-45` 次级文字（`agent-chat-ui.tsx:321`）。

### 1.2 老实现点击 / 键盘 / 交互行为（可测断言）

- A1 用户消息与助手消息在非流式且有正文时，消息下方出现复制按钮（`agent-chat-ui.tsx:323`）；其余行不出现。
- A2 助手流式期间：容器 `aria-busy="true"`；末尾 caret 持续闪烁；流式结束后 caret 消失。
- A3 新消息挂载即入场动画（rise；user 为 slide-in）；`prefers-reduced-motion` 下动画不执行。
- A4 系统行纯展示，无点击态；`meta` 不参与交互。
- A5 插话标签为纯展示徽标，无按钮行为；`withdrawn` 文案带删除线。
- **纯前端可独立对齐**：A1–A5 全部（复制按钮内部见 §12；流式态可用本地示例消息 + `isStreaming` 标志模拟，不接 SSE）。

### 1.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| user / assistant / system / error 分型渲染 | 已有 | `features/agent/ui/agent-message-list.tsx:70-120` | 四分支齐全。 |
| 列表滚动容器 | 已有 | `agent-message-list.tsx:144` | `flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-3 py-3`。 |
| 用户气泡反色底 + 右对齐 | 已有（口径不一致） | `agent-message-list.tsx:72-79` | 新 `max-w-[88%] px-3 py-2 bg-accent text-accent-fg`；老 `max-w-[82%] px-4 py-3`、左下圆角收窄。最大宽度与内边距口径需对齐。 |
| 助手正文无卡片底 | 不一致 | `agent-message-list.tsx:103` | 新助手整体包 `rounded-2xl border border-line-subtle bg-surface` 卡片；老助手正文透明底、不撑卡片。 |
| 消息列 60ch 居中 | 缺失 | — | 老 `max-width: 60ch`（`agent-panel.css:519-526`）；新无宽度约束。 |
| 段间距口径 | 不一致 | `agent-message-list.tsx:144` | 老相邻段 `--space-4`；新 `gap-3`。 |
| 系统行时间线图标 + 0.78 弱化 | 缺失 | `agent-message-list.tsx:93-98` | 新仅 `flex justify-center text-caption text-faint` 一行，无图标块、无左列。 |
| 流式圆点 / caret / `aria-busy` | 缺失 | `model/types.ts:131-141` | `AgentMessage` 无 `streaming` / `busy` 字段；UI 无脉冲点、无 caret、无 `aria-busy`。 |
| 入场动画（rise / slide-in） | 缺失 | — | 新消息无 `data-agent-enter` 与 keyframes。 |
| 插话状态标签 | 缺失 | `model/types.ts:131-141` | 类型无 `interjection`；UI 无徽标。 |
| meta 弱字段行 | 缺失 | `model/types.ts:131-141` | 类型无 `meta`。 |
| 自动滚到底部 | 缺失（老源码亦未见显式跟随逻辑） | — | 老面板滚动区为 `overflow-y-auto`（`agent-panel.tsx:918-920`），未检索到 `scrollIntoView` / 末尾跟随 effect；新同样缺失。可作为可选对齐项，见 §1.4。 |

### 1.4 对齐落地建议

- 用户气泡：采用 `max-w-[82%] px-4 py-3`，圆角 `rounded-2xl` 但左下用更小圆角（对齐老 `--space-2` 收窄），底 `bg-accent`、字 `text-accent-fg`；行容器 `justify-end`。
- 助手正文：去掉整段卡片边框与底色，正文 `max-w-full flex-1`、`[overflow-wrap:anywhere]`；思考组 / 工具卡 / 附件各自保留自己的浅底容器，不再共用一张大卡片。
- 消息列：加 `mx-auto max-w-[60ch] min-w-0`；段间距统一为 `space-y-4`（或沿用 `gap-4`）。
- 系统行：左列 20px 时间线圆块（`grid size-5 place-items-center rounded-full bg-sunken text-muted`，图标 `size-3`），右侧 `min-w-0 flex-1 leading-5 text-muted`，整行弱化；`meta` 以 `ml-2 opacity-60 text-label` 追加。
- 流式态（本地示例可验证）：`AgentMessage` 增加 `streaming?: boolean` 字段；流式容器 `aria-busy`；末尾挂 caret 闪烁（CSS keyframes 进 `styles.css` 或 feature 共置样式，遵守 reduced-motion 全局关闭）。
- 入场动画：列表项挂 `data-agent-enter`（user 为 `"user"`），复用 `agent-chat-rise` / `agent-chat-slide-in` 两个 keyframes，缓动 `ease-out-soft`；reduced-motion 已由 `styles.css:561-569` 全局兜底。
- 自动跟随（可选，纯前端）：在 hooks 层持有滚动容器 ref，末尾消息到达时若用户未上翻（距底阈值内）则 `scrollTo({ top: scrollHeight })`；用户上翻后不强制拉回。不进 ui 组件。
- 插话标签 / meta：类型补齐 `interjection?` 与 `meta?`；文案走 messages（key 见 §14）。

### 1.5 需要新增 / 调整的测试断言

- 渲染一条 user 消息：气泡容器 `justify-end`、底为强调色、文字反色；宽度口径与新规格一致。
- 渲染一条 assistant 消息：正文容器无 `border`、无独立 `bg-surface`；列宽受 60ch 约束。
- 渲染一条 system 消息：左侧存在时间线图标块，右侧文字为次级色；`meta` 弱字段可见。
- 本地示例流式消息：容器 `aria-busy="true"`；末尾 caret 元素存在；流式结束后 caret 移除。
- 新消息挂载触发入场动画（断言 `data-agent-enter` 属性存在）；reduced-motion 下动画时长为 0。

---

## 2. 思考过程折叠组（ReasoningFeed / ReasoningGroup）

### 2.1 老实现外观规格

- **折叠行**：`button.agent-activity-row`，`flex items-center gap-8px`，`min-height: 30px`，内边距 `5px 6px`，圆角 `--menu-radius`，透明底；字号 `--fs-caption`、行高 18px，文字弱化（`agent-chat-ui.tsx:567-575`；`agent-panel.css:2885-2908`）。
- **图标块**：20px 网格圆角块，浅底（tone 13% 混色）+ 1px 内描边，图标取 tone 80% 混主色；思考图标为一大一小两颗四角星 `AgentThinkGlyph`（`agent-chat-ui.tsx:568-570`；`agent-panel.css:2923-2935`；`agent-activity-icons.tsx:25-32`）。
- **标题**：流式为「正在思考」，非流式为「思考过程」；字重 500、主色 84%（`agent-chat-ui.tsx:571`；`agent-panel.css:2948-2953`）。
- **预览行**：折叠态在标题后挂单行预览，取本段最新一条非空首行（剥除 `#>*-_` / `**` / 反引号），超 160 字截断加「…」（`agent-chat-ui.tsx:541-550, 572`）；展开态预览隐藏（`agent-panel.css:3016-3018`）。
- **段数徽标**：非流式且段数 >1 时，右侧挂 `N 段` chip（`agent-chat-ui.tsx:564, 573`）；chip 为前景 6% 底、弱化字、`fs-label`、tabular-nums、`line-height: 16px`（`agent-panel.css:2963-2972`）。
- **箭头**：12px chevron，弱化 40%；展开态旋转 90°（`agent-chat-ui.tsx:574`；`agent-panel.css:2974-2988`）。
- **展开内容**：`AgentFeedDisclosure`，外层 `overflow: hidden`；展开时 `motion.div` height 0→auto、opacity 0→1，退出反向；时长取皮肤 `motionNormal`，reduced-motion 为 0（`agent-chat-ui.tsx:586-607`）。内容区 `agent-activity-body`，左缩进 28px，顶部一根 1px 细导线（图标块中线）（`agent-panel.css:2996-3012`）；思考正文 `12px / 1.75`、弱化 54%、`pre-wrap`（`agent-panel.css:1519-1526`）；旧版内容区限高 `max-height: min(180px, 24vh)`、纵向滚动（`agent-panel.css:1508-1517`）。
- **流式 live 态**：段内任一条 `streaming` 即为 live；标题「正在思考」；图标块外圈呼吸动画 `agent-activity-breathe` 1.8s（opacity 0→1、scale 0.86→1）（`agent-chat-ui.tsx:558, 566`；`agent-panel.css:2938-2946, 3035-3045`）；旧版另有状态圆点 `agent-reasoning-status-dot` 1.5s pulse（`agent-panel.css:1479-1486, 1528-1531`）。
- **空文案**：流式无文本时「正在整理思路…」；非流式无文本时「暂无可展示的推理摘要」（`agent-chat-ui.tsx:578`）。
- **无障碍**：`aria-expanded` 切换；`aria-controls={contentId}`；展开内容 `role="region"` + `aria-label="思考过程"`；按钮 `aria-label` 含「展开/收起 思考过程」（`agent-chat-ui.tsx:567, 576-580, 595-596`）。

### 2.2 老实现点击 / 键盘 / 交互行为（可测断言）

- B1 点击折叠行 → 展开态切换：`aria-expanded` `false→true`，内容区可见；再次点击收起。
- B2 展开状态保存在组件本地；新一轮流式消息到达不重置用户已展开/收起的状态（`agent-chat-ui.tsx:556` `useState`；段切分 key 取首条消息 id，`agent-operation-feed.ts:110-137`）。
- B3 折叠态显示预览行；展开态预览行隐藏。
- B4 live 段：标题为「正在思考」，图标外圈呼吸动画播放；reduced-motion 下呼吸动画关闭。
- B5 键盘可达：按钮可 Tab 聚焦，`focus-visible` 2px 描边（`agent-panel.css:2918-2921`）；Enter/Space 触发切换。
- **纯前端可独立对齐**：B1–B5 全部（本地示例 reasoning 条目即可验证；live 态用 `streaming` 标志模拟）。

### 2.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 折叠行按钮 + `aria-expanded` | 已有 | `features/agent/ui/agent-reasoning-group.tsx:19-27` | 可切换展开。 |
| 展开正文 | 已有 | `agent-reasoning-group.tsx:28-30` | 文本 `text-caption leading-[var(--lh-body)] text-muted`。 |
| 预览行（首行 160 字截断） | 缺失 | — | 新无预览、无摘要截取纯函数。 |
| 段数徽标 | 缺失 | `model/types.ts:112-115` | `ReasoningEntry` 单条；无段数聚合。 |
| chevron 旋转 | 缺失 | `agent-reasoning-group.tsx:25` | 新仅 `Brain` 图标，无箭头。 |
| 展开/收起动画 | 缺失 | — | 新条件渲染，无 height/opacity 过渡。 |
| live 态标题 + 呼吸动画 | 缺失 | `model/types.ts:112-115` | 无 `streaming` 标志；无呼吸外圈。 |
| 内容区限高滚动 | 缺失 | — | 新展开文本无 `max-height` 约束。 |
| 空文案两态 | 缺失 | — | 无「正在整理思路…」/「暂无可展示的推理摘要」。 |
| 无障碍 `aria-controls` / `role=region` / 按钮 aria-label | 缺失 | `agent-reasoning-group.tsx:21` | 仅 `aria-expanded`。 |

### 2.4 对齐落地建议

- 行几何：20px 图标块 + 标题 + 预览 + 段数 chip + 12px chevron，全部走 §0.2 语义类；图标保留 `Brain` 或换用思考四角星（`lucide-react` 无对应内建时可保留 Brain）。
- 预览纯函数进 `model/`（如 `reasoningPreview(entries): string`）：取最新非空首行、剥 markdown 标记、160 字截断；ui 只读结果。
- 展开动画：沿用老 `AgentFeedDisclosure` 形状——`overflow-hidden` 容器 + `motion.div` height 0→auto / opacity，时长 `--motion-dur-base`、`ease-out-soft`；reduced-motion 时长 0。
- live 态：`ReasoningEntry` / 消息级补 `streaming?: boolean`；标题切「正在思考」；图标外圈呼吸 keyframes 进样式层，遵守 reduced-motion。
- 内容区限高 `max-h-[min(180px,24vh)] overflow-y-auto`；空文案两态走 messages。
- 无障碍：补 `aria-controls`、`role="region"`、按钮 `aria-label`（展开/收起 + 标题）。

### 2.5 需要新增 / 调整的测试断言

- 点击折叠行：`aria-expanded` 由 `false` 变 `true`，正文区域可见；再次点击收回。
- 折叠态：存在预览文本；展开态：预览文本隐藏。
- 多段推理：段数 chip 显示 `N 段`。
- live 条目：标题为「正在思考」；非 live 为「思考过程」。
- 展开状态不被新增推理条目重置（本地 state 保持）。
- 聚焦按钮有 `focus-visible` 描边；Enter 触发切换。

---

## 3. 工具卡（ToolCard / PendingToolCard）

### 3.1 老实现外观规格

**普通工具卡 `AgentToolCard`**（`agent-chat-ui.tsx:819-926`）

- 行：`flex min-w-0 flex-1 items-start gap-2.5`，`text-xs leading-5`，透明底；无节点明细的纯读/操作行降为 `min-height: 28px`、无背景（`agent-panel.css:881-890, 923-929`）。
- **状态图标列**：左侧 16px 状态块，颜色按状态取语义色；图标四态——已完成 `CheckCircle2`（成功绿）、失败 `XCircle`（危险红）、未生效 `CircleAlert`（警告黄）、拒绝执行 `XCircle`（危险红）、处理中 `CircleDot`（弱化灰）（`agent-chat-ui.tsx:868-870, 1307-1317`）。
- **头部行**：`flex flex-wrap items-center gap-6px line-height:18px`，三段：类别 chip / 摘要 / 状态标签（`agent-chat-ui.tsx:872-883`；`agent-panel.css:951-958`）。
- **类别 chip**：`inline-flex gap-5px`，浅底（tone 9% 混色）、内边距 `2px 5px`，圆角 5px；字 10px / 700 / 15px 行高，前景 68%（`agent-panel.css:960-974`）。类别由工具契约判定：`vision` 查看画面 / `read` 读取清单·读取信息 / `create` 创建节点 / `operate` 修改画布 / `other` 其他操作（`lib/agent/agent-tool-presentation.ts:225-270`）；类别图标 16px 网格、1.5 线宽：清单 2×2 网格、文档折角、眼睛、加号方块、笔尖、滑杆、回转箭头（`agent-activity-icons.tsx:35-105, 120-127`）。
- **摘要**：`min-w-0 flex-1 180px` 起，省略号单行；主色 82%（`agent-panel.css:984-991`）。文案由 `friendlyAgentToolSummary` 按工具名 + 回执 + 待执行态生成（`agent-tool-presentation.ts:293-329`）。
- **状态标签**：10px / 600 / 15px 行高，语义色；已完成不重复显示标签（`agent-chat-ui.tsx:878-882`；`agent-panel.css:976-982, 1352-1355`）。
- **节点定位操作链接**：摘要下纵向链接列表 `gap-4px mt-8px`；链接按钮浅底圆角 8px、内边距 `--space-2 --space-3`、11px / 17px、主色 88%；hover 底加深 + 主字色；无 `onFocusNode` 时 `disabled`（`agent-chat-ui.tsx:884-898`；`agent-panel.css:993-1030`）。
- **清单节点折叠**：画布清单读取（`canvas_get_state`）默认只露 1 个节点链接，其余折叠；「另有 N 个节点只是清单（未查看画面），展开查看」/「收起其余 N 个节点」文本按钮，`aria-expanded` 切换（`agent-chat-ui.tsx:841-843, 899-903`；`agent-panel.css:1032-1048`）。
- **错误详情**：失败时摘要下补一段弱化错误文本；超 180 字收进 `<details>`「查看完整错误详情」（`agent-chat-ui.tsx:906-915`）；回执含 `taskId` 时补「任务 ID：…」弱化行（`agent-chat-ui.tsx:917-920`）。
- **自动纠正分组**：回执含重试记录时，整卡退化为 `<details>` 分组行：摘要「自动纠正记录 · 已恢复」或「自动纠正记录 · N/M 次尝试未通过」，展开后有序列表逐条「第 N 次：…」（`agent-chat-ui.tsx:849-865`；重试标签 `agent-tool-presentation.ts:364-368`）。

**待确认卡 `AgentPendingToolCard`**（`agent-chat-ui.tsx:724-790`）

- 容器：`agent-status-message flex items-start gap-2`；卡片 `min-w-0 flex-1 rounded-lg border py-2 pl-3 pr-3`，边框/底为警告色 22% / 5% 混色（`agent-chat-ui.tsx:730-733`）。
- 头部：`flex flex-wrap items-center gap-2 text-[13px] font-semibold leading-5`，标题「需要你的确认」+ 警告色胶囊「等待确认」（警告 10% 底、`fs-label`、500）；下方摘要 `text-xs leading-5`（`agent-chat-ui.tsx:736-747`）。
- **影响度量**：4 列网格（操作 / 涉及节点 / 删除 / 生成），label 弱化 `fs-tiny`，数值 `text-sm font-semibold tabular-nums`；删除/生成 >0 时数值转警告色（`agent-chat-ui.tsx:750-757, 792-803`）。
- **影响条目**：圆点 + 弱化文本列表 `space-y-1.5 text-xs leading-5`（`agent-chat-ui.tsx:758-767`）；警告横幅浅琥珀底、弱化字（`agent-chat-ui.tsx:768`）。
- **操作按钮**：`mt-2 flex gap-2`；左侧危险按钮「暂不执行」（`XCircle`），右侧成功描边按钮「确认执行」（`CheckCircle2`，成功色 42% 边框 / 成功色字 / 透明底）（`agent-chat-ui.tsx:771-786`）。

### 3.2 老实现点击 / 键盘 / 交互行为（可测断言）

- C1 节点定位链接：点击 → 调 `onFocusNode(nodeId)`；无注入定位端口时按钮 `disabled`，不可点。
- C2 清单折叠：点击「另有 N 个节点…展开查看」→ `aria-expanded=true`，其余节点链接展开；按钮文案切「收起其余 N 个节点」；再次点击收回。
- C3 错误详情：错误文本超 180 字时存在 `<details>`，默认收起；展开后显示完整错误文本。
- C4 自动纠正分组：折叠行显示纠正状态；展开后逐条尝试记录可见。
- C5 待确认卡：点击「暂不执行」→ `onReject`；点击「确认执行」→ `onApprove`；两按钮在无回调时不渲染。
- C6 所有链接/按钮 `focus-visible` 2px 描边；键盘可达。
- **纯前端可独立对齐**：C1–C6 全部（定位回调由 app 注入示例 stub；审批两按钮本地可点，不接后端合同）。

### 3.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 工具行：图标 + 工具名 + 摘要 + 状态 Tag | 已有 | `features/agent/ui/agent-tool-card.tsx:26-36` | 三态 `running/done/failed` → `info/success/danger`。 |
| 类别 chip + 类别图标 | 缺失 | `agent-tool-card.tsx:27` | 新统一 `Wrench`；无类别判定纯函数、无类别 chip。 |
| 状态四/五态标签（未生效/拒绝执行/处理中） | 缺失 | `model/types.ts:117-122` | `ToolCallEntry.status` 仅 `running/done/failed`；无 noop/rejected/pending 标签。 |
| 摘要文案纯函数 | 缺失 | — | 新直接展示 `call.toolName` + `call.summary`；无按工具契约生成摘要的投影层。 |
| 节点定位操作链接 | 缺失 | — | 无链接列表、无定位回调端口。 |
| 清单节点折叠 | 缺失 | — | 无「另有 N 个节点」展开/收起。 |
| 错误折叠详情 / 任务 ID 行 | 缺失 | — | 无 details、无 taskId 展示。 |
| 自动纠正分组 | 缺失 | — | 无重试记录分组 details。 |
| 待确认卡（影响度量 + 双按钮） | 缺失 | — | 新审批卡见 `agent-approval-card.tsx`，但消息流内待确认工具卡未对齐（本规格不展开审批卡本身）。 |

### 3.4 对齐落地建议

- 类别映射纯函数进 `model/`：`toolCategory(toolName, detail)` 与 `toolCategoryLabel(category, toolName)` 对齐老 `agent-tool-presentation.ts:225-270`；图标映射用 `lucide-react` 子集（清单/文档/眼睛/加号/笔尖/滑杆/回转），颜色走 tone 语义类。
- 状态归类纯函数：`toolStatus(title, text, detail)` → `completed/failed/noop/rejected/pending`；标签文案走 messages；Tag tone 映射 success/danger/warning/info/default。
- 摘要投影：`toolSummary(toolName, text, detail, pending)` 进 model；ui 只读。
- 节点链接：`ToolCallEntry` 补 `actions?: { nodeId: string; title: string }[]`；链接按钮复用 `ghost`/`subtle` 按钮形状；定位端口由 app 注入（本地 stub 可点）。
- 清单折叠：读清单类工具默认露 1 条，折叠按钮文案走 messages；`aria-expanded` 透出。
- 错误详情：>180 字收 `<details>`；`taskId` 弱字段行。
- 待确认卡：消息流内补齐警告色浅底卡片 + 影响度量 4 列 + 双按钮；回调端口与审批卡共用注入形状，不重复实现权限判定。

### 3.5 需要新增 / 调整的测试断言

- `done` 工具卡：状态 Tag 为成功 tone；`failed` 为危险 tone；`running` 为信息 tone。
- 类别 chip 文案：读清单 → 「读取清单」；看图 → 「查看画面」；创建 → 「创建节点」；修改 → 「修改画布」；未登记 → 「其他操作」。
- 节点链接点击：回调收到对应 `nodeId`；无定位端口时链接 `disabled`。
- 清单折叠：初始仅 1 条链接；展开后全部可见；按钮文案随态切换。
- 错误详情长文本：默认收起 details；展开可见完整文本。
- 待确认卡：点击「暂不执行」触发 reject 回调；点击「确认执行」触发 approve 回调。

---

## 4. 操作记录聚合段（OperationFeed）

### 4.1 老实现外观规格

- **聚合规则**：连续的 `role === "tool"` 消息（非审批、非载体）折成一段；段内报最新一步，点击展开完整记录；段 key 取首条消息 id，新步骤追加进同段、不重置展开态（`agent-chat-ui.tsx:937-1010`；`lib/agent/agent-operation-feed.ts:110-137`）。
- **折叠行**：`button.agent-activity-row.agent-operation-toggle`，几何同 §2.1；左侧类别图标块，类别标题（查看画面/读取清单/…/自动纠正），中间最新一步摘要（单行省略），右侧步数 chip `N 步` + chevron（`agent-chat-ui.tsx:973-1000`；`agent-panel.css:1074-1092, 2963-2988`）。
- **最新一步文案切换**：换步时旧文案淡出上移、新文案下方上浮（`AnimatePresence mode="wait"`，opacity 0→1、y 6px→0，退出 y -4px）；reduced-motion 只换不动（`agent-chat-ui.tsx:986-997`）。
- **live 流光**：段是对话末尾且还在跑（`live && !failed`）时，最新摘要文字做渐变蒙版高光扫过：`background-clip: text`，`agent-operation-sheen` 3.6s linear infinite（background-position 130%→-30%）；任务完成流光立即停（`agent-chat-ui.tsx:960, 968`；`agent-panel.css:1117-1142, 1182-1189`）。
- **失败段**：整行浅危险底（危险 6%）；摘要文字危险色 85%；图标块危险色（`agent-chat-ui.tsx:959, 968, 971`；`agent-panel.css:1145-1147, 3022-3029, 2711-2713`）。
- **自动纠正**：重试记录段类别标题为「自动纠正」，不进工具类别（`agent-chat-ui.tsx:965`）。
- **展开列表**：`agent-operation-list`，段内每条工具记录依次渲染；相邻步骤 `margin-top: --space-1`；每一步入场 rise 依次错峰（第 2 条 30ms、第 3 条 60ms、第 4 条起 90ms）（`agent-chat-ui.tsx:1002-1006`；`agent-panel.css:1161-1172, 2725-2739`）；展开后步骤不再重复状态勾/叉图标（`agent-panel.css:1178-1180`）。
- **无障碍**：`aria-expanded`、`aria-controls={listId}`、`aria-label` 含「展开/收起 N 步 类别记录，最新一步：…」（`agent-chat-ui.tsx:976-979`）；展开列表 `role="list"` 语义由步骤条目承担。

### 4.2 老实现点击 / 键盘 / 交互行为（可测断言）

- D1 N 条连续工具消息聚合为一段折叠行；折叠态只有该行可见。
- D2 点击折叠行 → `aria-expanded` 切换，完整步骤列表展开；再次点击收起；展开态不被新到达步骤重置。
- D3 live 段：摘要流光动画播放；失败段：摘要与图标为危险色、不流光。
- D4 换步：摘要文案随最新步骤切换，旧文案退场、新文案上浮；reduced-motion 下无位移动画。
- D5 展开列表步骤依次淡入（错峰延迟）。
- **纯前端可独立对齐**：D1–D5 全部（本地示例 tool 条目序列即可验证；live/失败态用本地标志模拟）。

### 4.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 工具记录逐条平铺 | 已有（形态不一致） | `agent-message-list.tsx:113-115` | `message.toolCalls.map` 直接渲染 `AgentToolCard`，无聚合段。 |
| 连续 tool 聚合一行折叠 | 缺失 | — | 无 `buildAgentFeedSegments` 等价切分；无 OperationFeed 组件。 |
| 折叠行：类别图标 + 标题 + 最新摘要 + 步数 chip + chevron | 缺失 | — | 见 §3.3 类别 chip 缺口。 |
| live 流光 sheen | 缺失 | — | 无渐变蒙版高光动画。 |
| 失败段危险底色/字色 | 缺失 | — | 无段级失败语义。 |
| 步骤列表错峰入场 | 缺失 | — | 展开后无依次淡入。 |
| 展开态持久化 | 缺失 | — | 无段级本地展开态。 |

### 4.4 对齐落地建议

- 段切分纯函数进 `model/`：对齐 `buildAgentFeedSegments`（reasoning / operations / message 三段；载体记录跳过；审批卡不折叠）；ui 按段渲染。
- 新增 `AgentOperationFeed` ui 组件：折叠行 + 披露动画 + 展开步骤列表；步骤条目复用 §3 工具卡的只读形态（隐藏重复状态图标）。
- live 流光：CSS keyframes `operation-sheen`（渐变 background-clip text，3.6s linear）；只挂在末尾且在跑的段；失败段不挂。reduced-motion 全局关闭。
- 失败段浅危险底 + 危险字；自动纠正段类别标题走 messages。
- 展开态存组件本地（按段 id），新步骤追加不重置。

### 4.5 需要新增 / 调整的测试断言

- 连续 3 条工具消息 → 渲染为 1 段折叠行；折叠态步骤列表不可见。
- 点击折叠行展开；步骤条目可见；`aria-expanded` 切换。
- 展开后新增一条工具步骤：已有展开态保持不重置。
- 失败段：摘要文字为危险色；live 段：流光动画类名存在（失败段不存在流光）。
- 展开列表条目带依次递增的入场延迟。

---

## 5. 错误卡（ErrorCard）

### 5.1 老实现外观规格

- **容器**：`agent-status-message--{warning|error} agent-error-message`，`flex items-start gap-2`，内边距 `--space-3`；1px 边框（错误/警告色 22% 混色），圆角 `--agent-radius-surface`，底为错误/警告色 5% 混浅浮层；文字主色（`agent-chat-ui.tsx:390`；`agent-panel.css:2362-2379`）。
- **图标块**：`size-6` 网格圆角块，错误/警告色 12% 底、语义色字；`CircleAlert size-3.5`（`agent-chat-ui.tsx:391-393`；`agent-panel.css:2381-2390`）。
- **标题**：`fs-body / 500 / --space-6 行高`；兜底文案：warning「Agent 正在重试」，error「Agent 暂时无法继续」（`agent-chat-ui.tsx:386-387`；`agent-panel.css:2392-2396`）。
- **描述**：`fs-caption / 1.6`，弱化字；`white-space: pre-wrap`（`agent-chat-ui.tsx:397`；`agent-panel.css:2398-2406`）。诊断号尾注从正文拆出：固定措辞「如反复出现，请把诊断号 X 反馈给管理员」剥离进诊断区（`lib/agent/agent-error-presentation.ts:22-26`）。
- **meta 行**：`fs-label` 弱化字（`agent-chat-ui.tsx:399`；`agent-panel.css:2408-2410`）。
- **诊断信息折叠**：`<details.agent-error-diagnostics>`，默认收起；summary 为 24px 高、`--button-radius`、弱化字，挂 `ChevronDown size-3`，展开态箭头旋转 180°（`agent-chat-ui.tsx:401-405`；`agent-panel.css:2412-2449`）。展开内容：浅浮层圆角块，内边距 `--space-2 --space-3`；诊断号 `code` 全选；Run ID 经可复制文本组件展示（`agent-chat-ui.tsx:406-420`；`agent-panel.css:2451-2469`）。展开入场 `agent-chat-fold-in`（opacity 0→1、translateY -4px→0）（`agent-panel.css:2459-2461`）。
- **重试按钮**：文本按钮 `size="small"`，重试中 `LoaderCircle animate-spin`，否则 `RotateCcw`；文案「重试中」/「重试本轮」；`retrying` 时 `disabled`（`agent-chat-ui.tsx:423-427`；按钮样式 `agent-panel.css:2471-2476`）。
- **tone 判定**：`errorSeverity === "warning"` 走警告色，缺省 error（`agent-chat-ui.tsx:386`）。

### 5.2 老实现点击 / 键盘 / 交互行为（可测断言）

- E1 诊断号 / Run ID 存在时，诊断区默认收起；点击 summary 展开，箭头旋转；再次点击收起。
- E2 点击重试按钮 → 调 `onRetry`；`retrying` 期间按钮 disabled、图标 spinner、文案「重试中」；非重试态文案「重试本轮」。
- E3 无 `onRetry` 回调时不渲染重试按钮。
- E4 Run ID 可复制（复制反馈内建组件）；诊断号 `code` 可全选。
- E5 warning 档整体警告色；error 档整体危险色；不可混用。
- **纯前端可独立对齐**：E1–E5 全部（重试回调本地 stub；不接会话恢复合同）。

### 5.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 错误卡：图标 + 标题 + 描述 + 重试按钮 | 已有 | `features/agent/ui/agent-error-card.tsx:20-40` | 结构骨架齐全。 |
| warning / error 双档 | 不一致 | `agent-error-card.tsx:20-21` | 新固定 `border-danger-soft bg-danger-soft text-danger`；无警告档。 |
| 诊断号 / Run ID 折叠 details | 不一致 | `agent-error-card.tsx:26-35` | 新两条平铺直出；老默认收进「诊断信息」details。 |
| Run ID 复制 | 缺失 | — | 无可复制操作。 |
| 重试中 spinner / 文案 | 缺失 | `agent-error-card.tsx:36-39` | 新按钮静态 `RefreshCw` + 「重试」；无 `retrying` 态。 |
| meta 弱字段行 | 缺失 | `model/types.ts:124-128` | `MessageError` 无 `meta`。 |
| 标题兜底两态 | 缺失 | `agent-error-card.tsx:23` | 无「正在重试 / 暂时无法继续」兜底。 |

### 5.4 对齐落地建议

- tone 双档：`MessageError` 补 `severity?: 'warning' | 'error'`；容器/图标/文字按档映射 warning / danger soft token；缺省 danger。
- 诊断区改 `<details>`：summary「诊断信息」+ chevron；展开内容浅浮层块；诊断号 `code`；Run ID 复制走 §12 复制 hook（图标按钮 + copied 态）。
- 重试态：补 `retrying?: boolean`；按钮 `disabled`、图标 spinner、文案切「重试中」；非重试「重试本轮」。
- meta 行：类型补 `meta?`，弱化字展示。
- 标题兜底按 severity 取 messages；描述保留 `pre-wrap`。

### 5.5 需要新增 / 调整的测试断言

- error 卡：边框/底/字为危险语义色；warning 卡为警告语义色。
- 诊断 details 默认收起；点击展开后诊断号 / Run ID 可见；箭头旋转。
- 重试按钮：`canRetry=false` 时 disabled；点击触发 `onRetry`；重试中文案为「重试中」、图标 spinner。
- 无重试回调时按钮不渲染。
- Run ID 复制按钮点击后进入 copied 态。

---

## 6. 执行计划条（PlanBar）

### 6.1 老实现外观规格

- **容器**：`agent-plan-bar mx-3 mb-2 overflow-hidden rounded-xl`，浅浮层底（`agent-chat-ui.tsx:1020`；`agent-panel.css:756-759`）。
- **折叠行头部**：`button w-full flex items-center gap-2 px-3 py-2 text-left`，`aria-expanded={!minimized}`；左侧 `ListChecks size-3.5`（全部完成 → 成功绿，否则弱化灰）；标题「本轮待办」`text-xs font-semibold`；计数 `doneCount/total` `text-[11px] tabular-nums opacity-50`；终态未完成提示「本轮已结束，未完成项已停止」`text-[10px] opacity-55`；右侧「展开/收起」+ chevron（`ChevronDown/Up size-3.5 opacity-50`）（`agent-chat-ui.tsx:1021-1031`）。
- **展开列表**：`ul.thin-scrollbar max-h-40 space-y-1 overflow-y-auto px-3 pb-2`；每条 `flex min-w-0 items-start gap-1.5 text-xs`（`agent-chat-ui.tsx:1033-1047`）。
- **步骤图标**：done `CheckCircle2`（成功绿）；doing `LoaderCircle`（强调色，非终态 `animate-spin`）；pending `CircleDot`（弱化灰）；终态未完成 `CircleAlert`（弱化灰）（`agent-chat-ui.tsx:1037, 1040-1043`）。
- **步骤文案**：done → 删除线 + 弱化 50%；终态未完成 → 弱化 55%；其余正常主字（`agent-chat-ui.tsx:1044`）。

### 6.2 老实现点击 / 键盘 / 交互行为（可测断言）

- F1 点击折叠行头部 → 展开/收起切换，`aria-expanded` 同步；展开列表可见，收起隐藏。
- F2 计数实时反映 done 条数；终态提示仅在 `terminal && !allDone` 时出现。
- F3 doing 步骤图标旋转；done 文案划线；终态未完成项弱化。
- F4 列表超 `max-h-40` 纵向滚动。
- **纯前端可独立对齐**：F1–F4 全部（本地示例 plan 步骤即可验证）。

### 6.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 步骤列表 + 状态图标 + 状态 Tag | 已有 | `features/agent/ui/agent-plan-bar.tsx:35-45` | 三态 done/doing/pending。 |
| stopped 终态提示 | 已有 | `agent-plan-bar.tsx:46-48` | 警告色文案。 |
| 可折叠条 + 头部汇总（标题 + done/total + 展开/收起） | 缺失 | `agent-plan-bar.tsx:30-35` | 新常驻展开、无头部汇总、无折叠。 |
| 展开列表限高滚动 | 缺失 | — | 新无 `max-h-40` 滚动区。 |
| done 划线弱化 / doing spin / 终态弱化 | 缺失 | `agent-plan-bar.tsx:39-44` | 新图标与文案无状态视觉区分。 |

### 6.4 对齐落地建议

- 改回可折叠条：头部按钮（ListChecks + 标题 + 计数 + 终态提示 + 展开/收起 chevron）；展开列表 `max-h-40 overflow-y-auto`。
- 步骤视觉：done 划线 + `opacity-50`；doing 图标 `animate-spin`；终态未完成弱化；状态 Tag 保留或降级为图标 + 文案（与老一致即可）。
- 折叠状态存组件本地；`aria-expanded` 透出。
- `PlanStep` 类型补 `terminal?: boolean`（或由外层 `stopped` 传入）。

### 6.5 需要新增 / 调整的测试断言

- 初始折叠态：步骤列表不可见；头部计数 `done/total`。
- 点击头部展开；再次点击收起；`aria-expanded` 同步。
- done 步骤文案带删除线；doing 图标为 spinner；终态未完成项弱化。
- 步骤数超限时列表纵向可滚动（`max-h-40`）。

---

## 7. 提问条、快捷选项与回复选项卡（QuestionBar / QuestionForm / ReplyOptionCards）

### 7.1 老实现外观规格

**提问条 `AgentQuestionBar`**（`agent-chat-ui.tsx:1054-1091`）

- 容器：`agent-question-bar mx-3 mb-2 overflow-hidden rounded-xl`，浮层底。
- 问题头部：`flex items-start gap-2 px-3 pt-2.5`；`HelpCircle size-3.5` 强调色；问题文案 `text-xs font-semibold leading-5 min-w-0 flex-1`（`agent-chat-ui.tsx:1057-1060`）。
- **选项卡（无 fields 时）**：`flex flex-wrap gap-2 px-3 pb-2 pt-2`；按钮 `max-w-full rounded-md border-0 px-3 py-1.5 text-left text-xs`，浅悬停底；`disabled` 时 `cursor-not-allowed opacity-50`；内部主标题 `block break-words font-medium`，可选副文案 `mt-0.5 block break-words text-[10px] leading-4 opacity-60`；`title` 挂 detail（`agent-chat-ui.tsx:1065-1083`）。
- **底部提示**：`px-3 pb-2 text-[10px] opacity-50`；`allowFreeform === false` → 「请从上面选一项。」；否则「点一项即可，也可以在下方输入框里自己说明。」（`agent-chat-ui.tsx:1086`）。
- **表单（有 fields 时）**：`AgentQuestionForm`（`agent-question-form.tsx:11-70`）——分段标题、字段 label（必填标注），按字段类型渲染 `Input / TextArea / Segmented / Select`（单选/多选/自定义 tags）；必填未填 `role="alert"` 错误文案；底部说明「确认后发送你的选择。执行操作仍遵循当前权限与审批要求。」+ 提交按钮「确认并发送」（`agent-question-form.tsx:24-67`）。

**回复选项卡 `AgentReplyOptionCards`**（`agent-reply-options.tsx:36-66`；样式 `agent-panel.css:2479-2594`）

- 容器：`agent-reply-options`，`grid gap-2 mt-3`，`role="group"` + 分组 aria-label。
- 选项按钮：相对定位、整宽、`min-height: 44px`、`flex gap-3`，内边距 `--space-2 --space-3`；1px 描边（前景 9%）、圆角 `--agent-radius-surface`、浅浮层底；入场 `agent-chat-rise` 错峰（`--agent-option-index × 30ms`）（`agent-reply-options.tsx:40-45`；`agent-panel.css:2485-2504`）。
- **编号徽标**：22px 圆角块，强调 14% 底、强调色字，`fs-label`、600、tabular-nums（`agent-panel.css:2535-2547`）。
- **文案列**：`flex-1 flex-col gap-2px`；标题 `fs-ui / 560 / 1.45`；副文案 `fs-label / 1.45`、弱化字（`agent-panel.css:2549-2569`）。
- **箭头**：14px `ArrowRight`，弱化 0；hover/focus 时 opacity 1、X 位移归位；触屏（`hover: none`）常显 0.6（`agent-reply-options.tsx:61`；`agent-panel.css:2571-2594`）。
- **hover 层**：伪元素 `-1px inset` 描边（强调 45%）+ 悬停底，opacity 0→1，按钮几何/命中区不变（`agent-panel.css:2507-2523`）。
- **disabled**：`cursor: not-allowed opacity-0.5`（`agent-panel.css:2530-2533`）。
- **选项识别**：末尾 1–4（保守版 `extractCloudAgentQuickActions`）/ 2–6（完整版 `extractAgentReplyOptions`）编号行；代码围栏内忽略；标题/说明按 `：` 或加粗拆分；正文剥离选项列表与「回复编号」提示（`agent-chat-ui.tsx:64-78`；`lib/agent/agent-reply-options.ts:253-259`）。
- **挂载条件**：只挂在最后一条未被回复的助手消息上；`busy` / `streamingPaused` 时不出选项；提问条已展示时不出（`agent-chat-ui.tsx:500-502, 528-529`；`agent-reply-options.ts:21-30`）。

### 7.2 老实现点击 / 键盘 / 交互行为（可测断言）

- G1 选项卡点击 → `onAnswer(option.label)`（表单提交 → `onAnswer(answer)`）；事件 `stopPropagation`，不触发面板/画布拖拽（`agent-chat-ui.tsx:1074-1079`；`agent-reply-options.tsx:15, 47-51`）。
- G2 回复选项卡点击 → `onSelect(option)`，整条选项文本作为用户回复发出；编号徽标/标题/副文案随选项展示。
- G3 `disabled` 态：选项不可点、透明度 0.5；提问条表单提交按钮同步 disabled。
- G4 表单必填未填 → 显示 `role="alert"` 错误文案，不提交；必填标注在字段 label。
- G5 选项卡键盘可达：`focus-visible` 描边 + hover 层淡入；箭头显隐。
- G6 选项识别纯函数：代码围栏内编号行不生成选项；陈述语气引导列表不生成选项；正文剥离选项后仍可展示。
- **纯前端可独立对齐**：G1–G6 全部（选项来源本地示例；表单提交回调本地 stub，不接后端）。

### 7.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 选项按钮组 + 点击回填 | 已有 | `features/agent/ui/agent-question-bar.tsx:18-35` | 字符串 chip 组；点击 `onPick(option)`。 |
| 问题头部（图标 + 问题文案） | 缺失 | `agent-question-bar.tsx:19` | 新仅一行 `question.label` 弱化标题。 |
| 选项主标题 + 副文案两行 | 缺失 | `agent-question-bar.tsx:31` | 新单文本 chip，无 detail。 |
| 底部自由输入提示 / 锁定提示 | 缺失 | — | 无「点一项即可…」/「请从上面选一项」。 |
| 编号徽标 + 箭头 + 卡片几何（min-h-44） | 缺失 | — | 老 ReplyOptionCards 的编号 chip、ArrowRight、错峰入场均未对齐。 |
| disabled 态 | 缺失 | `agent-question-bar.tsx:22-29` | 按钮无 disabled 语义。 |
| 提问表单（字段类型/必填/分段/校验） | 缺失 | — | 无 QuestionForm 等价物；`AgentUserQuestion` 类型未迁入。 |
| 选项识别纯函数 | 缺失 | — | 无 `extractAgentReplyOptions` / `extractCloudAgentQuickActions`。 |
| 挂载条件（最后一条助手消息 / busy 不展示） | 缺失 | `agent-panel.tsx:144` | 新 `AgentQuestionBar options={[]}` 恒空；无目标消息判定。 |

### 7.4 对齐落地建议

- 拆分两个组件：`AgentQuestionBar`（问题头部 + 选项卡 + 底部提示，可选表单插槽）；`AgentReplyOptionCards`（编号徽标 + 标题 + 副文案 + 箭头 + 错峰入场）。
- 选项数据类型：`QuestionOption { label: string; detail?: string }`；`UserQuestion { question: string; options: QuestionOption[]; fields?: QuestionField[]; allowFreeform?: boolean }`；字段类型枚举对齐老 `AgentQuestionField`。
- 选项识别纯函数进 `model/`：保守/完整版两套规则对齐老 `lib/agent/agent-reply-options.ts`；ui 只接收识别结果。
- 挂载判定纯函数：`replyOptionsTarget(messages)` → 目标消息 id + 选项；busy/streamingPaused 时返回 null。
- 表单字段控件复用 `shared/ui`（`input/textarea/select/segmented`）；必填校验在本地纯函数，错误文案走 messages；提交按钮 disabled 随 `disabled`  prop。
- 交互 stopPropagation 在按钮 onClick/onPointerDown 内完成；键盘 focus 态走全局 `focus-visible` token。

### 7.5 需要新增 / 调整的测试断言

- 提问条：问题文案可见；每个选项按钮含主标题；有 detail 时副文案可见。
- 自由输入开启：底部提示「点一项即可…」；锁定：「请从上面选一项」。
- 选项卡点击：回调收到对应 `label`；事件不冒泡到面板容器。
- disabled 选项：按钮 `disabled`、透明度降低，不可点击。
- 回复选项卡：编号徽标、标题、副文案、箭头随选项渲染；hover 时箭头显现。
- 表单：必填未填提交 → `role="alert"` 错误文案；填齐后提交回调收到答案。
- 识别纯函数：代码围栏内编号行不产出选项；陈述引导列表不产出选项；正文剥离选项后保留。

---

## 8. 记忆更新卡（MemoryUpdateCard）

### 8.1 老实现外观规格

- **容器**：`agent-status-message flex items-start gap-2 text-xs`，`role="status"`，`data-agent-memory-update={status}`（`agent-memory-cards.tsx:35`）。
- **时间线图标块**：20px 圆块，浅底 + 强调色；`BookMarked size-3`（`agent-memory-cards.tsx:36-40`）。
- **标题行**：`flex flex-wrap items-center gap-x-2`；标题按态：pending「Agent 想修改长期记忆，等你确认」；applied「长期记忆已更新」；undone「已撤销这次记忆修改」；摘要 `opacity-70` 追加（`agent-memory-cards.tsx:42-47`）。
- **变更列表**：`mt-1 space-y-0.5`，每条 `opacity-70`；格式「新增/改写/删除 · 关于用户/工作笔记：after 或 before」；最多 4 条；undone 后整列划线 + 0.6（`agent-memory-cards.tsx:48-58`）。
- **待确认提示**：pending 时底部「在「Agent 设置 → 长期记忆」里确认后才会生效。」（`agent-memory-cards.tsx:60`）。
- **撤销按钮**：非 pending 且有 `revisionId` 且未撤销时渲染；文本按钮 `Undo2 size-3.5`，`loading=undoing`，aria-label「撤销这次记忆修改」；文案「撤销」（`agent-memory-cards.tsx:62-66`）。
- **状态文案映射**：section `user` 关于用户 / `notes` 工作笔记；change `add` 新增 / `replace` 改写 / `remove` 删除（`agent-memory-cards.tsx:14-15`）。

### 8.2 老实现点击 / 键盘 / 交互行为（可测断言）

- H1 点击撤销按钮 → 调撤销接口（本地 stub：`undoing` → `undone`）；成功后标题变「已撤销这次记忆修改」，变更列表划线弱化；失败回 `idle` 并提示错误。
- H2 pending 卡：无撤销按钮；显示待确认提示。
- H3 变更列表最多展示 4 条；undone 态整列划线。
- **纯前端可独立对齐**：H1–H3 的外壳与本地状态可独立对齐；撤销接口本身属 B-06 缺口，按钮 disabled 占位。

### 8.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 记忆卡文案 key | 已有（未接线） | `messages/zh-CN.ts:72`、`en-US.ts:71` | `agent.message.memory` 存在；UI 未消费。 |
| 记忆卡组件 | 缺失 | `model/types.ts:131-141` | `AgentMessage` 无 `memoryUpdate` 字段；无卡片渲染。 |
| 变更列表 / section·change 文案映射 | 缺失 | — | 无类型与展示。 |
| 撤销按钮与 undoing/undone 态 | 缺失 | — | 无撤销交互。 |

### 8.4 对齐落地建议

- `AgentMessage` 补 `memoryUpdate?: MemoryUpdate`；类型对齐老 `AgentMemoryUpdate`（`revisionId/status/summary/changes[{kind,section,before?,after?}]`）。
- 新增 `AgentMemoryCard` ui：图标块 + 标题行 + 变更列表（≤4 条）+ pending 提示 + 撤销按钮；撤销走 api 端口（本地 stub 状态机：idle/undoing/undone），未接通时按钮 disabled。
- section/change 文案映射纯函数进 `model/`；标题三态走 messages。

### 8.5 需要新增 / 调整的测试断言

- applied 卡：标题「长期记忆已更新」；变更条目按「动作 · 分区：内容」展示。
- pending 卡：无撤销按钮；待确认提示可见。
- 撤销点击：进入 undoing；成功后标题与列表划线弱化（本地 stub 路径）。
- 变更超过 4 条：仅展示前 4 条。

---

## 9. 上下文压缩提示（CompactionNotice）

### 9.1 老实现外观规格

- **容器**：`role="status" aria-live="polite" flex items-start gap-3`（`agent-chat-ui.tsx:1214`）。
- **时间线标记**：running → `LoaderCircle animate-spin`（强调色）；完成 → `CheckCircle2`（弱化色）；20px 圆块（`agent-chat-ui.tsx:1215`；`agent-chat-ui.tsx:1280-1289`）。
- **标题行**：`flex flex-wrap items-center gap-2 text-[13px] font-medium`；标题 running「正在整理上下文」/ 完成「上下文整理完成」；右侧胶囊：running 强调色字 + 强调 9% 底「压缩中」；完成弱化字 + 浅底「结构化检查点」（fallback 模式「保底检查点」）（`agent-chat-ui.tsx:1217-1221`）。
- **描述**：`mt-0.5 text-xs leading-5` 弱化字；`meta` 弱字段行 `mt-0.5 text-[var(--fs-label)] opacity-65`（`agent-chat-ui.tsx:1223-1230`）。

### 9.2 老实现点击 / 键盘 / 交互行为（可测断言）

- I1 纯展示状态行，无点击按钮；`aria-live="polite"` 播报。
- I2 running 态图标 spinner + 「压缩中」胶囊；完成态勾 + 检查点胶囊；fallback 模式胶囊文案切换。
- **纯前端可独立对齐**：I1–I2 全部（本地示例状态即可）。

### 9.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 压缩文案 key | 已有（未接线） | `messages/zh-CN.ts:71`、`en-US.ts:70` | `agent.message.compacted` 存在；UI 未消费。 |
| 压缩提示组件 | 缺失 | `model/types.ts:131-141` | 消息类型无 compaction 状态字段。 |
| 双态图标/胶囊/描述/meta | 缺失 | — | 无 running/完成/fallback 视觉。 |

### 9.4 对齐落地建议

- `AgentMessage` 补 `compaction?: { status: 'running' | 'done'; mode?: 'structured' | 'fallback'; text: string; meta?: string }`。
- 新增状态行组件：时间线图标块 + 标题 + 胶囊 + 描述 + meta；`role="status" aria-live="polite"`。
- 胶囊文案三态（压缩中 / 结构化检查点 / 保底检查点）走 messages。

### 9.5 需要新增 / 调整的测试断言

- running 行：图标 spinner；胶囊「压缩中」。
- 完成行：勾图标；胶囊按 mode 显示结构化/保底检查点；描述与 meta 可见。
- 容器带 `role="status"` 与 `aria-live="polite"`。

---

## 10. 图片附件网格与预览（MessageAttachments / ImagePreview）

### 10.1 老实现外观规格

- **网格**：`mt-2 grid grid-cols-3 gap-1.5`；每条目 `button.group relative overflow-hidden rounded-lg`，点击或双击打开预览（`agent-chat-ui.tsx:1295-1299`）。
- **缩略图**：`img aspect-square w-full object-cover transition-transform group-hover:scale-105`（`agent-chat-ui.tsx:1298`）。
- **预览弹层**：`AgentImagePreview`（来自 `agent-composer.tsx`），大图查看 + 关闭回调；条目 `aria-label="查看图片 {name}"`（`agent-chat-ui.tsx:1297, 1302`）。
- **附件数据**：`{ id, name, url, nodeId?, kind?, status?, progress?, error?, retryable? }`（`chat-types.ts:35-45`）；状态含上传中/失败/缺失/可重试。

### 10.2 老实现点击 / 键盘 / 交互行为（可测断言）

- J1 点击图片条目 → 打开预览弹层；双击同样打开。
- J2 预览弹层关闭 → 回到消息列表；大图可见。
- J3 条目可键盘聚焦，`focus-visible` 描边；aria-label 含图片名。
- **纯前端可独立对齐**：J1–J3 全部（预览弹层本地组件；附件 URL 来自本地示例，不接素材库）。

### 10.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 附件网格 | 已有（形态不一致） | `agent-message-list.tsx:22-40` | `flex flex-wrap gap-2` 图标方块。 |
| 图片缩略图 object-cover | 缺失 | `agent-message-list.tsx:29-37` | 新 16×16 方块内放 `ImageIcon/Film/Music/File` + 截断 label；无真实缩略图。 |
| 预览弹层 | 缺失 | — | 无大图查看 / 关闭回调。 |
| 上传状态 / 失败 / 进度 / 可重试 | 缺失 | `model/types.ts:103-108` | `MediaAttachment` 仅 `id/kind/label/previewUrl?`；无 status/progress/error/retryable。 |
| hover 缩放 | 缺失 | — | 无 `group-hover:scale-105`。 |

### 10.4 对齐落地建议

- 网格改 `grid grid-cols-3 gap-1.5`；图片条目 `aspect-square overflow-hidden rounded-lg`，`img object-cover`，hover `scale-105`（transition 走 `--motion-dur-fast`）。
- 预览弹层复用 `shared/ui/dialog`（或 popover 大图形状）；打开/关闭回调经组件 props；`aria-label` 含附件名。
- `MediaAttachment` 补 `status?: 'uploading' | 'done' | 'failed' | 'missing'`、`progress?: number`、`error?: string`、`retryable?: boolean`；失败/进度态外壳先行，重试动作随 B-04 接通。

### 10.5 需要新增 / 调整的测试断言

- 图片附件：渲染 3 列网格；缩略图 `object-cover`；hover 触发缩放类名。
- 点击条目：预览弹层打开；关闭回调触发。
- 失败附件：展示失败态外壳（本地示例）；重试按钮在未接通时 disabled。

---

## 11. 批量生成进度条（MediaBatchBar）

### 11.1 老实现外观规格

- **容器**：`section.agent-media-batch-bar mx-3 mb-2 overflow-hidden rounded-xl`，浅浮层底；`aria-label="批量生成进度"`（`agent-media-batch-bar.tsx:22`）。
- **折叠行**：`button w-full flex items-center gap-2 px-3 py-2 text-left`，`aria-expanded`；`Layers size-3.5` 强调色；标题「批量生成」`text-xs font-semibold`；计数 `succeeded/total 完成`，附 `N 生成中` / `N 失败`，`fs-label tabular-nums opacity-60`，`aria-live="polite"`；右侧阶段文案 + chevron（`agent-media-batch-bar.tsx:23-34`）。
- **进度条**：`h-1 overflow-hidden rounded-full`，浅底；填充 `agent-media-batch-progress h-full rounded-full` 强调色，宽度 `finished/total` 百分比，宽度过渡 `--duration-normal ease-out`；`role="progressbar"`，`aria-valuemin/max/now`（`agent-media-batch-bar.tsx:36-38`；`agent-panel.css:700-702`）。
- **状态格网格**：`grid auto-fill minmax(14px,1fr) gap-4px`；格子 `height:10px border-radius:3px`，状态色：成功成功绿 / 失败危险红 / 生成中强调色 / 取消弱化灰 / 排队浅悬停底；hover 未禁用 `scaleY(1.4)`；`focus-visible` 2px 描边；`submitted` 呼吸动画 1.4s（opacity 0.45）（`agent-media-batch-bar.tsx:39-53`；`agent-panel.css:705-737, 739-743`）。
- **失败列表**：展开后 `mt-2 space-y-1 fs-label` 弱化字；每条 `#index 标题：错误`，截断 + `title` 提示（`agent-media-batch-bar.tsx:55-65`）。
- **状态文案**：pending 排队 / submitted 生成中 / succeeded 完成 / failed 失败 / cancelled 已取消（`agent-media-batch-bar.tsx:7`）。

### 11.2 老实现点击 / 键盘 / 交互行为（可测断言）

- K1 点击格子 → `onFocusNode(nodeId)`；无定位端口时格子 `disabled`。
- K2 折叠行点击 → 展开/收起失败列表；`aria-expanded` 同步。
- K3 进度条 `aria-valuenow` 等于已结束条目数；宽度百分比与之一致。
- K4 生成中格子呼吸动画；reduced-motion 下动画与过渡关闭。
- **纯前端可独立对齐**：K1–K4 全部（本地示例批次即可验证；定位回调 stub）。

### 11.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 批量进度组件 | 缺失 | `model/types.ts:131-141` | 消息类型无 `mediaBatch`；无进度条/状态格/失败列表。 |
| 进度条 / 状态格 / 失败清单 | 缺失 | — | 见 §11.1 全部视觉。 |

### 11.4 对齐落地建议

- 类型补 `MediaBatchProgress { total: number; items: { index: number; nodeId?: string; title: string; status: ...; error?: string }[]; phase: string }`；消息级挂 `mediaBatch?`。
- 新增 `AgentMediaBatchBar`：折叠行 + 进度条 + 状态格网格 + 失败列表；状态色映射 success/danger/accent/muted/control-surface。
- 格子点击走定位端口（本地 stub）；进度条 `role="progressbar"`  aria 口径对齐老实现。
- 呼吸动画 keyframes 进样式层，reduced-motion 关闭。

### 11.5 需要新增 / 调整的测试断言

- 折叠行计数显示 `succeeded/total 完成`；进度条 `aria-valuenow` 一致。
- 状态格按状态上色；生成中格子带呼吸动画类名。
- 展开后失败条目可见；格子点击触发定位回调（有端口时）。

---

## 12. 欢迎页（AgentWelcome）

### 12.1 老实现外观规格

- **容器**：`section.agent-welcome`，`flex min-height:100% flex-col justify-center items-center`，纵向 `--space-6` 内边距（`agent-welcome.tsx:21`；`agent-panel.css:552-559`）。
- **品牌标**：`agent-welcome-logo`，52×52，`object-fit: contain`，居中 + 下间距 `--space-5`（`agent-panel.css:567-573`）。
- **标题**：`h2`，主字色，`fs-title / 500 / 1.5`，字距 `-0.03em`，`text-wrap: balance`（`agent-panel.css:575-583`）。
- **描述**：`p`，弱化字，`fs-caption / 1.7`，上间距 `--space-2`（`agent-panel.css:585-590`）。
- **起始动作卡**：容器 `grid w-full max-w-360px gap-1 mt-8`；按钮 `flex items-center gap-4 px-4 py-3 border-0 rounded-[--space-4] transparent 底`，文字左对齐弱化字；hover 浅底 + 主字色；`focus-visible` 2px 焦点环；disabled 0.55 + not-allowed（`agent-welcome.tsx:29-37`；`agent-panel.css:592-630`）。
- **卡片内部**：图标 `--space-5` 方块、stroke 1.5；文案列 `flex-1`：标题 `fs-body / 400 / 1.6` 主字；副标题 `fs-label / 1.6` 弱化字；箭头 `ArrowUpRight --space-4`、0.6 透明度（`agent-welcome.tsx:31-36`；`agent-panel.css:632-665`）。
- **脚注**：`agent-welcome-footnote`，弱化字 `fs-label`，上间距 `--space-6`（`agent-panel.css:667-671`）。
- **三个起始点**（老内置文案，`agent-welcome.tsx:13-17`）：构思故事 / 主题、人物与冲突；规划一组镜头 / 景别、动作与节奏；探索视觉风格 / 色彩、光线与影调。点击把对应 prompt 投递草稿（`onDraftPrompt`）。

### 12.2 老实现点击 / 键盘 / 交互行为（可测断言）

- L1 动作卡点击 → 调 `onDraftPrompt(prompt)`；卡片 hover 浅底、focus 焦点环；disabled 不可点。
- L2 欢迎页在无消息且面板 ready 时展示；有消息后替换为消息列表（`agent-panel.tsx:919`）。
- **纯前端可独立对齐**：L1–L2 全部（prompt 为本地内置文案；不接技能目录 B-05）。

### 12.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 空态标题 + 副文案 | 已有 | `agent-message-list.tsx:134-140` | 标题 `welcome.title`、副文案 `welcome.empty` 居中展示。 |
| 品牌标 52px | 缺失 | — | 无 logo 槽位。 |
| 起始动作卡（图标 + 标题 + 副标题 + 箭头） | 缺失 | — | 新仅两行文字；无动作卡列表。 |
| 脚注 | 缺失 | — | 无 footnote 文案槽。 |

### 12.4 对齐落地建议

- 新增 `AgentWelcome` ui：品牌标槽位（logo 经外观配置注入，本地回退占位）+ 标题 + 描述 + 动作卡 grid（max-w-360px）+ 脚注。
- 动作卡数据 `{ icon: LucideIcon; titleKey: string; subtitleKey: string; prompt: string }`；三组默认卡对齐老内置文案；点击回填草稿（复用现有 `appendDraft` 形状）。
- 卡片 hover/focus/disabled 视觉走按钮语义类；箭头 `ArrowUpRight` 弱化。
- 品牌标与脚注文案走 messages；prompt 文本不入 messages（属本地示例数据）。

### 12.5 需要新增 / 调整的测试断言

- 空态：标题、描述可见；品牌标槽位存在。
- 三张动作卡：图标 + 标题 + 副标题 + 箭头；点击回填对应 prompt。
- 动作卡 disabled 时不可点；hover 浅底类名存在。

---

## 13. 复制按钮（CopyButton）

### 13.1 老实现外观规格

- **容器**：`agent-message-actions`，`flex mt-2px`，默认 `opacity: 0`；消息行 hover 或容器 `focus-within` 时 `opacity: 1`；触屏（`hover: none`）常显（`agent-chat-ui.tsx:364`；`agent-panel.css:3442-3457`）。
- **按钮**：`inline-flex items-center gap-3px h-22px px-6px border-0 rounded-6px transparent 底`；弱化字 `fs-label`；hover 悬停底 + 主字色；`focus-visible` 2px 焦点环（`agent-chat-ui.tsx:366-377`；`agent-panel.css:3458-3481`）。
- **图标 + 文案**：idle `Copy size-3` + 「复制」；copied `Check size-3` + 「已复制」；failed 「复制失败」；文案 `aria-live="polite"`（`agent-chat-ui.tsx:378-379`）。
- **复位**：copied/failed 后 1600ms 回 idle；定时器清理（`agent-chat-ui.tsx:358-362`）。
- **写入**：优先 `navigator.clipboard.writeText`；失败回退隐藏 textarea + `execCommand("copy")`；复制后焦点归还触发按钮（键盘用户不丢位置）（`agent-chat-ui.tsx:332-354, 370-375`）。

### 13.2 老实现点击 / 键盘 / 交互行为（可测断言）

- M1 点击复制 → 写入剪贴板；成功图标切 `Check`、文案「已复制」；1600ms 后复位 `Copy` + 「复制」。
- M2 写入失败 → 文案「复制失败」；1600ms 后复位；不抛错打断面板。
- M3 按钮在 hover/聚焦前不可见（opacity 0）；触屏常显。
- M4 复制后焦点归还原按钮；键盘 Tab 位置不丢。
- **纯前端可独立对齐**：M1–M4 全部（剪贴板经设备端口注入，fake 端口可验证成功/失败两路）。

### 13.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 复制 hook：copied 态 + 1600ms 复位 | 已有 | `features/agent/hooks/use-copy-text.ts:14-30` | 成功/失败都 mark 复位；设备端口注入。 |
| 按钮图标切换 | 已有 | `agent-message-list.tsx:46-53` | `Check / Copy size-3.5`。 |
| 按钮文案（复制/已复制/复制失败） | 缺失 | `agent-message-list.tsx:50` | 新仅 `aria-label` 「复制」，无可见文案；无 failed 态区分。 |
| hover/聚焦显现、触屏常显 | 缺失 | `agent-message-list.tsx:50` | 新按钮常显；无 opacity 过渡。 |
| 焦点归还 | 缺失 | `use-copy-text.ts:18-30` | 写入后不归还焦点。 |
| 剪贴板回退路径 | 已有（端口内） | `use-copy-text.ts:24-27` | 回退细节由设备端口 fake 覆盖；组件层不重复实现。 |

### 13.4 对齐落地建议

- 按钮容器补 hover/`focus-within` 显现（opacity 过渡 `--motion-dur-fast`）；`@media (hover: none)` 常显。
- 文案三态走 messages：复制 / 已复制 / 复制失败；`aria-live="polite"`；图标 `Check/Copy size-3`。
- 复制成功后焦点归还触发按钮（`focus({ preventScroll: true })`）；失败态同路径复位。
- 剪贴板写入与回退保留在设备端口/hook 层，ui 不直连 `navigator.clipboard`。

### 13.5 需要新增 / 调整的测试断言

- 点击复制：进入 copied 态（`Check` + 「已复制」）；1600ms 内复位。
- 剪贴板失败：文案「复制失败」；同样复位；不抛错。
- 按钮初始 opacity 0；消息行 hover 后 opacity 1。
- 复制后焦点在原按钮上。

---

## 14. Markdown 呈现（AIMessageMarkdown / AgentMarkdown）

### 14.1 老实现外观规格

- **渲染器**：`Streamdown`，`mode="streaming"`、`dir="auto"`、`parseIncompleteMarkdown`、`skipHtml`、`lineNumbers={false}`；流式动画 `fadeIn`（char 120ms / word 140ms，sep/stagger 随模式）（`components/ai/ai-message-markdown.tsx:42-57`）。
- **组件映射**：h1→h2、h2→h3、h3→h4、h4→h5；段落/无序/有序列表/列表项/引用/代码块/行内 code/链接/分割线/表格（表头单元格 + 单元格）/任务 checkbox（disabled input）（`ai-message-markdown.tsx:16-35`）。
- **链接**：默认 `target="_blank" rel="noreferrer"`，类 `ai-message-markdown-link`（`ai-message-markdown.tsx:29`）。
- **节点引用 chip**：Markdown 内节点 ID 改写为 `#agent-node:` 链接；画布里（有 `onFocusNode`）渲染为 chip：25px 预览块（缩略图或 CircleDot 图标）+ 类型标签 + 标题；点击 `preventDefault` + 定位；无定位端口时退化为纯文本（`agent-chat-ui.tsx:124-155, 170-213`）。
- **chip 样式**：`inline-flex max-w-300px gap-2`，1px 强调 28% 边框、强调 9% 浅底、圆角按钮级；预览块 25px 圆角、强调 16% 底；类型标签 `fs-label / 500` 弱化；标题 `fs-caption / 600`（`agent-panel.css:2597-2690`）。
- **提及标签**：`@[...]` 命中引用表时渲染 chip：`inline-flex gap-4px`，1px 强调 30% 边框、强调 10% 底、圆角 6px，`0.88em / 550`；技能图标 `✦`，其余 `@`（`agent-chat-ui.tsx:678-696`；`agent-panel.css:858-879`）。
- **行内 code**：浅底圆角 mono；代码块独立组件（含流式态样式）。

### 14.2 老实现点击 / 键盘 / 交互行为（可测断言）

- N1 节点 chip 点击 → 定位对应画布节点；`href` 不触发浏览器跳转。
- N2 无定位端口：节点引用为纯文本，不可点。
- N3 链接新窗口打开；`rel="noreferrer"`。
- N4 流式期间正文逐段淡入；reduced-motion 动画关闭。
- **纯前端可独立对齐**：N1–N4 全部（定位回调 stub；流式动画本地示例可验证）。

### 14.3 新项目现状与差距

| 项 | 状态 | 新证据 | 说明 |
| --- | --- | --- | --- |
| 受限 Markdown 渲染（heading/paragraph/list/quote/code/hr/link） | 已有 | `features/agent/ui/agent-markdown.tsx:48-90` | 自写 `parseMarkdown` 纯子集。 |
| 表格 / 任务 checkbox | 缺失 | `agent-markdown.tsx:48-90` | 无 table 映射、无任务列表 input。 |
| 代码块块级容器 | 已有（基础） | `agent-markdown.tsx:80-84` | `pre` 浅底圆角 mono；无高亮/流式态。 |
| 流式淡入动画 | 缺失 | — | 无 streaming 动画档位。 |
| 节点引用 chip（预览块 + 类型 + 标题 + 定位） | 缺失 | — | 无节点链接改写与 chip 渲染。 |
| 提及标签 chip | 缺失 | — | 无 `@[...]` 命中渲染。 |
| 链接新窗口 + noreferrer | 不一致 | `agent-markdown.tsx:33-36` | 新安全链接 `underline`，无 target/rel。 |

### 14.4 对齐落地建议

- 保留自写解析路线（不引 Streamdown）；补齐表格映射（wrap 容器 + 表头/单元格类）与任务 checkbox（disabled input）。
- 流式动画：本地示例态下可挂 CSS 段落淡入；不做逐字定时器（与老 typewriter 一致需另评估，本期只做段落级 fade）。
- 节点引用：链接安全判断后，`#agent-node:` 前缀路由到 chip 渲染；chip 数据（类型/标题/预览）由引用表经端口注入；无端口退纯文本。
- 提及 chip：`@[...]` 命中引用表时渲染；技能/其余图标区分。
- 外链补 `target="_blank" rel="noreferrer"`。
- Markdown 组件保持纯展示：不引入 IO、不持有状态；引用定位回调由 props 传入。

### 14.5 需要新增 / 调整的测试断言

- 标题层级、段落、有序/无序列表、引用、行内 code、分割线按类名渲染。
- 表格 Markdown → 表头单元格 + 数据单元格结构。
- 任务列表项 → disabled checkbox input。
- 节点 chip 点击触发定位回调；无端口时为纯文本。
- 外链带 `target="_blank"` 与 `rel="noreferrer"`。

---

## 15. 待新增 / 调整的 i18n key 清单

> 规则：key 同步 `zh-CN.ts` 与 `en-US.ts`；占位符 `{x}` 两边一致；CJK 字面量不进非 messages 文件。下表「状态」：新增 / 调整。已有 key 见 `messages/zh-CN.ts:58-79`、`messages/en-US.ts:57-78`。

### 15.1 思考 / 工具 / 操作段

| key | zh-CN 建议 | en-US 建议 | 状态 |
| --- | --- | --- | --- |
| `agent.message.reasoning.previewFallback` | 暂无可展示的推理摘要 | No reasoning summary available | 新增 |
| `agent.message.reasoning.live` | 正在思考 | Thinking | 新增（复用现有 `reasoningActive` 亦可，二选一，不重复） |
| `agent.message.reasoning.segments` | {count} 段 | {count} segments | 新增 |
| `agent.message.tool.category.read` | 读取清单 | Read list | 新增 |
| `agent.message.tool.category.info` | 读取信息 | Read info | 新增 |
| `agent.message.tool.category.vision` | 查看画面 | View image | 新增 |
| `agent.message.tool.category.create` | 创建节点 | Create node | 新增 |
| `agent.message.tool.category.operate` | 修改画布 | Modify canvas | 新增 |
| `agent.message.tool.category.other` | 其他操作 | Other | 新增 |
| `agent.message.tool.status.failed` | 执行失败 | Failed | 新增（现有 `tool.failed` 可合并） |
| `agent.message.tool.status.noop` | 未生效 | No-op | 新增 |
| `agent.message.tool.status.rejected` | 拒绝执行 | Rejected | 新增 |
| `agent.message.tool.status.pending` | 处理中 | Working | 新增 |
| `agent.message.tool.focusNode` | 在画布中定位{title} | Locate {title} in canvas | 新增 |
| `agent.message.tool.more` | 另有 {count} 个节点只是清单（未查看画面），展开查看 | {count} more nodes listed only; expand | 新增 |
| `agent.message.tool.moreCollapsed` | 收起其余 {count} 个节点 | Collapse {count} nodes | 新增 |
| `agent.message.tool.recover` | 自动纠正后已恢复 | Recovered after auto-retry | 新增 |
| `agent.message.tool.retryAttempt` | {label} · {attempt}/{max} 次尝试未通过 | {label} · attempt {attempt}/{max} failed | 新增 |

### 15.2 错误卡 / 计划条

| key | zh-CN 建议 | en-US 建议 | 状态 |
| --- | --- | --- | --- |
| `agent.message.error.warningTitle` | Agent 正在重试 | Agent is retrying | 新增 |
| `agent.message.error.errorTitle` | Agent 暂时无法继续 | Agent cannot continue | 新增 |
| `agent.message.error.diagnostics` | 诊断信息 | Diagnostics | 新增 |
| `agent.message.error.diagnosticHint` | 如反复出现，请将诊断号反馈给管理员 | If it recurs, share the diagnostic ID with an admin | 新增 |
| `agent.message.error.retrying` | 重试中 | Retrying | 新增 |
| `agent.message.error.retryRound` | 重试本轮 | Retry this round | 新增 |
| `agent.message.plan.title` | 本轮待办 | Plan for this round | 新增 |
| `agent.message.plan.expand` | 展开 | Expand | 新增 |
| `agent.message.plan.collapse` | 收起 | Collapse | 新增 |

### 15.3 提问 / 回复选项

| key | zh-CN 建议 | en-US 建议 | 状态 |
| --- | --- | --- | --- |
| `agent.message.question.freeform` | 点一项即可，也可以在下方输入框里自己说明。 | Pick an option, or describe it in the input below. | 新增 |
| `agent.message.question.locked` | 请从上面选一项。 | Choose one from the options above. | 新增 |
| `agent.message.option.marker` | {marker} | {marker} | 新增（编号徽标，可直接渲染 marker 不需 key，预留） |
| `agent.message.question.formSubmit` | 确认并发送 | Confirm and send | 新增 |
| `agent.message.question.formHint` | 确认后发送你的选择。执行操作仍遵循当前权限与审批要求。 | Your choice is sent after confirmation. Permission and approval rules still apply. | 新增 |
| `agent.message.question.required` | （必填） | (required) | 新增 |
| `agent.message.question.requiredError` | 请填写所有必填项 | Fill in all required fields | 新增 |

### 15.4 插话 / 记忆 / 压缩 / 批量

| key | zh-CN 建议 | en-US 建议 | 状态 |
| --- | --- | --- | --- |
| `agent.message.interjection.sent` | 插话 · 等待送达 | Interjected · waiting | 新增 |
| `agent.message.interjection.delivered` | 插话已送达 | Interjection delivered | 新增 |
| `agent.message.interjection.undelivered` | 插话未送达 | Interjection undelivered | 新增 |
| `agent.message.interjection.withdrawn` | 插话已撤回 | Interjection withdrawn | 新增 |
| `agent.message.memory.titlePending` | Agent 想修改长期记忆，等你确认 | Agent wants to update long-term memory | 新增 |
| `agent.message.memory.titleApplied` | 长期记忆已更新 | Long-term memory updated | 新增（现有 `memory` 合并） |
| `agent.message.memory.titleUndone` | 已撤销这次记忆修改 | Memory change undone | 新增 |
| `agent.message.memory.section.user` | 关于用户 | About user | 新增 |
| `agent.message.memory.section.notes` | 工作笔记 | Work notes | 新增 |
| `agent.message.memory.change.add` | 新增 | Added | 新增 |
| `agent.message.memory.change.replace` | 改写 | Revised | 新增 |
| `agent.message.memory.change.remove` | 删除 | Removed | 新增 |
| `agent.message.memory.pendingHint` | 在「Agent 设置 → 长期记忆」里确认后才会生效。 | Confirm under Agent settings → Long-term memory. | 新增 |
| `agent.message.memory.undo` | 撤销 | Undo | 新增 |
| `agent.message.compaction.running` | 正在整理上下文 | Compacting context | 新增 |
| `agent.message.compaction.done` | 上下文整理完成 | Context compacted | 新增（现有 `compacted` 合并） |
| `agent.message.compaction.runningBadge` | 压缩中 | Compacting | 新增 |
| `agent.message.compaction.structured` | 结构化检查点 | Structured checkpoint | 新增 |
| `agent.message.compaction.fallback` | 保底检查点 | Fallback checkpoint | 新增 |
| `agent.message.batch.title` | 批量生成 | Batch generation | 新增 |
| `agent.message.batch.done` | {succeeded}/{total} 完成 | {succeeded}/{total} done | 新增 |
| `agent.message.batch.submitted` | {count} 生成中 | {count} generating | 新增 |
| `agent.message.batch.failed` | {count} 失败 | {count} failed | 新增 |
| `agent.message.batch.pending` | 排队 | Queued | 新增 |
| `agent.message.batch.succeeded` | 完成 | Done | 新增 |
| `agent.message.batch.failedStatus` | 失败 | Failed | 新增 |
| `agent.message.batch.cancelled` | 已取消 | Cancelled | 新增 |
| `agent.message.batch.cellAria` | 第 {index} 条 {title}，{status} | Item {index} {title}, {status} | 新增 |

### 15.5 欢迎页 / 复制 / 节点链接

| key | zh-CN 建议 | en-US 建议 | 状态 |
| --- | --- | --- | --- |
| `agent.welcome.action1.title` | 构思故事 | Craft a story | 新增 |
| `agent.welcome.action1.subtitle` | 主题、人物与冲突 | Theme, characters, conflict | 新增 |
| `agent.welcome.action2.title` | 规划一组镜头 | Plan a shot list | 新增 |
| `agent.welcome.action2.subtitle` | 景别、动作与节奏 | Framing, action, pacing | 新增 |
| `agent.welcome.action3.title` | 探索视觉风格 | Explore visual style | 新增 |
| `agent.welcome.action3.subtitle` | 色彩、光线与影调 | Color, light, tone | 新增 |
| `agent.welcome.footnote` | 仅本会话生效 · 缺失技能将加入技能库 · Agent 按任务调用 | Session-only · missing skills are added to the library · Agent calls them per task | 新增 |
| `agent.message.copyFailed` | 复制失败 | Copy failed | 新增 |
| `agent.message.nodeLink.aria` | 定位到画布中的{title} | Locate {title} in canvas | 新增 |

### 15.6 已有 key 复核（避免重复新增）

- 已存在：`agent.message.copy` / `copied` / `reasoning` / `reasoningActive` / `toolCall` / `tool.running|done|failed` / `operation` / `error.title|retry|runId|diagnostic` / `compacted` / `memory` / `attachments` / `plan.done|doing|pending|stopped` / `question.label` / `option.default`（`zh-CN.ts:58-79`、`en-US.ts:57-78`）。
- 接线时优先合并：`memory` → `memory.titleApplied`；`compacted` → `compaction.done`；`tool.failed` → `tool.status.failed`；`reasoningActive` → `reasoning.live`。

---

## 16. 测试断言汇总（按新组件落点）

| 新文件（建议） | 覆盖断言 |
| --- | --- |
| `ui/agent-message-list.test.tsx` | §1.5：user/assistant/system 气泡形态与语义色；列宽 60ch；系统行图标块；流式 `aria-busy`；入场 `data-agent-enter`；空态欢迎标题/副文案。 |
| `ui/agent-reasoning-group.test.tsx` | §2.5：展开/收起 `aria-expanded`；预览行显隐；段数 chip；live 标题；展开态不重置；键盘可达。 |
| `ui/agent-tool-card.test.tsx` | §3.5：三/五态 Tag tone；类别 chip 文案；定位链接回调与 disabled；清单折叠；错误 details；待确认卡双按钮回调。 |
| `ui/agent-operation-feed.test.tsx` | §4.5：连续 tool 聚合一段；展开步骤列表；展开态持久；失败段危险色；live 流光类名；步骤错峰入场。 |
| `ui/agent-error-card.test.tsx` | §5.5：warning/error 双档；诊断 details 折叠；重试 disabled/回调/重试中文案；Run ID 复制；meta 行。 |
| `ui/agent-plan-bar.test.tsx` | §6.5：折叠/展开；done/total 计数；done 划线、doing spinner、终态弱化；列表限高滚动。 |
| `ui/agent-question-bar.test.tsx` | §7.5：问题头部；选项标题/副文案；自由输入/锁定提示；点击回填；disabled 不可点；表单必填校验与提交；选项识别纯函数用例。 |
| `ui/agent-memory-card.test.tsx` | §8.5：applied/pending 标题；变更列表 ≤4 条；撤销状态机；待确认提示。 |
| `ui/agent-compaction-notice.test.tsx` | §9.5：running/完成/fallback 双态；图标与胶囊；`role="status"` + `aria-live`。 |
| `ui/agent-message-attachments.test.tsx` | §10.5：3 列网格；缩略图 object-cover；预览弹层打开/关闭；失败态外壳。 |
| `ui/agent-media-batch-bar.test.tsx` | §11.5：计数与进度条 aria；状态格上色；呼吸动画；失败列表；格子定位回调。 |
| `ui/agent-welcome.test.tsx` | §12.5：品牌标槽位；三张动作卡；点击回填 prompt；disabled/hover 视觉。 |
| `hooks/use-copy-text.test.ts`（扩充） | §13.5：copied 态与 1600ms 复位；失败态复位；焦点归还。 |
| `ui/agent-markdown.test.tsx`（扩充） | §14.5：标题/段落/列表/引用/code/hr；表格结构；任务 checkbox；节点 chip 定位与退化纯文本；外链 target/rel。 |

> 验收口径：窄测试限定单文件/单包；不跑全量、不做 E2E；后端 B-02~B-06 未接通前，所有服务端交互按钮保持 disabled 占位，测试用本地示例消息与 fake 端口，不宣称真实会话链路已通过。
