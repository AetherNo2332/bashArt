# Handoff：首页 Agent P1（交接下一个会话）

- 日期：2026-12-25
- 工作区：`C:\Users\13537\.gemini\antigravity\worktrees\bashart\pr55_checkout`
- 分支 / HEAD：`pr55_checkout` @ `def2466f1`
- 当前阶段：**P1 只完成了范围澄清与技能债务登记；尚未写 P1 设计稿/实施计划，未改 P1 代码。**

> 注意：默认 cwd 可能是 `D:\DevProjects\bashArt`；本任务实际在 worktree `pr55_checkout`，shell 命令必须显式指定上面的 worktree 路径。

---

## 1. 已完成的前置工作（PR #55 首页 Agent 入口 P0 + 审查修复）

### 1.1 提交

- P0 及审查修复：`d4501ff00..ff9d36f36`（11 个提交，本地未 push）
  - `f9dc89c98` 设计稿与落地计划
  - `4b6a21b4a` Go `platform/self` profile（`scope_enabled=true, tools=[]`）
  - `fa2c15940` Go platform context（`providers=[]`、非空 selections 400、错误 scope 403；工具继续拒绝）
  - `45de00818` 前端定义命名对齐 `platform.agent`
  - `0cc72533e` `createAgentStore()` + `useAgentConversation` 可选 store 注入
  - `fccd15964` `startPrompt(..., { idempotencyKey })` 显式首发幂等入口
  - `a2d34858d` 首页整页对话页面面（`AgentHomeConversation` / header / composer / `useHomeAgentConversation`）
  - `a847410b0` landing ↔ conversation 两态、`home-agent-route.ts` 纯状态助手、`route-modules.ts` 共享生产端口装配
  - `c16ce2db9` StrictMode 下首发被 cleanup abort 的修复（微任务延迟 + cleanup 取消）
  - `9f4898cd9` 账号刷新保持 landing 草稿的额外测试
  - `ff9d36f36` 终审 Critical 修复：非终态 SSE 中断后按最后消费 `afterSeq` 重新订阅，不重复已收文本，清除旧 `stream-error` 卡
- 技能债务登记：`def2466f1`，新增 `docs/design/gen2/agent-skills-capability-debt-2026-12-25.md`

### 1.2 工作区状态

```text
git status --short
?? docs/superpowers/plans/2026-12-25-home-agent-entry-review-draft.md
```

- 该未跟踪 `*-review-draft.md` 是既有草案：**不要修改、不要提交**；其余工作区干净。
- 设计/计划基线：`docs/superpowers/specs/2026-12-25-home-agent-entry-design.md`、`docs/superpowers/plans/2026-12-25-home-agent-entry-implementation-plan.md`。
- P0 终审结论：独立 reviewer 给 **With fixes**，1 个 Critical（非终态 SSE 重试空转）已修复并回归；无其它 Important。3 个 deferred minors 见 §7。

### 1.3 P0 已实现的真实能力

- `/` 首页 Hero 文本输入 → 登录门禁通过后原地切换整页对话（不改 URL）；未登录发送只弹登录框、不 POST、取消保留草稿。
- 首发才由服务端惰性创建 `platform/self` 会话；刷新/新建对话回 landing，旧会话服务端保留；退出不取消后台 run。
- 首页局部 `createAgentStore()`，与 `Ctrl/⌘+J` 悬浮面板全局 store 完全隔离。
- 文本流式、显式幂等键、停止/取消、错误重试（含非终态 SSE 按 `afterSeq` 重试）、续聊、新建。
- Go `platform/self` 是零工具/零业务 context 的最小文本 scope。

### 1.4 P0 验证记录

