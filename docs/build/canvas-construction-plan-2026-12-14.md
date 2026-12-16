# Canvas 施工划分（S0–S6）

> **性质**：本项目 canvas 域的第一份施工文档。依据 `AGENTS.md` 与 `docs/gen2/`（`canvas2/` + 前端总纲 §6/§7），把"包怎么切、子模块怎么分、按什么顺序做、每批写哪些文件"定死。
>
> **状态**：划分已定，派发单已出（§10）。**后端基座与 `modules/canvas` 自 2026-12-14 起由外部协作者独立编写，本仓库暂不做后端**；当前施工只做前端 canvas 内核（§11），后端到了经 `services/api/canvas.ts` 适配。本文 §5 仍是我们内核的合同说明书，不再作为外协后端的输入约束。
>
> **不做什么**：本文不是设计稿重述，也不做老项目迁移计划。设计理由一律回到 `docs/gen2/` 原文。
>
> **图示**（`docs/build/diagrams/`，由 `scripts/diagrams/draw_canvas_arch.py` 生成；结构变了同批重画）：图 1 后端模块与依赖方向 · 图 2 前端模块与端口注入 · 图 3 写入/订阅链路与并发语义 · 图 4 字段三层、槽位统一与 refs 归一。

---

## 1. 范围与边界

**第一批目标（S1–S3）**：`text` 节点端到端可用——

```
创建画布 → 创建 text 节点 → 字段级 CRUD（create / set / unset）→ 读视图 → 收到变更事件
```

**边界**：

- 只做 canvas 域。`task` / `generation` / `assets` 不在本批实现：`task` 的泛化提交合同（§5.6）在 S6 与 canvas 的 `submission` 同批冻结形状，实现随 `task` 批次；`generation` / `assets` 只保留端口形状。
- **三个操作面同级，op 是唯一操作单位**：`user`（前端）/ `program`（回写）/ `agent` 在画布后端**同级**——同一条写路径 `Write.Apply`、同一套字段声明校验、同一个回执与冲突语义。本批只接 `user`，`program` 随 `task` 批次接，`agent` 的面按"形状先定、实现后接"处理：冻结 `Surface=agent` 的 op 形状与字段白名单，不建目录、不写实现。`Surface` 只是来源标注，不作权限依据。
- 不做 `previs` / `director`、行表节点（`script` / `batch-table`）、分享；**不做协同编辑形态**（光标 / presence / 逐字符合并），但做多来源同字段写入的 LWW 覆盖（§5.7）。
- 不做 E2E、不做老项目 golden 对比（对照的是本项目冻结合同）。
- 不做 legacy 兼容：没有 `canvas1`、没有整份保存、没有文档差分、没有 `materializer` / `mediaversions`、没有"一条 tool 通道 + 一条 command 旁路通道"的双通道形态——batch 编排建立在 agent 操作面**之上**，产出仍是普通 op（§5.2）。

---

## 2. 仓库落点

```text
go.mod                       module github.com/yyvan/bashcanvas-tmp   ← 已按 remote 落定（§8-①）
cmd/server/                  进程入口，只调 assembly
assembly/                    跨域装配，按用例一文件（canvas.go / canvas_http.go）
modules/canvas/              canvas 域包（§3）
capability/eventbus/         变更流能力包（S2）
capability/authz/            授权最小实现（S1，见 §8-④）
foundation/sse/              SSE 字节布局（帧编码，不含业务判断）
foundation/identity/         纯类型 Principal（无实现）
foundation/submission/       泛化提交快照合同（纯值类型，任何业务域产同一形状）
capability/task/             全局任务控制面（独立批次，不属于 canvas 范围）
migrations/canvas/           表结构，按域前缀集中
web/                         前端 SPA（§4）
```

**两条优先于 `canvas2/01` 的裁决**（新项目纪律取代老稿细节）：

1. **端口放 `modules/canvas/api/deps.go`，不建 `port/` 包**（R2 优先于 `canvas2/01` §3 的 `port/`）。
2. **表前缀 `canvas_`，不用 `canvas2_`**——模块名就是 `canvas`，R6 要求前缀与域包一致，"2.0"不是域身份。

---

## 3. 后端模块划分

### 3.1 包清单

按批次引入，**不进本批的包不建目录**（避免"先建个门面以后有人用"的预留式抽象）。

| 包 | 拥有的不变量 | 批次 | 允许依赖 |
| --- | --- | --- | --- |
| `api/` | 对外契约：`contract.go` / `deps.go` / `dto.go` / `errors.go` / `contracttest/` | S1 | `foundation/identity`（纯类型） |
| `node/` | 节点类型与**字段声明表**（唯一声明源：key ↔ 存储路径、Kind / 枚举 / 默认值 / 必填、`Readers` / `Writers` 归属面）+ 字段级静态校验 | S1（含结构字段，见 §8.2-3） | `foundation/identity` |
| `view/` | 字段行 → 节点视图（读模型装配）+ 字段版本区间 | S1 | `node`、`api.Deps.Store` |
| `write/` | 提交内核：字段级 CRUD（`set` / `unset`）、LWW 覆盖、幂等、结构 CAS、回执、变更集、软删级联 | S1 | `node`、`api.Deps{Store,ChangeSink,Authorizer}` |
| `read/` | 读面：视图 + 历史分页 | S1 | `view`、`api.Deps.Store` |
| `store/` | 持久适配（字段行 CRUD、单事务、幂等表、命令日志） | S1 | 只依赖 `api/dto` 的值与字符串路径，行级中性 |
| `surface/http/` | 入参校验、出参装配、SSE 端点 | S2 | `facade`、`foundation/sse`、`capability/eventbus/api` |
| `facade.go` | 三面聚合（只别名，零逻辑） | S1 | 各子包（仅别名） |
| `module.go` | `New(deps) (*Module, error)`，域唯一构造函数 | S1 | 各子包 |
| `slot/` | 槽位模型与写入校验（单来源、Kind、Role、版本钉住） | S6 | `node` |
| `edge/` | 槽位 → 边投影（只读、纯函数） | S6 | `node`、`slot` |
| `refs/` | 槽位 / `@` / 资产 → `ref1..N` 的唯一实现 | S6 | `node`、`slot` |
| `submission/` | 把画布语义装配成**泛化快照** `foundation/submission.Submission`（内容 + 设定 + `ref1..N` + `fingerprint`）；出域后不含 `nodeId` / `slotId` / 坐标 | 随 `task` 批次 | `node`、`view`、`refs`、`foundation/submission` |
| `surface/agent/` | agent 操作面适配：`tools/` 单步原语 + `command/` 其上的批量编排声明；运行时编排归 agent 侧 | 暂缓（形状先定） | `facade`、`foundation/toolapi` |

**为什么 `slot` / `edge` / `refs` / `submission` 不在第一批**：它们各自的唯一消费者（槽位 UI、连线渲染、`task` / `generation`）在第一批都不存在。按 `AGENTS.md` §3 的准入判据，"仅 1 个消费者且尚未出现"的抽象一律不建；`text` 节点没有槽位，也不需要提交视图。建了就是第五份真相的种子。

**与 `task` 的边界（硬约束）**：`task` 是全局控制面，必须能被 canvas 之外的生成入口复用（workbench 工具任务、drama 分镜、ecommerce 素材流），所以它**只认泛化提交合同** `foundation/submission.Submission`（§5.6），不认识 `node` / `slot` / `edge` / 坐标 / 画布 `revision`，也不按业务 `Kind` 分支业务规则。反过来，画布的能力组合顺序、失败补偿、槽位校验、`@` 解析、`ref1..N` 归一**全部留在 `modules/canvas`**，`task` 不得实现第二份。快照层是泛化纯值合同，不是 canvas 私有 DTO 的搬运。

### 3.2 依赖 DAG（硬约束，守卫按此出白名单）

```text
         facade.go（别名 + 接口）
    ┌────────┼─────────┬──────────┐
    ▼        ▼         ▼          ▼
  write     read   surface/http   （S6: submission）
    │        │
    │        ▼
    │      view ─────► node
    ▼        │
  store      └────────► node

允许： view→node   write→node   read→view,node
      store→（仅 api/dto 的值类型）
      surface/http→facade
禁止： view→write/submission/read   read→write   write→view
      node→任何同域子包              store→业务子包 / node
      任意不变量子包→facade.go / 兄弟 internal
```

两条与守卫白名单相关的口径（2026-12-14 复核补），不写清会有两个合法写法被判违规：

- **`module.go` 与 `surface/*` 是域根装配 / 适配面**，可 import `api/deps` 与 `facade.go`；上面第三条的"任意子包"只指**不变量子包**（`node` / `view` / `write` / `read` / `slot` / `edge` / `refs` / `submission`），而不含域根文件与 `surface/`。否则 S2 的 `surface/http` 一接线就红。
- **`store/` 实现 `Store` 端口时不 import `api/deps`**：用方法集结构相同的方式实现，由 `assembly/` 用 `var _ canvasapi.Store = store.New(...)` 做编译期断言。守卫的"`api/deps.go` 接口只允许 `assembly/` 引用"按**跨域**解释——同域实现方（`store/`、`surface/`、`module.go`）不算违规；被判违规的是别的域引用 `modules/canvas/api` 的端口接口。

