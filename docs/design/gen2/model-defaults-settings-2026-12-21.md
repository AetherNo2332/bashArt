# 模型默认设定子包：设计定调（2026-12-21）

> 本文是「默认生图模型 / 默认视频模型」的**设计定调与施工真相源**。
> 上位定调：`capability-fact-vs-product-promise-2026-12-21.md`（能力事实归渠道、产品承诺归逻辑模型）、
> `model-channel-coordination-2026-12-21.md`（model/channel 与 task/billing/generation 的协调边界）、
> `debt-rulings-2026-12-21.md` §3（canvas settings A/B 类裁决）。
> 冲突时以上位定调为准，并回来修订本文。

## 1. 结论先行

| 判据 | 裁决 | 依据 |
|---|---|---|
| 落点 | `capability/logicalmodel/defaultmodels/` 子包，**不建独立 capability** | `backend/ARCHITECTURE.md:57` 明定"模型目录、能力规格与默认值事实来自 logicalmodel"；用户"作为 model 的相关设定子包存在" |
| Scope 层级 | **只做 system + user 两级**；业务域（project/canvas/…）要不要做自己的偏好由业务包自己决定，本包不提供业务域 scope | 用户 2026-12-21 收窄口径；避免"业务域偏好归谁"的争议 |
| 值真源 | 存 **logical model ID**（`LogicalModel.ID` 稳定引用），写入时校验存在于 catalog | 老项目败笔=存展示串 Label/ModelKey/LogicalID 三选一；`api/contract.go:36` |
| 写入语义 | `Set(actor, scope, capability, modelID, expectedRevision)`，revision CAS + 审计，与 policysettings.Set 同构 | `capability/policysettings/module.go:268-336` |
| 覆盖优先级 | `user(scope_id=当前用户) → system → 未设置(fail-closed)`，取第一个非空 | 仿 storage 的 `storage.setting.<id>` → `storage.system` 二级回退（`policysettings/module.go:30-39`） |
| 消费侧 | 解析结果是**引用**，消费端（canvas 新建节点 / 前端设定 UI）据此填 model；不把模型快照写进 node | 与 canvas A/B 类裁决一致（B 类业务数据不进 capability spec） |

**一句话**：默认值事实属于 model 域，做成 logicalmodel 的一个设定子包；只维护 system 与 user 两级指向逻辑模型的引用，业务域偏好不归本包。

## 2. 为什么不照搬老项目

老项目 `DefaultImageModel`/`DefaultVideoModel` 是 `model.Project` 上的附属标量列（`models_project.go:221-238`，string size:500），设计意图合理（缺省补缺），实现有四处败笔——新项目逐一规避：

| 老项目败笔 | 证据 | 新项目对策 |
|---|---|---|
| 三套默认并存无单一真源（AiConfig / project 列 / 短剧 settings） | `model-selection.ts:347-362`、`repository_shortplay.go:256-262` | 单一设定包 owner；system/user 两级统一从本包读 |
| 存展示串而非稳定 ID（Label/ModelKey/LogicalID 三选一） | `project.go:247-255,309-322` | 只存 logical model ID，写时校验 catalog 存在 |
| 写不校验、读才校验，时机不一致 | `media_preparation.go:299-320` | 写入即校验存在+enabled+capability 匹配，拒绝则不落库 |
| 投影失败只记日志、静默不一致 | `settings.go:180-191` | fail-closed：任何解析失败返回错误，不降级放行 |

新项目现状（本批前）：节点 model 默认空串（`node/node.go:774,789`）、project 域无默认模型字段（`00021_project.sql:5-17`）、logicalmodel 无 DefaultModel（只有 `DefaultOptionsJSON`/route priority，`catalog.go:58-67`）、前端只有 disabled 壳（`models-pane.tsx:22-83`）。无历史包袱，直接建真实实现。

## 3. 子包结构与守卫

`capability/logicalmodel/defaultmodels/` 与同域 `catalog/`、`routing/`、`capabilityguard/` 同构：

```
capability/logicalmodel/
  api/contract.go        # + Defaults 接口、ModelDefault DTO、scope/capability 常量、DefaultStore 端口
  api/errors.go          # + ErrDefaultNotFound / ErrDefaultModelInvalid（Err* 白名单）
  defaultmodels/
    defaultmodels.go     # 唯一 New + 门面（只 import api + internal）
    internal/internal.go # 纯逻辑：scope key 编码、覆盖优先级、写入校验（无 IO）
  store/store.go         # + model_defaults 表读写（owner=logicalmodel）
  surface/http/handler.go # + /api/model-defaults 读、/admin/model-defaults 写
  module.go              # 聚合 defaultmodels（唯一总 New）
```