- 前端：`bun run i18n:check`、`bun run typecheck`、定向 11 个测试文件 **70 pass / 0 fail**、`bun run guard`、`bun run build`、`bun run size`（B1/B2/B3 通过；agent chunk 约 140.04 kB）。
- 后端：`go -C backend test ./assembly -run 'TestAgentWorker(Profile|ContextFetch|Tools)' -count=1` 通过。
- 本地浏览器实测（上一会话）：未登录发送弹登录框且无 conversation POST；登录后发送原地切页并流式显示 mock 回复；二次发送创建新 session；新建/刷新回 landing；`Ctrl+J` 浮窗独立；模型不可用显示错误卡；退出无 cancel 请求。
- 本地 mock 说明：e2e 用了临时 localhost mock 上游；因生产 outbound 默认拒绝私网，临时构建 allow-private 后端验证模型步骤，临时源码已删并恢复标准 `.local/bashart-server.exe`；mock 服务已停。**不可宣称真实外部上游 HTTP/TLS 已验证**。
- 本地环境提示（可能已变动，接手先核实）：上一轮三进程在跑——backend 8080（标准二进制）、web 5273、agent 18081；本地 SQLite 保留测试账号 `homeagenttest`（admin，密码在 `.local/e2e_account.json`，不要打印/提交）及 `local-agent-text`/mock 渠道配置。

---

## 2. 本轮（P1）已完成的会话进度

### 2.1 用户已拍板的 P1 范围

原“A：首页 P0 排除项补齐”收敛为以下四项：

| 能力轴 | 用户选择 | 含义 |
| --- | --- | --- |
| **队列** | **A** | 与悬浮面板同级：复用 `AgentMessageQueue` 托盘动作（暂停/恢复、编辑、插队、撤回）+ queue/interject `sendMode` 切换；运行中 Enter 按当前 `sendMode` 发送（**推翻 P0“固定 queue、隐藏队列”**） |
| **审批** | 纳入（仅接线） | 首页呈现真实审批事件/卡片/决定链（`AgentApprovalCard` + hook 已有 `approval`/`decideApproval`）；因 `platform/self` 仍零工具，**不会有真实审批事件**，只做 fake SSE 测试和准备接线；不要为了演示加工具 |
| **模型 / 推理** | 纳入 | 首页补齐模型与 reasoning 控件 + 数据装载；**permission mode 仍未裁，不接权限控件**；复用既有 reasoning 链路 |
| **历史** | **A** | 保持 `/` 两态外壳：刷新/新建仍回 landing；历史为对话页内抽屉/侧栏，列当前账号 `platform` scope 旧会话，可原地切换、重命名、归档、删除；不改 URL、不做刷新恢复 |
| **首页 chrome** | **B** | 与悬浮面板全功能对齐：历史抽屉 + composer `AgentControls`（仅模型/推理）+ `AgentContextRing` + 设置视图（复用 `AgentPanelSettings`）+ 轨迹视图（复用 `AgentContextTrace`，需可注入局部 store + 加载 trace）；审批卡仅在有事件时出现在消息区 |

### 2.2 明确不做 / 已移出本批

- **技能（全部不做）**：用户裁定“这个是能力包功能缺陷，先登记债务”，不纳入首页 P1：
  - 不做技能 UI/技能库入口，不发送 `skill_ids`，不显示假技能列表。
  - 已登记 `docs/design/gen2/agent-skills-capability-debt-2026-12-25.md`（commit `def2466f1`）：
    - `DEBT-SKILLS-01`：skills 能力包缺 `platform` scope（resolve/defaults/管理端/`00082_skills.sql` CHECK；后续迁移需 SQLite + 真 PG）。
    - `DEBT-AGENT-SKILLS-01`：平台 Agent 技能选择/下发/注入链路缺失（Web `skillIds` 不进请求；Go profile 无 resolved skills；Node 默认静态 profile 无技能）。
  - 已明确拒绝方案 A（消费端 `platform → global` 映射，绕开能力包门面）；未来修复只能由 skills 能力包拥有 `platform` scope（B 方向），且不得在消费端映射。