- `write` 不 import `view`：回执与变更集只需要 `node` 的字段声明与 `Store`，读面装配不是写路径的输入（对应 blast radius = 0）。
- `store` 不认识 `node`：路径只是字符串，值只是 `json.RawMessage`。
- 端口实现只在 `assembly/` 与 `modules/canvas/store/`、`modules/canvas/surface/` 三个落点。

### 3.3 端口（`api/deps.go`）

| 端口 | 方法（自有类型） | 谁实现 | 批次 |
| --- | --- | --- | --- |
| `Store` | `LoadCanvas` / `LoadNodes` / `LoadFields` / `Commit(tx)` / `History` | `modules/canvas/store` | S1 |
| `Authorizer` | `Authorize(ctx, Principal, action, TargetRef) (Grant, error)`（`action` = read / write，一条授权轴；§8-④ 倾向由此取代原 `CanRead` / `CanWrite` 两方法） | `capability/authz` | S1 |
| `ChangeSink` | `Publish(ctx, Change) error` | `capability/eventbus` 适配器 | S2 |
| `ChangeSource` | `Subscribe(ctx, canvasID, cursor) (<-chan Change, error)` / `Head(ctx, canvasID)` | `capability/eventbus` 适配器 | S2 |
| `AssetResolver` | `Resolve(ctx, AssetRef) (Asset, error)` | `capability/assets` | S6 |
| `ModelCatalog` | `Capabilities(ctx, modelID) (Capability, error)` | `capability/generation` | 随 generation |

**禁止**：端口参数出现 `task.Input`、`generation.Input`、`eventbus.Frame` 等外部类型；**同一端口里出现第二条能力轴**——两种失败语义、两类消费者需求、或某个方法其实属于另一个外部系统——那就是两张清单，拆成两个端口。同一能力轴上的方法个数不是判据（§8 判据总则在 `AGENTS.md` §2.1）。

### 3.4 表与迁移

```text
canvas_canvases   (id PK, owner_scope, title, revision, epoch, created_at, deleted_at)
canvas_nodes      (id PK, canvas_id, type, scope_id, version, deleted_at)
canvas_fields     (node_id, path, value JSON, version, PK(node_id,path))   ← 唯一内容真源
canvas_commands   (op_id PK, canvas_id, actor, surface, base_revision, status, receipt JSON, revision, created_at)
```

四条硬规则：

1. **没有 edges 表、没有 document JSON 列。** 视图每次装配，需要性能时进缓存，不回写。
2. **`canvas_commands` 兼任变更日志**：订阅流 = 已应用命令按 `revision` 顺序回放，`revision` 即序列号。第一批不建独立事件表，避免"命令日志 + 事件表"两份真相；`final` 在本阶段恒为 true（一条命令一个批次），等批量写出现再引入批次内序号。
3. **幂等**：`op_id` 唯一；同 `op_id` 且命令体一致 → 返回原 `receipt`；体不同 → `operation_id_reused`。命令体摘要存 `receipt` 旁的 `body_hash` 列。
4. **软删**：`canvas_nodes.deleted_at`，字段行保留；删 `frame` / `submap` 时其 `scope_id` 下子节点同事务软删（只级联一层）。

### 3.5 HTTP 端点

统一响应信封 `{code, data, msg, reason}`（`code !== 0` 即失败，HTTP 状态与 `code` 都要表达真实失败）。

| 方法 | 路径 | 用途 | 返回 |
| --- | --- | --- | --- |
| POST | `/api/canvases` | 创建画布 | `{canvasId, revision}` |
| GET | `/api/canvases/:id` | 读视图 | `View`（含派生 `edges[]`） |
| POST | `/api/canvases/:id/commands` | 唯一写入口 | `Receipt` |
| GET | `/api/canvases/:id/history?cursor=` | 历史分页 | `{items[], nextCursor}` |
| GET | `/api/canvases/:id/changes?after=<cursor>` | 变更流（SSE） | `Change` 帧 |

- 越权读统一 **404 + `reason=entity_deleted`**（不用 403，避免存在性侧信道）；越权写 403 + `unauthorized`。
- 写面出现 `edges` 字段 → 直接 `invalid_command`，不忽略。
- `Surface` 只进回执与事件标注，不参与权限判断。
- **提交不在这些端点里**：生成走 `POST /tasks`（`task` 的 surface），画布只负责把内容 + 设定 + `ref1..N` 装配成 `Submission`；画布不调 `task`、不调 `generation`、不认识 provider。

### 3.6 守卫（canvas 具体化）

| 检查 | canvas 口径 |
| --- | --- |
| 导出面形态 | 导出方法与 interface 同轴、单向、唯一构造入口；跨轴导出、双向 interface、第二份通用能力实现 → 失败；符号 / 方法计数只出报告 |
| `New` 形态 | 每子包 `New(Deps) (*T, error)`；`Deps` 字段数 = 真实能力条数，每个 interface 只含一条能力轴 |
| 字段声明完整性 | 每节点类型字段 `Key` 唯一、`Path` 非空、`Kind` 与 `Surface` 合法；`runtime` 字段 `Writers` 只含 `program`；每个字段 `Readers` / `Writers` 非空 |
| 散落路径字符串 | `write` / `view` / agent 适配 / 前端不得出现裸存储路径字面量（如 `"geometry.x"`），字段 key 只引声明常量或生成物；`store` 例外（行级中性） |
| import 白名单 | 按 §3.2 DAG；`node` 零同域依赖；`store` 不 import `node` |
| 门面边 / 端口边 | `Deps` 出现 `node.Field` 这类纯值 → 应改门面边；`T` 字段出现兄弟具名类型 → 失败 |
| IO 名册 | `store` / `billing` / `assets` / `task` / `generation` / `audit` / `eventbus` 出现在 `internal/` 直接调用 → 失败 |
| blast radius | 改 `view/` 只命中 `view/`；`api/` DTO 变更需 PR 标注"契约变更" |
| 单包可构建 | `go build ./modules/canvas/...` 与 `go test ./modules/canvas/<sub>` 分开跑，不混 `./...` |
| 出域形状 | 交给 `task` / `generation` 的结构体（含嵌套类型与 JSON tag）出现 `nodeId` / `slotId` / `canvasId` / `scopeId` / `edge` → 失败 |
| 基础能力边界 | canvas 是消费域：业务子包零 IO、`store/` 是唯一持久落点且行级中性、DB 句柄只经 `assembly` 注入、运行期无 DDL、跨域只经 `api/`（细目见 §3.8 C1–C6） |
| 目录黑名单 | 域根无 `domain/` `application/` `adapters/` `ports/` `shared/` `common/` `pkg/` `utils/` |

### 3.7 测试分工

| 类型 | 落在哪 | 覆盖 |
| --- | --- | --- |
| 纯函数表驱动 | `node`、`refs`、`edge` | 字段 key 映射、排序全序、投影去重 |
| 子包不变量测试 | `write`、`view` | 幂等重放、同字段两来源后到覆盖（LWW）与 `superseded` 通知、结构冲突（删除-编辑 / `scopeId` 移动 / 指针 CAS）被拒、运行域拒写、软删级联、槽位单来源 |
| 契约测试 | `api/contracttest/Run(t, New)`，由 `read` / `write` 消费方调用 | 三面的请求/响应形状与冻结合同逐字段一致 |
| 消费侧安全不变量 | `surface/http`、前端订阅 | 06 §4 六条（跨 scope 拒绝、不覆盖未确认、不重复安装、不遮蔽远端新增、通知不触发全量读、部分应用不得确认） |

**不移植任何老项目测试**；测试随实现同批交付。

### 3.8 基础能力边界：canvas 是消费域，不直接读写数据库等基础能力

> 2026-12-14 用户口径：canvas 作为**消费域**，不允许直接对数据库、缓存、对象存储、消息总线、模型目录这些基础能力读写。落到可执行规则如下。

| 规则 | 内容 | 守卫怎么判 |
| --- | --- | --- |
| **C1 业务子包零 IO** | `node` / `view` / `write` / `read` / `slot` / `edge` / `refs` / `submission`、`facade.go`、`module.go` 不得 import 任何基础能力实现（`database/sql`、ORM、redis、对象存储 SDK、HTTP client、`eventbus` 实现、`repository`） | AST import 黑名单，命中即失败 |
| **C2 唯一持久落点** | 只有 `modules/canvas/store/` 可以接触持久层，且只实现 `api.Deps.Store`；它不 import 任何业务子包，只认字符串路径 + `json.RawMessage` 行 | `store/` 的 import 里出现 `node` / `view` / `write` / `read` 即失败 |
| **C3 句柄只经装配注入** | `store.New(driver Driver)`，`Driver`（连接、事务、执行器）由 `assembly/` 从基础设施传入；canvas 不认识 DSN、连接池、事务管理器、重试策略 | 业务代码出现 `*sql.DB` / `*gorm.DB` / `Begin()` / `Ping()` 类型或调用即失败（仅 `store/`、`assembly/` 允许） |
| **C4 表归域、DDL 不进运行期** | `canvas_*` 表结构与迁移归 canvas（R6），只放 `migrations/canvas/**`；运行期不建表、不改列、不做 `AutoMigrate` | 生产代码出现 `AutoMigrate` / `CREATE TABLE` / `ALTER TABLE` 即失败 |
| **C5 跨域只经 `api/`** | 其他域读画布数据只能经 `modules/canvas/api` 的 DTO，不许直读 `canvas_*` 表、不许共享 ORM model | `go list` 邻接表 + 表名字符串扫描 |
| **C6 事件与订阅不自己造** | 变更发布只经 `ChangeSink`，订阅只经 `ChangeSource`（`capability/eventbus` 适配注入）；canvas 内不建事件表、不写 SSE 帧 | `write/` 里出现事件表写入或帧编码即失败 |

