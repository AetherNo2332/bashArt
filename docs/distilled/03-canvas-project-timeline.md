# 支柱 3 业务逻辑蒸馏：画布、项目、时间线与姿势库（叠加 Canvas 2.0 定稿）

> **旧仓坐标基线**：`D:/DevProjects/pr10-agent-sdk-v2`（HEAD `1b8377ae5`，只读查证）。  
> **新仓落点**：`modules/canvas`（Slice 3，按 `docs/design/gen2/canvas2/*` 绿地构建）、`modules/project`（Slice 3）、外围 `timeline` / `poselibrary`（Slice 5 按准入规则落包）。

---

## 一、旧仓体量对照（解释为什么必须用 Canvas 2.0 重写实现）

| 模块 | 旧仓体量 | 旧实现病灶 |
| --- | --- | --- |
| `backend/internal/canvas` | 751 文件 / **87,722** 生产行 | `agentadapter/` 占 53,165 行；`commands/upstream_pure.go` 4,046 行 + `planner.go` 629 行；12 方法 `canvas.Host` + `Host.CanvasCommands()` 回环；三条写路径并存 |
| 前端 `pages/canvas/` + sync | 64+ 文件 / **22,859+** 行 | `project.tsx` 4,280 行、`canvas-event-consumer.ts` 871 行、`user-data-sync.ts` 2,003 行 |
| `backend/internal/canvascommand` | 12 文件 / 1,203 生产行 | 本身具备 compile/gate/plan/execute 形状，但旧仓靠 `Host.CanvasCommands()` 反向构造 |
| `backend/internal/project` | 50 文件 / 5,953 生产行 | `ProjectLegacy` 与 `ProjectRuntime` 双服务并存 |
| `backend/internal/timeline` | 8 文件 / 1,344 生产行 | 独立 FFmpeg/Whisper 管线 |
| `backend/internal/poselibrary` | 10 文件 / 1,527 生产行 | 独立姿势库与同步导入 |

---

## 二、✅ 已验证的旧仓业务逻辑（继承核心规则与参数边界）

### 1. 节点、字段与校验边界
- **节点内容与结构几何门限**（`capability/builtin.go:4-144`、`document_format.go:13-124`）：
  - 标题 `<= 240`、正文 `<= 16,000`（文档类 `<= 1MB`）、坐标 `[-1e6, 1e6]`、`width/height [1, 100000]`、`fontSize [8, 120]`；
  - 四域字段语义：`metadata.prompt`（内容）、`metadata.generationSettings`（持久化设定）、`metadata.inputBindings`（槽位/参考声明）、`metadata.task*` + `outputs[]`/`currentOutputId`（运行态）；
  - 安全防线：禁内嵌 `data:image/`/`video/`/`audio/`；字段深度 `<= 64`、体量上限校验、严禁 `__proto__/prototype/constructor` 原型污染键；命令幂等 `OpID/MutationID` 同键同体返原回执，同键异体拒收冲突。
- **引用归一语义**：连线、`@mention`、资产绑定最终收敛成编号引用 `ref1..N` + 角色 + 媒体；`convert`/`character` 等特殊节点写/建约束继承业务意图；编辑层（`slot`）与提交快照层（`task`）职责分离。
- **Timeline / PoseLibrary / Project 边界**：
  - `edit_timeline`：`1..10000` ops、`tracks <= 1000`、`clips <= 10000`、`startMs+durationMs <= 1e12`、`volume [0, 10]`（`commands/timeline.go:8-229`）；服务端渲染默认 `1920x1080`（`[16, 4096]` 偶数、`30fps`、`44100Hz`、纵横比偏差 `<= 3%` 自动裁切，`timeline/render_plan.go:101-348`）。
  - `PoseLibrary`：JSON `<= 16MB` / `20,000` 条、原图 `<= 20MB`/`8192px`/`40MP`、同步 `4` worker/`40s` 预算/单批 `<=40`、用户单次插入 `<= 16`（`poselibrary/service.go:28-48`）。
  - `Project`：单次导入 `1..2500` 章、替换分镜 `1..200` 镜头（单镜 `<= 6` 资产版本）、候选 `1..100`；`ProjectStatusArchived` 禁改写禁建生成任务；`DeleteProject` 查全关联画布 `ActiveTaskCount > 0` 即拒绝；`validateStoryboardOccupancy` 禁覆盖有在途任务的分镜行。