- **附件上传、`@` 引用**：不做（P0 排除项保留）。
- **permission mode / 浏览器 capabilities 端点**：permission mode 仍是待裁决设计稿（`agent-reasoning-permission-mode-recon-design-2026-12-24.md` §9.1 明确未裁），不接、不伪造 `permissionModes`；浏览器 capability 投影端点不在本批。
- **平台业务工具**：`DEBT-AGENT-B4-TOOLS-01` 仍未做，`platform/self` 继续零工具/零业务 context。

### 2.3 本轮尚未决定/需在设计稿中落定的细节

1. **设置视图分区**：`AgentPanelSettings` 当前包含默认发送方式、推理、模型、权限、技能、能力只读明细、扩展槽。首页复用时，**权限段和技能段应隐藏/不展示**（permission mode 未裁、skills 出批），还是保留“未声明/不可用”的诚实空态？建议：隐藏技能段与权限切换（或只读不可用），保留默认发送方式、推理、模型。需要在设计中写清。
2. **首页数据装载架构**：**尚未定方案**。当前 `useAgentData` 写死全局 `useAgentStore`、且挂载即 `openSession(declaration)` 取最近会话；首页需要：挂载后拉模型目录/会话列表但**不打开最近会话**，历史切换时按 sessionId 加载快照。候选方向：抽 store-aware 的数据装载 hook/共享函数，panel 仍用全局 store + restore-latest，home 用局部 store + blank 起步。设计时需定“不出现第二份查询编排、不破坏浮窗行为”。
3. **按 sessionId 打开会话的端口**：现有 `AgentTransport.openSession(declaration)` 只选当前 scope 最近非归档会话，无 sessionId 入参；需扩端口/适配器（如 `openSession(declaration, signal?, options?)` 或新窄方法）复用后端已有 `GET /agent/sessions/{sid}` + `/messages` + `/context` + `/trace` + `/runs` + `/getRun`，不改后端合同。
4. **历史/会话切换细节**：宽屏内联侧栏 vs 覆盖抽屉；切换时 abort 旧 SSE/队列/审批、忽略迟到结果（账号 scope + 请求代际守卫）；选中会话若有非终态 run 如何重新挂接（可复用 `openSession` 已有“只对非终态 run 自动订阅”规则）；切换**不取消后台 run**；新建/返回仍走 `onExit` 回 landing。
5. **轨迹数据刷新**：`AgentContextTrace` 目前直接读全局 `useAgentStore`；需改成纯 props 或可注入 store。`trace` 只在会话快照加载时带入；切会话时从 `openSession`/trace 接口加载；新会话 run 结束后轨迹如何更新（建议一次性在进入轨迹视图或 terminal 后拉取，**禁止轮询**）。
6. **队列 + composer 结构**：首页 `AgentHomeComposer` 是 P0 专属轻量输入器（固定 2 行、无候选/附件/控件）。P1 需要加：队列托盘、queue/interject 切换、模型/推理控件、上下文环、停止/发送；建议抽出/复用现有 `AgentMessageQueue`、`AgentControls`、`AgentContextRing`、`useAgentComposerHeight` 等，不复制逻辑；是否同时修掉 deferred minor（自适应高度）可一并决定。
7. **审批卡位置**：`AgentHomeConversation` 复用 `AgentApprovalCard`，建议放在消息列表 footer（与 `AgentPanel` 一致）或 composer 上方；`onRetryMessage` 已有 SSE stream-error 的 `retryRun()` 逻辑不要回退。

---

## 3. 关键代码现状与证据（接手先读这些）

### 3.1 前端（`web/src`）

- `features/agent/hooks/use-agent-conversation.ts`
  - 唯一协议实现：发送、幂等键、run 发现、SSE 归约/重试、取消、队列读/改/插队/撤回/暂停、审批决定（含拒绝理由作为 interject 用户消息发送）、`startPrompt`、`retryRun`。
  - 已支持可选注入 store（首页局部 store、浮窗全局）。
  - **缺口**：无 `switchSession`、无 rename/archive 动作；不负责加载模型/技能/会话（这是 `useAgentData`）；`submitPrompt` 里 `refs: []`（技能不做，无需改）；运行中重试等已具备。