**不削弱已有裁决**：`store/` 留在 `modules/canvas/store/` 是 `AGENTS.md` §4 允许的"持久适配"落点，不是"canvas 直连数据库"；判断标准是**业务子包零 IO + 句柄由装配注入 + store 行级中性**这三条同时成立。若将来把 `store` 挪到共享基础设施，只需换 `assembly` 的注入点，`api.Deps.Store` 与业务子包零改动——这正是端口边要买的东西。

---

## 4. 前端模块划分

### 4.1 落点

```text
web/src/
├── features/canvas/
│   ├── ui/           视口、节点渲染、属性面板、冲突条
│   ├── hooks/        会话装配、命令构造、拖拽/缩放
│   ├── model/        真源 store、selector、投影、wire→model 映射
│   ├── api/          transport 端口的实现（http / fake）
│   ├── messages/     zh-CN.ts / en-US.ts（本域唯一文案落点）
│   └── index.ts      本域唯一对外门面
├── app/
│   ├── routes/canvas-route.tsx        路由级懒加载
│   ├── providers/canvas-session.tsx   注入 transport（真 / fake）
│   └── mock/canvas-fake.ts            开发期 fake（不进生产构建）
├── services/api/canvas.ts             wire 合同 + http 门面
└── i18n/                              唯一内核 + codegen 注册表
```

`features/canvas` 是一个域、一个 `index.ts`；节点类型、视口、面板、投影都是**域内子模块**，不拆成平级 feature。

### 4.2 六层职责

| 子模块 | 做什么 | 禁止 |
| --- | --- | --- |
| `ui/` | 视口壳、节点外观、属性面板、冲突条、工具栏 | 直接 `fetch` / 调 `services/api`；跨域 import |
| `hooks/` | 命令构造（`OpID` / `BaseRevision`）、会话装配、拖拽/缩放手势、订阅生命周期 | import `ui/`；把 CAS 逻辑写进组件 |
| `model/` | 规范化真源（节点/字段/`revision`/待确认队列）、selector 派生视图、本地视觉边投影、wire→model 映射 | 触碰 React、路由、存储 IO |
| `api/` | 实现 transport 端口：真实 HTTP 与开发 fake 两套，形状同源 | 写业务规则、拼 provider payload |
| `messages/` | 译文（节点类型名、冲突提示、写面错误文案） | 逻辑、跨域 import |
| `index.ts` | 只再导出窄接口与页面入口 | 内联实现、业务逻辑 |

### 4.3 端口与 IO 名册

canvas 需要三样外部能力，**全部端口化，由 `app/providers/canvas-session.tsx` 注入**：

```ts
// features/canvas/model/ports.ts（本域声明，app 注入）
interface CanvasTransport {
  read(canvasId: string): Promise<View>
  apply(canvasId: string, cmd: Command): Promise<Receipt>
  changes(canvasId: string, cursor?: Cursor, signal?: AbortSignal): AsyncIterable<Change>
}
interface CanvasClock { now(): number }          // OpID 生成可单测
interface CanvasProjectionStore {                // 视觉边 localforage，键为 (账号 scope, canvasId) 复合键
  load(scope: string, canvasId: string): Promise<Edge[]>
  save(scope: string, canvasId: string, edges: Edge[]): Promise<void>
}
```

IO 名册命中即端口边：`fetch`、`EventSource` / SSE、`localforage`、路由跳转、`crypto.randomUUID`（经 `CanvasClock` 或注入的 `newOpId`）。业务组件里出现上述任一 → 守卫报错。

### 4.4 状态分层（真源 / 视图 / 投影）

| 层 | 落点 | 内容 | 纪律 |
| --- | --- | --- | --- |
| 真源 | `model/store.ts`（Zustand 实例） | `entities.nodes` 规范化、`revision`、`pending[opId]`、`conflicts[]` | 只由 `apply` 回执与 `changes` 事件写入；服务端实体是唯一事实 |
| 视图 | `model/selectors.ts` | `nodes[]`、`edges[]`（由槽位/字段派生）、选中集合 | 纯函数派生，**不写回真源** |
| 投影 | `model/projection.ts` | 手工连线（视觉边） | 只进 `localforage`，键为 `(账号 scope, canvasId)` 复合键；随画布会话关闭清空、重载由字段重解析；不进导出、不期望跨设备还原 |

- `CanvasTransport` 之外的组件不持有 `revision`；`BaseRevision` 只能从 store 读，禁止写死 0。
- 冲突不吞：`conflicts[]` 进 `conflicts` 切片并驱动 UI。`superseded`（你的写入被覆盖）给"以服务端为准 / 用草稿重试 / 导出草稿"；结构冲突（删除-编辑、`scopeId` 移动）给"重读 / 覆盖重试 / 导出草稿"；两类都二次确认 + `flight ref` 防重复提交。
- 订阅事件是安装的**唯一权威**；回执 `changes[]` 只用于 ACK 与水位提示，不能当作安装依据。

### 4.5 组件子树（第一批）

```text
CanvasPage
├── CanvasViewport        缩放/平移手势、帧预算、可视区裁剪
│   ├── NodeLayer         按视图渲染（第一批只有 text）
│   │   └── TextNode      内容编辑（tiptap 之外的纯文本域先手写，按字段类型分派）
│   ├── EdgeLayer         edges[] 画线（派生边 + 本地视觉边，两种样式）
│   └── SelectionLayer    选中框、拖拽 handle
├── NodeInspector         属性面板（第一批：content）
├── ConflictBar           conflicts[] 三动作
└── CanvasToolbar         新建 text 节点、保存状态（本地/服务端分开显示）
```

- 节点尺寸、标签、类型清单从 `capability-manifest` 式单一门面读（本域 `model/registry.ts`），不在组件里散落 `if (type === ...)`。
- 文案一律 `t()` 在渲染期求值，禁止模块级 `translate()`；切语言无 reload，画布未提交内容与游标保留。

### 4.6 与其他域的边

| 关系 | 边类型 | 说明 |
| --- | --- | --- |
| canvas → assets | 门面边（DTO）+ 端口边（取 Blob） | 第一批不接线，S6 起 |
| canvas → tasks（提交） | 端口边 | 画布只产出泛化 `Submission`（§5.6）；`task` 不认识画布，业务校验与补偿留在画布内；第一批不接线 |
| canvas → agent | 端口边 | 暂缓 |
| drama → canvas（分镜投射） | 门面边（纯 DTO） | 后续批次 |

---

## 5. 跨端合同 v1（冻结后才能开工 S1 实现）

### 5.1 View

```jsonc
{
  "canvasId": "c_1", "revision": 12,
  "nodes": [{
    "id": "n_1", "type": "text", "scopeId": null, "version": 3,
    "fields": { "content": "hello", "x": 120, "y": 80 },  // 暴露面扁平 key，含结构字段（x / y / width / height / locked）
    "settings": {},                           // settings.*，第一批为空
    "runtime": {},                            // 只读：status / lastTaskId / outputs[] …
    "slots": {}
  }],
  "edges": [{ "from": "n_2", "to": "n_1", "labels": ["参考图 1"] }]  // 派生，无 ID 稳定性承诺
}
```

读视图按消费面装配：`user` 面给全集（结构 + 内容 + 设定 + `runtime` 只读分区）；`agent` 面按字段声明的 `Readers` 裁剪，结构字段（坐标、`locked`、`scopeId`）默认不下放；`submission` 视图独立装配，不含坐标与身份字段（§5.6）。

**读写 key 同一口径（2026-12-14 写死）**：`fields` / `settings` / `runtime` 只是**按 `Domain` 分组后的摆放位置**，key 本身与 `Command.path` 完全同名（`x`、`prompt`、`ratio` 都是扁平 key，不出现 `settings.ratio`）。分组规则只有一份：`Domain=structural|content` 进 `fields`，`Domain=setting` 进 `settings`，`Domain=runtime` 进 `runtime`。前端不做 `settings.` 字符串拼接与反向拆解，wire→model 的映射只放 `services/api/canvas.ts` 一处。

### 5.2 Command

```jsonc
{
  "canvasId": "c_1",                        // 目标画布：命令是画布作用域内的操作，由适配层从路径参数填入
  "surface": "user",                       // user | program | agent：三面同级，只作来源标注
  "opId": "9f2c…",                          // 一次操作一个（一个 op = 一条 Command = 一次 Apply）；重试复用
  "baseRevision": 12,
  "creates": [{ "type": "text", "scopeId": null, "fields": { "content": "" } }],
  "deletes": [],
  "fieldWrites": [
    { "nodeId": "n_1", "path": "content", "op": "set",   "value": "hi", "baseVersion": 3 },
    { "nodeId": "n_1", "path": "prompt",  "op": "unset",             "baseVersion": 4 }
  ],
  "slots": []                               // S6 起启用
}
```