守卫红线（G1–G8 + ARCHITECTURE）：
- 子包恰好一个 `<sub>.go` 门面、一个 `New`；门面只 import api + 自身 internal，**零兄弟 import**（G5）。
- 模型存在性校验**注入为函数值**（仿 `routing.Deps.Covers`，`module.go:52`），门面不 import catalog。
- api 只导出 DTO / 接口 / 常量 / 错误（R1）；端口只在 `api/deps.go` 声明，由 assembly 注入。
- 包级 var 仅 `Err*` 哨兵（G4）；无中文字面量进导出代码（G6）；无轮询语义。
- 新表 `model_defaults` 登记 `migrations/ownership.txt` owner=logicalmodel，否则 G6 红。

## 4. Scope 模型与存储形状

### 4.1 两级 scope

| scope | scope_id | 谁写 | 端点 |
|---|---|---|---|
| `system` | 空串 | 管理员 | `/admin/model-defaults`（PUT） |
| `user` | 当前用户 ID | 用户自己（经 session principal） | `/api/model-defaults`（PUT/GET） |

- **key 编码**：`(<scope>, <scope_id>, <capability>)` 三元组，capability ∈ {image, video, …}（来自 logicalmodel model 的 Capability 字段，非前端硬编码）。
- **存储**：单表 `model_defaults(scope_kind TEXT, scope_id TEXT, capability TEXT, model_id TEXT, revision INTEGER, updated_by TEXT, created_at, updated_at)`，主键 `(scope_kind, scope_id, capability)`；scope_id 用空串表示 system 行。
- **不建业务域 scope**：project/canvas 等若要做自己的偏好，由对应业务包自行决定实现路径；本包的 `Resolve` 只接受 userID 一个 scope 参数。

### 4.2 读：Resolve

`Resolve(ctx, capability, userID) (ModelDefault, bool, error)`：
1. 查 `(user, userID, capability)` —— 命中且 model 仍存在且 enabled → 返回。
2. 未命中 → 查 `(system, "", capability)` —— 命中且有效 → 返回。
3. 全未命中 → 返回 `(zero, false, nil)`，**不伪造默认**（消费端自行回落，如按 enabled 目录首个，或提示用户选择）。
4. 命中但 model 已不存在/已归档/能力不匹配 → 返回 `(zero, false, ErrDefaultModelInvalid)`（fail-closed，不静默跳到下一级）。

### 4.3 写：Set

`Set(ctx, actor, scope, scopeID, capability, modelID, expectedRevision) (ModelDefault, error)`：
1. 校验 actor 非空、scope ∈ {system,user}、capability 合法、modelID 非空。
2. 注入的 `ValidateModel(ctx, modelID, capability) (bool, error)` 校验：存在 + enabled + Capability 匹配；失败 → `ErrDefaultModelInvalid`，**不落库**。
3. revision CAS：`expectedRevision` 必须等于当前行 revision（新建为 0），否则 `ErrRevisionConflict`。
4. 审计：`defaultmodels.set`，target=`model_defaults`，metadata 带 scope/capability/model_id/revision。
5. 与 policysettings.Set 同事务顺序：校验全过 → store 写 + 审计同一事务回调，审计失败回滚值写。

## 5. 与消费侧的关系

| 消费方 | 本批动作 | 边界 |
|---|---|---|
| canvas 新建图片/视频节点 | 本批**不改** node 声明默认（仍是空串）；预留 `Resolve` 供后续批次填 initial model | 不把模型快照写进 node；model 仍由用户/提交链决定 |
| 前端设定 UI（models-pane） | 候选从公共目录 `GET /api/models`（`LogicalModelCatalogPort.listCatalog`，非 admin）按 capability 分组；去 disabled、接写回 | 走 app/adapters 门面（G31），不深导入 capability；文案进 i18n（G6） |
| generation / billing | 无直接关系；默认值只是选择入口，不影响提交期能力校验与计费 | 不改 generation CapabilitySpec、不改 billing |

## 6. 不变量（可机械验收）

1. 设定值只有 logical model ID，无展示串、无渠道 ModelKey、无快照字段。
2. `Resolve` 优先级严格 user → system → 未设置；命中无效 model 时 fail-closed（报错），不静默降级。
3. `Set` 写入即校验 model 存在+enabled+capability 匹配，拒绝则不落库、不产生审计行。
4. revision CAS 保证并发写不丢失；审计与值写同事务。
5. 只存在 system/user 两级 scope；无 project/canvas/tenant scope 常量或端点。
6. 子包门面零兄弟 import；模型校验经注入函数值；api 只导出 DTO/接口/常量/错误。
7. 新表 owner=logicalmodel 已登记；无业务域表被本包写入。

## 7. 施工批次

- **Wave1（后端核心）**：api 契约 + 子包 + store + 表 + 门面 + 窄测。写域 `capability/logicalmodel/**` + `migrations/**`（migrations 为集成者写域，主 agent 统一提交）。
- **Wave2（装配+HTTP+前端）**：assembly 注入 ValidateModel + module 聚合 + HTTP 端点 + 前端 models-pane 写回 + i18n。写域 `assembly/**`、`capability/logicalmodel/surface/**`、`web/src/**`。

每批精确 `--only` commit，不 push；完成以 `go build ./...` + `go test ./...` + arch 0 findings + 前端 `bun run verify` 全绿为准。