- `features/agent/hooks/use-agent-data.ts`
  - 挂载即 `openSession(declaration)`；加载 `listModels` / `listSkills`（platform 会 400）/ `listSessions`；全部写入全局 `useAgentStore`。目前只被 `AgentPanelHost` 调用。
  - 首页不调用它，所以首页 store 的 `models/skills/sessions/trace` 为空；模型选择/轨迹需 P1 接上。
- `features/agent/hooks/use-home-agent-conversation.ts`
  - 每次挂载 `createAgentStore()` 局部 store；StrictMode 微任务延迟后 `startPrompt`；返回 `AgentConversationActions`。
- `features/agent/ui/home/agent-home-conversation.tsx`
  - P0 极简：`AgentHomeHeader` + 消息滚动容器 + `AgentHomeComposer`；消息复用 `AgentMessageList`；仅对 `*:stream-error` 接 `retryRun`；无审批卡、无队列、无模型/推理/上下文、无历史/设置/轨迹。
- `features/agent/ui/home/agent-home-composer.tsx`
  - P0 文本输入 + 发送/停止；固定 `rows={2}`、Enter 直接 `send('queue')`；无队列托盘、无模式切换、无控件。
- `features/agent/ui/agent-panel.tsx` / `agent-panel-host.tsx`
  - 全局悬浮面板：侧栏 `onSelect: () => undefined`（**历史选择未接线**）；已有 `AgentApprovalCard`、`AgentComposer`（含队列托盘、控件）、`AgentPanelSettings`、`AgentContextTrace`、`AgentSkillLibraryModal`；全局 `useAgentData` 挂载时打开最近会话。
- `features/agent/ui/agent-context-trace.tsx`
  - 直接 `useAgentStore` 读 `traceStats/traceRows`，P1 需解耦成 store 注入/纯 props。
- `features/agent/ui/agent-panel-settings.tsx`
  - 纯 props；含默认发送方式、推理、模型、权限、技能、能力明细、扩展槽；P1 复用需处理权限/技能分区（见 §2.3）。
- `features/agent/ui/agent-skill-library-modal.tsx`
  - 直接读全局 `useAgentStore`，按钮 disabled；**本批技能不做，别动它**（除非为保持浮窗行为不受影响）。
- `app/adapters/agent-capability-ports.ts`
  - 真实适配器：`openSession`（目前只取最近会话；用 `listSessions` + `sessionHistory` + `getRun` + `loadSessionMessages` + context + trace）、`sendMessage`、SSE、队列、审批、模型、skills（`options.skills.resolveSkills(scope.kind)`，platform 会 400）、`renameSession`/`archiveSession`/`deleteSession`、`listRuns/getRun/cancelRun`。
  - **缺**：按 sessionId 打开/加载；`AgentTransport` 端口需在 `features/agent/api/ports.ts` 同步扩展（端口只收自有类型）。
- `app/routes/creation-route.tsx`、`app/routes/home-agent-route.ts`、`app/routes/route-modules.ts`
  - `CreationHomeRoute` 持有 `PendingStart { prompt, idempotencyKey, accountScope }`；账号 scope 变化清 pending 回 landing；`AgentHomeConversation` 生产端口由 `useAgentProductionPorts` 经 `runtime.appAgentAdapter` + `skillsRuntime.appSkillsAdapter` 注入；`props.ports` 可覆盖供测试 fake。
- 现有可复用组件：`AgentMessageList`、`AgentApprovalCard`、`AgentMessageQueue`、`AgentControls`、`AgentContextRing`、`AgentContextTrace`、`AgentPanelSettings`、`AgentSessionSidebar`、`AgentViewHeader`、`AgentComposer`（可参考其队列/模式切换/高度逻辑，但不要直接把浮窗布局/状态耦合进首页）。

### 3.2 后端 / Node（P1 预计无需改动）

- 后端已具备 P1 所需全部读/写接口（通过现有 `capabilities/agent` 已接）：
  - 会话列表/详情/历史 runs/messages/context/trace；runs、run 详情、取消；run SSE；队列 GET/PATCH/POST + 消息编辑/撤回；审批 decide；rename PATCH、archive POST、delete DELETE。