- **`canvasId` 在命令体里，不在 `Apply` 签名里**（`Apply(ctx, principal, cmd)`）：命令必须自带画布定位，适配层从路由参数填写，写核用它取快照、判归属；`Authorization` 仍按 `(principal, canvasId)` 由 `Authorizer` 判。客户端不得自定义该字段绕过路径校验（适配层以路径为准覆盖）。
- **幂等哈希只认意图**：`surface + creates + deletes + fieldWrites(path/op/value)`，**不含 `baseRevision` / `baseVersion`**——重试时基线变了仍然命中同一回执，否则"网络失败后重试"会退化成重复写入。同 `opId` 且意图一致 → 返回原 `revision` + 原 `changes[]`；同 `opId` 意图不同 → `operation_id_reused`，不静默当成功。

- **op 是画布后端唯一操作单位**：一次意图 = 一条 `Command` = 一次 `Write.Apply`，分配一个 `OpID` 与一个画布级 `revision`。三个操作面**同级**（同写路径、同校验、同回执）；不同级的只有各面声明的可写字段与词汇表来源。
- 这是**字段级 CRUD**（字段写入），不是"在整份文档上打差量"：`op` 只有 `set` / `unset` 两种，缺省为 `set`；`unset` 即删除该字段行。同字段并发按服务端到达顺序覆盖（LWW，§5.7），`baseVersion` 只作观测与本地未确认保护，**不拒绝写入**。
- `path` 只取**字段声明表里的扁平 key**（内容 `content` / `prompt` / `count` / `drawing` / `conversion`，设定 `ratio` / `size` / `duration` / `seed` / `model` / `references`，结构 `x` / `y` / `width` / `height` / `locked` / `scopeId`），**不接受 `content.prompt`、`geometry.x` 这类内部路径**。
- **写面校验按声明**：`path` 必须在声明表内、命令 `Surface` 必须 ∈ 该字段 `Writers`，否则 `invalid_command`，整条命令不落库——不裁剪、不忽略。运行域字段在声明里 `Writers=[program]`，因此 `status` / `progress` / `error` / `outputs` / `currentOutputId` / `lastTaskId` 出现在 `fieldWrites` 中同样 `invalid_command`，但这是声明判定的结果，不是另一张运行域 key 黑名单。
- **结构字段也走同一张表**：`x` / `y` / `width` / `height` / `locked` / `scopeId` 默认 `Readers=[user]`、`Writers=[user, program]`——前端能拖拽、回写能落位，agent 默认既看不到也改不了；agent 需要编辑时在该字段声明里显式加上 `agent`（§5.2.1）。

### 5.2.1 字段声明（唯一声明源，Command 的校验前提）

> 本节是 §5.1 / §5.2 的实现前提：**字段形状只声明一次**，写法见 `docs/gen2/canvas2/02-node-model.md` §5。这里只定交付口径。

```go
// modules/canvas/node —— 每个节点类型一张字段表
type Field struct {
    Key      string    // 扁平暴露 key："x" / "prompt" / "ratio"
    Path     string    // 存储路径："geometry.x" / "content.prompt" / "settings.ratio"
    Domain   Domain    // structural | content | setting | runtime
    Kind     Kind      // enum | number | string | bool
    Values   []string  // 静态枚举
    Default  string    // "" = 无默认（解析顺序见 canvas2/08 §3.3）
    Required bool
    Readers  []Surface // 出现在哪些面的读视图：user | agent
    Writers  []Surface // 允许经 Write.Apply 写入的面：user | program | agent
}
```

四条硬规则：

1. **一个字段登记一次**：不按面拆表、不另写"agent 可编辑字段"白名单——面归属就是记录上的 `Readers` / `Writers`。
2. **`runtime` 域的 `Writers` 只含 `program`**：声明加载期校验，出现 `user` / `agent` 即失败。
3. **结构字段默认不给 agent**：`x` / `y` / `width` / `height` / `locked` / `scopeId` 默认 `Readers=[user]`、`Writers=[user, program]`；要给 agent 编辑就改声明，工具 schema 与写校验同批生效。
4. **下游只读声明**：写面校验、读视图裁剪、agent 工具 schema、前端类型与候选枚举、默认值解析全部从这张表派生；生成物带 `--check`，漂移即失败，任何一层手写字段清单都判为第二份真相。

**声明不是权限**：`Writers` 说的是字段属于哪个操作面的合同；能不能写这块画布由 `Authorizer` 判。

### 5.3 Receipt

```jsonc
{
  "revision": 13,
  "changes": [{ "seq": 13, "type": "node.upsert", "nodeId": "n_1", "fields": {"content": "hi"} }],
  "conflicts": [
    { "type": "superseded", "nodeId": "n_1", "path": "content", "serverVersion": 14, "clientBaseVersion": 13 }
  ]
}
```

- `conflicts[]` **不再表示"写入被拒绝"**：字段写入始终生效（§5.7），`superseded` 只说明"你这条已被后来的写入覆盖"。
- `superseded` 的触发口径：仅当本次写入的 `baseVersion > 0` 且服务端当前 `fieldVersion` 比它更新时追加；`baseVersion = 0`（新建字段、无意向基线）不产生 `superseded` 噪音。
- 只有结构性冲突才阻止写入，并**以分类错误返回**（`*api.Error{Reason: conflict}` + `Conflicts[]`，整条命令不落库，不是"部分成功 + 回执里有冲突"）：写入已删节点（`entity_deleted`）、`scopeId` 归属移动违规、运行态 `currentOutputId` 指针 CAS 不一致。

### 5.4 Change（SSE 帧）

```jsonc
{ "cursor": "13", "final": true, "surface": "user",
  "ops": [{ "type": "node.upsert", "nodeId": "n_1", "nodeType": "text", "fields": {...} }] }
```

- **`nodeType` 只在 `node.upsert` 上而且必带**：节点身份（id → type）不可变，客户端靠它把新节点装进 registry；缺类型的 upsert 只能更新已有节点，不能创建。
- `cursor` 不透明，客户端不得解析、不得当 `revision` 用；断线用 `after=<cursor>` 续读，不用 `Last-Event-ID` 语义混用。
- 同一字段的连续覆盖以 `revision` 定序：客户端按 `revision` 单调安装，`fields` 里同 key 后到覆盖先到，不合并、不拼接。
- 零事件 ≠ 已追平：必须核对 `Head`（`GET /history?cursor=` 返回最新 `revision`）。
- 游标失效 → 明确定义"从快照冷启动或报错"，不静默从头重放。

### 5.5 reason 枚举（第一批）

`invalid_command` · `operation_id_reused` · `revision_mismatch` · `conflict` · `entity_deleted` · `unauthorized` · `not_supported`（后续追加：`stale_binding` · `invalid_reference` · `capability_unsupported`）

**`revision_mismatch` 的适用范围（2026-12-14 写死）**：只用于 `creates` / `deletes` 这类**结构操作**的基线失效（节点 id 唯一性、并发创建/删除同批），**字段写入永不因 `baseVersion` 不符返回它**——字段级并发按 §5.7 的 LWW 覆盖，`baseVersion` 只是观测值。实现时若把 `revision_mismatch` 用作字段写入的拒绝条件，即判为把 LWW 写回了"拒绝式并发"，测试必须能拦下。

### 5.6 泛化提交合同（`foundation/submission`）

`task` 是全局控制面，必须能被 canvas 之外的生成入口复用（workbench 工具任务、drama 分镜、ecommerce 素材流）。因此**提交前的快照层是泛化的纯值合同**，由 `foundation/submission` 拥有，任何业务域产同一形状：

```go
type Submission struct {
    Kind        string     // 提交方声明（"canvas.generate" / "workbench.image"），task 不解释业务含义
    OwnerScope  string
    Content     Content    // Text + Parts，已归一（@ 已替换为 [Label]）
    Settings    Settings   // 有序键值，值带 Kind；有序才能保证 fingerprint 稳定
    Refs        []Ref      // ref1..N：连续、单调、全序
    Fingerprint string     // 由产出方（canvas）计算，task 只存不比
}

type Ref struct { Index int; Kind RefKind; Role string; Media Media; Label string }
type Media struct { AssetID string; Version int; URL string }
type Settings struct { Values []Setting }
type Setting struct { Key string; Kind SettingKind; String string; Number float64; Bool bool; Enum string }
```

四条约束：

1. **`task` 只认这个结构**：`Submit(ctx, Principal, Submission) (TaskID, error)`，只负责任务身份、owner 范围、状态机、租约、幂等、重试/取消、结果路由、计费退款边界；**不认识 node / slot / edge / 坐标 / 画布 revision**，不 import `modules/canvas`，不按 `Kind` 分支业务规则。
2. **业务逻辑拦在画布内**：能力组合顺序、失败补偿、槽位校验、`@` 解析、`ref1..N` 归一全部在 `modules/canvas`；`task` 不实现第二份。
3. **出域结构体禁画布字段名**：`Submission` 及其嵌套类型（含 JSON tag）出现 `nodeId` / `slotId` / `canvasId` / `scopeId` / `edge` 即失败。
4. **快照只进 task，不回写画布**：`ratio` 在编辑层是"我现在选的"，在快照里是"那次提交用的"；已提交任务不锁住画布设定，画布也不留只读影子字段。

