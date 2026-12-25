# 适配器减薄与契约对齐（2026-12-25）

> **性质**：适配器 / 契约对齐问题的唯一真相源；稳定判据在 `AGENTS.md` §1.4 / §3.3 / §3.4 / §10，当前进度在 `Current.md`。规则 id / 判据清单不在此抄写（入口：`go run ./scripts/arch --list-rules`、`web/scripts/guard.mjs --list-rules`）。
> **范围**：只登记现状证据、根因、施工顺序、守卫现状与债务；裁决完成后由账本 owner 回填。

## 1. 结论

适配器过厚的主因不是「适配器」这个角色本身，而是契约 / 表结构 / 命名不对齐被层层搬运掩盖：wire 两套命名、表多代列并存、金额口径分裂、跨能力 DTO 复制、跨端 HTTP DTO 没有声明真源、管理面前端用无类型 `AdminRow` 承接强类型 DTO。理想适配器只做语义映射与错误映射，不做同形字段拷贝。

## 2. 主要证据（2026-12-25 实读）

- 前端 `web/src/app/adapters/admin-capability-ports.ts`（约 3.9k 行）：无类型 `AdminRow` + 数百行逐字段拷贝；同域双名 `inputPriceMicrocredits` / `inputPrice`；`features/admin/api/unavailable-ports.ts` 是第二套全量端口实现。
- assets 表结构：`resources` 多代列并存（`stored_bytes` / `size_bytes`、`storage_location` / `storage_location_id`、`provider` / `bucket` / `public_url` / `status`、offload `local_path`）；store SQL 用 `CASE WHEN` 现推，`api.Resource` 原样暴露多代字段。
- 价格列命名分裂：`logical_models.input_price_microcredits` vs `logical_model_price_skus` / `channel_models` / `billing_orders.input_token_price_microcredits`。
- 金额类型：DB 全 `BIGINT`，`billing` / `affiliate` / `payment` / `task` 的 api 大量 `big.Int`，store / assembly 反复转换；重复 helper `bigFromInt64` / `bigOfInt64`。
- JSON 字符串直通 DTO：后端 api 多个 `*JSON string`，前端 `*_json`，admin 表单按文本框暴露。
- 跨能力同形 DTO 复制：`Principal` 已有 `foundation/identity` 单源，但 `task` / `project` / `workbench` 仍各写副本，assembly 有互转函数；`QuotaStatus` / `Reservation` / `ReserveRequest` / `Order` / `SettleRequest` / `StorageGrantRequest` / `CommissionRequest` 等同形复制。
- 平台存储 16 个事实三份结构且改名字（`policysettings api` → `assembly.PlatformStorageSnapshot` → `PlacementDriverConfig`），前端再有 camelCase 一份。
- 五个 `PolicyStore` 适配器同构（`assembly/policy_document_adapter.go`）。
- 跨端 wire 命名两套：部分 api struct 无 json tag（PascalCase），部分 snake_case；前端 `contracts.ts` 约 5k 行手写镜像；`declaration-ledger.md` 未登记 HTTP DTO 清单。
- 前端能力 adapter 模板重复：约 19 个能力各写 `classify` / `normalize` / `readErrorBody`；identity 已声明驱动，assets policy 有 `ASSETS_POLICY_FIELDS` 但 adapter 仍手写映射；storage-quota 无声明。
- codegraph 只能用于圈候选面：索引未与工作区同步，calls 解析率 Go 32.4% / TS 39.5%，动态 import 调用方会漏；消费方清单以 `rg` + 编译器 / 类型检查 + 窄测试为准。

## 3. 判据（已写入 AGENTS.md）

- **§1.4**：对齐老项目只对齐可观察行为与能力，不复刻老仓表结构 / wire 命名 / 字段搬运；缺口以契约裁决进入，不预建无消费字段。
- **§3.3**：跨能力纯值形状单一真源在 `foundation/`（如 `foundation/identity.Principal`）；能力包不得重定义同形 DTO；消费端口直接引用提供方 `api` DTO；只做同形字段搬运的适配层不算适配器。
- **§3.4**：契约演进顺序＝字段集合裁决 → 单一真源 DTO / 声明 → 守卫固化 → 实现重构；对外 HTTP DTO 显式 snake_case `json` tag；JSON 列领域层解析；金额口径统一；跨端 contracts 生成物禁手写。
- **§10**：契约缺口必须回报并登记后裁决，不得在消费端私自补字段 / 搬运 / 兼容；派工按类：纯改名按写域整组、表结构按「表 + 全部消费方」一个纵向 owner、其他按写域切片、共享文件串行。