- Go 平台/Node 侧：`platform/self` profile/context 最小支持已落地；不要改 Node loop、平台 v1 契约或 Agent 表（`DEBT-R02B-01` 提示平台 v1 跨端 manifest 仍欠账）。
- 若 P1 纯前端 + 适配器（按现状判断应如此）：不改 SQL，不需要 PG；窄测 + typecheck + i18n + guard + build + size。

### 3.3 本轮之前已确认的相关裁决（设计时必须遵守）

- 首页方案 A：`docs/superpowers/specs/2026-12-25-home-agent-entry-design.md`（两态、局部 store、单协议、无 URL、刷新/新建回 landing、浮窗不变、`platform/self` 零工具）。
- Agent SDK v2 面板/会话规则：`docs/design/gen2/agent-sdk-v2.md` §2.1–2.2、`agent-sdk-v2-interfaces.md` §5.1–5.3 + 文末 R02b 声明（Node 为唯一 Agent 写者；Go 只保留 `/agent/*` 网关与平台 v1；切换作用域/账号废弃旧订阅、忽略迟到响应、不取消后台运行；归档/删除语义；空白草稿不落库）。首页刷新回 landing 是该页面面的有意例外。
- Reasoning / permission / 审批 / 技能 / tools：
  - `docs/design/gen2/agent-reasoning-permission-mode-recon-design-2026-12-24.md` §9–§10：reasoning P1 已落（Pi 词表、`logicalmodel` 声明真源、OpenAI 两协议请求侧、Node 快照冻结、thinking 回程不做）；B2 `toolCalling/vision` 保持未声明，不伪造；B1 拒绝理由作为 `mode: interject` 的 user 消息，不进审批 decision；`interject` 只是队列消息、不是 run 内 steer；permission mode 未裁（P1 不做）；B4 平台工具推迟（`DEBT-AGENT-B4-TOOLS-01`）。
  - `docs/design/gen2/agent-loop-provider-boundary-2026-12-24.md` §10：权限权威只在 Go/Node host tool runtime，不进 loop provider；v1 不做 in-run steering；不改 loop provider 契约。
  - `docs/design/gen2/declaration-ledger.md`:39 `DEBT-R02B-01`；`docs/design/gen2/agent-skills-capability-debt-2026-12-25.md` 两条技能债务。
- 前端/工程硬约束（`AGENTS.md`）：features 不跨域 import、跨域只在 `app/`；能力包合同优先；单一职责六层文件（§7.10）；i18n 单一内核 + messages + codegen/check；禁轮询（G37/G8）；Radix/shadcn/lucide/Tailwind + 现有 token，不引第二套主题/UI 库；无 E2E/RUM/SSR；窄测试 + guard/typecheck/build/size；不做无授权顺手改。
- PR #55 审查裁决：`AgentContextTrace` 等若被首页复用，必须解决全局 store 泄漏（注入局部 store 或纯 props）；不自动滚动等 deferred minors 见 §7；`Ctrl/⌘+J` 浮窗行为保持不变。

---

## 4. 下一个会话的建议起点（按 brainstorming 架构路径）

1. **不要直接写代码/计划**：先完成设计澄清（最多剩 2–3 个设计细节，见 §2.3，通常可在设计稿里给出推荐并让用户确认）：
   - 设置视图的权限/技能分区处理；
   - 数据装载与按会话打开端口的共享方案（不复制查询编排、不改变 panel 行为）；
   - 历史切换响应守卫/迟到响应处理、trace 加载时机（无轮询）。
2. 按 brainstorming 路径：在对话中分节呈现设计并取得用户确认（重点是模块/端口/状态流/测试/验收）→ 写 P1 设计稿（建议 `docs/superpowers/specs/2026-12-25-home-agent-p1-design.md`）→ 用户审阅 → 用 `writing-plans` 写实施计划 → 再实施。
3. 设计稿必须显式记录两处对旧裁决的改判：
   - P0 §1.4 排除项中队列、审批、模型/推理、上下文环、历史、设置/轨迹纳入 P1；附件、`@`、技能仍不做；permission mode 仍未裁；
   - 原“运行中 Enter 固定 queue、无队列 UI”改为 queue/interject 切换 + 完整队列托盘。