`generation` 侧只做 `Submission + 模型能力 → provider payload` 与能力硬校验；`task` 只存 `Submission` 的 JSON 与 `fingerprint`，不做映射、不碰 provider。

**落地时机**：`foundation/submission` 与 canvas 的 `submission` 装配器同批建（S6 之后、`task` 接入前），不提前建空包——纯值合同也需要真实产出方，否则仍是预留式抽象。

### 5.7 并发与覆盖（字段级 LWW）

**结论**：不做协同编辑（没有光标、presence、逐字符合并），但**多来源并发写同一字段不拒绝**——按服务端到达顺序覆盖，后到者生效。这是基础写入语义，不是协同功能。

| 项 | 规则 |
| --- | --- |
| 定序权威 | 服务端：每条已应用命令分配画布级 `revision`（单调），字段行 `fieldVersion` = 该次 `revision`。客户端不得自行推断顺序，也不得用本地时间戳排序 |
| 同字段并发 | 后到覆盖先到，不合并、不拒绝、不回退；被覆盖方在 `conflicts[]` 收到 `superseded`（事后通知，不改变已发生的写入） |
| `BaseVersion` | 观测值：上送用于诊断与本地未确认保护，**不再作为拒绝条件** |
| 仍要 CAS 的结构操作 | `creates` 的 `opId` 幂等与节点 id 唯一；写入已软删节点 → `entity_deleted`；`scopeId` 归属移动（frame/submap 互斥、不嵌套、容器不持 `scopeId`）；运行态 `currentOutputId` 改指向（不一致只追加）；运行域字段只由回写写 |
| 客户端安装规则 | 远端事件不覆盖**正在输入且未提交**的字段（保留草稿）；用户提交时按 LWW 覆盖并提示"已被覆盖"；禁止用本地草稿反向覆盖服务端事实 |

**明确不做**（写死在这里，避免反复讨论）：OT / CRDT、逐字符或段落合并、光标与 presence、跨端 undo、离线合并、字段级权限细分。

**代价要说清**：两人同改同一段文本时，一方输入会整体丢失——这是 LWW 的固有代价，不是 bug。真要文本级协同必须换 CRDT，届时字段模型、`refs` 的"全序"假设与 `fingerprint` 规则都要重评，属于换内核级改动。

---

## 6. 施工批次

| 批次 | 内容 | 写集 | 收尾判据 |
| --- | --- | --- | --- |
| **S0 地基冻结**（无业务代码） | Go module + 目录骨架 + `api/` 空白契约；守卫脚本（导出面 / `Deps` / import 白名单 / 目录黑名单）+ IO 名册 + 空 baseline + CI；web 脚手架（Vite / TS strict / Radix+shadcn / Tailwind4 / Query / Zustand / localforage / i18n 内核）+ lint 门禁；本文 §5 合同定稿 | 根配置、`scripts/arch/**`、`web/**`（脚手架）、`docs/build/**` | 故意注入深层 import、`Deps` 纯值、门面写逻辑、模块级 `translate()` → 守卫全红；`web` build 通过；合同文档评审通过 |
| **S1 后端写核与读面** | `node` / `view` / `write` / `read` / `store` + `api/deps` + `contracttest` 骨架 + 迁移 + `capability/authz` 最小实现 | `modules/canvas/{api,node,view,write,read,store}/**`、`migrations/canvas/**`、`capability/authz/**` | 幂等重放不重复写、同字段两来源后到覆盖并回 `superseded`、结构冲突被拒、运行域拒写（按字段声明 `Writers=[program]`）、写未声明给该面的字段即 `invalid_command`、软删级联一层、契约测试绿、`go build ./modules/canvas/...` 独立通过 |
| **S2 订阅与 HTTP 面** | `foundation/sse` + `capability/eventbus` 最小（`Publish` / `Subscribe` / `Head`，追加日志 + 游标）+ `surface/http` + `assembly/canvas.go` | `foundation/sse/**`、`capability/eventbus/**`、`modules/canvas/surface/http/**`、`assembly/**`、`cmd/server/**` | SSE 断线按 `after` 续读；跨 scope 读 404 / 写 403；零事件≠追平；请求带 `edges` 报 `invalid_command` |
| **S3 前端第一刀（text）** | `features/canvas/{model,api,ui,hooks,messages,index}` 最小 + `services/api/canvas.ts` + `app/providers/canvas-session` + fake + 路由 | `web/src/features/canvas/**`、`web/src/services/api/canvas.ts`、`web/src/app/**`、`web/src/i18n/**` | 建画布→建节点→字段写入（set / unset）→读视图→重放不重复；冲突条三动作可用；首屏无 i18n key 字符串；未改老项目任何文件 |
| **S4 订阅消费与冲突** | 前端 SSE 消费（`frame` + `sse-transport`）、按 `revision` 单调安装、按批次渲染、待确认队列、不覆盖本地未确认、部分应用不得确认 | `web/src/services/event/**`、`features/canvas/model/**`、`hooks/**` | 06 §4 七条消费侧不变量逐条可验；同字段覆盖按 `revision` 定序；通知类事件不触发 `Read.Canvas` 全量拉取 |
| **S5 视觉边与画布交互** | 本地投影边（localforage + `(账号 scope, canvasId)` 复合键，随会话关闭清空）、拖拽/缩放 + 帧预算、可视区裁剪、深链加载时序；**结构字段的交互（拖拽写入 `x` / `y`、缩放写 `width` / `height`、锁定写 `locked`）**——声明表已在 S1 落地，本批不改声明 | `features/canvas/{ui,hooks,model}/**`、`web/src/lib/canvas/**` | 刷新后视觉边不期望服务端持久化；切换 / 重建画布无旧边残留（投影随会话清空、重载由字段重解析）；导出不含视觉边；深链当前路由 chunk 早于侧栏 chunk；结构字段读写走已声明的 `user` 面，`agent` 面读视图不含结构字段 |
| **S6 槽位批次（video 前）** | `slot` / `edge` / `refs` + 前端槽位 UI；`submission` 装配器与 `foundation/submission` 同批（产出泛化快照，`task` 批次消费） | `modules/canvas/{slot,edge,refs,submission}/**`、`foundation/submission/**`、前端槽位子模块 | 槽位单来源、`@` 指向不存在槽位写入即失败、边只投影、`ref1..N` 连续且二次解析字节相同、出域结构体无画布字段名 |

**每批纪律**：类型检查 + 窄测试 + build + 全部守卫 + 体积对比；不跑全量；测试随实现同批；未验证的项不写成"已通过"。

**为什么 S1 与 S3 不并行**：S3 需要冻结合同 + 可跑的 fake；合同在 S0 冻结后，S3 可以**与 S1/S2 并行开工**（fake 驱动），只要 S3 只写前端写集。因此实际可并行的是 S1 ∥ S3（fake 驱动），S2 完成后 S3 切真实链路。

---

## 7. 并行写域（多 agent 时）

| 角色 | 独占写域 | 依赖 |
| --- | --- | --- |
| A 地基 | `scripts/arch/**`、根配置、CI、空 baseline | 无（先做） |
| B 前端脚手架 | `web/**`（脚手架、i18n 内核、lint 门禁） | 与 A 并行（不同目录） |
| C 后端值域与读面 | `modules/canvas/{api,node,view,read,store}/**`、`migrations/canvas/**` | A 的守卫骨架 |
| D 后端写核 | `modules/canvas/{write}/**`、`capability/authz/**` | C 的 `api` 冻结 |
| E 订阅与 HTTP | `capability/eventbus/**`、`foundation/sse/**`、`modules/canvas/surface/**`、`assembly/**`、`cmd/server/**` | D 的回执形状 |
| F 前端 canvas | `web/src/features/canvas/**`、`web/src/services/api/canvas.ts`、`web/src/app/**` | 冻结合同（S0） |

**共享文件只由集成者改**：`AGENTS.md`、`docs/**`、`go.mod`、`assembly/**`、`cmd/server/**`、守卫白名单与 baseline、`web/src/i18n/**`（F 与 B 交界，需在 S0 定完接口后交由 B 或集成者）。

> 本节只定义**写域边界**；谁先做、哪两波可并行、每波交接物与门禁命令见 **§10 派发单**。

---

## 8. 待裁定（开工前需要一句话确认）

下表"默认"列是**已按此写进文档的取值**；"倾向"列是调研后的倾向结论，属**【待裁定】倾向，不是裁决**，不得被后续文档当裁决引用。

