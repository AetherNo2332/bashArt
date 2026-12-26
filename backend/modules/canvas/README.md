# modules/canvas

canvas 域的**内核**：字段声明、读视图装配、写核、读门面，以及守卫。

## 物理边界

- bashArt 单一 Go module（`bashart/backend`）下的一个业务域包（`modules/canvas`），**零第三方依赖**，对外只经 `facade.go` / `api/` 暴露，装配由 `assembly/` 注入。
- 作为业务域，其子包（node / view / read / write）是同一功能的有机组成，按根 `AGENTS.md §2.1` 与 `backend/ARCHITECTURE.md` 的分层口径：数字预算走 `arch: observe` 观测，能力包专属的 `New(Deps)` 形状 / 门面零兄弟 import / 端口仅组合根引用等约束不适用；纯性质检查一致生效。
- 本目录**不含**持久适配、DDL、HTTP/SSE 面、能力包与跨域装配；这些是外部能力，域内只留端口声明。

## 目录与不变量

| 路径 | 拥有的不变量 |
| --- | --- |
| `api/` | 对外契约：操作面、`Command`/`Receipt`/`View`/`Change`、三个门面、三个端口、reason 分类。只有声明与纯值，不 import 任何子包。 |
| `api/contracttest/` | 冻结合同探针 `Run(t, NewModule)` + 内存 fake（`MemoryStore` / `AllowAll` / `Policy` / `RecordingSink`）。 |
| `node/` | 节点类型与**字段声明表**（唯一声明源：key↔存储路径、Domain/Kind/枚举、`Readers`/`Writers`）+ 字段静态校验 + 归属容器规则。纯值 + 纯函数。 |
| `view/` | 字段行 → 节点视图（按 Domain 分组、按 Readers 裁剪、按 id 稳定排序）。无状态、无缓存。 |
| `read/` | 读门面：授权（fail-closed，越权/不存在统一 `entity_deleted`）+ 视图 + 历史分页（`Head` 是权威水位）。 |
| `write/` | 写核：命令形状校验、幂等重放、结构基线 CAS、字段声明校验、字段级 LWW + `superseded`、scopeId 归属、软删级联一层、单事务提交 + 重试。 |
| `facade.go` | 只放类型别名与常量，零函数、零兄弟 import。 |
| `module.go` | 唯一构造入口 `New(api.Deps) (*Module, error)`：端口齐全 → 声明表合法 → 装配读 / 写门面。 |
| `internal/archguard/` | 架构守卫：DAG 白名单、域根目录黑名单、门面零逻辑、`New` 单 `Deps` 参数、`api` 纯契约、裸存储路径字面量、写核零 `Surface` 分支、零 IO import、零 `t.Skip`、声明完整性。**零 baseline**。 |

## 端口（`api/deps.go`）

`Store`（一致快照 / 单事务提交 / op_id 唯一 / 命令日志 / 历史）、`Authorizer`（单授权轴 `Authorize(action, target)`，fail-closed）、`ChangeSink`（只做唤醒，不承担变更权威）。

`AssetResolver` / `ModelCatalog` / `ChangeSource` **本批不声明**：`assets` / `generation` / `eventbus` 的合同未定形，预留即空包。

## 验收命令（module 内，不跑仓库级全量）

```bash
go build ./...
go vet ./...
go test ./node/... ./view/... ./read/... ./write/... ./internal/archguard/ .
```

## 相对 `docs/build/canvas-construction-plan-2026-12-14.md` §5 的补完（同批反馈给集成者）

1. **`Command.CanvasID`**：§5.2 的命令体缺画布定位，而写门面 `Apply(ctx, p, cmd)` 不带画布参数。已在 `api.Command` 增加 `canvasId`（适配层从路径参数填入）；不新增门面方法。
2. **`ChangeOp.NodeType`**：§5.4 的变更帧只有 `nodeId` + `fields`，客户端无法安装"新建节点"（不知道类型）。`node.upsert` 现必带 `nodeType`（节点身份不可变）。
3. **幂等哈希只认意图**：`opId` 的体摘要包含面、新建、删除与字段值，**不含** `baseRevision` / `baseVersion`——后者被裁决为观测值，客户端重试时刷新基线不应变成"另一条命令"。
4. **`superseded` 的落地语义**：字段写入按 LWW 永远生效，回执里的 `superseded` 表示"本写入覆盖了一个比 `BaseVersion` 更新的字段值"（回写侧 `outputs[]` 追加同样携带合并所依据的行版本基线），带上 `serverVersion`（被覆盖的字段版本）与 `clientBaseVersion`。`BaseVersion=0`（未跟踪）不产生噪音。唯一硬性 CAS 拒绝是 `currentOutputId` 改指向（`pointer_cas`）。
5. **结构冲突走分类错误**：`scopeId` 违规等阻止写入的冲突以 `*api.Error{Reason: conflict}` + `Conflicts[]` 返回（整条命令不落库），回执只在成功时出现——Go 的 `(Receipt, error)` 一次只交付一侧。

## 明确没做

`store/`、`migrations/`、`surface/`、`assembly/`、`cmd/`、`capability/*`、`foundation/*` 实现；`slot` / `edge` / `refs` / `submission`（S6，依赖 assets/task 合同）；`Subscribe` 实现（需要 ChangeSource 端口）；画布行创建（三个门面已冻结，没有 `CreateCanvas`，归持久适配；若需域内入口须先改合同）。