4. 实施时用 TDD 窄测试覆盖（参考）：
   - 首页数据装载（局部 store 拿到 models/sessions，**不触发 openSession 恢复最近会话**；不写全局 store）；
   - 历史切换（A→B→A、旧订阅 abort/迟到响应丢弃、不取消后台 run、加载旧消息/context/trace、账号切换清态）；
   - 队列托盘与 sendMode 切换（运行中 Enter 按当前模式，暂停/恢复/编辑/插队/撤回走真实 hook/端口）；
   - 模型/推理控件（selected model 的 reasoning 选项过滤、POST 带 `model_id`/`reasoning_level`；权限控件不出现/不可用）；
   - 设置视图（默认发送方式、模型、推理；不显示不可用技能/权限假入口）；
   - 轨迹视图（局部 store 注入；进入/切会话拉取 trace；空态正常、无轮询）；
   - 审批卡（fake SSE/getRun 产生 approval → 卡片渲染、allow/skip/defer 调用 `decideApproval`、拒绝理由作为 interject 消息发送）；
   - 浮窗回归（`agent-panel.mount.test.tsx` / `agent-panel.connected.test.tsx` 全绿，全局行为不变）。

---

## 5. 上轮验证命令（供参考；P1 按实际改动窄跑）

- web（workdir = `web`）：
  - `bun test src/features/agent/model/store.test.ts src/features/agent/hooks/use-agent-conversation.store.test.tsx src/features/agent/hooks/use-agent-conversation.start.test.tsx src/features/agent/ui/home/agent-home-conversation.test.tsx src/features/agent/ui/agent-panel.mount.test.tsx src/features/agent/ui/agent-panel.connected.test.tsx src/features/creation/ui/creation-pages.mount.test.tsx src/app/routes/home-agent-route.test.ts src/app/routes/creation-route.test.tsx src/app/adapters/agent-capability-ports.test.ts src/features/agent/model/panel-config.test.ts`
  - `bun run typecheck` / `bun run i18n:check` / `bun run guard` / `bun run build` / `bun run size`
- backend（workdir = 仓库根）：`go -C backend test ./assembly -run 'TestAgentWorker(Profile|ContextFetch|Tools)' -count=1`
- 环境约束：Windows PowerShell 5.1 不支持 `&&`/`||`，命令分开写或用 `;`；shell 中指定 worktree workdir；不要打印或提交 `.local` 密钥。

---

## 6. 已知遗留 / deferred minors（P0 审查，非本批必须）

- 错误卡点“重试本轮/重试”回填后不自动把焦点还给输入器；
- `AgentHomeComposer` textarea 固定 `rows={2}`、无自适应高度（P1 若改 composer 可顺手评估）；
- 首发失败后用户改写草稿再重试时，pending 气泡仍投影初始 `start.prompt`（P1 可保持）；
- 不自动滚动到最新消息（上一轮裁决维持；若要改需用户确认）；
- `AgentHomeConversation` 的 pending 气泡/审批/队列等与 `useAgentConversation` 的边界，设计时注意不要复制 reducer/协议逻辑。

## 7. 纪律提醒

- 当前分支未 push；不要主动 push / 开 PR，除非用户要求。
- 未跟踪 `docs/superpowers/plans/2026-12-25-home-agent-entry-review-draft.md` 保持原样，不提交。
- 设计稿/计划/债务等共享文档的写域与提交由当前会话独占；实现后保持 worktree 干净，只留该未跟踪草案。
- 本批不做 PG/SQL/真实外部上游验证，不要声称已验证；若后续误触 SQL/迁移再按 `AGENTS.md §10` 做 SQLite + 真 PG。