| # | 项 | 默认（已按此写） | 倾向与理由 | 影响 |
| --- | --- | --- | --- | --- |
| ① | Go module path | **`github.com/yyvan/bashcanvas-tmp`**（2026-12-14 复核修正：原默认 `github.com/yyvan/bashcanvas` 与 remote 不一致） | **按 remote 落定**：`git remote -v` 实测为 `https://github.com/yyvan/bashcanvas-tmp.git`，module path 必须与 remote slug 一致才能被 `go get` 与 CI 正常解析；仓库将来改名时一次性全量替换，S0 之前改成本为零。此项**不再保留为待裁定**，S0 直接按此建 `go.mod` | 全仓库 import 前缀，S1 后再改是全量替换 |
| ② | 表前缀 | `canvas_*`（不用 `canvas2_*`） | **维持默认**：模块名即域身份，"2.0"不是身份；R6 要求前缀↔域包一致，未上线无兼容包袱。`canvas2/` 目录名保留，01/02/03/06 里的旧前缀已同批改为 `canvas_*` | 迁移文件与 DTO 命名 |
| ③ | 前端画布实体真源落点 | `features/canvas/model/store.ts`；全局 `stores/` 只放跨域 UI 与 scope | **维持默认**：服务端事实与其写面状态（`pending` / `conflicts`）随域共置；全局 store 装实体即撞"一个域一个门面"与删域判定；跨域读取经 `features/canvas/index.ts` 的选择器/快照 DTO。S0 细则需补一句：这里的 Zustand 是**域内会话镜像**（由回执 + 订阅安装），不是全局缓存，也不替代 Query 的 scope 键隔离 | 总纲 §6.2 表述可两解，需在 S0 写进前端目录细则 |
| ④ | 第一批是否做 `capability/authz` 最小实现 | **做**（fail-closed，无 principal 即拒绝；dev 用显式配置的单一 principal） | **做，且端口收敛为单方法** `Authorize(ctx, Principal, action, TargetRef) (Grant, error)`：读判定与写判定同属一条授权轴，`CanRead` / `CanWrite` 会复制同一份 owner 解析、撞"两份等价契约"。`foundation/identity` 只放纯类型；principal 由认证边界铸造，消费者不得从正文 / metadata / 持久行反推；dev 缺配置即拒绝，不存在"放行所有人" | 不做则写入无归属校验，撞硬门禁（owner 归属） |
| ⑤ | 订阅是否走 `capability/eventbus` | **走**（只做追加日志 + 游标，不做多轴发布框架） | **走，但切法要写死**：持久追加归 canvas（写事务内落 `canvas_commands`），游标（Sequence↔revision、`Head`、只前进、缺口显式报错）归 eventbus，帧字节布局归 SSE 层，canvas 只产出 `Change` 语义；eventbus 不新增业务表，否则就是 §3.4-2 禁止的"命令日志 + 事件表"两份真相 | 不做则只能在 canvas 内自建事件表，后续必然二次迁移 |

### 8.1 本窗口已裁决（用户口径，优先级高于上文默认）

1. **结构判据按性质，不按数字**：端口、子包门面、`api/`、前端模块的拆分只看能力轴 / 失败语义 / fake 边界 / 归属唯一 / 第二份实现 / 声明单一真源；方法数、符号数、行数只作观测报告。判据总则见 `AGENTS.md` §2.1。原"端口方法超过 3 个就拆""子包 ≤3 方法 / ≤1 interface / ≤10 符号"等数字判据已全仓替换（`AGENTS.md`、`domain-package-discipline`、本文、`canvas2/*`、前端总纲）。
2. **三个操作面同级，op 建立在 agent 操作面之上**：`user` / `program` / `agent` 对画布后端同级映射到同一 op（一条 `Command` = 一次 `Write.Apply`）；批量命令编排（`canvascommand`）是**建立在 agent 操作面之上**的组合层，产出仍是普通 op，不是域内更内层组件、也不是第二条旁路通道。
3. **节点字段声明含结构字段，并按面声明**：`x` / `y` / `geometry` / `locked` / `scopeId` 是合法的节点字段，与内容、设定字段同入一张声明表；结构字段默认只声明给 `user` 与 `program`（即不进 agent 操作面），agent 需要编辑时在声明里显式加入（§5.2.1）。
4. **显式 + 声明式驱动优先 + 简洁**：形状先声明后实现，代码 / 守卫 / 类型 / 工具 schema 全部从声明派生；一个概念一处声明，出现第二份等价清单即失败。

### 8.2 复核结论（2026-12-14，派发前一致性检查）

按"能不能直接开工"逐条核对 `gen2` + `AGENTS.md` + 本文，六处需要落定，处置如下。**已改**的已写进正文，**待确认**的只差一句话，**排期**的不阻塞 W0–W3。

| # | 发现 | 证据 | 处置 |
| --- | --- | --- | --- |
| 1 | module path 与 remote 不一致 | `git remote -v` = `https://github.com/yyvan/bashcanvas-tmp.git`，本文原默认 `github.com/yyvan/bashcanvas` | **已改**：§8-① 改为 `github.com/yyvan/bashcanvas-tmp`，W0 直接落 `go.mod`，不再挂待裁定 |
| 2 | 守卫白名单自相矛盾：`surface/http` 允许依赖 `facade`，但 DAG 写"任意子包→facade.go 禁止" | §3.1 与 §3.2 原文对照 | **已改**：§3.2 补两条例外——`module.go` / `surface/*` 可 import `facade.go` 与 `api/deps`；`store` 实现端口不 import `api/deps`，由 `assembly` 断言；"deps 只允许 assembly 引用"按跨域解释 |
| 3 | 结构字段入表时机与合同冲突：§5.1 的 `View.fields` 已含 `x` / `y`，但 §3.1 写"结构字段随 S5 入表" | §5.1 vs §3.1 表 | **已改**：结构字段（`x` / `y` / `width` / `height` / `locked`）随 **S1** 一次入声明表，S5 只做拖拽/缩放交互，不再改声明；否则 S1 的 `view` 产出不了合同里的字段，S3 与 S5 要两次改 `node/`、前端类型与守卫白名单 |
| 4 | 读形状与写形状不对称：`View` 按 `fields` / `settings` / `runtime` 分组，`Command.path` 是扁平 key | §5.1 vs §5.2 | **待写死**（S0 合同冻结时落一句）：同一个 key 两边同名，读面按字段声明的 `Domain` 分组、写面只收扁平 key；前端不做 `settings.` 字符串拼接，映射只放 `services/api/canvas.ts`。不改形状，只补映射口径 |
| 5 | `revision_mismatch` 在 LWW 下语义悬空：`BaseRevision` 已降为观测值，不再拒绝字段写入 | §5.5 枚举 vs §5.7 | **待写死**：`revision_mismatch` 只用于 `creates` / `deletes` 等结构操作的基线失效，字段写入永不因基线不符返回它；否则实现者会把 LWW 写成拒绝 |
| 6 | `canvas2/08` 的 D1–D3 未裁定，涉及"规则放写核还是前端" | `canvas2/08` §8 | **排期**：不阻塞 W0–W3（第一批 `text` 无设定字段）。在 S6 槽位批次与 settings 入表**之前**必须定 D1/D2/D3，否则前端会先按"写核 reconcile"预填默认值，再按另一版返工 |

**结论**：1–3 修完后，W0 没有结构性阻塞；4–5 是 S0 冻结合同时的一句话，6 是 S6 前的排期项。派发按 §10 执行。

### 8.3 后端内核交付回填（2026-12-14，已同步进正文）

`modules/canvas` 域内内核已交付（api / node / view / read / write / facade + module + archguard，62 个测试函数全绿，13 条合同子用例），实现过程中发现五处合同需要在文档侧补完，**已按实现回填正文**：

| # | 补完项 | 落点 |
| --- | --- | --- |
| 1 | `Command.CanvasID`：`Apply(ctx, p, cmd)` 不带画布参数，命令体必须自带定位 | §5.2 字段注释 + 首条规则 |
| 2 | `ChangeOp.NodeType`：没有类型，客户端装不进 registry | §5.4 帧结构与首条规则 |
| 3 | 幂等哈希只认意图，不含 `baseRevision` / `baseVersion` | §5.2 第二条规则 |
| 4 | `superseded` 落地口径：`baseVersion = 0` 不产生噪音 | §5.3 第二条 |
| 5 | 结构冲突走分类错误（`*api.Error{Reason: conflict}` + `Conflicts[]`，整条命令不落库） | §5.3 第三条 |

**仍待裁定（一句话可定）**：三个门面（`Read` / `Write` / `Subscribe`）没有 `CreateCanvas`，建画布的入口目前归持久适配。两个选项——(a) 画布创建归 `store` 适配（先按此走，`CreateCanvas` 只是分配 id + 空快照，无领域语义）；(b) 在 `canvas` 域加第四个门面 `Lifecycle`（一旦未来有"从模板建画布""复制画布""删除画布"，它就是真需求）。**倾向 (b)，但现在不建**：没有第二种画布来源前，加门面属于预留式抽象。外协合同确认后一句话落定。

---

## 9. 收尾检查清单（每批）

1. 改动是否只落在本批写集；共享文件是否由集成者改。
2. 新增抽象是否回答"删掉或合并了哪一个"或命中准入项。
3. 写路径是否带 `OpID` + `BaseRevision`；字段写入是否只有 `set` / `unset`；**每个 `path` 是否都在字段声明表内、`Surface` 是否 ∈ 该字段 `Writers`**；同字段并发是否按 LWW 覆盖并有 `superseded` 断言；结构冲突（删除-编辑 / `scopeId` 移动 / 指针 CAS）是否被拒。
4. 出域结构体（`Submission` 及其嵌套、JSON tag）是否夹带画布字段；`task` / `generation` 是否反向依赖 `modules/canvas`。
5. 守卫是否全绿且 baseline 未增长；新增依赖是否有台账与体积对比。
6. 窄测试、契约测试是否与实现同批；是否有 skip 未登记债务。
7. 文档是否同步（合同变更必须同批改本文 §5 与前端类型）。
8. 交付说明是否如实——未验证项写成"未验证"，不写"已通过"。

