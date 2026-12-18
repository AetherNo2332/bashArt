# 00 共享简报：老项目 canvas 域侦察（2026-12-15，范围已收窄）

> 本文件是本次并行侦察的**唯一共享前提**。开工前先读完整份，再读自己的派发单（派发单只说"你负责哪一块"，不重复这里的规则）。
>
> **2026-12-15 范围收窄（用户指令，覆盖此前版本）**：本次**只侦察 canvas 相关的前后端代码**。老仓库里 drama、shortplay、billing/payment、generation/生成链路实现、ecommerce、workbench、agent 内核、admin 后台等**一律不读、不测绘、不出 PRD**。

---

## 0. 边界（硬）

1. **侦察起止点是 canvas 代码所在的目录/包**：
   - 前端：`F:\Trae projects\open-ai-canvas-pr3\web\src` 下的 canvas 页面、画布内核、节点渲染、面板、状态与取数（`pages/canvas/**`、`components/canvas/**`、`services/**canvas**`、`stores/**canvas**`、`hooks/**`、`lib/canvas/**`、`types/canvas*`、`routes` 中 canvas 相关项）。
   - 后端：`backend/internal/canvas`、`backend/internal/canvascommand`、`backend/internal/handler` 下 `canvas_*.go` 与 canvas 路由注册处；canvas 相关的表与迁移、读写路径。
2. **canvas 与外部域的交界只记 canvas 侧**：画布提交任务、拉生成结果、资产引用、事件推送——只记录"canvas 这一侧做了什么、依赖了什么合同（端点/字段/事件）"，**不深入对方域实现，不为对方域出 PRD、不做代码地图**。一句话即可，不展开。
3. 老仓库只读：不写入、不安装依赖、不跑构建/测试。新仓库只写派发单指定的那**一个**文件，不得改其它文件、不得跑 build/test/install。
4. **不迁移、不兼容、不复刻**：不得建议"搬老代码""保留老接口""加兼容层"。项目未上线 cutover，没有存量。
5. **证据制**：每条结论带 `file:line` 或 codegraph 符号；查不到写 **`未验证`**。数字（行数/文件数）只作观测，不作结构判据。

---

## 1. 三份交付物与分工

| # | 交付物 | 谁写 | 文件 |
| --- | --- | --- | --- |
| ① | **canvas PRD 功能地图**（按用户可见能力组织） | 画布 PRD 子任务 | `10-canvas-prd.md` |
| ② | **canvas 代码地图（后端）**（入口 → 子模块 → 数据结构，带证据） | 后端代码地图子任务 | `11-canvas-backend-codemap.md` |
| ② | **canvas 代码地图（前端）**（同口径） | 前端代码地图子任务 | `12-canvas-frontend-codemap.md` |
| ② | **节点类型规格 + 交互规则规格**（可测断言） | 节点规格子任务 | `10b-canvas-node-and-interaction-spec.md` |
| ③ | **缺口清单**（对照 `docs/gen2` 尤其 canvas2 十篇 + `modules/canvas` 现状，反推待办） | 组织者汇总 reducer 产出 | `13-canvas-gap-vs-gen2.md` |

分工纪律：①以"用户看到/能做什么、按什么规则"为主，代码只作证据；②以"文件/符号/表/链路"为主，功能只作索引。两侧都别越界写对方的主线。

---

## 2. 目标态（新框架 canvas 侧）摘要