### 2. 权限与脱敏边界
- 写入前校验 `Principal` 非 viewer、账户 active 与所有者/作用域授权；未注入端口 fail-closed；版本恢复仅限 `owner`。
- 公开分享脱敏：32B 随机令牌存 SHA-256 哈希与密文，有效期 `0..365d`；分享投影剥离 `chatSessions`/`apiKey`/`storageKey`/`task*`/`references` 等私有数据；资源下载按当前公开投影重新计算 `allowedResources` 白名单，非引用资源一律 `404`。
- Agent 命令禁止模型透传虚假版本号或 `snapshotHash` 绕过服务端新鲜度裁决。

---

## 三、❓ 待确认的假设
1. `ProjectLegacy` 的 6 个旧接口在绿地 `modules/project` 是否需要全部重映射覆盖，还是随前端重构下线。
2. `poselibrary` 数据所有权在 Slice 5 究竟落为独立 `capability/poselibrary` 还是并入 `capability/assets`。
3. 公开分享链接与历史版本（`Read.History`）在 Canvas 2.0 首个可发布版本中的裁剪范围（例如历史快照条数上限是否沿用 `20`）。

---

## 四、🛠️ 明确改变与 Gen2/Canvas 2.0 绿地重写决定

> 新仓无历史存量数据与线上 cutover 负担，不建 `canvas1` 兼容层、不做双写、不迁 `legacymigrate`。

1. **按 Gen2 `canvas2/01`–`08` 彻底重写实现骨架**：
   - 平铺 8+1 子包：`node` / `slot` / `refs` / `view` / `edge` / `submission` / `write` / `read` + `store`，对外仅暴露 `Read` / `Write` / `Subscribe` 三个门面（表前缀固定 `canvas_*`）。
   - **取消整份保存、`planner`/`upstream_pure` 文档级差分、`Document` 对象、`materializer`（500ms 轮询）与 `mediaversions` 独立包**（版本历史退化成 `outputs[]` + `currentOutputId` + 指针 CAS；回写全走 `task.ResultSink`；连线只前端投影不落库）。
2. **落实 Gen2 最新三项关键定稿（2026-12-14）**：
   - **三面同级与 `op` 唯一**：`user` / `program` / `agent` 同走 `Write.Apply`；`OpID` 同体返回原回执、异体拒绝 `operation_id_reused`；订阅事件为唯一更新权威。
   - **结构字段统一声明 + 字段级 LWW**：`x/y/width/height/locked/scopeId` 进入同一 `node.Field` 声明表并显式列 `Readers`/`Writers`（`agent` 默认不写结构字段）；同 `(nodeId, path)` 后到覆盖前到（保留删改冲突、`scopeId` 移动与指针 CAS），取消 `OT/CRDT/presence`。
   - **未授权/已删读统一 `404` + `entity_deleted`**，并按 `08` 采纳 D1–D3（切模型保留/回退入写核、能力不可用 `fail-closed`、持久化 `settings.sizeSource`）。
3. **彻底退役域与子域**：
   - 严禁新建 `previs` / `director` 节点、`script` / `batch-table` 行表节点、`legacymigrate` 与 `agentadapter`（5.3 万行）；
   - `canvascommand` 的 `plan`/`execute`/`gate` 运行时全部迁归 **`agent` 侧（Slice 4）**，画布域内至多保留 `surface/agent/command/` 声明空位。
4. **节点渐进点亮顺序**：首批按 `text → draw → image/video/audio → convert → submap → frame` 顺序验证，配合 Golden 测试与合同测试逐类启用。