---

## 10. 派发单（Dispatch）

> 本节把 §6 的批次与 §7 的写域转成**可派发**的开工单：谁先做、谁能并行、每波入口条件、交接物与门禁命令。派发顺序变了要改本节，不改 §6 的批次定义。

### 10.1 四条派发纪律

1. **门禁先于代码**：W0 的守卫必须能"故意写错就红"，否则 W1 不开工——greenfield 零 baseline，守卫晚一天就等于默许一天。
2. **写域不重叠**：同一波次内两个 owner 不写同一个目录；共享文件（`AGENTS.md`、`docs/**`、`go.mod`、`assembly/**`、`cmd/server/**`、`scripts/arch/**` 与白名单、`web/src/i18n/**`）只由集成者改。
3. **交接物是文件，不是口头**：每波出口必须落一个能被人直接读的文件（冻结的 `api/deps.go`、`node` 字段声明、`Receipt` / `Change` DTO、i18n 注册表接口），下游按文件开工，不按聊天记录开工。
4. **卡住即停**：同一 blocker 连续两次无法在自己写域内解决，停下报集成者，不跨域"顺手改一下"（跨域改动是 blast radius 判红的第一来源）。

### 10.2 波次、写域与门禁

> **2026-12-14 起生效的暂停**：后端基座与 `modules/canvas` 改由**外部协作者独立编写**（见 §11），因此下表中的 **W0-A / W1-C / W1-D / W2-E 暂时不做**；当前实际推进 **W0-B → W1-F1 → W3 → S5**，`S6` 的后端部分（`slot/edge/refs/submission`）同样暂停，前端槽位 UI 等合同对齐后再排。

| 波次 | 并行 owner | 独占写域 | 入口条件 | 出口门禁 | 交接物 |
| --- | --- | --- | --- | --- | --- |
| **W0-A 后端地基** | A | `go.mod`、`scripts/arch/**`、`.github/**`、`modules/canvas/api/{contract,deps,dto,errors}.go`、目录骨架 | 无（第一波） | 注入样例全红（深层 import / `Deps` 收纯值 / 门面写逻辑 / 域根黑名单目录 / 跨域 import 非 `api` / 出域结构体带画布字段）；`go build ./modules/canvas/api/...` 通过 | 冻结的 `api/deps.go` + `dto.go` + `errors.go`；`scripts/arch/io-registry.txt`；注入样例清单与期望输出 |
| **W0-B 前端脚手架** | B | `web/**`（脚手架、lint、`web/src/i18n/**`） | 无（与 A 并行，不同目录） | `bun run typecheck` + `build` 通过；故意写 `@/features/x/internal/*` 与模块级 `translate()` 时 lint 红；首屏无 i18n key 字符串 | i18n 内核 + codegen 注册表接口；`features` 边界 eslint 规则；体积基线 |
| **W1-C 值域与读面** | C | `modules/canvas/{node,view,read,store}/**`、`migrations/canvas/**` | W0-A 门禁绿 | `node` 声明表（`text` + 结构字段）表驱动测试；`view` 装配与 `Read.Canvas` 形状对齐 §5.1；`store` 不 import `node` / `api/deps`，由 `assembly` 断言；迁移可跑 | **`node` 字段声明表 + `store` 端口实现**（D 的开工前置，见 10.3） |
| **W1-D 写核与授权** | D | `modules/canvas/write/**`、`capability/authz/**` | C 交 `node` 声明表 + W0 的 `api/deps.go` | 幂等重放不重复写；同字段两来源后到覆盖并回 `superseded`；`entity_deleted` / `scopeId` 移动 / `currentOutputId` CAS 被拒；运行域字段（`Writers=[program]`）与未声明字段即 `invalid_command`；软删级联一层；fake `Deps` 单测能跑 | `Receipt` / `Change` 的 Go 形状 + `write` 单测证据（E 的开工前置） |
| **W1-F1 前端 fake 第一刀** | F | `web/src/features/canvas/**`、`web/src/services/api/canvas.ts` | W0-B 通过 + §5 合同冻结（W0-A 交） | 建画布→建节点→`set` / `unset`→读视图→重放在 fake 上走通；`conflicts[]` 三动作有 UI；fake 不进生产构建（构建产物无 fake chunk） | fake transport + model store/selectors（W2-F2 直接在其上切真实链路） |
| **W2-E 订阅与 HTTP 面** | E | `foundation/sse/**`、`capability/eventbus/**`、`modules/canvas/surface/http/**`、`assembly/**`、`cmd/server/**` | D 交回执形状；`api/deps.go` 已冻结 | SSE 断线按 `after` 续读；零事件≠追平（`Head` 核对）；跨 scope 读 404 / 写 403；请求带 `edges` 报 `invalid_command`；`surface/http` 只 import facade | 可跑的 HTTP + SSE 端点与 curl 取证 |
| **W2-F2 切真实链路（S3 验收）** | F | 同 W1-F1（+ `web/src/app/**`） | E 的端点可访问 | §4.4 / §9 第一刀五条验收；真实链路下 `OpID` 重放不产生第二个节点；`BaseRevision` 只从 store 读 | S3 验收记录（含失败项如实标注） |
| **W3 订阅消费（S4）** | F | `web/src/services/event/**`、`features/canvas/{model,hooks}/**` | W2-F2 绿 | 06 §4 七条消费侧不变量逐条可验；按 `revision` 单调安装；通知类事件不触发 `Read.Canvas` 全量拉取 | 七条不变量的测试用例 |
| **W4 交互与槽位（S5–S6）** | F（S5 交互）+ C/D（S6 后端） | S5：`features/canvas/{ui,hooks}`、`web/src/lib/canvas/**`；S6：`modules/canvas/{slot,edge,refs,submission}/**`、`foundation/submission/**` | S5 需 W3 绿；S6 需 `task` 批次排期确认（§5.6 落地时机） | S5：刷新后视觉边不期望服务端持久化、深链时序、导出不含边；S6：槽位单来源、`@` 未命中即失败、`ref1..N` 连续且二次解析字节相同、出域结构体无画布字段名 | S6 的 `Submission` 纯值合同 + 守卫出域字段检查 |

**关键路径**：`W0-A → W1-C → W1-D → W2-E → W2-F2 → W3`。W0-B → W1-F1 与后端三波完全并行；F 的任何真实链路验收都必须等 E，不允许用 fake 结果充当 S3 通过证据。

### 10.3 交接物与"提前交接"规则

| 交接物 | 谁交 | 谁收 | 何时交 | 为什么要提前 |
| --- | --- | --- | --- | --- |
| `api/deps.go` + `dto.go` + `errors.go` | A | C、D、E、F | W0 出口 | 端口与 DTO 是四个 owner 的共同输入，晚冻结就是四处各猜一版 |
| `node` 字段声明表（`text` + 结构字段） | C | D、F | C 开工后**第一件事**，不等 C 整包完成 | D 的写校验、F 的类型与候选枚举都从它派生；等 C 收尾会让 D、F 空转 |
| `Receipt` / `Change` Go 形状 | D | E、F | D 第一次能编译通过时 | E 的 SSE 帧与 F 的安装逻辑都只认这两个形状 |
| i18n 注册表接口 | B | F | W0-B 出口 | F 的文案落点是 `features/canvas/messages/*`，接口晚定就是 F 回头改 B 的域 |

### 10.4 门禁命令（每波固定，不跑全量）

```bash
go build ./modules/canvas/...
go test ./modules/canvas/node/... ./modules/canvas/view/... ./modules/canvas/read/...
go test ./modules/canvas/write/...            # 只在 D 的写域
node scripts/arch/check.mjs                   # 六类守卫一次跑完
cd web && bun run typecheck && bun run build && bun run guard
```

- 禁止 `go test ./...`、禁止无参全量脚本；E2E 不做（`AGENTS.md` §1、§10）。
- 守卫红先判断"是代码错还是白名单缺一条"，白名单变更必须由集成者改并在 PR 说明写理由；**不许加 baseline 额度绕过**。

### 10.5 开工单模板（派给一个 owner 时逐项填满）

```text
目标：<这一波的一句话不变量>
写域：<独占目录，逐条列全>
禁止触碰：<共享文件 + 其他 owner 的写域>
入口条件：<需要哪份已冻结的交接物>
交付物：<文件级清单，含测试>
验收命令：<本波实际会跑的 3–5 条>
失败即停：<什么情况不许自行扩权，必须报集成者>
```

### 10.6 侦察索引（老项目只读，路径已核对存在）

根目录 `F:\Trae projects\open-ai-canvas-pr3`。**只读**：不改、不搬目录、不复制结构；每条只回答"看什么、抄思路还是抄反例"。