真相源：`F:\Trae projects\bashcanvas-tmp\docs\gen2\canvas2\`（`README` + `01`–`09`）、`docs/gen2/frontend-greenfield-construction-standard-2026-12-14.md`、`docs/gen2/domain-package-discipline-2026-12-14.md`、仓库根 `AGENTS.md`。冲突以原文为准。

### 2.1 canvas2 合同（已在 gen2 冻结）

- **字段是唯一真源，节点是字段的装配视图**。没有 Document 对象、没有整份保存、没有快照差分、没有 planner。`materializer`/`mediaversions` 不保留。
- 对外只有三个门面：`Read{Canvas,History}`、`Write{Apply(Command)}`、`Subscribe{Changes}`；`SubmissionView` 单独由 `submission` 装配，只有 `generation` 读。
- **`Command` = 一个 op = 一次 `Write.Apply`**，分配 `OpID` 与画布级 `revision`；op 内字段动作只有 `set`/`unset`；写面不接受 `edges`。
- `Surface`（user / program / agent）**同级**：同一写路径、同一字段声明校验、同一回执与冲突语义；写核不出现 `if surface == ...` 改变写语义。
- 字段归属以声明为准（`Readers`/`Writers`）；未声明给该面的字段被写入 → `invalid_command`。结构字段（`x/y/width/height/locked/scopeId`）默认只归 user+program。
- 幂等：同 `OpID` 同体 → 原回执；同 `OpID` 不同体 → `operation_id_reused`。
- 并发：同一 `(nodeId, path)` 多来源写入按服务端到达顺序 **LWW**，不拒绝不合并；`conflicts[]` 只报 `superseded` + 结构冲突（删节点、`scopeId` 移动、`currentOutputId` CAS）。不做 OT/CRDT、不做 presence。
- 变更权威分离：订阅事件是安装变更唯一权威；回执 `changes[]` 只作 ACK/水位。
- 游标 `nextCursor` 不透明；零事件 ≠ 追平，必须核对权威 head。
- 越权读统一 **404 + `reason=entity_deleted`**（不用 403）。
- 引用归一只有一个模块：槽位 / `@mention` / 资产绑定 → `refs` → `ref1..N`；槽位只有 `Kind`/`Label`/`Role`/`Source`，**不支持槽位级覆盖**；连线只是投影、不落库。
- 两层分离：画布存**意图**（参考哪个节点/哪版资产、prompt、ratio），`task` 存**事实**（冻结 settings + 实际资产 + fingerprint）；快照不回写画布。
- 画布不进提交写路径：`前端 → POST /tasks → task → worker → generation`；画布只用 `Write.Apply(Surface=program)` 回写 `lastTaskId`/`status`。`task` 只认 `foundation/submission.Submission`，不认识 node/slot/edge/坐标/revision。
- 首批节点：`text` / `draw` / `image` / `video` / `audio` / `convert` / `frame` / `submap`；`frame`/`submap` 互斥不嵌套，一个节点最多一个 `scopeId`。
- 不做：previs/director 系节点、行表节点（`script`/`batch-table`/storyboard rows）、分享与协同编辑、旧画布兼容层。

### 2.2 后端分层纪律（结论要落到这些概念）

- 域包唯一出口 `api/`（只导出接口/DTO/常量/错误分类）；外部能力在 `api/deps.go` 声明端口，`assembly/` 注入；禁 import 别域实现、禁跨域共享 ORM model / `*gorm.DB`。
- 域根只许：`api/`、`facade.go`（只别名/常量/单行转发）、`module.go`（唯一 `New(deps)`）、不变量子包（`node`/`slot`/`view`/`write`/`read`/`edge`/`submission`/`refs`…）、`store/`、`surface/{http,agent}`。禁 `domain/`、`application/`、`adapters/`、`shared/`、`common/`、`pkg/`、`utils/`。
- **薄厚原则**：业务域只做领域语义映射 + 编排（顺序与补偿是本分）；单价/计价/扣账/退款、幂等键、租约、资源 URL 签发、权限判定、模型能力探测、事件帧归能力包（域内出现即越界）。
- 契约边（只 import 对方 `api/`）/ 注入边（装配层适配）/ 实现边（只在 `assembly/`、`surface/`、`store/`）。

### 2.3 前端纪律（结论要落到这些概念）

- 目录按不变量切：`app/`（装配，业务永不 import）、`features/<域>/{ui,hooks,model,api,messages,index.ts}`、`shared/`、`services/{api,<副作用>}/`、`lib/`、`stores/`、`i18n/`。
- 六层单向：`ui → hooks → model`；`ui → api → services/api`；`messages/` 纯数据；`index.ts` 只再导出窄接口；跨域只 `import "@/features/x"`。
- **单一职责**（AGENTS.md §7.10）：一文件只属一层；JSX 不得与 IO / 全局事件监听 / 状态仓创建 / `z.object` 校验 / 文案表共现；页面文件只做装配。行数只做体检（> 400 行评审点名解释），不作闸门。
- 栈：React 19 + TS strict + Vite；Radix + shadcn（不引 AntD）；TanStack Query（服务端态）/ Zustand（跨 feature UI 态）/ localforage（大对象草稿）/ localStorage（小配置）分工不互换；`motion` 唯一动效库；i18n 唯一内核、禁模块级 `translate()`、切语言不 reload。

---

## 3. 已有覆盖（别重复）

| 文件 | 已覆盖 |
| --- | --- |
| `docs/build/recon/old-canvas-frontend-recon-2026-12-14.md`（45KB） | **画布页外观与交互测绘**：路由入口、顶栏/侧栏/停靠面板、工具条与浮层、视口缩放平移网格小地图连线、节点外观与类型枚举、选择与手势、属性面板、弹窗清单、设计 token、i18n、图标、动效库 |
| `docs/build/canvas-frontend-parity-plan-2026-12-14.md`（35KB） | 对齐方案 + 缺口 G-01~G-14 + 批次 P1–P6 + 三项已裁决 |
| `docs/build/canvas-construction-plan-2026-12-14.md`（68KB） | canvas2 施工计划 |
| `docs/build/recon/2026-12-15-feature-map/02-new-repo-current-state.md` | 新仓库现状（`modules/canvas` 与 `web/src/features/canvas` 已建/未建事实） |

→ 不要重测"长什么样、多少 px、什么颜色"。要测**功能与规则、数据与链路、以及 gen2 还没定死的行为**。

---

## 4. 老仓库定位与工具

### 4.1 canvas 相关目录（实测）

前端（`web/src`）：
- `pages/canvas/`：`project.tsx`（3971 行，单文件混装页面装配/Provider 编排/面板条件/编辑器外壳/视口/节点渲染/手势快捷键/取数同步）、`use-canvas-media-tools.ts`（2181）、`use-canvas-upload.ts`（1061）、`use-canvas-viewport-controller.ts`、`use-canvas-connection-controller.ts`（957）、`canvas-project-top-bar.tsx`；另有 `shared` 分享页
- `components/canvas/`：`canvas-viewport.tsx`、`canvas-node.tsx`（950）、`canvas-node-content.tsx`、`canvas-node-media-content.tsx`、`canvas-node-status-content.tsx`、`canvas-node-toolbar.tsx`、`canvas-toolbar.tsx`、`canvas-connections.tsx`、`canvas-mini-map.tsx`、`canvas-zoom-controls.tsx`、`canvas-workspace-panel.tsx`、`canvas-active-task-panel.tsx`、`canvas-timeline-dialog.tsx`（1065）、`canvas-script-node.tsx`（1042）；`previs/**` 只需确认其为 previs（不在范围）
- `lib/canvas/**`：`node-registry/definitions/builtin-nodes.tsx`、`canvas-node-spec.generated.json`、`tool-registry/definitions/*`、`canvas-theme.ts`
- `services/`、`stores/`：canvas 相关（自行 grep `canvas`）；`types/canvas.ts`

后端（`backend/internal`）：
- `canvas/`：639 文件 / 10 万行（含 `application/`、`domain/`、`agentadapter/`、`store`、`creationplatform` 消费点）
- `canvascommand/`：12 文件 / 2028 行（命令/op 形状）
- `handler/canvas_*.go`：`canvas_events.go`、`canvas_history.go`、`canvas_realtime.go`、`canvas_share.go`、`canvas_storyboard.go`、`canvas_ports.go`、`api.go`（路由注册）
- 表与迁移：自行 grep `canvas_` 前缀迁移与 model

### 4.2 API 契约与路由

- `backend/internal/handler/openapi.yaml`（293KB、239 路径）= 已有契约；`openapi-route-baseline.txt`（404 行）= 未入契约的存量路由。
- 汇总索引：同目录 `01-api-route-inventory.md`。
- 前端路由：`web/src/router.tsx`（`/canvas`、`/canvas/:id`、`/share/canvas/:token`）。

### 4.3 codegraph（索引已就绪，必须用）

CLI：`codegraph`（`F:\npm\codegraph.ps1`），老仓库索引：6,808 文件 / 116,812 节点。**必须带 `-p`**：

```powershell
codegraph status -p "F:\Trae projects\open-ai-canvas-pr3"
codegraph query "ApplyCommand" -p "F:\Trae projects\open-ai-canvas-pr3" -l 20
codegraph explore "画布节点字段写入与版本冲突" -p "F:\Trae projects\open-ai-canvas-pr3"
codegraph node "DocumentService.Apply" -p "F:\Trae projects\open-ai-canvas-pr3"
codegraph callers "xxx" / callees "xxx" / impact "xxx" -p "<old>"
codegraph files -p "<old>" --filter backend/internal/canvas --format flat
```

用法：codegraph 找入口与调用链 → 直接 Read 确认语义与行号。**"相关符号"不等于事实**。

---

## 5. 输出规范

八节结构（②类文档可把重心放在 3/4/5 节，但不得少节）：

```markdown
# <主题>（只读侦察，2026-12-15）

## 1. 范围与边界（读了什么、没读什么、外部域只记接口）
## 2. 能力清单（①类：PRD 级表格；②类：入口清单）
| ID | 能力/入口 | 用户可见行为与规则 | 入口（路由/按钮/快捷键） | 数据与接口 | 老代码落点 file:line | 成熟度 |
## 3. 代码地图（入口 → 子模块 → 数据结构，带 file:line）
## 4. 不变量与可测断言（必须永远成立 + 失败语义 + 能写成窄测试的断言）
## 5. 与 canvas2 / 新框架的对应关系
| 老能力/老结构 | 新落点（modules/canvas 子包 / features/canvas 层 / 能力包端口） | 理由 | 越界或冲突 |
## 6. 反推待办（本侧还要做什么；按正确形态写，不写"迁移"）
## 7. 老实现反模式（会出事的做法 + 证据 + 正确形态）
## 8. 证据索引（20–40 条 file:line，按主题分组）
```

质量线：中文；表格优先；每条带行号；成熟度取 `完整可用 / 半成品（有 UI 无后端 或有后端无 UI）/ 仅后端 / 仅前端壳 / 已废弃`；不得出现"整体重构""以后优化"这类无落点表述；单文件 ≤ 60KB。