**「未消费」口径**：为老站对齐 / 功能缺口保留的字段分两类——已裁定要做、只差消费方落地的（如 `allow_user_s3`、`libtv`、task 恢复写面）进 DTO 真源并标 owner + 里程碑 + 退出条件；无裁定、无消费方的不进 DTO（fail-closed，不借对齐复活多代列）。

## 4. 施工顺序与工作包

| 阶段 | 内容 | 写域 / 并行性 | 估算 |
| --- | --- | --- | --- |
| 0 契约裁决 | 定 wire 规范、金额口径、JSON 列边界、assets 保留列、价格列名；输出「老站对齐字段清单（字段→owner→里程碑→是否进 DTO）」 | 串行，账本 / 集成 owner | 0.5–1 人日 |
| 1 DTO 真源 | 后端 api 补 tag / 改字段集合 → 生成前端 contracts → 删手写 wire（同批收口） | 后端两片写域 + 前端生成，不能跨批 | 8–12 人日 |
| 2 守卫固化 | 观测升硬判：DTO tag / 命名、禁同形 DTO、contracts 生成物陈旧检查，逐条配夹具 | 专项集成 agent | 2–3 人日 |
| 3 实现重构 | assets 列收敛、价格列改名、金额统一、assembly 删转换、前端 adapter / admin 减薄、JSON 边界解析 | 按写域并行（4–6 lane） | 18–26 人日 |

关键路径：Stage 0 → 后端 DTO 两片 + 前端 contracts 生成 → 前端 admin 减薄。范围耦合：`model / logicalmodel / channel / provider-catalog / model-defaults` 归 channel 专项（R4 新建 providercatalog 的新 DTO 按 §3.4 出生）；`admin-capability-ports.ts` / `registry.ts` / i18n 生成物串行共享，admin 减薄等波次 2 与 channel 专项收口后启动。按写域组包，不按细粒度问题一对一拆 agent。

## 5. 守卫现状与升级路径

- **后端观测**（`backend/scripts/arch/contract_shape_advisory.go`）：只报不判红——api 导出字段缺显式 `json` tag、`*JSON string`、`big.Int` 字段、跨 api 包同形 DTO 副本（跳过 `deps.go` / `contracttest`）。
- **前端观测**（`web/scripts/guard.mjs` 的 advisory 注册表）：能力包 `adapter.ts` 本地定义 `classify` / `readErrorBody`、`contracts.ts` 缺 `Code generated` 标记。
- **升硬判前置**：Stage 1 / 2 清完存量；按 §6 零 baseline，新硬判自带「写错即红、删掉即绿」夹具；不在文档 / 注释写第二份 id 清单。
- **只观测不设守卫**：表结构收敛与金额口径属于迁移 + PG 实测 + 窄测试，不由静态守卫判。

| 债务 ID | 根因 | 归属 | 退出条件 |
| --- | --- | --- | --- |
| `DEBT-DECL-HTTP-01` | 跨端 HTTP DTO 无「真源→生成→陈旧检查→禁手写」三件套（见 `declaration-ledger.md`） | 专项集成 agent | 生成链 + 陈旧检查 + 禁手写守卫齐备，存量清完并升硬判 |
| `DEBT-ADAPTER-ADMIN-01` | 管理面前端以无类型 `AdminRow` 逐字段承接强类型 DTO | 前端 admin lane | 消费类型化 DTO / 声明派生投影，删除纯字段拷贝 |
| `DEBT-ADAPTER-ERROR-01` | 各能力包重复错误分类 / 归一化 helper | 前端 adapter lane | 收敛到共享层，能力包只留错误语义映射 |
| `DEBT-SCHEMA-ASSETS-01` | assets `resources` 多代列并存、状态现推 | assets schema lane | 单一写点 + 迁移收敛 + 双 SQLite / PG 测试 |

## 6. 契约缺口回报

施工中发现字段 / 命名 / 类型 / 表结构不对齐：① 不在消费端私自补字段、搬运或兼容；② 汇报写明缺口、owner、影响面、建议裁决并登记台账；③ 由总控 / 账本 owner 裁决后再改；④ 裁决结果进入 DTO / 迁移同批更新，并补守卫或窄测试。