| 参考文件 | 用来回答 | 抄什么 / 不抄什么 |
| --- | --- | --- |
| `backend/internal/canvas/operations_apply.go` | 回执、冲突、字段级应用的形状 | 抄"一条命令一次应用、回执带变更集"的形状；不抄文档差分 |
| `backend/internal/canvas/operations_field_fence.go` | 写入期字段围栏 | 抄"声明之外一律拒绝"的 fail-closed 口径；不抄它的字段清单（新项目从 `node` 声明派生） |
| `backend/internal/canvas/commands/document_commit.go` | 提交事务、幂等、CAS | 抄事务边界与 `opId` 幂等判定；不抄整份文档提交 |
| `backend/internal/canvas/capability/builtin.go` | 节点类型与字段清单 | 只作"第一批要覆盖哪些字段"的对照；不搬 Descriptor 结构 |
| `backend/internal/canvas/user_data.go` | 读视图装配 | 抄读面形状与分页；不抄 Document 对象 |
| `backend/internal/canvas/events.go` + `eventsync_adapter.go` | 事件与游标 | 抄"游标不透明、断线续读、零事件≠追平"；不抄 eventsync 双写 |
| `backend/internal/canvas/references/` | 引用解析 | 抄失败语义与角色序；产出必须是 `ref1..N`，不搬四处解析并存 |
| `backend/internal/canvas/connection/` | 连线 | 只作投影输入格式参考；不落库 |
| `backend/internal/architecture/` + `backend/cmd/check-architecture-baseline/` | AST 守卫的写法范式 | 抄 `ast.Inspect` + 显式白名单 + 失败信息定位；**不继承任何 baseline / ratchet 文件** |
| `web/scripts/architecture-guard.mjs` | 前端 import 守卫 | 抄 import 归一化（别名 / 动态 import 都算）与规则表结构；删掉 baseline 额度机制，新项目零豁免 |

**明确不看**：`planner`、`upstream_pure.go`、`agentadapter/*`、`materializer`、`mediaversions`、`legacymigrate`、`storyboard` 行表逻辑——这些是 `canvas2/01` §7 判定"不保留、不设等价物"的部分，读它们只会把旧形态带进来。

---

## 11. 外部协作切分（后端外协，先做前端 canvas 内核）

> **2026-12-14 决定**：后端基座与 `modules/canvas` 由**外部协作者独立编写**，本项目在他交付合同之前**不做后端基座**。因此施工顺序调整为：**先把前端 canvas 内核做成可独立演进的东西，后端到了再接**。

### 11.1 暂停 / 继续

| 段落 | 状态 | 说明 |
| --- | --- | --- |
| W0-A 后端基座（`cmd/`、`assembly/`、`foundation/*` 实现、CI 后端 job、跨域装配） | **暂停** | 等外协；不在本仓库先建基座，避免两套并存 |
| **W1-C / W1-D 域内实现**（`api/`、`node/`、`view/`、`write/`、`read/`、`facade.go`、`module.go`） | **继续（2026-12-14 恢复，范围收窄）** | 只做 canvas **域内不变量**，自成**独立 Go module**（`modules/canvas/go.mod`），可原样并入外协仓库；端口只声明、只用测试 fake 实现 |
| 持久适配 `store/` 与 `migrations/canvas/` | **暂停** | 属外部能力：DB 句柄、DDL、连接池归外协（§3.8 C2–C4） |
| 能力包 `authz` / `eventbus` / `assets` / `task` / `generation` | **暂停** | 外协负责；canvas 只留端口声明 |
| W2-E 订阅与 HTTP 面（`eventbus` / `sse` / `surface/http` / `assembly`） | **暂停** | 依赖上两行 |
| S6 后端部分（`slot`/`edge`/`refs`/`submission`/`foundation/submission`） | **暂停** | 依赖 `assets` / `task` 语义，等外协合同 |
| W0-B 前端脚手架 | **继续** | 已完成 |
| W1-F1 前端内核（fake 驱动） | **继续** | 已完成 |
| W3 订阅安装与冲突 UI | **继续** | 先用 fake 的事件源跑通七条消费侧不变量 |
| S5 交互（拖拽/缩放/视觉边） | **继续** | 只依赖本地投影与已声明字段 |

**独立 module 的用意**：`modules/canvas` 不 import 本仓库其他任何包，也不被其他包 import，所以它既能在这里单独 `go build ./... / go test ./...`（仅在 module 内），也能整目录落进外协仓库；外协的基座、能力包、适配器一行都不用改，只做装配。这就是"只做域内"的物理保证——凡是需要外部东西的地方，都只剩一个端口声明。

`docs/gen2/canvas2/*` 与本文 §5 仍是**目标合同**，但它现在的作用是"我们内核自己的形状说明书"，**不是外协后端的输入约束**；外协交什么，我们适配什么。

### 11.2 唯一适配面（差异只许落在这里）

```text
features/canvas/ui|hooks|model|messages      ← 不认识任何 wire 细节
        ▲
        │ CanvasTransport（本域声明的端口，纯类型）
        │
web/src/services/api/canvas.ts               ← 唯一适配层：wire ↔ model
        │
     fake transport（开发期）  |  外协 HTTP/SSE（交付后）
```

四条规矩：

1. **wire 知识只放 `services/api/canvas.ts`**：字段名、错误码、游标编码、SSE 帧格式、分页形状都在这里翻译；`model/`、`ui/`、`hooks/` 出现 `fetch`、URL、`eventSource`、`data.data` 即违规（沿用 §4.3 IO 名册）。
2. **fake 与真实后端跑同一组用例**：合同探针（contract probe）先对 fake 跑，接上外协后再对真实端点跑同一组；两边不一致时**不许改用例迁就**，而是记"适配缺口"。
3. **语义级差异要显式降级，不许在前端伪造**：外协若不提供字段级 LWW、`conflicts[]`、游标语义，则内核有三种合法应对——① 关掉对应能力（冲突条不显示，明确告知"当前后端不支持并发提示"）；② 用轮询整份读（只在后端无订阅时，且必须在 `services/api/canvas.ts` 内实现，模型层仍按增量接口）；③ 记缺口并要求后端补。**禁止**假装有 `superseded`、禁止前端自己造 revision 定序。
4. **合同变更只改适配层 + 冻结文档**：外协改字段形状时，同批改 `services/api/canvas.ts`、fake、以及本文 §5 的"实际合同"备注列；`model/` 的规范化形状不因后端改名而改。

### 11.3 内核交付顺序（本轮）

1. **脚手架**：Vite + TS strict + Tailwind4 + Radix/shadcn + TanStack Query/Zustand/localforage + i18n 唯一内核 + lint 与 `features` 边界规则 + 体积基线。
2. **kernel 骨架**：`features/canvas/{model,api,hooks,messages,ui,index.ts}` 六层，`CanvasTransport` / `CanvasClock` / `CanvasProjectionStore` 三个端口先声明。
3. **可跑的第一刀（fake）**：建画布 → 建 `text` 节点 → `set`/`unset` → 读视图 → 事件安装；`OpID` 重放不重复、`conflicts[]` 三动作有 UI、待确认队列不覆盖本地未提交。
4. **内核不变量测试**：命令构造（`OpID` / `BaseRevision` 只从 store 读）、安装顺序（按 `revision` 单调、不拼接）、投影（视觉边只进 localforage）、字段 key 只来自声明生成物或单一映射表。
5. **适配层与探针**：`services/api/canvas.ts` 落 wire 映射 + fake 实现 + 探针用例；外协交付后只换实现，不动 1–4。

### 11.4 明确不做

- **不做外部能力与适配器**：`store/`（DB）、`migrations/canvas/`（DDL）、`surface/http/`、`assembly/`、`cmd/`、`capability/*`、`foundation/*` 实现、CI 后端 job。canvas 只声明端口，测试用 fake。
- 不做 E2E；不做真实后端联调用例（外协未交付）。
- 不把 fake 当"后端已实现"的证据；fake 只证明接线形状与不变量。
- 不因为"后端可能这样"就提前把外协的字段名写进 `model/` 或 `api/dto`。

### 11.5 canvas 域内实现的落地口径（2026-12-14 恢复后）

- **物理边界**：`modules/canvas/go.mod` 独立 module，不 import 本仓库任何其他包，也不被其他包 import；外协基座只需 `replace` 或直接拷目录即可装配。
- **范围**：`api/`（`contract.go` / `deps.go` / `dto.go` / `errors.go` / `contracttest/`）、`node/`（字段声明表 + 静态校验）、`view/`（字段行 → 视图）、`write/`（幂等、LWW、结构 CAS、回执、软删级联）、`read/`（视图 + 历史分页）、`facade.go`、`module.go`。
- **端口只声明**：`Store` / `Authorizer` / `ChangeSink` 在 `api/deps.go` 声明，测试用内存 fake；`AssetResolver` / `ModelCatalog` 等 `assets` / `generation` 未定形的端口先不声明（不预留）。
- **守卫用 Go 测试，不引外部脚本**：module 内一个 `internal/archguard` 测试包，用 `go list` 拿 import 图，断言 §3.2 DAG 白名单、域根目录黑名单、`facade.go` 零业务逻辑、`New` 单参、`api/deps.go` 跨域引用限制、`Domain=runtime` 的 `Writers` 只含 `program`、出域结构体无画布字段名。这样守卫跟着目录走，进外协仓库也生效。
- **验收命令**（在 module 内，不跑仓库级全量）：`go build ./...`、`go test ./node/... ./view/... ./write/... ./read/...`、`go test ./internal/archguard/`。