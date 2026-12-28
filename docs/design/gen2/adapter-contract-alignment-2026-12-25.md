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

> **2026-12-26 状态注记**：H-CHANNEL-20（`ab848e55c`）与 H-CHANNEL-21（`963063b41`）已落地——`logicalmodel` 13 处与 `channeladmin` 17 处 `*JSON string` 清零、单套 snake_case；迁移 `00092_logicalmodel.sql` 已把 `logical_models` 四价格列改名 `*_token_price_microcredits`。第 2 节其余扫描项与行号基线保留为 2026-12-25 实读记录。

## 3. 判据（已写入 AGENTS.md）

- **§1.4**：对齐老项目只对齐可观察行为与能力，不复刻老仓表结构 / wire 命名 / 字段搬运；缺口以契约裁决进入，不预建无消费字段。
- **§3.3**：跨能力纯值形状单一真源在 `foundation/`（如 `foundation/identity.Principal`）；能力包不得重定义同形 DTO；消费端口直接引用提供方 `api` DTO（保留本域导出名用 `type X = 提供方api.X` 别名）；同形形状按 **X13 四类判定**（同一事实 → owner 别名 / 业务中立纯值 → `foundation` / 语义不同 → 换语义名另立 + 仅 `assembly` 语义映射 / 读面子集 → 边界派生）；只做同形字段搬运的投影 / 适配层禁止（必须有语义映射或错误映射）。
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
- **前端观测**（`web/scripts/guard.mjs` 的 advisory 注册表）：能力包 `adapter.ts` 本地定义 `classify` / `readErrorBody`；G50 wire 契约观测——生成物 `generated/contracts.ts` 缺 `Code generated` 标记、手写 `contracts.ts` 与生成物同名重复类型、手写层未从生成物转发（re-export 后观测消失），试点期不判红。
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

## 7. 已裁定（2026-12-25，用户拍板 7.1–7.6 全 A + 三处口径订正）

> **状态**：**已裁定**（2026-12-25 用户拍板：7.1–7.6 全部取建议 A，7.6 的三处口径订正一并确认）。**前置**：§8「预留能力与未消费判别」完成前，7.2–7.6 涉及的删改项不得进入施工——仓库处于「对齐补齐老项目 `open-ai-canvas-pr3`（只读）能力缺口」的施工中间态，部分列 / 字段 / DTO 是给后续能力预留的，判别结论以 §8 为准；保留/延后项只冻结，删除项才进 Stage 3。
> **性质**：Stage 0 产出，只写文档、未改任何代码；6 项各给「选项 / 建议 / 影响面 / 证据」。证据取样于 2026-12-25 当前工作区（只读 grep / 定点读，未全仓扫描），行号以工作区为准，数量均为正则取样信号而非守卫口径。由账本 owner 回填 §1–§6，并把结论写进 §4 Stage 1 的派工约束。

### 7.1 wire 命名统一 snake_case

- **现状**：后端对外 HTTP DTO 两套命名并存——`assets` 的 `api.Resource` 全字段无 `json` tag（`encoding/json` 按 Go 字段名输出 PascalCase，前端 contracts 注释已明写这一点）；`billing` / `storagequota` / `task` / `policysettings` / `logicalmodel` 多数带 snake_case tag 但仍有缺口；`channeladmin` 同一文件内既有 snake_case 又有 camelCase tag。前端 21 个 `capabilities/*/contracts.ts` 共 4725 行、0 个 `Code generated` 标记，是手写镜像；`admin-capability-ports.ts` 里另有一段段 snake↔camel 的逐字段搬运。
- **选项**：
  - **A（推荐）全量 snake_case**：对外 HTTP DTO 的每个导出字段必须带显式 snake_case `json` tag（`api/` 契约类型）；wire 只 emit snake_case；前端 `contracts.ts` 由后端声明生成（带 `Code generated` 标记），手写镜像删除；camelCase 只存在于前端域内投影。greenfield 未上线，直改不留双读/兼容。
  - **B 维持双轨**：后端各能力自己定名，前端逐能力手写适配（即现状，继续把对齐成本压在前端）。
  - **C 全量 camelCase**：与 Go 默认序列化一致但违背 §3.4「显式 snake_case json tag」判据，且需对 `billing` / `task` / `logicalmodel` 等已上线面全部改名，不取。
- **建议**：**A**。与 7.2 / 7.3 同批（同一轮 DTO 真源改动里把命名、金额类型、JSON 边界一次改完），由 Stage 1「后端两片 → 生成前端 contracts → 删手写 wire」同批收口；Stage 2 把 `contract_shape_advisory` 升硬判（缺 tag 即红）。
- **影响面**：
  - 后端：`assets`（`resource.go` 34 个导出字段 0 tag；`adminresources.go` 采样 57 字段 0 tag）、`billing`（采样 317 导出字段 / 18 tag）、`storagequota`（73 / 12）、`policysettings`（107 / 84）、`logicalmodel`（204 / 190）、`task`（382 / 322）、`channeladmin`（同文件两套 tag）。
  - 前端：21 个 `capabilities/*/contracts.ts`（4725 行）全部重生成；`admin-capability-ports.ts` 删逐字段搬运。
  - 守卫：`backend/scripts/arch/contract_shape_advisory.go` 观测面现成，清完存量后升硬判 + 夹具。
- **证据**：
  - `backend/capability/assets/api/resource.go:21-75`（无任何 `json` tag）
  - `backend/capability/assets/api/adminresources.go:141-195`（`AdminResourceItem` / `AdminStorageStats` 无 tag）
  - `backend/capability/billing/api/contract.go:458,469`（`AmountMicrocredits big.Int` 无 tag；同文件 375-379 有 tag）
  - `backend/capability/affiliate/api/commission.go:34,43,49`（`BaseMicrocredits big.Int` 无 tag）
  - `backend/capability/channeladmin/api/contract.go:28-29,55-57,83,99`（snake_case）对 `:436,453,460,471`（`tags` / `capabilityConfig` / `selector` / `tokenPriceRules` camelCase）
  - `web/src/capabilities/assets/contracts.ts:1-6`（注释原文：后端 api DTO 当前无 json tag，按 PascalCase 序列化）
  - `web/src/app/adapters/admin-capability-ports.ts:1291,1309,1350`（snake_case→camelCase 搬运）
  - `web/src/capabilities/*/contracts.ts`：21 个文件 / 4725 行 / 0 个 `Code generated` 标记（2026-12-25 计数）

### 7.2 金额口径：`big.Int` vs `int64`

- **现状**（2026-12-25 盘点快照）：DB 全部 `BIGINT`；`billing` / `affiliate` / `payment` / `task` 的 `api/` 用 `math/big.Int` 承载 microcredits；`channeladmin` / `logicalmodel` / `affiliate/bonus` 用 `int64`；`billing/store` 频繁 `big.Int`↔`int64` 互转；`assembly` 里两个重复 helper（`bigFromInt64` 8 处调用、`bigOfInt64` 4 处调用）；前端金额字段本来就是 `number`。**2026-12-26 状态注记**：生产侧已清零（`983df4690` 金额口径统一 int64 + assembly 直连接口、`e904b4b62` metrics 桶与定价换算去 `big.Int`）；`backend/capability/{billing,payment,affiliate,task}/**` 无 `math/big` import（`identity/oauth` 的 JWKS 验签属密码学用途，不在金额口径内）；残余仅 billing `api/` 金额上限常量与校验（本节 §7.2 选项 A Stage 1 新增项，尚未落；见 §11.2 行）。
- **选项**：
  - **A（推荐）全仓统一 `int64` microcredits**：`api/` 金额字段与入参一律 `int64`；金额语义（非负 + 上限）由 billing 能力包在 `api/` 收口为校验（Stage 1 定上限常量）；DB 维持 `BIGINT` 不动；删 `big.Int` 字段与全部转换 helper。
  - **B 全仓统一 `big.Int`**：保留大数语义，但 DB `BIGINT` 装不下超出 `int64` 的值，要么改 DB 类型（超出本任务面）要么接受写入截断；且零值/比较/可作 map key 都不如 `int64`，不取。
  - **C 分层（api `int64`、能力内部 `big.Int` 计价）**：等于承认两套口径并存，转换点仍在，不解决根因。
- **建议**：**A**。理由：① DB 唯一持久化口径已是 `BIGINT`；② 前端金额是 JS `number`（安全整数 ±2^53），microcredits 实用量级远低于此；③ 转换点已很密（见影响面），每多一处都是一次口径漂移风险；④ `int64` 零值即 0、可比较、可排序，天然贴合「金额就是整数 microcredits」。
- **影响面**：
  - 后端：`billing/api/contract.go`（73 处 `big.Int` 引用；`contracttest.go` 63 处 `.Int64()`）、`billing/pricing/internal/logic.go`（22）、`billing/records/internal/metrics.go`（16）、`billing/wallet/internal/logic.go`（7）、`billing/store/store.go:174-175,189-190`、`billing/order/internal/logic.go`；`affiliate/api/*` 5 文件（`bonus.go:34-35,73-74`、`commission.go:34,43,49` 等）；`payment/api/contract.go`（6）；`task/api/contract.go` + `deps.go`（各 2）；`assembly/workbench_adapters.go:195,209-224` 与 `task_agent_preparer.go:217-220,284`（helper 收编后删）。
  - 前端：`web/src/app/adapters/admin-capability-ports.ts:278,294-303` 已是 `number`（若 `big.Int` 曾以大数字符串出 wire，改 `int64` 后为 JSON number，与 7.1 同批改）。
  - 迁移：**无**（DB 已是 `BIGINT`，`00006 / 00015 / 00016 / 00089` 不改）。
  - 新增：billing `api/` 补「金额上限」校验与常量（Stage 1 由 billing owner 给值），替代原先 `big.Int` 的隐含无界语义。
- **证据**：
  - `backend/migrations/00006_billing.sql:24-28`、`00015_channeladmin.sql:44-48,76-84`、`00016_logicalmodel.sql:19-23,74-77`、`00089_billing.sql:11-15`（全 `BIGINT`）
  - `backend/capability/billing/api/contract.go:8,375-379,458,469`（`big.Int` 口径声明与字段）
  - `backend/capability/affiliate/api/bonus.go:34-35`（`int64`）与 `commission.go:34,43,49`（`big.Int`）同包并存
  - `backend/capability/channeladmin/api/contract.go:90-94`（`int64` 价格列已成主流）
  - `backend/capability/billing/store/store.go:174-175,189-190`（`.Int64()` 转换）
  - `backend/assembly/workbench_adapters.go:195,209-224`；`backend/assembly/task_agent_preparer.go:217-220,284`（两个重复 helper 定义与调用）
  - `web/src/app/adapters/admin-capability-ports.ts:294-303`（前端 `number`）

### 7.3 JSON 字符串列边界

- **现状**：后端 `api/` 多个字段是 `*JSON string`（DB JSON 列的字符串原样透传到 DTO）：`channeladmin`（`models_json` / `retired_models_json` / `headers_json` / `tags_json` / `capability_config_json` / `selector_json` / `token_price_rules_json` 等）、`logicalmodel`（`legacy_model_ids_json` / `capability_spec_json` / `default_options_json` / `selector_json` / `model_overrides_json` 等）、`task`（`input_json` / `plan_json` / `capabilities_json` / `result_json`）、`generation`（`spec_json`）、`assets`（`location.go` 的 `ValueJSON`）。`policysettings` 已用 `json.RawMessage`（是对象不是字符串），是现成范式。前端 admin 表单按文本框暴露 `_json` 字符串（约 13 处）。**2026-12-26 状态注记**：`channeladmin`（17 处）与 `logicalmodel`（13 处）已清零并提交（H-CHANNEL-21 `963063b41` / H-CHANNEL-20 `ab848e55c`）；`task` / `generation` / `assets` 仍按本节原口径待对齐。
- **选项**：
  - **A（推荐）对外 HTTP DTO 不出 `*JSON string`**，分两类边界：
    1. **本域解释的 JSON**（`capability_spec` / `default_options` / `selector` / `model_overrides` / `input` / `plan` / `result` / `tags` 等）：在 `api/` 边界解析成强类型 DTO（或至少 `json.RawMessage`，wire 是 JSON 对象/数组）；DB 列名 `*_json` 保留（store 内部命名，不进 DTO 字段名）。
    2. **上游原样快照**（例如 `logicalmodel` 从 channel 原样复制的 `capability_config`，以及含加密凭证的 `assets` location `value_json`）：允许 `json.RawMessage` 透传，仍不得进公开读模型为字符串；凭证类字段不进任何公开 DTO。
  - **B 维持 `*_json` 字符串透传**：前端继续 `JSON.parse` / 文本框（即现状，admin 表单仍要在前端维护第二份形状）。
  - **C 只对新 DTO 禁、存量不动**：会变成两套规则，违背零 baseline，不取。
- **建议**：**A**。本域解释的优先强类型，纯快照用 `json.RawMessage`；与 7.1 / 7.2 同批（DTO 真源一次改完）。前端 `admin-capability-ports.ts` 的 `*_json` 文本框改为结构化表单或只读 JSON 视图，属 Stage 3 前端减薄。
- **影响面**：
  - 后端（`JSON string` 采样约 43 处）：`channeladmin/api/contract.go` 17 处（含 `:28-29,55-57,83,99,118,126,137,303,315,436,453,460,471`）、`logicalmodel/api/contract.go` 13 处（`:97,133-134,158,203-204,227,237,309,380,426-427,494`）、`task/api/contract.go` 8 处（`:255-256,454-455,466,508,807`）+ `task/api/deps.go:160`、`task/api/logs.go`、`generation/api/contract.go:122`、`assets/api/location.go:55`。
  - 参照范式：`policysettings/api/contract.go:36,50,77,80`（`json.RawMessage`）。
  - 前端：`web/src/app/adapters/admin-capability-ports.ts:813,836,846,946-947,961,974,1033,1044,1059,1070,1323`（`_json` / `*Json` 文本框搬运）。
  - 纯前端（不改 wire）：`web/src/capabilities/*/contracts.ts` 随生成物更新。
- **证据**：
  - 上述行号；另 `logicalmodel/api/contract.go:245-250`（`UserGroup.ModelOverridesJSON` 注释已把「只有 snake_case keys」写成契约，说明这是序列化后协议而非不透明字符串）
  - `web/src/app/adapters/admin-capability-ports.ts:946-947,974`（`models_json: input.modelsJson.trim()`，把结构化配置当文本框字符串提交）

### 7.4 assets `resources` 保留列集合

- **现状**：`resources` 现有 30 列（`00004` 11 列 + `00010` 11 列 + `00044` 1 列 + `00075` 6 列 + `00076` 1 列）；`api.Resource` 原样暴露全部列；管理统计在 store SQL 用 `CASE WHEN` 现推（`size_bytes > 0 ? size_bytes : stored_bytes`、`provider` 空按 `storage_location` 退化为 local/remote）；`api.Resource` 注释说 `provider/bucket/public_url` 由 placement 路径写入、绑定「B7b 批次」接入。

| 列组 | 列 | 来源 | 建议 |
| --- | --- | --- | --- |
| 对象本体 | `id, user_id, kind, object_key, ingest_mode, created_at, updated_at` | 00004:5-18 | 保留 |
| 计费大小 | `stored_bytes` | 00004:10 | 保留（配额 / offload / 回收站口径） |
| 播放/会话 | `playback_status, playback_object_key, thumbnail_status, upload_key` | 00004:12-15 | 保留 |
| 探测事实 | `container, video_codec, audio_codec, width, height, duration_ms, fast_start, needs_transcode, probed_at, probe_error` | 00010:11-20 | 保留（一组 probe 事实） |
| offload 状态 | `storage_location`（`local` ↔ `object_storage`） | 00010:21 | 保留为 offload 状态列（`store/sql.go:188-190` 以它做切换条件），不再当「位置事实」读 |
| 回收站 | `delete_sealed_at` | 00044:24 | 保留 |
| 媒体类型 | `mime_type` | 00075:36 | 保留 |
| 可见大小 | `size_bytes` | 00075:37 | 保留（`AdminStorageStats.LogicalBytes` 的 Q7 口径靠它，见 `adminresources.go:155-160`）；但写点唯一化 |
| 放置事实 | `provider, bucket` | 00075:38-39 | **建议删**：由 `storage_location_id` → `storage_locations` 解析（注意 `bucket` 在 `storage_locations.value_json` 内，删列需先在 `storage_locations` 落可读列，见影响面） |
| 公共链接 | `public_url` | 00075:40 | **建议删**：写入来自 `placement.PublicBaseURL`（`ingest/ingest.go:493`），是 location 的派生，不是资源自有事实 |
| 生命周期 | `status`（`ready \| uploading \| blocked`，带 CHECK） | 00075:41-42 | 保留（唯一权威写列；统计不再 `CASE WHEN` 现推） |
| placement 绑定 | `storage_location_id` | 00076:65 | 保留（唯一位置绑定） |

- **选项**：
  - **A（推荐）收掉 3 个派生列、留 27 列**：删 `public_url`、`provider`、`bucket`（外加把 `storage_locations` 补一个可读 `bucket` 列，否则读路径要解密 `value_json`）；`size_bytes` 与 `stored_bytes` 并存但写明「各自唯一写点」（计费 vs 可见）；`storage_location` 定为 offload 状态；`CASE WHEN` 派生收口到 store 读模型单点（或 `store/internal/query`）；`api.Resource` 拆「用户视图 / 管理视图」，不再原样暴露 30 列。
  - **B（最小风险）30 列全保留**：只做「写点收口 + `api` 读投影拆分 + `CASE WHEN` 收口」，不动表结构（与 `DEBT-SCHEMA-ASSETS-01` 退出条件「迁移收敛」冲突，需接受）；
  - **C（激进最小集）只留 `storage_location_id` + `stored_bytes`**：`provider` / `bucket` / `public_url` / `size_bytes` / `storage_location` 全删；改动最大（管理统计、offload 状态机、前端 `StorageLocation` 展示都要改）。
- **建议**：**A**。理由：greenfield 未上线无存量（§1.2）——`00075` / `00076` 注释里为「迁移前旧行」写的 `unbound legacy` 兜底读路径没有真实对象，不需要为它保留列；`public_url` 写点本身是 location 的派生；`provider/bucket` 删列后读路径只认 `storage_location_id` 绑定，与 `00076:33-39`「不得伪造 location」的语义一致。
- **影响面**：
  - 迁移：`00016` 之后新增一份 assets 迁移（删 3 列 + `storage_locations` 补 `bucket` 列/回填）；SQLite 与 PG 双实测（`BASHART_TEST_PG_DSN`）。
  - 后端：`assets/store/sql.go:6-20`（列清单）、`:44-47,61-64`（`CASE WHEN` 现推）、`:52,188-190`（按 `storage_location` 分组 / offload 切换）、`assets/store/store.go:120-121,617,717-718`（读写列）、`assets/api/resource.go:63-74`（`Provider/Bucket/PublicURL` 字段）、`assets/api/adminresources.go:155-172`（`ByProvider` / `LogicalBytes` 口径）、`assets/ingest/ingest.go:490,493`（写点）、`assets/location/location.go:106-110`（绑定解析）。
  - 前端：`web/src/app/adapters/admin-capability-ports.ts:715,719,722,724`（`storageLocation` / `sizeBytes` / `publicUrl` / `storageLocId`）；`web/src/capabilities/assets/contracts.ts:34,56,59,62`。
  - 风险提示：`bucket` 删列的前提是先给 `storage_locations` 可读的 bucket 列；否则读路径要解密 `value_json`（`00076:45-57` 只把 `provider` 放成列，`bucket` 在 `value_json` 里）。
- **证据**：
  - `backend/migrations/00004_assets.sql:5-18`、`00010_assets.sql:11-21`、`00044_assets.sql:24`、`00075_assets.sql:36-42,27-31`（「默认值即事实未知，不得伪造」）、`00076_assets.sql:33-39,45-57,65`
  - `backend/capability/assets/store/sql.go:6-20,44-47,52,61-64,188-190`
  - `backend/capability/assets/api/resource.go:63-74`；`backend/capability/assets/api/adminresources.go:154-172`
  - `backend/capability/assets/ingest/ingest.go:490,493`（`PublicURL = placement.PublicBaseURL`）

### 7.5 logicalmodel 价格列命名

- **现状**：同一概念四套命名：`logical_models`（`00016:19-23`）用 `unit_price_microcredits` / `input_price_microcredits` / `output_price_microcredits` / `cached_price_microcredits` / `cache_write_price_microcredits`；`logical_model_price_skus`（`00016:74-77`）用 `unit_price_microcredits` / `input_token_price_microcredits` / `output_token_price_microcredits` / `cached_token_price_microcredits`；`channel_models`（`00015:44-48`）与 `billing_orders`（`00006:24-28`）用 `*_token_price_microcredits` 五件套；`logicalmodel/api/contract.go` 两套 DTO 并存（`:93-96` 短名 vs `:160-163` `*TokenPriceMicrocredits`）；前端同一份 admin adapter 里「输入价」两处两个名字（`:1309` `input_price_microcredits` vs `:1350` `input_token_price_microcredits`）。**2026-12-26 状态注记**：迁移 `00092_logicalmodel.sql`（`ab848e55c`）已把 `logical_models` 四价格列改名为 `input/output/cached/cache_write_token_price_microcredits`（`unit_price_microcredits` 不变）；`logical_model_price_skus`、`channel_models`、`billing_orders` 口径不动。
- **选项**：
  - **A（推荐）统一 `*_token_price_microcredits`**：`logical_models` 四列改名为 `input_token_price_microcredits` / `output_token_price_microcredits` / `cached_token_price_microcredits` / `cache_write_token_price_microcredits`（`unit_price_microcredits` 不变）；`api` DTO 对应改 `InputTokenPriceMicrocredits` 等；前端同步。
  - **B 统一短名 `*_price_microcredits`**：把 skus / channel_models / billing_orders 全部去 `_token_`。改动面更大，且 `unit_price` 与 token 价靠 `token` 词区分，失去语义。
  - **C 只改 DTO / 前端、DB 列名不动**：DB 与 wire 两份命名永久并存，违背声明单一真源，不取。
- **建议**：**A**。`unit_price_microcredits`（按次/按单位）与 `*_token_price_microcredits`（按 token 模式）的差异是真实语义，`token` 后缀应当保留；`reference_video_*`（`00015:83-84`）同理已是显式长名，保持不动。
- **影响面**：
  - 迁移：新增一份 `logicalmodel` 迁移 `ALTER TABLE logical_models RENAME COLUMN`（SQLite 3.25+ / PG 均支持；属 `logicalmodel` 写域，按 §10「表 + 全部消费方」一个纵向 owner）。
  - 后端：`logicalmodel/store/store.go:86-87,226-227,243-244`；`logicalmodel/api/contract.go:92-96`（模型 DTO）与 `:160-163`（SKU DTO 已是 `*Token*`，无需改）；`channeladmin` 若读 logicalmodel DTO 按 `api` 同步。
  - 前端：`web/src/capabilities/logicalmodel/contracts.ts`；`web/src/app/adapters/admin-capability-ports.ts:1309`（改为 `input_token_price_microcredits`）。
  - 注：`logicalmodel` 整块前端按用户 2026-12-24 裁定归 channel 专项（`docs/build/2026-12-24-admin-remaining-todo.md:97`），改名落地时点与该专项对齐。
- **证据**：
  - `backend/migrations/00016_logicalmodel.sql:19-23,74-77`；`00015_channeladmin.sql:44-48,76-84`；`00006_billing.sql:24-28`
  - `backend/capability/logicalmodel/api/contract.go:92-96,160-163`
  - `backend/capability/logicalmodel/store/store.go:86-87,226-227,243-244`
  - `web/src/app/adapters/admin-capability-ports.ts:1309,1350`

### 7.6 老站对齐未消费字段清单（字段 → owner → 落地里程碑 → 是否进 DTO）

- **现状表**（2026-12-25 实读；「裁定」列只引用已有裁定原文，不新造裁定）：

| # | 字段 / 能力 | 现状证据 | 裁定状态（已有） | owner | 落地里程碑 | 是否进 DTO |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | `allow_user_s3`（policysettings 键） | 已接线：`assembly/slice1.go:837-838` → `assets/api/deps.go:403-407` → `assets/oss/oss.go:260-261`；前端形状 `web/src/capabilities/policysettings/policy.ts:63-67` | 已裁定做，**已落地消费** | assets + policysettings | —（已完） | 是（保留） |
| 2 | assets 调优三键 `transfer_timeout_seconds` / `error_body_kb` / `non_seekable_buffer_mb` | 已投影：`assembly/slice1.go:879-897` → `cmd/server/infra/config.go:84-93` → `infra/storage.go:59-79`、`cmd/server/main.go:376-379` | 已裁定做，**已落地消费** | assets + infra | —（已完） | 是（保留） |
| 3 | `PublicAppearance`（`site_appearance` 公共读投影） | 消费中：`policysettings/surface/http/public.go:65`、`scripts/arch/route-auth-public.txt:29`；仍列 `policysettings-consumer-legacy.txt:22`（`review: B3`） | 已在用；legacy 台账行待清 | policysettings / 集成 | Stage 1 清账 | 是（已在） |
| 4 | feedback 附件门禁 `AttachmentLookup.ByIDs` | 缝未挂 Deps：`feedback/api/deps.go:44-46`；上传链在后端已有，前端入口未接（`2026-12-24-admin-remaining-todo.md:94`） | 设计推迟项，**未裁定** | feedback（后端）+ feedback 前端 | 待用户裁定后 | 否（fail-closed，不进） |
| 5 | `providercatalog` 目录向导（目录浏览 / 刷新 / Key 校验 / 一键安装） | 已裁定迁（B）：`2026-12-24-admin-remaining-todo.md:50-56,93`；新建 `capability/providercatalog` | 已裁定做 | channel 专项 | channel 专项会话 | 是（新合同按 §3.4 出生，不预建） |
| 6 | task 恢复写面（D-1：退款重跑 + 管理员手动恢复三端点 / 批量 / 媒体恢复） | 用户裁决：`2026-12-24-admin-remaining-todo.md:97` | 已裁定做 | task（channeladmin 侧归 channel 专项） | 随 D-1 施工批 | 是 |
| 7 | logicalmodel 分组管理前端 U9–U12 | 移交用户与分组面：`2026-12-24-admin-remaining-todo.md:93`（H-CHANNEL-12~14） | 已裁定做（纯前端） | 用户与分组面 | 该面批次 | 否（后端合同已在，无新字段） |
| 8 | `logoFrameEnabled`（R2） | 裁定 B 不迁：`2026-12-24-admin-remaining-todo.md:91`；前端零渲染点 | 已裁定不迁 | — | — | 否 |
| 9 | 运行时缓存清理写面（R1） | 裁定 A 不迁：`2026-12-24-admin-remaining-todo.md:90`；本仓无缓存层 | 已裁定不迁 | — | — | 否（无字段） |
| 10 | 六不迁项 `libtv` / `plugins` / `pose-library` / `prompt-templates` / `system-update` / `inspirations` | 已清理勿复活：`2026-12-24-admin-remaining-todo.md:80` | 已裁定不迁 | — | — | 否（fail-closed） |
| 11 | `qiniuDefaultPresignTTL` 死常量 | 无引用：`2026-12-23-admin-settings-handoff.md:127` | 清理项，非字段 | infra | 随 infra 清理 | 否 |

- **口径订正（需用户确认）**：
  1. §3「未消费」口径举的三个例子有两个已不成立：`allow_user_s3` 已接线消费（#1），`libtv` 已裁定不迁并清理（#10）；只剩「task 恢复写面」属实（#6）。建议把 §3 例子改为 `providercatalog` 向导 / task 恢复写面 / feedback 附件门禁。
  2. `docs/build/2026-12-23-admin-settings-handoff.md:127` 的「assets 三键未消费 + `qiniuDefaultPresignTTL` 死常量」前四项已接线（#2），仅死常量仍开。
  3. `docs/build/2026-12-23-admin-settings-handoff.md:258` 的「feedback 前端尚未消费 `reply` / `q` / `DELETE`」已被能力层消费（`web/src/capabilities/feedback/contracts.ts:25,27,58,79`、`adapter.ts:114,150,160`），仅剩 UI 面板与附件入口接线。
- **选项**：
  - **A（推荐）按上表落「裁定即字段」**：#1 / #2 / #3 保留既有 DTO；#5 / #6 按 §3.4「字段集合裁决 → 单一真源 DTO」随各自里程碑出生；#4 在门禁裁定前不进 DTO、不挂 Deps；#7–#11 不进。同步订正上面三处过时口径（账本 owner 改 §3 例子 + 两处 build 文档对应行）。
  - **B 只登记不订正**：保留 §3 与旧台账原文，把过时项留给后续施工 agent 自己发现（会产生重复裁决）。
  - **C 老站有就先进 DTO 再找消费方**：违反 §1.4 fail-closed 与 §3.4 字段集合裁决顺序，不取。
- **建议**：**A**，并给每条「已裁定做」项加退出条件：落地时须有消费点窄测试钉住（如 #1 的 `oss.go` 路径已有测试 `assets/oss/oss_test.go:129`），防止再出现「登记了没消费」的悬空字段。
- **影响面**：仅文档与台账订正（`adapter-contract-alignment` §3 例子、`2026-12-23-admin-settings-handoff.md:127,258`、`policysettings-consumer-legacy.txt:22`）；`providercatalog` / task D-1 的 DTO 出生随各自写域，不在本批。零代码。
- **证据**：表中各 `file:line`。

### 7.7 拍板结果（2026-12-25：7.1–7.6 全 A；三处口径订正一并确认）

| 项 | 决策要点 | 裁定 | 裁定日期 |
| --- | --- | --- | --- |
| 7.1 | wire 命名是否全量 snake_case（含生成前端 contracts） | **A** 全量 snake_case | 2026-12-25 |
| 7.2 | 金额口径是否全仓统一 `int64` microcredits | **A** `int64` | 2026-12-25 |
| 7.3 | 对外 DTO 是否禁止 `*JSON string`（强类型 / `json.RawMessage`） | **A** 禁止 | 2026-12-25 |
| 7.4 | assets `resources` 保留列集合（删哪几列） | **A** 删 `public_url` / `provider` / `bucket`，留 27 列 | 2026-12-25 |
| 7.5 | logicalmodel 价格列统一为 `*_token_price_microcredits` | **A** 带 `token` 后缀 | 2026-12-25 |
| 7.6 | 未消费字段清单 + 三处过时口径订正 | **A** 按表落 + 订正 | 2026-12-25 |

**裁定范围注记**：7.2–7.6 涉及删列 / 删字段 / 改名 / DTO 去留的条目，裁定的是**方向**；逐项「保留 / 删除 / 延后」以 §8「预留能力与未消费判别」为准——被判别为「预留 / 延后」的项在本批不动，只冻结并登记 owner + 里程碑。

后续：账本 owner 回填 §1–§6 与相关台账；按 §4 Stage 1 拆「后端两片 DTO 真源 + 前端 contracts 生成」同批派工（7.1 / 7.2 / 7.3 不得跨批），Stage 2 守卫升硬判，Stage 3 按写域并行实现重构（7.4 / 7.5 走「表 + 全部消费方」纵向 owner；以 §8 判别结论先删减施工清单）。

## 8. 预留能力与未消费判别（2026-12-25）

> **背景**：本仓处于「对齐补齐老项目 `open-ai-canvas-pr3`（只读）能力缺口」施工中间态；部分列 / 字段 / DTO 是预留给后续能力或后续里程碑的，不能只凭「当前无消费方」判删。本节对 §7.2–7.6 计划涉及的删改项逐项判别，判别列只用 `保留` / `删除` / `延后` 三值；证据为 2026-12-25 定点 grep / 定点读取样（后端 api / assembly / migrations / 前端 contracts / admin adapter + 测试），老项目全程只读侦察。

### 8.1 判别口径（先读）

- **保留**：有当前消费方，或已裁定做；按 §7.1–7.5 方向随 Stage 1/3 落地（改名 / 改类型 / 收敛 DTO 均属此类，字段本身不删）。
- **删除**：真无消费方、无预留、无裁定（或已裁定不迁）；可进 Stage 3 删除清单。
- **延后**：预留给后续里程碑 / channel 专项 / 暂缓重设计模块 / 待裁定读投影；本批冻结不动，只登记 owner + 里程碑，不进本批删改。
- **预留归类**：① channel 专项写域（H-EXCL-02，`2026-12-24-admin-remaining-todo.md:97`）；② 暂缓重设计模块（H-EXCL-03，`2026-12-24-admin-remaining-todo.md:75-77`）；③ 已裁定迁但未落地的里程碑（如 R4 providercatalog）；④ 未裁定、留待后续批次的读投影（feedback 附件门禁）。
- **与 §7 的关系**：§7.7 注记——§7.1–7.6 裁定的是方向；本节逐项冻结 / 保留，延后项本批不动，删除项才进 Stage 3，保留项按 §7 方向落地。
- **冲突标记**：§7 建议删、而老项目有对应功能，或现有消费方 / 后续里程碑仍依赖的行，在「理由与证据」中标「**与 §7 建议冲突，需用户再拍板**」，汇总见 8.8。

### 8.2 assets `resources` 列（对照 §7.4）

| 项 | 形态 | 判别 | 理由与证据 | 预留 owner/里程碑 |
| --- | --- | --- | --- | --- |
| `resources.public_url`（`api.Resource.PublicURL`） | 派生事实列（location 公网基址派生） | 延后 | **与 §7 建议冲突，需用户再拍板**。老项目：`model.Resource.PublicURL` 持久化（`open-ai-canvas-pr3/backend/internal/model/models_project.go:50`），前端直链兜底消费（`web/src/services/file-storage.ts:97`、`image-storage.ts:54,76`）。本仓：写点 `assets/ingest/ingest.go:493`（`placement.PublicBaseURL` 派生）；后端读路径零消费（access 层自行签发 URL）；前端仅 `web/src/app/adapters/admin-capability-ports.ts:722` 映射进 AdminRow，资源面板无 publicUrl 渲染列；测试 `ingest/ingest_test.go:605,620`、`store/facts_and_jobs_sqlite_test.go:25,54,62`。§7.4 A 建议删；是否删除取决于签发 URL 是否覆盖老站直链可观察行为，见 8.8。 | 待拍板后归 assets schema lane；B7b2 接入收口复评 |
| `resources.provider`（`api.Resource.Provider`） | 位置事实列 | 延后 | **与 §7 建议冲突，需用户再拍板**。老项目：`models_project.go:44`，存储匹配 `oss.go:121`（`StorageLocationMatches(setting, resource.Provider, resource.Endpoint, resource.Bucket)`）。本仓仍有消费方：未绑定 legacy 反查 `assets/location/location.go:118-127`（读 `resource.Provider`）；管理统计 ByProvider `assets/api/adminresources.go:161-172`、`store/sql.go:60-65`；前端筛选 + 列 `features/admin/ui/storage-resources-panel.tsx:530,624,669`、`capabilities/assets/contracts.ts:294`、`admin-capability-ports.ts:720`；测试 `facts_and_jobs_sqlite_test.go:25,54`。§7.4 A 建议删（由 `storage_location_id` → location 解析）；删列前须先把 legacy 反查与 ByProvider/UI 切到 location 派生，见 8.8。 | assets schema lane；B7b2 legacy 反查找口收口后复评 |
| `resources.bucket`（`api.Resource.Bucket`） | 位置事实列 | 延后 | **与 §7 建议冲突，需用户再拍板**。老项目：`models_project.go:46`，同上存储匹配。本仓消费方：`location.go:124` legacy 反查；`assets/migrate/migrate.go:358`；前端筛选 + 列 `panel.tsx:537,627,670`、`contracts.ts:295`、`admin-capability-ports.ts:721`；测试 `store/migration_jobs_sqlite_test.go:67`、`store/storage_locations_sqlite_test.go:115,280`。§7.4 风险提示：删列前须先给 `storage_locations` 补可读 bucket 列（`00076_assets.sql:45-57` bucket 在 `value_json` 内），见 8.8。 | assets schema lane；同上 |
| `resources.size_bytes` 与 `resources.stored_bytes` 并存 | 两列并存、写点不同 | 保留 | 老项目对应 `Size` / `StoredBytes` 并存（`models_project.go:52,54`）。本仓：`size_bytes` 为可见大小（LogicalBytes，`adminresources.go:155-160`、`store/sql.go:45`）；`stored_bytes` 为计费 / 物理占用（PhysicalBytes、配额、回收站口径）。§7.4 A 保留并存、各自唯一写点；不删任一列。 | — |
| `resources.storage_location`（offload 状态） | 状态列（`local` ↔ `object_storage`） | 保留 | 本仓：`store/sql.go:46-47,51-52` 按它分组 / 切本地远端；`location/location.go:74` local 判定；§7.4 A 保留为 offload 状态列，不再当位置事实读。 | — |

### 8.3 logicalmodel 价格列改名（对照 §7.5）

| 项 | 形态 | 判别 | 理由与证据 | 预留 owner/里程碑 |
| --- | --- | --- | --- | --- |
| `logical_models` 四列 `input/output/cached/cache_write_price_microcredits` → `*_token_price_microcredits` | DB 列 + api DTO + wire 改名（`unit_price_microcredits` 不改） | 保留 | 老项目 LogicalModel 同为短名（`models_logical_model.go:31-34`）；渠道 tier / 账单订单已是 `*_token_price_microcredits`（`internal/model/credit_cost.go:8-11`）。本仓消费：迁移 `00016_logicalmodel.sql:20-23`；`logicalmodel/api/contract.go:93-96`；`logicalmodel/store/store.go:86-87,226-227,243-244`；前端 `capabilities/logicalmodel/contracts.ts:28-31`、`admin-capability-ports.ts:1309`。§7.5 A 带 `token` 后缀。改名落地时点对齐 channel 专项（见预留列）。 | channel 专项会话（H-EXCL-02；`todo:93,97`）；Stage 3 纵向 owner |

### 8.4 `*JSON string` 字段边界（对照 §7.3）

| 项 | 形态 | 判别 | 理由与证据 | 预留 owner/里程碑 |
| --- | --- | --- | --- | --- |
| channeladmin `*JSON string`（`models_json` / `retired_models_json` / `headers_json` / `tags_json` / `capability_config_json` / `selector_json` / `token_price_rules_json` 等 17 处） | 上游快照 / 本域配置混合 | 延后 | 本仓 `channeladmin/api/contract.go:28-29,55-57,83,99,118,126,137,303,315,436,453,460,471`（§7.3 已列行号）。channeladmin 整块归 channel 专项写域（H-EXCL-02；`todo:97`），本批不动；类型边界按 §7.3 A：本域解释走强类型、上游快照走 `json.RawMessage`。 | channel 专项会话 |
| logicalmodel `*JSON string`（`legacy_model_ids_json` / `capability_spec_json` / `default_options_json` / `selector_json` / `model_overrides_json` 等 13 处） | 本域解释为主 | 延后 | 本仓 `logicalmodel/api/contract.go:97,133-134,158,203-204,227,237,309,380,426-427,494`（§7.3 已列行号）。logicalmodel 整块归 channel 专项（H-CHANNEL-12~15；`todo:93,97`），本批不动。 | channel 专项会话 |
| task `*JSON string`（`input_json` / `plan_json` / `capabilities_json` / `result_json` 等 8 处 + `deps.go:160`） | 本域解释快照 | 保留 | 本仓 `task/api/contract.go:255-256,454-455,466,508,807`、`task/api/deps.go:160`（§7.3 已列行号）。task 为活动域；按 §7.3 A 在 Stage 1/3 改强类型或 `json.RawMessage`，wire 不出字符串。 | — |
| generation `CachedProfile.SpecJSON`（`spec_json`） | 本域 profile 快照 | 保留 | 本仓 `generation/api/contract.go:122`。按 §7.3 A 强类型 / `RawMessage`；无凭证字段。 | — |
| assets location `UpsertLocationRequest.ValueJSON` | 上游凭证原样快照 | 保留 | 本仓 `assets/api/location.go:55`。属 §7.3 A 第 2 类：`json.RawMessage` 透传；凭证类不进公开读模型。 | — |

> **2026-12-26 状态注记（§8.4）**：`channeladmin` `*JSON string` 17 处已清零（H-CHANNEL-21，`963063b41`）；`logicalmodel` 13 处已清零（H-CHANNEL-20，`ab848e55c`）。上表第 1–2 行原「延后」判别保留为 2026-12-25 扫描基线；`task` / `generation` / `assets location` 三行仍待对齐批次 Stage 1/3 处理。

### 8.5 金额 `big.Int` → `int64`（对照 §7.2）

| 项 | 形态 | 判别 | 理由与证据 | 预留 owner/里程碑 |
| --- | --- | --- | --- | --- |
| billing api `big.Int` 金额字段 | 金额字段类型 | 保留 | 本仓 `billing/api/contract.go:8,375-379,458,469`（73 处 `big.Int` 引用，§7.2 已列）；store / order / pricing / wallet / records 转换点见 §7.2 影响面。老项目模型侧即 `int64`（`credit_cost.go:8-11`）。§7.2 A：Stage 1 统一 `int64` microcredits，DB `BIGINT` 不动，删 `big.Int` 与转换 helper。 | — |
| affiliate api `big.Int`（bonus / commission / commissionlisting / credit / referral） | 金额字段类型 | 保留 | 本仓 `affiliate/api/bonus.go:49,62,83`、`commission.go:34,43,49`、`commissionlisting.go:22,24`、`credit.go:23`、`referral.go:20,46`。seam 消费中；随 §7.2 A 统一 `int64`。 | — |
| payment api `big.Int` | 金额字段类型 | 保留 | 本仓 `payment/api/contract.go:300,335,417,424,435`。seam 消费中；随 §7.2 A 统一 `int64`。 | — |
| task api `big.Int` | 金额字段类型 | 保留 | 本仓 `task/api/contract.go`（2 处）、`task/api/deps.go:60`（`RestoreCharge` 金额入参）。随 §7.2 A 统一 `int64`。 | — |

### 8.6 跨能力同形 DTO 收敛（对照 §2 证据 + §3.3）

> **2026-12-27 修订（`admin-rulings-2026-12-24.md` §1 X13，用户确认）**：本表「判别」列的「保留」是 2026-12-25 的**初始处置，不再代表现行口径**；不得据「保留」继续复制同形类型。现行判定按 X13 四类：① 同一事实同字段集 → 单一 owner 声明 + `type X = ownerapi.X` 别名（G2 契约边已放行，X11）；② 业务中立纯值 → `foundation/<轴>` 单源 + 双方别名；③ 语义不同（seam：事务回调 / 价格快照 / 解密值）→ 换语义名另立，映射只在 `assembly/` / `surface/`，禁同名或自称镜像；④ 读面子集 → 端口返 owner 全量类型，窄化只在边界派生。未收口行以行末「待裁 / 已收口」回填为准。**X13 存量清项**：直接别名 4 对（`paymentapi.TopupCredit`→`billingapi.TopupEntry`、`affiliateapi.BonusCreditRequest`→`billingapi.BonusCreditRequest`、`policysettingsapi.RegistrationPolicy`→`identityapi.RegistrationPolicy` 或退场、`channeladminapi.CallLogMediaRecoveryRequest`→`taskapi.MediaRecoveryRequest`）；先字段集合裁决再别名 3 项（`paymentapi.StorageGrantRequest`↔`storagequotaapi.IssueGrantRequest`：先统一 `DurationDays int64` + `StartsAt` 归 storagequota；`paymentapi.CommissionRequest`→ 更名 `CommissionForOrderRequest` 后别名 `affiliateapi.CommissionForOrderRequest`，affiliate 显式费率 `CommissionRequest` 保留不再同名；`taskapi.Order`→ 选项 A 直引 `billingapi.Order`，删 `taskapi.Order` 与 assembly 搬运）；接线投影（`PlatformStorageSnapshot` / `PlacementDriverConfig` / `PlatformStorageRuntime` 三份收敛为 policysettings 一份，删 `projectPlatformRuntime` 逐字段拷贝）；计费 seam（`ReserveRequest` 纯值部分别名，`Then` 回调留 billing 自有类型，task 侧按 task 语义命名）。
> **守卫固化（下一批，本轮不改代码）**：`contract-shape-advisory` 的 duplicate-shape 仅对带显式 `json` tag 的导出 struct 升硬判（别名不命中；排除 `deps.go` / contracttest）；新增「跨 api 包同名不同形」观测；advisory 区分 seam（无 tag + 注释 `seam: <owner> / <原因>`）降噪；前端 G50 维持 advisory 至 20 个 adapter 本地 classify 清零（H-FOLLOW-07 前置）。

| 项 | 形态 | 判别 | 理由与证据 | 预留 owner/里程碑 |
| --- | --- | --- | --- | --- |
| `Principal`：task / project 副本 | seam 主体副本 | 保留 | 真源 `foundation/identity/identity.go:36`。副本：`task/api/contract.go:32`（assembly seam `agentworker_execution.go:81,87,433` 消费）、`modules/project/api/contract.go:67`（`assembly/platform.go:111`、`platform_drama.go:58-60` 消费）。按 §3.3 收敛为端口直引 `identity.Principal`，Stage 1/3 落地。**波 1 回报补记（2026-12-27）**：未收敛，`task/api/contract.go:32`、`modules/project/api/contract.go:67` 仍在；归 A1-10（H-FOLLOW-05）。**波 4 已收口（`2b5688bcc`，W4-S2-03）**：`task/api/contract.go` 与 `modules/project/api/contract.go` 均 `type Principal = identity.Principal`；`Capabilities []identity.Capability`、`role/status/capabilities` 去 `omitempty`；task 生成物 26 接口重生成 SHA256 `82D756841FF681949BFF8D0C39674AA7AA5F54889A2764D57BBCCD5EE954097E`；assembly 跟随（`platform_identity.go`、`workbench_adapters.go` 直返 / 逐元素转 `identity.Capability`；`task/authorization` `identitySubject` 瘦身 `return principal`）；`go build ./...` / `go vet ./assembly/...` 0。workbench 副本仍挂起（下行）。 | 已收口（波 4 `2b5688bcc`） |
| `Principal`：workbench 副本 | seam 主体副本 | 延后 | 副本 `modules/workbench/api/contract.go:29`。workbench 整体暂缓待产品形态重设计（H-EXCL-03；`todo:75`），本批不动；重设计批次再随 identity 真源收敛。 | workbench 重设计批次 |
| `QuotaStatus`：assets 副本 ↔ storagequota | 读模型镜像 | 保留 | `assets/api/quota.go:15-27` 镜像 `storagequota/api/contract.go:73-85`；assets seam 消费中。按 §3.3 端口直引 storagequota DTO，删同形副本。**波 1 回报补记（2026-12-27）**：波 1 assets 生成链只覆盖 assets 自身生成物，未动跨包镜像；副本仍在，归 A1-10（H-FOLLOW-05）。**波 4 已收口（`101c5b3ab`，W4-S2-01）**：`assets/api/quota.go` `QuotaStatus = storagequotaapi.QuotaStatus`、`ReserveRequest = storagequotaapi.ReserveRequest`；`resourcemanager.go` `Reservation = storagequotaapi.Reservation`；`assembly/slice1.go` `assetsQuotaAdapter.Status` / `ReserveUpload` 直传减薄（`128ce0712`）；assets 生成物 39 接口（净 +`QuotaStatus`；`QuotaStatus` 进 assets 生成物属 GAP-3 观察项，不改生成器）。 | 已收口（波 4 `101c5b3ab` + `128ce0712`） |
| `ReserveRequest` / `Reservation`：assets ↔ storagequota | 上传预约镜像 | 保留 | `assets/api/resourcemanager.go:126-134`（`Reservation`）、`quota.go:30-34`（`ReserveRequest`）镜像 `storagequota/api/contract.go:212-227`。同上收敛。**波 1 回报补记（2026-12-27）**：副本仍在（`assets/api/quota.go:30`、`resourcemanager.go:129`；`storagequota/api/contract.go:212,223`），归 A1-10（H-FOLLOW-05）。**波 4 已收口（`101c5b3ab`）**：两形别名 `storagequota/api`；首轮暴露 GAP-1/2（`Reservation` 提供方无 tag → 生成物判 seam 删除 → 前端 TS2305 + `assets/surface/http/handler.go:554` 回包键退化 PascalCase），集成面裁决 A：提供方 `Reservation` 补 7 个显式 snake_case tag（`id/user_id/upload_key/size/day/expires_at/created_at`；字段名/类型不动），assets 生成物回归含 `Reservation` 块（39 接口，SHA256 `60AE3520CFD8FB6C855E56ABDBBB37FC0F9531FBFA6984EAD42D6BF8796D7CE9`）；storage-quota 生成物字节未变（6 接口，`Reservation` 不在其 surface 根集合）；`ReserveRequest` 两侧仍无 tag seam。 | 已收口（波 4 `101c5b3ab`） |
| `ReserveRequest`：billing / task 计费 seam | 计费 seam 形状（价格快照 / `Then` 回调） | 保留 | `billing/api/contract.go:936-996`（含冻结价格快照 + `Then func(tx.Tx) error`）；`task/api/contract.go:192-217`（平摊价格事实，回调另作参数）。两形都不是纯值形状，不能并表；先按 §3.4 做字段集合裁决，再定共享中性形状，不强行合并。 | — |
| `SettleRequest` / `Order`：billing；task `Order` 投影 | 计费 seam + 读投影 | 保留 | `billing/api/contract.go:1002-1009`（`SettleRequest`）、`:848`（`Order`）；`task/api/contract.go:542-553`（task 侧订单证据投影）。task 投影端口直引 billing DTO 或裁决共享投影形状。**波 5 3b 判定（2026-12-27，不施工待裁）**：`SettleRequest`（`billing/api/contract.go:1018`）单源无第二份副本、无需并（task 用自有 `Usage`，assembly 映射）；`Order`（task 窄 10 字段投影 ↔ billing 50+ 字段 wire DTO `billing/api/contract.go:853`）字段集合待裁——选项 A task 端口改返 `billingapi.Order` 删 `taskapi.Order` 与 assembly 搬运（参考 affiliate 先例），选项 B 保留窄投影登记为合法读投影。**波 6 定稿（X19，2026-12-27）**：`SettleRequest` 单源不并；`Order` 选**选项 A**——task 端口返 `billingapi.Order`，删 `taskapi.Order` 与 assembly 字段搬运，窄化只在 HTTP 响应 DTO / 前端生成物派生（不再保留窄投影；原选项 B 保留窄投影作废）；施工列下一批，本波未落。 | 选项 A 已定稿（X19）；施工列下一批，本波未落 |
| `StorageGrantRequest`：payment ↔ storagequota `IssueGrantRequest` | 发放 seam 镜像 | 保留 | `payment/api/contract.go:445-456` 注释明示镜像 storagequota 发放合同；assembly seam 映射。收敛后直引 storagequota DTO。**波 5 3b 判定（2026-12-27，不施工待裁）**：payment 10 字段 `DurationDays int64` ↔ storagequota `IssueGrantRequest` 11 字段 `DurationDays int32` + `StartsAt time.Time`；先裁 `DurationDays` 统一 int64（倾向 quota int32→int64，无迁移）+ `StartsAt` 归属，裁决前不并表、不建共享投影。**波 6 已收口（X14+X17，`f9626720f`/`6bc367980`/`0d7efb84b`）**：payment 删 `StorageGrantRequest` 直引 `storagequotaapi.IssueGrantRequest`；`DurationDays` 全链 int64 已统一；`StartsAt` 归 storagequota（零值=now，payment 不填）；`Source` 直用 `storagequotaapi.GrantSourcePayment`；assembly `paymentStorageGrant` 直传、删 Source 空串兜底/逐字段搬运/`int32()` 强转，错误映射保留。 | 已收口（X14+X17） |
| `CommissionRequest`：affiliate / payment | 佣金 seam 镜像 | 保留 | `affiliate/api/commission.go:30-36`；`payment/api/contract.go:432-436`。字段集合有差异（affiliate 带 `ReferrerUserID` / `CommissionBPS`）；裁决后定共享面，不先并表。**波 1 回报补记（2026-12-27）**：未收敛；同包 `CreditRequest` / `CreditResult`（`affiliate/api/credit.go:15-29`）亦与 billing `CommissionCreditRequest` / `CommissionCreditResult`（`billing/api/contract.go:581-600`）同形重复（见下行），归 A1-10（H-FOLLOW-05）。**波 4 收口说明**：同包 `CreditRequest` / `CreditResult` 已收敛（下行）；本条 `CommissionRequest` 字段集合不一致（affiliate 带 `ReferrerUserID` / `CommissionBPS`，`payment/api/contract.go:457-461` 无）→ **不并入、不建共享投影，留 §8.6 后续裁决**（W4-S2-02 遗留登记）。**波 5 提案转主控（2026-12-27，不施工）**：仅出账本 owner 字段集合裁决提案——① payment seam 是否更名 `CommissionForOrderRequest` 并别名 `affiliateapi.CommissionForOrderRequest` 消除跨包同名不同形；② payment 链路是否需要 `ReferrerUserID`/`CommissionBPS`；③ 裁决前不并表、不建共享投影、不改端口字段。**波 6 已收口（X14，`f9626720f`/`0d7efb84b`）**：payment 删 `CommissionRequest` 直引 `affiliateapi.CommissionForOrderRequest`；不预建 `ReferrerUserID`/`CommissionBPS`；affiliate 显式费率 `CommissionRequest` 保留；assembly `affiliateCommissionSink` 为忽略返回值的薄转发。 | 已收口（X14）；不预建 `ReferrerUserID`/`CommissionBPS` |
| `CreditRequest` / `CreditResult`：affiliate ↔ billing 台账端口 | 账本入账请求 / 回执镜像 | 保留 | `affiliate/api/credit.go:15-29`（`CreditRequest{EntryID, UserID, OrderID, ReferenceKey, ActorUserID, Memo, AmountMicrocredits, CreatedAt}`、`CreditResult{Applied}`）镜像 billing 台账入账端口形状（`billing/api/contract.go:581-593` `CommissionCreditRequest` / `CommissionCreditResult`、`:600` `CreditCommission`）；先字段集合裁决再收敛到提供方 `api` DTO，不另立共享投影。**波 1 回报补记（2026-12-27）**：slot 3 回报记为与 billing 侧同形重复；归 A1-10（H-FOLLOW-05）。**波 4 已收口（`9aad6455b`，W4-S2-02）**：`affiliate/api/credit.go` `type CreditRequest = billingapi.CommissionCreditRequest`、`type CreditResult = billingapi.CommissionCreditResult`（保留 affiliate 导出名；billing/api 零改动）；`assembly/affiliate.go` `CreditCommission` 直传减薄；两生成物字节未变（affiliate `3BBA2FD6…F9D380`、billing `57178952…041876`）；`affiliate/api → billing/api` 促使 G2 api 分支放宽（`c558c2783`，契约边，见 `admin-rulings-2026-12-24.md` §1 X11）。 | 已收口（波 4 `9aad6455b`） |
| `PlatformStorage`：policysettings runtime → assembly 两份投影 → 前端 camelCase | 三份结构（含接线侧投影） | 保留 | 源 `policysettingsapi.PlatformStorageRuntime`；assembly `PlatformStorageSnapshot`（`assembly/storage_snapshot.go:18-34`）、`PlacementDriverConfig`（`:39-55`）；前端 `policysettings/contracts.ts:117-119,140-142` + `adapter.ts:234-236,282-284,307-309`。assembly 两份是实现边接线投影（明文密钥只在接线侧，不出现在公开读模型），保留接线适配；非密事实的单一真源随 Stage 1/3 裁决，密钥形状不下沉 `foundation/`。**波 5 3b 判定（2026-12-27）**：`assembly/storage_snapshot.go` 两份接线侧投影含明文密钥，保留接线适配口径不变，随 Stage 1/3 裁。**波 6 定稿（X19，2026-12-27）**：`PlatformStorageSnapshot`/`PlacementDriverConfig`/`PlatformStorageRuntime` 三份收敛为 policysettings 一份，删 `projectPlatformRuntime` 逐字段拷贝（原「保留接线投影」作废）；施工列下一批，本波未落。 | 已定稿（X19）；施工列下一批，本波未落 |

### 8.7 策略 / 能力字段（对照 §7.6 清单）

| 项 | 形态 | 判别 | 理由与证据 | 预留 owner/里程碑 |
| --- | --- | --- | --- | --- |
| `allow_user_s3`（policysettings 键） | 用户自带 S3 门控 | 保留 | 已接线消费：`assembly/slice1.go:837-838` → `assets/api/deps.go:403-407` → `assets/oss/oss.go:260-261`、`oss/internal/logic.go:80`；测试 `oss/oss_test.go:129`。老项目对应 `platform.AllowUserS3`（`oss.go:30`、`storage/settingsapp/write.go:74,100,111`）。已裁定做、已落地，保留既有 DTO。 | — |
| assets 调优三键 `transfer_timeout_seconds` / `error_body_kb` / `non_seekable_buffer_mb` | 驱动调优策略键 | 保留 | 已接线消费：`assembly/slice1.go:879-897` → `cmd/server/infra/storage.go:59-79` → `cmd/server/main.go:377-379`；测试 `infra/storage_tuning_test.go:31,65-72,79-80,97,131,201-202`。老项目对应 `runtime_policy.go:88,91-92,203-207,460,469,472`。已裁定做、已落地，保留。 | — |
| feedback `AttachmentLookup.ByIDs` | 未挂缝的附件读投影端口 | 延后 | 缝未接 Deps：`feedback/api/deps.go:40-46`（接口声明，`Deps` 字段 `:50-59` 不含它）；老项目反馈附件为上传链 + JSON 附件清单（`internal/feedback/service.go:20,78-85,128`），无 ByIDs 元数据读投影。裁定状态：未裁定（`todo:64,94`；设计推迟项）。fail-closed：裁定前不注入、不进公开 DTO；预留后续读投影批次。 | feedback 读投影批次（待用户裁定） |
| `runtime_policy` 遗留聚合键 | 已退场策略键 | 删除 | 生产代码零引用：后端 grep 仅余注释里的历史口径（如 `task/policy/internal/logic.go:17`、`assets/api/policy.go:15`、`provider/api/policy.go:8,14`、`identity/policy/internal/logic.go:13`）；`web/src` 零引用。键 / 类型 / 视图 / 默认 / 校验已退场（提交 `7ce653664`；守卫 G5-PS-RUNTIME-FREEZE 拦新增）。无字段 / DTO 保留。 | — |
| R2 `appearance.logoFrameEnabled` | 老站 Logo 外框开关 | 删除 | 已裁定 B 不迁（`todo:91`；rulings A0，`admin-rulings-2026-12-24.md:141`）。本仓零字段、零渲染点（grep `web/src` / 后端无 `logoFrameEnabled` / `brand-logo-frame` / `data-logo-frame-enabled`）。老项目确有该开关（`web/test/appearance-bootstrap.test.ts:59,63,68,100,107`、`styles/globals.css:1885`、`admin-ui.css:127` 起），但对齐裁决已排除，不补字段。 | — |
| R4 `providercatalog` 目录向导（浏览 / 刷新 / Key 校验 / 一键安装） | 后续能力（四端点 + 三步向导） | 延后 | 已裁定迁 B（`todo:50-56,93`；H-CHANNEL 组）。本仓已有骨架：`backend/capability/providercatalog/api/contract.go`、`assembly/providercatalog_adapters.go`、前端 `features/admin/ui/provider-catalog-wizard.tsx`（`channels-workspace.tsx:37,524`）。归 channel 专项里程碑；本批不扩字段、不预建无消费合同，新 DTO 按 §3.4 随专项出生。 | channel 专项会话 |

> **2026-12-26 状态注记（§8.7 R4）**：H-CHANNEL-22 已落地（`3453fc265` providercatalog；`d3b32ad89` assembly；`aec1a4ae4` 前端）——四端点（目录浏览 / 刷新 / Key 校验 / 一键安装）+ 三步向导已挂载 `web/src/features/admin/ui/channels/channels-workspace.tsx:37,524`；成本腿缺口另立专项。

### 8.8 三项删列：已拍板延后冻结（2026-12-25）

以下三项与 §7.4 A 的删列建议冲突，§8 判 `延后`；**用户 2026-12-25 拍板：按建议延后冻结，本批不删列**，待下列前提满足后另裁再进 Stage 3：

1. **`resources.provider` 删列**：§7.4 A 建议删；本仓仍有 legacy 反查（`location.go:118-127`）、ByProvider 分组（`adminresources.go:161-172`、`store/sql.go:60-65`）与前端列 / 筛选（`panel.tsx:530,624,669`、`contracts.ts:294`）消费；老项目持久化并用于存储匹配（`models_project.go:44`、`oss.go:121`）。拍板点：是否先把 legacy 反查与 ByProvider / UI 切到 location 派生，再删事实列。
2. **`resources.bucket` 删列**：同上；另须先给 `storage_locations` 补可读 bucket 列（`00076_assets.sql:45-57`，bucket 当前在 `value_json` 内），否则读路径要解密快照文档。
3. **`resources.public_url` 删列**：§7.4 A 建议删；后端读路径与前端渲染零消费（仅 `admin-capability-ports.ts:722` 行映射），但老项目以 `publicUrl` 作直链兜底（`file-storage.ts:97`、`image-storage.ts:54,76`）。拍板点：确认 greenfield access 层签发 URL 已覆盖该可观察行为后再删。

### 8.9 判别补充说明

- **已清理项（非预留）**：`qiniuDefaultPresignTTL` 死常量（§7.6 #11）本仓已无引用，随 infra 批次清理，不属字段预留。
- **未在本节重复裁定的项**：§7.6 #3 `PublicAppearance`、#6 task 恢复写面（D-1）、#7 logicalmodel 分组前端 U9–U12 等已在 §7.6 表登记 owner / 里程碑，本节不重复；其 DTO 随各自里程碑按 §3.4 出生。
- **取样限制**：本节为定点 grep / 定点读，未全仓扫描；行号以 2026-12-25 工作区为准；老项目全程只读，未修改、未复制目录、未迁代码。

## 9. 跨端 DTO 声明三件套落地方案（2026-12-25）

> **性质**：本节是 DEBT-DECL-HTTP-01 的可施工设计（§9.10 已拍板；2026-12-25 按拍板口径同步 9.1–9.9，audit 试点已进施工）。判据沿用 AGENTS.md §2.1 / §3.4 与本文件 §3；规则 id 只就地引用现状，不另抄第二份清单（入口 `go run ./scripts/arch --list-rules`、`web/scripts/guard.mjs --list-rules`）。取样为 2026-12-25 工作区定点读，行号以工作区为准。

### 9.1 现状与缺口（DEBT-DECL-HTTP-01）

> **口径状态（2026-12-25）**：§9.10 七项已拍板（用户确认）；下文 9.2–9.9 已按拍板口径同步。audit 为 Step 1 纵向试点（单包垂直切片，后端 tag + 生成物 + 前端 re-export + 陈旧登记同批）。**落地进度（2026-12-26）**：audit、feedback、mail 已切换生成物链（audit `902fc7716`、feedback `13f4d45bf` / `e17445238`、mail `d24dbb39e` / `902961113`）；feedback 查询投影已收口（`AdminFeedbackPageQuery` 删除，端口直收生成物 `AdminFeedbackQuery`，共享调用面 `admin-capability-ports.ts` 把 admin `keyword` 映射为 wire `q`）；mail `sendTest` 匿名请求 / 响应包装已补 `SendTestEmailInput` / `SendTestEmailResult` 进真源（上述两项本轮待提交）；其余能力包仍手写 wire，按 9.9 Step 2 逐包切换，剩余包只读盘点已出下一批建议（observability → announcements）。

**现状事实（已取证）**：

- 台账登记：跨端 HTTP DTO 契约的真源是后端 `api` struct，生成物未生成、陈旧检查未建、禁手写守卫未建，现状为前端手写镜像（`docs/design/gen2/declaration-ledger.md:51`）。
- 前端 21 个 `web/src/capabilities/*/contracts.ts`，实测 0 个 `Code generated` / `@generated` 标记（§7.1:69 记 4725 行）；`capabilities/` 下尚无 `generated/` 目录——既有生成物落点仅 `web/src/features/canvas/model/generated/`、`web/src/features/drama/model/generated/`、`web/src/i18n/generated/`（实测目录枚举）。
- 后端形状观测：`backend/scripts/arch/contract_shape_advisory.go:46`（`contractShapeNotes`）扫描 api 导出字段缺显式 json tag（判据 :97）、`*JSON string`（:111）、`big.Int`（:116）、跨包同形副本（:124），只 observe 不判红。
- 前端观测：`web/scripts/guard.mjs:1672-1683`（G50）对缺生成标记的 `contracts.ts` 发 advisory；注册于 `guard.mjs:254`。
- 既有三件套范式两条可复用：
  - canvas 字段声明：真源 `modules/canvas/node`，生成物 `node-declarations.json`，陈旧守卫 `backend/modules/canvas/node/declgen_test.go:137`（`TestDeclarationArtifactCurrent` 逐字节比对），禁手写守卫 `guard.mjs:2250-2271`（`declaration-mirror`）。
  - drama 限额：真源 `modules/drama/api/contract.go` 标记 const 块，生成物 `drama-limits.json`，陈旧守卫 `backend/modules/drama/api/declgen_test.go`（`TestDramaLimitsArtifactCurrent`），禁手写守卫 `guard.mjs:2315-2330`（`handwritten-limit-mirror`，键名运行时从生成物派生）。
- 陈旧检查执行面：注册表 `backend/scripts/arch/declaration_stale.go:61-70`（`declarationStaleChecks`）；`--decl` 开关 `main.go:25`、执行 `main.go:105-112`；包 / 测试消失即红 `declaration_stale.go:100-121`。

**缺口对照三件套（ledger §1:16-18）**：

1. **唯一真源**：api struct 事实存在，但无纳入口径与标注规则，seam / 内部形状与 wire 形状混在同一 `api/`。
2. **字节稳定生成**：无生成器、无生成物路径、无序列化风格约定。
3. **陈旧检查 + 禁手写**：无；G50 仅 advisory 观测「缺标记」，不拦重复类型 / 手写字段清单。

**与已裁定项的关系**：§7.1 A（全量 snake_case + 生成前端 contracts + 删手写 wire）、§7.2 A（金额 int64）、§7.3 A（对外 DTO 禁 `*JSON string`）是本链的前置字段集合裁决；本节不重复裁决，只给生成链落地路径。7.2–7.6 被 §8 判「延后」的项随各自里程碑出生，不预建进生成链。

### 9.2 真源范围与标注规则

**纳入集合**：`backend/capability/*/api` 与 `backend/modules/*/api` 中，被 `surface/http` handler 序列化进响应体、请求体或 query 形状的导出 struct。

**请求 DTO 与响应包装（9.10 #1 / #5 已拍板）**：

- **请求 DTO 同纳入真源与生成物**：body 与 query 形状一视同仁；wire 字段一律补显式 snake_case `json` tag（§7.1 A）；query 形状的键名以 handler 实际 `q.Get` 键为准，全字段可选 → tag 带 `omitempty`（→ `field?: T`）。audit 例：`Filter` 15 个 query 键（`actor_user_id` / `action` / `target_type` / `target_id` / `reason` / `result` / `ip` / `user_agent` / `session_ref` / `method` / `keyword` / `from` / `to` / `limit` / `offset`）与 handler `q.Get` 逐键一致；POST body 为 `Entry`。
- **handler 组装的响应包装进真源**：如 `{entries, total}` 由后端补接口 DTO（audit 为 `EntryPage{Entries []Entry \`json:"entries"\`; Total int64 \`json:"total"\`}`）进真源，handler 直接返回该 DTO（删 `map[string]any` 组装），wire 输出逐字段不变；前端薄层不得再手写 wire 接口（`AuditListWire` 改由生成物 `EntryPage` 转发），且**不获禁手写守卫豁免**（9.7）。

**排除集合**：

- 接口类型（如 `audit/api/contract.go:15-23` `Recorder`）；
- seam / 内部形状：assembly 回调、store 模型、不进 HTTP 的投影（如 `feedback/api/contract.go:142-146` `SubjectSnapshot`、`:151-156` `AttachmentMeta` 是否 wire 暴露，逐包对照 handler 核对）；
- 错误 sentinel / 错误分类常量、`deps.go`、`contracttest/`、foundation 中非 wire 形状。

**标注与纳入口径**：

- **推荐**：生成器从 `surface/http` 调用点反向派生纳入集合（传给写响应 / 解请求体 / 组装 query 的类型），api 侧不再写第二份类型白名单（§2.1 声明单一真源）。
  - 备选 A：api struct 文档注释加 `// wire: http` 标记，按标记圈定（drama 限额标记范式，`backend/modules/drama/api/declgen_test.go` 的 `limitsBlockMarker`，不按类型名硬选）。
  - 备选 B：api 包内 `wire.go` 显式白名单。
  - 取舍：A/B 都是第二份清单，仅当反向派生不可行时启用；标记 / 白名单本身是真源，守卫不得另写等价名单。
- **别名跟随**：`Entry = auditmodel.Entry`（`audit/api/contract.go:28`）跟随别名到 `backend/foundation/audit/audit.go:43-61` 取字段；别名链解析为生成物内同一接口，不复制字段。
- **字段纳入口径**：
  - 必须带显式 snake_case `json` tag（§7.1 A；tag 判定 `contract_shape_advisory.go:97`）。生成器遇无 tag 的导出字段即报错，不静默按 Go 标识符名输出；无 tag 字段随 Stage 1 补 tag 后再纳入。
  - `json:"-"` 字段不进生成物。
  - 带 `omitempty` 的字段记录为可选（映射见 9.3）。
  - 嵌入字段（匿名 struct 无 `json` 名）：按 Go `encoding/json` 提升语义**展平**到外层接口（匿名嵌入 struct 的导出字段提升为外层字段；与 Go 一样遵循 JSON tag / 冲突规则）；不得静默丢弃字段，生成器未支持时 fail-closed。`contract_shape_advisory` 的跳过口径只作用于观测扫描，不等于生成物可丢字段。
  - 枚举闭集、泛型、`json.RawMessage` 处置见 9.3；未识别类型 fail-closed。

**可验收判据**：试点包纳入 / 排除清单由生成器打印（类型名 + `file:line`），与 handler 调用点人工核对一致；排除项在台账登记理由。

### 9.3 Go→TS 类型映射规则

| Go 形状 | TS wire 类型 | 备注 / 判据 |
| --- | --- | --- |
| `string` | `string` | — |
| `int` / `int32` / `int64` | `number` | 金额按 §7.2 A 统一 int64；JS number 安全整数 ±2^53，microcredits 量级内（§7.2:96） |
| `float32` / `float64` | `number` | — |
| `bool` | `boolean` | — |
| `time.Time` | `string` | RFC3339Nano / UTC；解析先例 `audit/surface/http/handler.go:81,89`；生成物不生成 `Date` / 时间戳 |
| `[]T` | `T[]` | — |
| `map[string]T` | `Record<string, T>` | `map[string]string` → `Record<string, string>`（`foundation/audit/audit.go:59` `Metadata`） |
| `*T`（指针） | 见下（9.10 #4 已拍板） | 仅 `omitempty` → `field?: T`；仅 `*T` 无 `omitempty` → `field: T \| null`；两者兼有 → `field?: T`。试点 audit 无指针，规则在 feedback 批首次落地并补窄测 |
| 嵌套 struct（同包 / foundation 命名类型） | 生成物内命名单独接口 | 被引用方先输出（拓扑序）；先例 `FeedbackPage.Items []Feedback`（`feedback/api/contract.go:76`） |
| `json.RawMessage` | `unknown` | `map[string]json.RawMessage` → `Record<string, unknown>`（`policysettings/api/contract.go:36,50`）；禁止生成 `any` |
| 别名 struct | 跟随别名同名接口 | 见 9.2 别名跟随 |
| 命名 `string` 类型（如 `type Status string` / 常量枚举闭集） | `string` | 统一先映射为 `string`，不按常量名前缀猜（9.10 #3 已拍板）；需要字面量联合时先在真源命名 string 类型 + 常量块，再在生成器加对应规则后生成；生成器须把命名 string 类型视为 `string`，不属待裁决项 |
| query 形状（请求 DTO） | 字段全可选 → `field?: T` | 键名以 handler 实际 `q.Get` 为准，tag 带 `omitempty`（9.10 #1；audit `Filter` 15 键）；body 形状同表其余规则（audit `Entry`） |

- **fail-closed**：未识别类型、泛型、接口字段 → 生成器报错，禁止降级 `any` / `unknown` 兜底。
- **可验收判据**：试点包每个 wire 字段在生成物有对应 TS 字段；窄测钉住每种已落地形状（`string` / `int64` / `time.Time` / `slice` / `map` / `omitempty`；查询形状 `Filter` 可选字段；指针 / 嵌套 / `RawMessage` 随对应包补测）。

### 9.4 生成物路径与命名

- **落点（9.10 #2 已拍板）**：`web/src/capabilities/<pkg>/generated/contracts.ts`。`generated/` 子目录对齐既有 `features/canvas/model/generated/`、`features/drama/model/generated/`、`i18n/generated` 惯例；守卫按 `generated/` 路径排除已有先例（`guard.mjs:287,1648,2317`）。
- **生成物内容**：仅 wire DTO（接口 / 类型 / 必要别名）；不含前端投影类型、错误分类、端口、IO。
- **手写 `contracts.ts`（9.10 #2 已拍板）**：只 re-export 生成物 wire 类型（`export * from './generated/contracts'` 或具名转发，旧出口名用 `export type { Entry as AuditEntryWire, ... }` 转发保持包门面不变），再声明前端投影（camelCase，如 `audit/contracts.ts:72-99` `AuditEntry`）与错误分类（`:122-140` `AuditErrorCode` / `AuditError`）；不得再写 wire 接口或字段清单。
- **取舍**：
  - 备选 A：全量生成并覆盖现状 `contracts.ts`。**否决**：投影 / 错误类型是前端域内策略，不属后端真源（§7.1:71：camelCase 只存在于前端投影）；全量生成会把前端策略拖进生成物。
  - 备选 B：集中 `web/src/capabilities/generated/` 跨包目录。**否决**：破坏按能力包切域，adapter 跨包深引用。
  - 备选 C：包根平铺 `contracts.generated.ts`。已否决（9.10 #2 拍板用 `generated/contracts.ts`，对齐既有 `generated/` 目录惯例）。
- **标记**：首行 `// Code generated by <工具名>; DO NOT EDIT.`（口径对齐 `guard.mjs:1674` 与后端生成标记守卫 `g5_subpackage_props.go:218`）。
- **命名**：TS 接口名 = Go struct 名。命名漂移随迁移同批对齐（已落）：feedback Go `AdminFeedbackQuery` 直接作为端口入参（原手写投影 `AdminFeedbackPageQuery` 已删除，共享 `admin-capability-ports.ts` 把 admin `keyword` 映射为 wire `q`）；Go `HandleFeedbackInput` 已对齐前端同名转发。greenfield 未上线，不留兼容层 / 过渡开关（§1.2）；旧名不另写兼容别名。
- **可验收判据**：生成物目录下无手写类型；手写 `contracts.ts` 的 wire 类型全部来自生成物；包门面出口不变（`audit/index.ts:9`）。

### 9.5 字节稳定排序与生成命令

- **确定性规则**：
  - struct 输出序：包内按文件名字典序 + Go 声明序；字段按 struct 声明序（wire 顺序是契约一部分，不按字段名排序；canvas 范式 `declgen_test.go:21-22`）。
  - 嵌套拓扑序：被引用 struct 先于引用方；同层字典序兜底。
  - 序列化：两空格缩进、单引号、无分号（对齐现状 `contracts.ts` 实测风格；`feedback/contracts.ts` 0 分号）、末尾保留一个换行；不写时间戳、环境信息、生成机路径；版本元信息如需只进固定头注，不进类型体。
  - 不依赖 Go map 遍历序：encoding/json 会给 map 键排序，会丢掉声明序（drama 范式自定义 `MarshalJSON` 保声明序，`backend/modules/drama/api/declgen_test.go`）。
- **生成命令（9.10 #6 已拍板：共享生成核心 + 极薄 declgen 测试）**：
  - **共享生成核心**：`backend/scripts/tsdeclgen`（package `tsdeclgen`，纯 Go 标准库）：反向派生纳入集合（`surface/http` 非测试文件里的 `api.<Ident>` 引用，别名跟随 + 嵌套拓扑序 + 类型映射 + 未识别 fail-closed）；单一 `Generate(cfg)` 出字节，供各包薄测试复用。
  - **每包 declgen 测试**：`<api 包>/declgen_test.go` 极薄，只调共享函数：`UPDATE_<PKG>_CONTRACTS=1 go test -count=1 -run ^<Test>$ ./<pkg>` 写盘；不带 env 逐字节比对（失败报首行 diff）。陈旧检查仍登记 `declarationStaleChecks`（9.6，`go run ./scripts/arch --decl` 执行）。
  - 试点 audit：`UPDATE_AUDIT_CONTRACTS=1 go test -count=1 -run '^TestAuditContractsArtifactCurrent$' ./capability/audit/api` 写盘，输出 `web/src/capabilities/audit/generated/contracts.ts`。
  - 案 1（独立 `go run ./scripts/gen-contracts` CLI）不再作为生成入口；共享核心只在 declgen 测试 / `--decl` 链路上被调用。
- **幂等判据**：同真源连跑两次 `git diff` 为空；UPDATE 写盘后再跑陈旧测试无差异；生成物不含任何随环境变化的值。
- **可验收判据**：陈旧测试内置字节比对（仿 `declgen_test.go:137-163`）；两次生成 `bytes.Equal` 通过。

### 9.6 陈旧检查接入（`--decl` / G5-DECL-STALE）

- **挂靠位置**：`declarationStaleChecks` 注册表（`declaration_stale.go:61-70`）每包一条：`Name`（包名）+ `Pkg`（api 包目录）+ `Test`（陈旧测试函数名）；执行入口 `go run ./scripts/arch --decl`（开关 `main.go:25`，执行 `main.go:105-112`）。
  - audit 试点条目（2026-12-25 登记）：`{Name: "audit capability DTO contracts", Pkg: "capability/audit/api", Test: "TestAuditContractsArtifactCurrent"}`。
  - feedback 条目（2026-12-25 登记）：`{Name: "feedback capability DTO contracts", Pkg: "capability/feedback/api", Test: "TestFeedbackContractsArtifactCurrent"}`。
  - mail 条目（2026-12-26 登记）：`{Name: "mail capability DTO contracts", Pkg: "capability/mail/api", Test: "TestMailContractsArtifactCurrent"}`。
- **判据**：测试内从真源重建生成物字节 == 磁盘字节；不一致即红，差异定位到首个不同行（仿 `declgen_test.go:159-162` `diffSummary`）。
- **注册表自洽**：包目录 / 测试函数消失即红（`declaration_stale.go:100-121`，`declaration_stale_test.go`）；新增 DTO 链只在该注册表登记，不另建执行面。
- **后端形状观测**：`contract_shape_advisory.go` 继续观测缺 tag / `*JSON string` / big.Int / 同形副本；Stage 2 随存量清完升硬判（§5:48），本链不重复实现该扫描。
- **前端不另跑生成**：生成物由后端测试 / 工具写盘；前端守卫只做禁手写（9.7）。
- **可验收判据**：`--decl` 输出包含试点包陈旧检查且退出 0；删改生成物不重生成即红。
- 注：规则 id 不在本节罗列；新增 / 升级规则在 `guard.mjs` 与 `rule.go` 注册表登记（AGENTS §6）。

### 9.7 禁手写守卫方案

- **现状**：G50 advisory 已落最小扩展（生成物 `generated/contracts.ts` 缺 `Code generated` / `@generated` 标记、手写 `contracts.ts` 与生成物同名重复类型、手写层未从 `./generated/contracts` 转发；re-export 生成物后观测消失），试点期仍 advisory 不判红（`guard.mjs:1682-1749`，注册表 `:254`）；硬判范式 `declaration-mirror`（`guard.mjs:2250-2271`：必须 import 生成物 + 禁 `path: '<字面量>'`）、`handwritten-limit-mirror`（`:2315-2330`：键名运行时从生成物派生，守卫不写死键名 / 数值）。
- **建议扩 `web/scripts/guard.mjs`**（写域归专项集成 agent，本节不改守卫）：
  0. **响应包装不豁免（9.10 #5 已拍板）**：handler 组装的响应包装（如 `{entries, total}`）一律由后端补接口 DTO 进真源（audit `EntryPage`），handler 直接返回该 DTO；前端薄层不得再声明 `AuditListWire` 之类的 wire 接口，**不给禁手写守卫豁免**（wire 类型必须从生成物 import 后转发，下面 2 / 3 两条同样适用于包装类型）。
  1. **生成物标记**：`capabilities/<pkg>/generated/contracts.ts` 缺 `Code generated` / `@generated` 标记即红（现 G50 标记检测 `:1674` 扩到生成物路径）；手写 `capabilities/<pkg>/contracts.ts` 无标记但 re-export 生成物（`export ... from './generated/contracts'`）即合规，不再因缺标记告警。
  2. **禁手写重复类型**：手写 `contracts.ts` 出现与生成物同名的 `interface` / `type` 声明即红；wire 类型必须从生成物 import 后转发（仿 `declaration-mirror` import 判据 `:2254`）。
  3. **禁手写 wire 字段清单**：手写层把生成物派生的 snake_case 字段名再声明成对象字面量 / 类型第二份即红；键名运行时从生成物解析，守卫不内置字段名清单（仿 `handwritten-limit-mirror` `:2318-2329`）。
- **夹具**：`web/scripts/fixtures/violations/src/capabilities/<pkg>/contracts.ts` 手写镜像 → 红；改 import 生成物转发 → 绿；元测试仿 `guard.test.ts:1848-1871`（G50 用例：写错即红、合规即绿；advisory 阶段断言 observe，升硬判后断言 report）。
- **分阶段**：试点期随 G50 保持 advisory（只观测，不升硬判；最小夹具先随 audit 试点落 `guard.test.ts` G50 用例：生成物缺标记 / 手写同名重复类型 → observe，re-export 后观测消失）；全量清完随 9.9 Step 4 升硬判。
- **可验收判据**：夹具红 / 绿双向用例进 `guard.test.ts`；前端守卫自测 `bun test scripts/guard.test.ts` 绿（已在陈旧注册表 `declaration_stale.go:72`）。

### 9.8 试点选择：audit（推荐）

取样 2026-12-25 对照：

| 维度 | audit | feedback |
| --- | --- | --- |
| 后端 api | `contract.go` 95 行；`Filter` 查询形状 + `Entry` foundation 别名（`contract.go:28`；`audit.go:43-61`） | `contract.go` 188 行；响应 `Feedback` / `FeedbackPage` + 4 个请求 / 内部形状（`:54-156`） |
| 前端 contracts | 141 行：wire 3 接口 + 投影 2 + 错误 1（`contracts.ts:19-140`） | 102 行：wire 4 + 错误 1（`:9-101`） |
| 类型覆盖 | `string`、`time.Time`、`map[string]string`、`omitempty`（`audit.go:56-60`） | `string`、`int64`、`int`、`*time.Time`、`*string`、`[]string`、嵌套、`omitempty`（`:55-71,120-121,133-136`） |
| `*JSON string` / big.Int | 无 | 无 |
| 请求 DTO tag | `Filter` 无 tag（query 手工组装 `handler.go:67-111`） | 请求 4 形状无 tag（`:84-122,129-137`）；命名已漂移 |
| 消费方 | `adapter.ts:12-20` + `index.ts:9`；`adapter.test.ts` / `handler_test.go` | `adapter.ts` + `index.ts`；`adapter.test.ts` / `handler_test.go` |

**推荐 audit 首个试点**：

1. 体量最小，生成器骨架 / 陈旧注册表 / 守卫夹具一次跑通全链；
2. 类型面覆盖主干（`string` / `time.Time` / `map` / `omitempty`），足以验证 9.3 主干映射；
3. 无指针可空、嵌套、`RawMessage`、`*JSON string`、big.Int 这些需先做字段集合裁决的边界（§3.4 顺序）；
4. 投影 / 错误分类手写薄层已存在，生成物只接 wire 段，切分点清晰；
5. 窄测试基础现成（`adapter.test.ts`、`handler_test.go`），可绑契约不变量。

**feedback 列第二批**：它压指针 / 可空 / 嵌套 / int64 映射；请求 DTO 无 tag + 命名漂移的口径已定（9.10 #1 / #3：纳入真源并补 snake_case tag；枚举先 `string`），列在 audit 试点之后同批处理。

**落地进度（2026-12-26）**：audit 试点已落地（`902fc7716`）；feedback 第二批已切换生成物链（`13f4d45bf` / `e17445238`）；mail 第三包已切换生成物链（`d24dbb39e` / `902961113`），其 `sendTest` 请求 / 响应包装已补 `SendTestEmailInput` / `SendTestEmailResult` 进真源（本轮待提交）。

**audit 试点两个口径（已拍板）**：① `Entry` 别名真源在 `foundation/audit`（9.2 别名跟随）；② 响应包装 `{entries, total}`（前端 `AuditListWire` `contracts.ts:37-40`；后端 `([]Entry, int64)` 经 handler 组装）不在后端 struct → 按 9.10 #5 后端补 `EntryPage` 进真源、handler 直接返回、前端 `AuditListWire` 由生成物 `EntryPage` 转发。

### 9.9 存量迁移与升硬判步骤

**前置**：试点包字段集合裁决完成（§3.4：字段集合 → 真源 DTO → 守卫固化 → 实现重构）；7.1 / 7.2 / 7.3 方向已裁定（§7.7）。

| 步骤 | 内容 | 验收命令 | 退出条件 |
| --- | --- | --- | --- |
| Step 1 audit 试点 | 共享生成核心 `backend/scripts/tsdeclgen` + audit 极薄 `declgen_test.go`（`TestAuditContractsArtifactCurrent`：UPDATE 写盘 / 陈旧逐字节比对）+ 生成物 `web/src/capabilities/audit/generated/contracts.ts`；audit/api 补显式 snake_case tag（`Filter` 15 个 query 键，omitempty 表可选）+ 响应包装 `EntryPage` 进真源、handler 直接返回；陈旧检查登记 `declaration_stale.go`；前端 `contracts.ts` 切 re-export 生成物（保留投影 / 错误类型，`index.ts` 出口名不变）；G50 最小夹具（生成物缺标记 / 手写同名重复类型，试点期保持 advisory） | `go test ./capability/audit/... -count=1`；`go run ./scripts/arch --quiet`；`go run ./scripts/arch --decl`；`bun test src/capabilities/audit`；`bun run typecheck`；`bun run guard`；`bun test scripts/guard.test.ts` | 试点包 wire 类型全部来自生成物；G50 该包标记观测消失；`--decl` 绿；生成物 + 手写层 + `Filter` tag + `EntryPage` 同批入库 |
| Step 2 逐包推广 | 按写域逐包纳入：类型面简单包 → 指针 / 嵌套包 → `RawMessage` / 快照包；每包同批：补 snake_case tag（§7.1）→ 生成 → 删手写 wire → 陈旧检查登记 | 每包同 Step 1 命令；`go run ./scripts/arch --decl` 全绿 | 每包 wire 类型全部来自生成物；手写 wire 字段清单清零 |
| Step 3 全量清完 | 21 个 `contracts.ts` 全部转为生成物；`admin-capability-ports.ts` 逐字段搬运删除（§7.1:77 影响面）；跨能力同形 DTO 按 §8.6 收敛后直引 foundation / 拥有方 api DTO | `bun run guard`；`bun run typecheck`；全量窄测 | 手写 wire 镜像清零；无第二份同形字段清单 |
| Step 4 升硬判 | G50 contracts 段（缺标记 / 手写重复类型 / 手写字段清单）advisory → 硬判，夹具红 / 绿双向；`contract_shape_advisory` 缺 tag 段随 Stage 2 升硬判（§5:48） | `bun test scripts/guard.test.ts`；`go run ./scripts/arch --decl` | 新硬判自带夹具（写错即红、删掉即绿）；零 baseline 无存量豁免 |

> **落地进度（2026-12-26）**：Step 1（audit 试点）已落地（`902fc7716`；G50 最小夹具随 `c0ccad4a1` 落 advisory 观测）；feedback 按 Step 2 口径同批切换（`13f4d45bf` / `e17445238`）；mail 第三包已切换（`d24dbb39e` / `902961113`），`sendTest` 匿名请求 / 响应补 `SendTestEmailInput` / `SendTestEmailResult` 进真源（`868697b06`）；feedback 查询投影收口已提交（`aa5462189`）。**剩余包盘点建议（2026-12-26 只读，已按既有裁决校正）**：下一批优先 observability → announcements，storagequota 候补。已裁定、不属于待裁决：billing / payment / affiliate 的 `big.Int` 按 §7.2 A 全仓统一 `int64` microcredits（`billing/api` 收口金额上限校验，删 `big.Int` 字段与转换 helper），当前只受在途写域影响，按能力包纵向切片推进；`any` / `map[string]any` 按 §7.3 A 处置（本域解释的 JSON 改强类型，纯快照用 `json.RawMessage`，生成物按 §9.3 映射 `unknown` / `Record<string, unknown>`），不新增裁决；announcements 缺 tag 的 Query / Input 与 mark-read / banners 包装 DTO 按 §7.1 / §9.10 #1、#5 直接补进真源并生成。observability 两条属生成器实现补齐而非裁决：`tsdeclgen` 补匿名嵌入展平与命名 string 类型映射并加窄测（§9.2 / §9.3 已写明口径）。channeladmin / logicalmodel / providercatalog 归 channel 专项，本批不接。Step 3 / Step 4 未启动。

> **2026-12-26 providercatalog 契约冻结状态注（A 裁决已落地）**：用户裁定 A（单一真源、真源下沉 `foundation/` 共享纯值）：新增 `backend/foundation/pricing.PriceTierSelector`（7 字段，`attributes` 为 `map[string]json.RawMessage` → TS `Record<string, unknown>`），`channeladmin/api.PriceTierSelector` 改为其别名，`pricingtier` Normalize 对 RawMessage attributes 做稳定 canonical JSON；`providercatalog/api` 的 `PriceTier.Selector` / `ChannelPriceTier.Selector` 改用共享类型，parser 归一外部目录扁平 selector（6 已知键大小写/别名 + `attributes` 合并 + 未知顶层键收进 `attributes` 保持 JSON 原样，`null` → 零值 wire 恒为 `{}`，宽容转换从 assembly 移入 parser），assembly 删除 `priceTierSelectorFromMap` 直接赋值；providercatalog 纳入生成物链（`web/src/capabilities/providercatalog/generated/contracts.ts` 12 接口 + `api/declgen_test.go` + `declaration_stale.go` 注册）。前端手写层未动；`cost_cache_write_microcredits` 成本腿缺失、selector opaque/可空口径、`source: string` 窄投影留待下一批前端重构。验收结果见 `Current.md` OP-ADAPTER-01。

> **2026-12-26 前端跟随注（结论）**：providercatalog 前端 B2 已完成跟随——能力包切生成物 `*Wire` 转发，admin 投影 `selector` 改非空 typed、补齐 `cost_cache_write_microcredits` 成本腿、`tierSpecLabel` 改 typed selector 展示；验收命令与结果见 `Current.md` OP-ADAPTER-01。

> **2026-12-26 logicalmodel 契约冻结状态注（D1–D7 裁决已落地）**：D1 `SimulationIntent.Input` → `map[string]int`（TS `Record<string, number>`）；D2/D3 `ModelDefault` 8 字段留内部 seam 不进生成物，`Defaults` 接口返回 `ModelDefaultRow` / `ModelDefaultResolve`；D4 `ActionStatusResult{status}` 共享 DTO；D5 `UserModelDefaultInput` 删 `scope`（admin 侧保留）；D6 `GroupPolicy` / `GroupRules` 留内部 seam 不进生成物；D7 `FrontendModelDetail{model, revision?, routes?}`（`price_skus` 不进 wire）；handler 4 匿名请求 + 3 响应包装直解直出；生成物 23 接口 + `api/declgen_test.go` + `declaration_stale.go` +1 注册。前端手写层未动，UserGroupWire 4 事实 / `model_overrides` 可选性 / routes/revision 归一化 / `price_skus` 预留注释等待下一批前端跟随；验收结果见 `Current.md` OP-ADAPTER-01。

**与 §4 Stage 关系**：Step 1–3 属 Stage 1（DTO 真源 + 生成前端 contracts + 删手写 wire，同批不跨批，§4:38）；Step 4 属 Stage 2（守卫固化，§4:39）；Stage 3 实现重构不阻塞生成链落地。

**DEBT-DECL-HTTP-01 退出条件**（`declaration-ledger.md:51`）：三件套齐备（真源 api struct → 字节稳定生成 → 陈旧检查 + 禁手写守卫）+ 手写镜像清零。每包纳入时在台账登记生成物路径 / 陈旧测试 / 守卫挂靠点。

### 9.10 已拍板（2026-12-25 用户确认）

> 用户 2026-12-25 回复「按你的建议来」：下列七项全部按建议口径拍板关闭，9.2–9.9 已按本口径同步。

1. **请求 DTO 纳入真源**：body 与 query 形状同纳入真源、同进生成物；wire 字段补显式 snake_case `json` tag（§7.1 A）；query 形状键名以 handler 实际 `q.Get` 键为准、全字段可选 → tag 带 `omitempty`（→ `field?: T`）。audit 例：`Filter` 15 个 query 键与 handler `q.Get` 逐键一致；POST body 为 `Entry`。
2. **生成物落点**：`web/src/capabilities/<pkg>/generated/contracts.ts`；手写 `contracts.ts` 只 re-export 生成物（旧出口名可 `export type { Entry as AuditEntryWire, ... }` 转发）并保留前端投影（camelCase）与错误类型；包门面 `index.ts` 出口名不变。
3. **枚举**：先统一 `string`，不按常量名前缀猜；需要字面量联合时，先在真源把字段改成命名 string 类型 + 常量块，再在生成器加对应规则后生成。
4. **指针可选口径**：仅 `omitempty` → `field?: T`；仅 `*T` 无 `omitempty` → `field: T | null`；两者兼有 → `field?: T`。
5. **handler 组装的响应包装**：后端补接口 DTO 进真源（audit 为 `EntryPage`），handler 直接返回该 DTO（wire 逐字段一致）；前端薄层不写 wire 接口，且**不给禁手写守卫豁免**。
6. **生成器形态**：共享生成核心（`backend/scripts/tsdeclgen`，反向派生纳入集合 / 别名跟随 / 拓扑序 / fail-closed）+ 每个 api 包极薄 declgen 测试只调用共享函数写盘 / 逐字节比对；陈旧检查仍挂 `declarationStaleChecks`（`go run ./scripts/arch --decl`）。
7. **与 §7.1 的批次关系**：按能力包垂直切片同批（后端 snake_case tag + 生成物 + 前端 re-export + 陈旧登记 + §10 映射更新一起），不做全仓单批；顺序 audit 试点 → feedback → 其余包。

> **取样限制**：本节为定点 grep / 定点读，未全仓扫描；行号以 2026-12-25 工作区为准；老项目全程只读，未修改、未复制目录、未迁代码。

## 10. 施工面待办移交（2026-12-25）

> **口径**：§8 判「保留」中承接面不是对齐批次自身的、以及判「延后」的项，不在本对齐批次的 Stage 1 / Stage 3 里做；全部转成对应施工面的待办，**唯一跟踪载体是 `docs/design/gen2/admin-handoff-2026-12-24.md` 的移交台账**（状态只在 handoff 更新，本表是映射索引、不记状态）。对齐批次的 Stage 1 / Stage 3 **只做已判「可施工」项**（下表「承接施工面 = 对齐批次」的行，handoff 条目为「—」）。
> 老项目 `open-ai-canvas-pr3` 只读；本表未写新裁定，只搬运 §8 的判别与 §7.6 / handoff 已有裁定。

| 项（§8 行） | §8 判别 | 承接施工面 / 会话 | 待办 | 前置条件 | 退出条件 | handoff 条目 |
| --- | --- | --- | --- | --- | --- | --- |
| `resources.provider` / `resources.bucket` / `resources.public_url`（§8.2 L246-248；§8.8 已拍板延后冻结） | 延后 | channel 专项（消费方切换）+ assets owner + 集成面 | 三列不删；三项前置：① 消费方切到 location 派生（legacy 反查 `assets/location/location.go:118-127`、ByProvider `assets/api/adminresources.go:161-172` / `assets/store/sql.go:60-65`、前端 `panel.tsx:530,624,669`、`contracts.ts:294`）；② `storage_locations` 补可读 `bucket` 列（`00076_assets.sql:45-57`）；③ 确认 access 层签发 URL 覆盖老站直链兜底（老项目 `file-storage.ts:97`、`image-storage.ts:54,76`） | 本批已冻结；前置任务逐项在 handoff 验收 | 三项前置全绿 + 用户二次确认删列（迁移 + SQLite / PG 双测） | `H-CHANNEL-23` |
| `logical_models` 四价格列改名 `*_token_price_microcredits`（§8.3 L256） | 保留（改名已落地：H-CHANNEL-20，2026-12-26） | channel 专项（logicalmodel 写域） | `ALTER TABLE logical_models RENAME COLUMN` 4 列 + `logicalmodel/store/store.go` + `logicalmodel/api/contract.go:92-96` + 前端 contracts / adapter（`admin-capability-ports.ts:1309`）同批 | channel 专项会话启动；列名口径按 §7.5 A | 列 / DTO / 前端全为 `*_token_price_microcredits`，双 SQL 测试绿 | `H-CHANNEL-20` |
| logicalmodel `*JSON string` 13 处（§8.4 L263） | 延后 → 已落地（H-CHANNEL-20，2026-12-26） | channel 专项（logicalmodel 写域） | 按 §7.3 A 改强类型 / `json.RawMessage`；`model_overrides_json` 已有 snake_case 键契约（`logicalmodel/api/contract.go:245-250`） | 与 H-CHANNEL-20 同批；合同先定 | DTO 无 `*JSON string`；前端不再文本框 `JSON.parse` | `H-CHANNEL-20` |
| channeladmin `*JSON string` 17 处（§8.4 L262） | 延后 → 已落地（H-CHANNEL-21，2026-12-26） | channel 专项（channeladmin 写域） | 按 §7.3 A 改强类型 / `json.RawMessage`；同批收口同文件 snake_case / camelCase 两套 tag（`channeladmin/api/contract.go:28-29,55-57` 对 `:436,453,460,471`） | channel 专项会话 | DTO 无 `*JSON string`、单套 snake_case tag；`arch --quiet` 0 findings | `H-CHANNEL-21` |
| R4 `providercatalog` 目录向导（§8.7 L300） | 延后 → 已落地（H-CHANNEL-22，2026-12-26；成本腿缺口另立专项） | channel 专项（providercatalog） | 四端点（目录浏览 / 刷新 / Key 校验 / 一键安装）+ 前端三步向导；骨架已在 `providercatalog/api/contract.go`、`assembly/providercatalog_adapters.go`、`features/admin/ui/provider-catalog-wizard.tsx`（`channels-workspace.tsx:37,524`）；新 DTO 按 §3.4 随专项出生 | 已裁定迁 B（`docs/build/2026-12-24-admin-remaining-todo.md:50-56,93`） | 四端点 + 三步向导落地，窄测试 + `arch --quiet` 0 findings | `H-CHANNEL-22` |
| `Principal` workbench 副本（§8.6 L282） | 延后 | workbench 重设计会话 | 重设计时收敛到 `foundation/identity/identity.go:36` 单源，删 `modules/workbench/api/contract.go:29` 副本 | workbench 重设计启动（H-EXCL-03） | 直接引用 `foundation/identity.Principal`，无同形副本 | `H-EXCL-09` |
| feedback `AttachmentLookup.ByIDs`（§8.7 L297） | 延后 | feedback 后续批次（后端）+ account 前端接线（H-ACCOUNT-01） | 读投影端口挂 Deps + 存在性 / 归属 / 类型门禁 + 前端附件入口接线 | 设计裁决（rulings F5 / W1-feedback） | 门禁生效；用户侧附件上传入口可用 | `H-ACCOUNT-04` |
| `runtime_policy` 遗留聚合键（§8.7 L298） | 删除 → 已清理（2026-12-26） | 集成面（清理） | 清掉 13 个 policy 相关文件的注释残留（task/assets/provider/identity 的 api、policy/internal、policy_test 与 identity/module.go）；`G5-PS-RUNTIME-FREEZE` 与守卫侧维持不动 | —（生产零引用；已退场 `7ce653664`） | 仓内零引用（注释亦清），守卫保持绿 | `H-INTEG-07` |
| R2 `appearance.logoFrameEnabled`（§8.7 L299） | 删除（不迁，无动作） | — | 无字段、不新建；裁定已落（`todo:91`） | — | — | —（无需跟踪） |
| `allow_user_s3` / assets 调优三键（§8.7 L295-296） | 保留（已消费） | —（对齐批次不派） | 无待办；接线证据见 §7.6 #1 / #2 | — | — | —（已完） |
| `size_bytes` 与 `stored_bytes` 并存 / `storage_location` 定 offload（§8.2 L249-250） | 保留 | 对齐批次 Stage 3（assets 写域） | `size_bytes` 与 `stored_bytes` 写点唯一化；`storage_location` 定 offload 状态、不再当位置事实读 | §8.2 已判保留 | assets 窄测试 + 读模型口径注 | —（本批 Stage 3） |
| `big.Int` 金额字段（billing / affiliate / payment / task，§8.5 L272-275） | 保留（改 `int64`） | 对齐批次 Stage 1 / 3（各能力包纵向 owner） | 按 §7.2 A 统一 `int64` microcredits + billing `api/` 上限校验；assembly 两个 helper 收编（已完成） | §7.2 已裁定 | `api/` 无 `big.Int`；`arch --quiet` 0 findings | —（本批 Stage 1 / 3） |
| task / generation / assets-location `*JSON string`（§8.4 L264-266） | 保留（改强类型 / `RawMessage`） | 对齐批次 Stage 1 / 3 | 按 §7.3 A：task `input/plan/capabilities/result` 等 8 处 + `deps.go:160`、generation `SpecJSON`、assets location `ValueJSON`（凭证快照 → `RawMessage`） | §7.3 已裁定 | 对外 DTO 无 `*JSON string` | —（本批 Stage 1 / 3） |
| 跨能力同形 DTO：`Principal`（task / project）、`QuotaStatus`、assets↔storagequota `ReserveRequest`/`Reservation`、billing/task `ReserveRequest`、`SettleRequest`/`Order`、`StorageGrantRequest`、`CommissionRequest`、`PlatformStorage`（§8.6 L281,283-289） | 保留（收敛） | 对齐批次 Stage 1 / 3（能力包 DTO 留 `api/`，消费端口直引提供方 `api`；`Principal` 单源 `foundation/identity`） | 按 §3.3 消费端口直引提供方 `api` DTO；seam 形状（计费 `ReserveRequest`、`PlatformStorage` 接线侧投影）保留语义映射不并表 | §7.1 / §7.3 同批；生成链（§9）落 audit 试点后推广 | 非 seam 同形副本清零；`arch --quiet` 0 findings | —（本批 Stage 1 / 3） |

**与 §4 / §9 的关系**：本表不改变 §4 的施工顺序（Stage 0 → Stage 1 后端两片 + 前端生成 → Stage 2 守卫 → Stage 3 实现重构）；§9 跨端 DTO 声明三件套（audit 试点）不被本表延后项阻塞。被 §8 判「延后 / 保留待承接」的行（`H-CHANNEL-20`~`23`、`H-EXCL-09`、`H-ACCOUNT-04`、`H-INTEG-07`）在本对齐批次内不排期、不占 Stage 1 / 3 的写域，待对应承接会话按 handoff 条目验收销项。**2026-12-26 状态注记**：H-CHANNEL-20/21/22 已由 channel 专项落地并提交，本表对应三行状态已更新为「已落地」；H-CHANNEL-23 仍按延后冻结。

## 11. K2 D1–D5 裁决与老项目后台功能缺口矩阵（2026-12-26）

> **口径**：本节只落用户已裁定的 K2 D1–D5 与 7 个窄口径只读核对（渠道模型目录 / 支付计费返佣 / 用户分组登录 / 邮件反馈公告外观 / 存储资产 OSS / 系统运维策略日志诊断 / 排除面）的事实矩阵；不新立裁定、不复制旧仓表结构或 wire 命名。老仓 `open-ai-canvas-pr3` 全程只读。状态词沿用 `Current.md`：已闭环 / 本批施工 / 后续批次 / 待裁决 / 不迁·排除。

### 11.1 K2 D1–D5 裁决（channeladmin 契约冻结，用户 2026-12-26 裁定）

| 项 | 裁定口径（不得改写） | 落点 / 契约资产 | 本批状态 |
| --- | --- | --- | --- |
| D1 `CallLogQuery` | `CallLogFilter` 改名 `CallLogQuery`，call-log query wire DTO 进真源；11 字段 snake_case 全 `omitempty`（`user_id` / `channel_id` / `model` / `capability` / `status` / `operation` / `keyword` / `from` / `to` / `page` / `page_size`，与 handler `q.Get` 一致）；Reader / Analytics / Store / module / tests / assembly 跟随；handler 保留时间解析与默认窗口，但解析结果类型为 `api.CallLogQuery`；生成物 `CallLogQuery` 与前端现有同名类型对齐 | `channeladmin/api/contract.go`、`calllog` / `store` / `surface/http`、生成物 `web/src/capabilities/channeladmin/generated/contracts.ts` | 后端已落（L-CHANNEL-BACKEND）；前端已跟随（L-FRONTEND-FOLLOW） |
| D2 `CallLogMedia` 流式边界 | 媒体是二进制流、不是 JSON wire；`LogMediaRef` 保留内部 seam；`CallLogMedia` / `Data []byte` 退出 surface 生成器闭包（seam 例：`CallLogMediaReader.CallLogMedia(ctx, id) (CallLogMediaMeta, []byte, error)`）；metadata seam 不补 json tag、不生成 TS；handler 删除 `api.CallLogMedia{}` 引用，nil 结果走 `ErrOutboundUnavailable`；`GET/HEAD /admin/api-logs/{id}/media` 的 Range / Content-Type / Cache-Control / download 行为不变；不造假 JSON wire | `channeladmin/api/contract.go`、`channeladmin/surface/http/calllogs.go`、`channeladmin/api/deps.go` | 后端已落（L-CHANNEL-BACKEND）；前端已跟随（不再引用已删 wire） |
| D3 `httpx.StatusResult` | 新增 `foundation/httpx.StatusResult{Status string `json:"status"`}` 唯一字段真源；channeladmin 5 处 `{"status": ...}` 改 `type OperationStatusResult = httpx.StatusResult` 并 handler 直出；logicalmodel `ActionStatusResult` 改 `= httpx.StatusResult` 别名，生成名保持 `ActionStatusResult`；全仓不出现第二份同形定义；同步 logicalmodel 生成物与形状测试 | `foundation/httpx/httpx.go`、`channeladmin/api` + `surface/http/handler.go`、`logicalmodel/api/contract.go` + 生成物 / 形状测试 | 后端已落（L-CHANNEL-BACKEND）；logicalmodel 生成物字节不变；前端已跟随 |
| D4 `ChannelModelWrite` 与版本只读 | `price_version` / `capability_version` 是服务端只读版本事实、不得客户端写；`price_currency` 可编辑（空值默认 `credits`，按老仓合法值校验）；`catalog_model_key` / `reference_video_billing` 编辑器需回填。`ChannelModelRow` 投影补 `price_version` / `price_currency` / `capability_version` / `catalog_model_key` / `reference_video_billing`；新增请求 DTO `ChannelModelWrite`（仅可编辑字段，不含 `id` / `revision` / `created_at` / `updated_at` / `price_version` / `capability_version`），POST/PUT 改解 `ChannelModelWrite`，`Admin.SaveChannelModel` / module 跟随；新建按老仓初始化版本；更新仅在相关字段实际变化时自增；`PriceTier.price_version` 暂按既有 tier 契约保留 | `channeladmin/api/contract.go`、`surface/http/handler.go`、`module.go`、`store`、`contracttest` | 后端已落（L-CHANNEL-BACKEND）；前端已跟随（写映射剔除版本列，Row 投影 5 字段） |
| D5 `CallLogOperation` 枚举 + 生成规则 | `channeladmin/api/operations.go` 落命名 string 类型 `CallLogOperation` + 常量块（`create` / `poll` / `agent` / `text`），`ApiCallLog.Operation` / `CallLogQuery.Operation` 使用；`tsdeclgen` 补最小规则：命名 string + 完整字符串常量块 → 生成字面量联合 + 常量值数组（如 `CALL_LOG_OPERATIONS`），带窄测与夹具；前端日志筛选从生成值派生、删自由文本第二份字符串；完成 H-CHANNEL-04 三件套并销项；若遇生成器跨包约束不得恢复手写列表，至少登记 handoff | `channeladmin/api/operations.go`、`backend/scripts/tsdeclgen/**`、生成物、前端 `logs-pane` 派生 | 已完成·已销（H-CHANNEL-04）：后端常量 + 生成物 + 陈旧检查 + 前端 `logs-pane` 由 `CALL_LOG_OPERATIONS` 派生，手写 operation 清单删除 |

> **口径不变量**：版本自增是服务端事实，不由客户端请求携带；`price_currency` 归一与合法性校验在 channeladmin 域内完成；媒体字节不进入 JSON wire / 生成物；`StatusResult` 只以别名复用，不另建同形 struct。
>
> **D5 实现备注（跨包约束登记）**：`tsdeclgen` 的枚举渲染按显式注释门 `// tsdeclgen:enum` 启用（类型声明具备命名 string + 完整字符串常量块且标注该门才生成联合 + 常量数组），用于保住存量 observability `Status` 生成物字节不变；channeladmin `CallLogOperation` 已标注并生成 `export type CallLogOperation = ...` + `export const CALL_LOG_OPERATIONS = [...] as const`。若后续要改为无条件自动识别，需同批评估 observability 生成物与前端类型并单独立项；本批不恢复手写第二份列表。

### 11.2 老项目后台功能缺口矩阵（窄核对汇总，≤7 个域）

| 域 | 旧后台能力 / 缺口 | 本仓现状 | owner | 建议 DTO / 接线 / 契约落点 | 批次 |
| --- | --- | --- | --- | --- | --- |
| 渠道模型目录 | K2 D1–D5（CallLogFilter / 媒体流 / 匿名 status / 模型写含版本列 / Operation 裸字符串） | **本批施工**：五条已裁定；窗口 366 天 + 近 30 天默认已闭环；媒体流端口已闭环 | channeladmin + logicalmodel + 集成面 | 见 §11.1；生成物 + 陈旧注册 + 前端派生 | 本批 |
| 渠道模型目录 | 渠道 duplicate / export / import | 已闭环：duplicate 复制配置与价格档且不含密钥；export 为 `GET /admin/channels/export?ids=`（旧 POST，契约重定）；import best-effort + format/version 门禁 | channeladmin | 无需补；旧 POST 形状不迁 | 已闭环 |
| 渠道模型目录 | providercatalog 目录浏览 / 刷新 / Key 校验 / 一键安装 | 已闭环；成本腿已补 `cost_cache_write_microcredits`；前端 B2 已跟随 | providercatalog | 无（A 裁决生成链已落） | 已闭环 |
| 渠道模型目录 | 逻辑模型报价 `POST /models/:id/quote`、渠道模型报价 `POST /model-catalog/quote`、公共 `GET/POST /model-catalog`、旧 `GET /channels/system` | 本仓无对应端口/路由；公共面仅 `/api/models`、`/api/models/:code` | 待裁决（logicalmodel / channeladmin / account 归属） | 先做字段集合与归属裁决，再定 DTO / 端口；不预建无消费字段；报价落账归 billing | 已裁定（2026-12-27 R-04 ①）：归 channel 专项本批不碰（`debt-rulings-2026-12-21.md` §7） |
| 渠道模型目录 | 旧 `capabilityProfiles`、tier 上 `tokenPriceRules` / `referenceVideo*` 公共投影、`price_skus` | 已裁定：`FrontendModelDetail` 不携带 `price_skus`（仅 Admin 可见）；旧公共投影字段不补 | logicalmodel | 前端 `price_skus` 仅留投影 `[]` 并注「公共详情暂不下发；老站定价展示缺口若立项再升 wire 并标 owner/里程碑」 | 前端跟随 |
| 渠道模型目录 | H-CHANNEL-18 跨 owner 概览读端口 | 部分闭环：channeladmin 日志聚合 + 只读投影已闭环；billing 已有 `AdminOrderMetricsReader` / `AdminTotalsByUserIDs`；task 全局计数/排队端口、assets 按用户计数、identity 用户汇总端口未出 `api/`。**2026-12-26 列口径修订**：必要统计辅助列 / 索引可按 §11.3 新增；仍不建 analytics 包。 | billing / task / assets / identity（channeladmin 给合同清单） | 各 owner `api/` 提供只读方法 + assembly 薄注入；不建 `capability/analytics`；概览行集/口径与 CSV 聚合留 `web/src/features/admin` model（O8）；DAU/WAU/MAU 等按 D-3 不补 | 后续批次 |
| 用户分组登录 | 用户目录（列表 / 新建 / 编辑 / 停用 / 批量停用） | 已闭环；编辑面口径收窄：邮箱走自助、无密码重置字段 | identity | 无；如后续需后台重置密码另立裁决 | 已闭环 |
| 用户分组登录 | 用户详情跨域子页签（账本 / 任务 / 审计已接；存储页签缺席） | 账本/任务/审计已闭环；存储子页签未建，identity DTO 不带存储字段 | assets（存储投影）；admin 前端 | assets owner 只读投影端口接入；详情抽屉补页签 | 后续批次 |
| 用户分组登录 | `GET /admin/references`；`DELETE /admin/users/:id` | 均未迁；references 当前无消费方（fail-closed）；DELETE 显式 405（现为停用替代） | identity | 有消费方再补；若需硬删除先在 rulings 立口径；不预建。**2026-12-26 列口径修订**：裁决后新增字段 / 列按 §11.3；现状 fail-closed。 | 已裁定（2026-12-27 R-04 ⑧）：先只做归属 + 字段集合裁决（每项 0.5 轮）再定 DTO / 端口，本轮不预建字段；现状 fail-closed 维持 |
| 用户分组登录 | 登录日志列表 / 详情 | 列表经 audit 台账合并查询已闭环；详情缺口：audit 无单条读面，前端 `auditToRow` 丢弃 snapshot/IP/UA/reason/sessionRef；旧 `source` 维度未入冻结 metadata | audit（+ identity） | 先裁决单条读面或列表行内展开；前端补详情投影；`source` 是否入 frozen metadata 键集另裁。**2026-12-26 列口径修订**：source/detail 所需可索引列 / 快照按 §11.3 可新增；metadata 键集仍先裁决；R3 纯前端抽屉、不新增单条后端路由。 | 已裁定（2026-12-27 R-04 ⑥）：先只做归属 + 字段集合裁决再定 DTO / 端口，本轮不预建字段 |
| 用户分组登录 | 用户/分组列表筛选控件、分组四事实呈现、登录日志筛选控件 | 后端查询参数齐备；前端部分控件/列未落（D-IA-10） | admin 前端 | 按声明字段派生控件；补四事实列；不新增后端字段 | 后续批次（前端） |
| 用户分组登录 | `UserGroupWire` 四事实 / `model_overrides` 可选性 / 旧 currency 二选一推导 | 后端 wire 已冻结且生成物齐备；手写层漂移：`UserGroupWire` 缺四事实、`model_overrides` 手写必填、`groupToRow` 仍按旧二选一推导 | logicalmodel → admin 前端 | 手写 contracts 对齐生成物；`model_overrides?` 序列化空数组落 `[]`；删旧 currency 派生，双值并列由调用方渲染 | 前端跟随 |
| 用户分组登录 | 访问设置（注册开关 / 协议 / 登录方式 / Linux.do 配置）、未保存离开拦截 | 已闭环（策略键 + identity 公开派生 + 21 字段表单 + revision CAS + `useLeaveGuard`）；Linux.do 上游端到端联调未做（集成环境项） | policysettings + identity + 集成面 | 无合同缺口；上游真实联调另排 | 已闭环 / 联调后续 |
| 支付计费返佣 | 订单列表 / 查单 / 关单合同 / 对账触发与批次明细 / 三条 CSV 导出 | 合同 / HTTP / 前端闭环；关单不调上游（D-2）；D-1 `Gateway.Query` 适配器已落，合同测试已复核销项（2026-12-27 波 2 槽 3 `a8c34bc73`：Query 归一化专用测试 `payment/checkout/internal/logic_test.go:141,168` + 流程级 `checkout_test.go:1246,1296,1317,1344,1579`，见 handoff H-FOLLOW-10）。**波 2 收口（2026-12-27）**：D-1 已销项（专用 Query 归一化测试 `payment/checkout/internal/logic_test.go:141,168` + 流程级 `checkout_test.go:1246,1296,1317,1344,1579`；`a8c34bc73`；H-FOLLOW-10 已销·已关闭）；D-2 已收口（`payment/api/deps.go:189` `Gateway.Close`；`checkout/checkout_test.go:1393,1460,1468`）；payment 契约 wire 仍 PascalCase（`payment/api/contract.go:290-308` `PaymentOrder` 无 json tag；生成物仅 9 接口无 Order；前端 `payment-admin-ports.ts:166-181` 仍读 PascalCase → H-FOLLOW-01，后续批次） | payment | D-2：`api/deps.go` Gateway 增 `Close` → provider 适配器实现 → 未支付分支先调上游；D-1 已销；payment wire 逐包切 snake_case（生成物 + 适配器，H-FOLLOW-01） | 已闭环；D-1 已销（H-FOLLOW-10）/ D-2 已收口；payment wire 后续（H-FOLLOW-01） |
| 支付计费返佣 | legacy 按日重算导出（D-3）、`recovered` 自动补发（D-8） | 旧路由仍挂载（D-3）；D-8 不迁已裁定 | payment | D-3 拆「审计化 `POST /reconciliations` + 只读已存 run 导出」，删按日重算；D-8 不再实现，若未来做须独立带 actor/审计动作 | 后续 / 不迁 |
| 支付计费返佣 | 渠道配置 / 支付设置 / 商品列表与启停 | 已闭环；商品旧营销字段（`description` / `sortOrder` / `saleStrategy` / `periodDays` / `periodPurchaseLimit` / `saleStartAt` / `saleEndAt`）DTO 缺失 | payment | 先字段集合裁决，再扩 `Product`/`ProductWrite` 或显式排除，走声明三件套。**2026-12-26 列口径修订**：字段集合裁决后可新增营销列，按 §11.3 双目标 / 回填回滚 / DTO 生成物同步。 | 已裁定（2026-12-27 R-04 ②）：先只做归属 + 字段集合裁决再定 DTO，本轮不预建字段 |
| 支付计费返佣 | 对账 `kind` 词表（D-4）、同日 running 互斥 / 失败态（D-5）、paid 入账跨 billing 事务（D-7） | D-4 api 仍为 string 字面量、前端单份 UI 声明；D-5 未做；D-7 维持现状（幂等兜底）。**波 1 回报补记（2026-12-27）**：D-4 前端对账 kind 展示已由 `RESULT_KIND_OPERATIONS` 派生（`f0bd74949`；`web/src/features/admin/model/reconciliation-kind.ts:48-57`）；`api` 仍为 string 字面量；查询字段 `AdminPaymentReconciliationItemQuery.result` 仍 `string`（`features/admin/model/types.ts:803-807`），老仓对账结果标签表 / 筛选下拉未迁（H-FOLLOW-02） | payment / billing | D-4 api 导出 `ResultKind` 常量、前端选项由生成物派生；D-5 需改 schema 另立设计；D-7 待跨能力同事务接缝。**2026-12-26 列口径修订**：互斥 / 失败态列与索引不再等单独 schema 许可，按 §11.3 边界走；设计与 owner 仍需落地。 | 已裁定（2026-12-27 R-05 → A）：D-7 维持幂等兜底；D-5 登记债务另立设计（不排期）；D-4 前端筛选见 H-FOLLOW-02 |
| 支付计费返佣 | 兑换码批次/单码停用前端接线 | 后端合同 + 能力包 adapter + app 适配器就绪；前端 `registry.ts` / `types.ts` 行动作与 intent 未接。**波 1 已闭环（2026-12-27）**：disable intent / rowActions 已在仓；`admin-capability-ports.ts` 写轴已注入 `disableRedemptionBatch` / `disableRedemptionCode` 透传（`804903ecc`；域侧实现 `billing-admin-ports.ts:264,275`），未注入回落 unavailable（窄测覆盖） | billing → admin 前端 | 补 rowActions 与 disable intent；接线后按声明派生选项 | 已闭环（`804903ecc`） |
| 支付计费返佣 | 全局默认倍率 + 按模型倍率映射、钱包/签到/返佣用户侧入口 | 本仓倍率随模型/分组定价（logicalmodel/channeladmin），无独立全局积分策略端点；开放侧接口后端已落，account 入口施工中 | 待裁决（billing vs 定价域）+ account 面 | 倍率归属先裁决；account 侧随 H-ACCOUNT-03 | 后续批次 |
| 支付计费返佣 | §7.2 A `int64` microcredits | **生产侧已清零（2026-12-26 复核）**：`backend/capability/{billing,payment,affiliate,task}/**` 无 `math/big` import（`983df4690` 金额口径统一 int64 + assembly 直连接口、`e904b4b62` metrics 桶与定价换算去 `big.Int`）；残余仅 billing `api/` 金额上限常量与校验（§7.2 Stage 1 新增项，常量值待 billing owner 给，尚未落）。**波 1 已落（2026-12-27，`f59bed513`）**：上限常量 `billing/api/money.go:18` `MaxMicrocredits = math.MaxInt64`（G1 禁 api 导出函数）；金额边界校验落共享轴 `billing/pricing/pricing.go:98,103`（实现 `pricing/internal/logic.go:118,132`）与 `billing/wallet/internal/logic.go:282,295` 各一份**波 2 收口（2026-12-27）**：wallet 重复校验已删，改调 `pricing.CheckNonNegativeMicrocredits` / `CheckSignedMicrocredits`（`billing/wallet/internal/logic.go:282-283,297`；`a8c34bc73`）；`dag.txt:30` 加 `billing wallet pricing` 边（`b189c5a31`）；OD-19 已销、H-FOLLOW-13 已销·已关闭 | billing | 单份实现（pricing）+ DAG 边已登记；api 不导出函数口径不变 | 已闭环（OD-19 / H-FOLLOW-13 已销·已关闭，`a8c34bc73` + `b189c5a31`） |
| 邮件反馈公告外观 | mail SMTP 配置 / 测试信 / 投递日志 / 注册域名白名单 | 已闭环 | mail | 无 | 已闭环 |
| 邮件反馈公告外观 | 邮件模板 Text+HTML、用户订阅+消费日报、用途词表 | `Delivery` 仅 Subject/Body；旧 `email.ts` 订阅/消费日报本仓 0 命中；新闭合用途集缺 `registration` / `profile_email` / `email_changed` / `consumption_report`；模板 CRUD 旧仓亦无，不迁 | mail（消费报告调度待定） | 先字段集合/用途词表裁决，扩 `mail/api` 契约；消费日报调度另立项；不预建模板 CRUD。**2026-12-26 列口径修订**：仍属未决业务范围，不得改成已裁定做；若立项，所需表 / 列按 §11.3 边界评审。 | 已裁定（2026-12-27 R-04 ④）：先只做归属 + 字段集合裁决再定 DTO / 端口，本轮不预建字段；消费日报调度另立项不变 |
| 邮件反馈公告外观 | feedback 提交 / 列表 / 处置 / 硬删除 / 附件引用计数 | 已闭环；附件上传复用 assets；**波 2 收口（2026-12-27，`b4d98dc57`）**：`AttachmentLookup.ByIDs` 已挂 `Deps.Attachments`（`feedback/api/deps.go`），`intake/intake.go` `resolveAttachments` 门禁（存在性 / 归属 / 类型 image\|video；nil fail-closed、缺失/归属/类型 `ErrInvalidRequest`），装配注入 `assembly/feedback.go` `feedbackAttachments`（`assets.Module.Resource`）；前端附件上传入口已接（A2-05，`feedbacks-pane.tsx` 文件选择器 + `account-capability-ports.ts` reserve→chunk→complete）；旧 `environment` 客户端快照无新 DTO 字段；archived/archive 明确不迁（`closed` 终态）。H-ACCOUNT-04 / H-ACCOUNT-01 已销·已关闭 | feedback + assets | 门禁已落（H-ACCOUNT-04 已销）；`environment` 字段化/附件引用计数列仍按 2026-12-26 数据库列补充许可，留待有消费方时裁决（不预建）；`register`/`probe` 未接→H-FOLLOW-18 | 已闭环（H-ACCOUNT-04 / 01 已销，`b4d98dc57`） |
| 邮件反馈公告外观 | announcements 公告 / banner / 标题分段 / 素材引用；公告图片投递端点；appearance 外观 KV / 外观素材槽位 | 公告与外观核心已闭环；公告图片投递随 assets 投递边；外观素材槽位/匿名投递未建；排除面（`logoFrameEnabled` / `brandSlug` / 多皮肤 / CanvasAppearance / updates / Live2D / AgentAvatarBundle / tldraw key）已裁定 | announcements / assets / policysettings | 公告图片投递接 assets 投递边；外观素材槽位按后续批次；排除项不复活 | 已裁定（2026-12-27 R-04 ⑦）：公告图片投递维持 D-4 URL 模型不做；其余已闭环主体 / 后续残参见 H-FOLLOW-03~05 |
| 存储资产 OSS | 平台存储配置 GET/PATCH + test + 六驱动；后台资源管理；每用户容量账本（`storagequota`）；用户自带 OSS | 核心已闭环；退款回收 seam 已接但 payment 退款状态机未落地（A5-03 → H-FOLLOW-11）。**波 1 回报补记（2026-12-27）**：① 删除 outbox 摘要 wire 无 `pending_bytes`（`assets/api/adminresources.go:250-255`，对照 `OffloadSummary.PendingBytes:243`；前端诚实投影 0：`admin-capability-ports.ts:1130,1137` → H-FOLLOW-03）；② 跨能力同形 DTO 未收敛（`assets/api/quota.go:15,30`、`resourcemanager.go:129` ↔ `storagequota/api/contract.go:73,212,223` → H-FOLLOW-05）；③ 前端手写层残留：`AssetsPolicyWire` 镜像 `capabilities/assets/policy.ts:18-25`（`recycle_bin_retention_days?: number \| null` vs 生成物 `?: number`）、`AssetsChunkState.PartSizes` 手写 seam `capabilities/assets/contracts.ts:168-180` → H-FOLLOW-04 | assets / storagequota / payment | 后续随 payment 退款状态机接线；S-01..S-08 环境项（真实 provider 联调、multipart Join、双源一致性、PG 活库、大对象流式 Put、故障注入等）另行排期；E2E 按 AGENTS 不做 | 已闭环主体 / 环境项后续；**H-FOLLOW-03 已销·已关闭（2026-12-27 裁定 B：维持不补 `pending_bytes`，不预建 wire 字段）**；H-FOLLOW-05（同形 DTO 收敛）/ H-FOLLOW-04（生成器·手写层）后续批次；**H-FOLLOW-11（A5-03 退款回收 seam）已收口（2026-12-27 波 5 槽 2，`662970656` / `2248ede41`）**：payment 两阶段退款状态机 `paid→refunding→refunded` + storage 回收 seam + admin refund 路由 `POST /payment/admin/orders/{id}/refund` + 00097 迁移三列；credits 商品退款扣回微积分缺口转 H-FOLLOW-25（billing 侧 top-up 冲正/负向入账端口）；**波 6 收口（2026-12-27，X14/X15/X16/X17，`f9626720f`/`0d7efb84b`/`6bc367980`）**：payment 端口直引提供方 api DTO（`Creditor`/`CommissionSink`/`StorageGrant`）、channel_id 走端口形参不进写体、出参列表恒 `T[]`、storagequota `DurationDays` int64 全链统一 |
| 存储资产 OSS | H-CHANNEL-23 `resources.provider/bucket/public_url` 三列 | 冻结不删；前置①消费方切 location 派生、②`storage_locations` 补可读 bucket 列、③access 签发覆盖老站直链均未全绿 | channel 专项 + assets + 集成面 | 前置全绿 + 用户二次确认后才删列；本批不动 | 冻结 / 后续 |
| 系统运维日志 | observability 性能/进程快照 | 已闭环（子集；host/disk/load/memory/Redis/build）；无后台刷新、请求触发 | observability | 无 | 已闭环 |
| 系统运维日志 | R1 缓存清理、R2 `logoFrameEnabled`、六不迁项 | 已裁定关闭不迁；`runtime_policy` 聚合键已退场，限额按 task/identity/assets/storage-quota/provider 各自 GET+PUT+reset（`policysettings` 仅 KV 底座） | — | 不建假端点、不复活；H-INTEG-07 仅清 13 个 policy 相关文件的遗留注释口径，守卫侧不动 | 关闭 / 集成清理 |
| 系统运维日志 | features / response-interception / drawing-engine 设置 | 已闭环（键 + 校验 + reader + 消费/表单） | policysettings（+ task/worker 消费） | 无 | 已闭环 |
| 系统运维日志 | call-log 列表 / 详情投影 / 媒体 / 恢复写面 / 导出 / 写链路 | 已闭环（D1/D2/D4 后前端已跟随）；`api_call_logs` 无 request/response body 列，请求/响应正文明文列不预建、不复活（2026-12-26 数据库列补充许可） | channeladmin + task / billing / assets / logicalmodel 只读端口 | 报文列不预建、不复活；其余见 §11.1 / 前端跟随 | 已闭环 / 前端跟随 |
| 系统运维日志 | diagnostics 预览 / 导出 / 客户端事件采集 | 本仓未建；account `exportDiagnostics` 回退 null、UI 计数占位；无后端路由 | 待裁决（候选新 `capability/diagnostics`，只读投影） | 先做合同裁决（Preview/Export、脱敏、元数据留存）；数据经 task/audit/channeladmin 只读端口，不落诊断表。**2026-12-26 列口径修订**：仍属未决业务范围，不得改成已裁定做；若立项，所需表 / 列按 §11.3 边界评审。 | 已裁定（2026-12-27 R-04 ⑤）：不立项（`debt-rulings-2026-12-21.md` §7） |
| 系统运维日志 | H-CHANNEL-18 分析概览 / models / users 表 / CSV（O2–O5、O8） | 同上：不建 `capability/analytics`；billing 已有部分只读口；DAU/WAU/MAU 等按 D-3 不补；旧 `model_pricings` CRUD 排除归 channeladmin/logicalmodel。**2026-12-26 列口径修订**：必要统计辅助列 / 索引可按 §11.3 新增；仍不建 analytics 包。 | billing / task / assets / identity + admin 前端 | 各 owner 只读方法落 `api/`；概览行集/聚合/CSV 留 admin model 层；上限复用 200 行/次 | 后续批次 |
| 排除面确认 | 老仓 admin agents / skills / workbench / drama / ecommerce / ark-private-assets / plugins / pose-library / prompt-templates / LibTV / inspirations / system-update | 全部命中既有排除清单（H-EXCL-01/03/04/05；老仓 `router.tsx` 对应路由已核对）；admin 下无 drama 页面目录；`ark-assets/` 随 ark-private-assets 整体排除；未发现名单外 admin 排除项 | — | 不派写面、不复活 | 不迁·排除 |

> **波 1 施工回报补记（2026-12-27）**：上表只更新受影响行的现状证据（支付计费返佣 3 行、存储资产 OSS 1 行）；波 1 回报产生的移交 / 后续批次条目统一落 `admin-handoff-2026-12-24.md` §H-FOLLOW（H-FOLLOW-01..13），跨域待裁定两条落 `open-decisions-2026-12-23.md` OD-2026-12-23-19 / OD-2026-12-23-20；与已裁定 / 排除面 / 冻结项冲突者维持原状态，不新开。

> **波 2 收口 / 接账补记（2026-12-27；提交 `c134d6576` → `df9945bf7`，账本回填 `33137fd53` + 本次勾销）**：上表受影响行已更新——支付计费返佣（D-1 已销 H-FOLLOW-10 `a8c34bc73`；D-2 已收口；int64 校验去重 OD-19/H-FOLLOW-13 已销 `a8c34bc73` + `b189c5a31`）、邮件反馈公告外观（附件门禁 H-ACCOUNT-04/H-ACCOUNT-01 已销 `b4d98dc57`）、存储资产 OSS（H-FOLLOW-03 已销维持不补；05/04/11 后续）。波 2 新冒 5 条遗留接账为 `admin-handoff-2026-12-24.md` §H-FOLLOW-14..18：**14** task 6 处内部 seam `*JSON string` 阻断于 assembly 字面量（`task/api/contract.go:276-277,475-476,529,869`；`assembly/task_agent_preparer.go:67,280`、`workbench_preflight.go:318`、`agent_billing.go:495`、`workbench_worker.go:879,902`）→ 后续带 assembly 写域的一批；**15** canvas outputs 过期仍 LWW（只事后 superseded，未硬拒绝/未提交时冻结；`canvas/write/write.go:560`、`writeback/writeback.go:135-137,169`）→ 待 canvas 域负责人裁；**16** identity `Profile.is_promoter` 前端未建模（`identity/api/profile.go:23`；前端 `Omit<ProfileWireGen,'is_promoter'>`）+ 管理面 `AdminUser*` 本地投影未进生成物 → 字段集合裁决项；**17** protocol manifest 建模裁剪（gemini-image 内联 DataURL、minimax-video 条件 ratio、veo `done` 布尔经 statusMap）→ 需扩 DSL；**18** 反馈附件前端只接 chunk 链（`register`/`probe` 未接，本流程不需要）。声明链现状：`declaration_stale.go` 共 22 条登记、14 个契约能力包 DTO（identity 14 接口 `c134d6576`、task 26 接口 `3b36a41af`）。

> **波 3 收口补记（2026-12-27；提交 `44d07a02c` → `495e11aa5`）**：A1-05 policysettings 切生成链（`44d07a02c`：8 接口，`api/contract.go` tag 与 handler 逐条一致、后端零改；前端 `contracts.ts`/`adapter.ts` 转发）；A1-06 storagequota 切生成链（`10ab79fe2`：`api/contract.go` 补 6 个 wire DTO 显式 snake_case tag，生成物 6 接口；与 assets 同形 DTO 收敛留 A1-10）；A1-08 generation 不切生成链（无 `surface/http`、无前端消费者；`CachedProfile.SpecJSON` 按 §7.3 收敛为强类型 `Spec CapabilitySpec` + store 领域层编码解码，`assembly/pg_live_s2a_test.go` 同步，`160353784`）；A1-09 agentgateway / eventbus 评估均不切生成链（非浏览器边 wire / 进程内总线；agentgateway 尝试切链暴露 `tsdeclgen` 对「wire DTO 引用被排除 seam」未 fail-closed → H-FOLLOW-20）。声明链现状：`declaration_stale.go` 共 24 条登记、16 个契约能力包 DTO（`44d07a02c` + `10ab79fe2`，`declaration_stale.go:81-82`）；不切链豁免 3 包（generation / agentgateway / eventbus，`declaration-ledger.md` §2）。A4-02 时钟注入撞 `H-EXCL-02` channel 专项写域（logicalmodel/store 8 处、channeladmin/store 5 处）→ 只登记 H-FOLLOW-19；可落项 `billing/module.go:934` 改 `m.now()`（`8924507ea`）。G50 维持 advisory（H-FOLLOW-07 评估落盘：实测 25 条命中，升硬判条件见状态列）。A4-04 已删手写 `KNOWN_TYPES`/`KnownNodeType` 改生成物派生，TS JSON import 放宽闭包联合接 H-FOLLOW-21（`859fdeeae`）；A2-03 用户详情存储页签随 `859fdeeae` 接入。

### 11.3 已裁定不重开与后续登记口径

- **已裁定不重开**：R1 缓存清理不迁、R2 `logoFrameEnabled` 不迁、R3 纯前端抽屉、R4 providercatalog 已迁、§7.2 A 全仓 `int64` microcredits、§8 排除面、`H-CHANNEL-23` 三列冻结、`H-ACCOUNT-04` 已裁定（R-03 → B）并已销·已关闭（`b4d98dc57`）、六不迁项关闭；`D-3` 活跃口径按既有补注（登录活跃台账已落，老仓业务事件「真实使用活跃」仍不补）。
- **待后续裁决（不阻塞本批；2026-12-27 拍板后口径：R-04 ① 归 channel 专项 / ⑤ 不立项 / ⑦ 维持 D-4 URL 模型不做；②③④⑥⑧ 待「归属 + 字段集合」裁决；R-05 A：D-7 维持幂等兜底 / D-5 登记债务另立设计；R-07 维持挂起）**：逻辑模型 / 渠道模型报价与公共目录投影归属与 DTO（①归 channel 专项）；`GET /admin/channels/system` 归属；商品营销字段集合（②）；全局倍率策略归属（③）；`GET /admin/references` 与 `DELETE /admin/users/:id`（⑧）；diagnostics 是否立项（⑤不立项）；mail 模板 HTML / 用途词表 / 消费日报（④）；公告图片投递边（⑦不做）；`H-CHANNEL-23` 三项前置；payment D-1 已销（`a8c34bc73`）/ D-2 已收口 / D-3 / D-4 前端派生已落、api 词表见 H-FOLLOW-02 / D-5 债务登记 / D-7 维持幂等兜底；S-01..S-08 环境项。H-FOLLOW-14..18（task 内部 seam / canvas LWW 尾巴 / identity 前端字段与管理面投影 / protocol 建模裁剪 / 反馈附件 register·probe）与波 3 新接账 H-FOLLOW-19..21（A4-02 时钟注入残余撞 channel 专项写域 / tsdeclgen seam 悬空引用 + 三包不切链豁免 / canvas `KnownNodeType` 闭包联合待 TS mirror）按 `admin-handoff-2026-12-24.md` §H-FOLLOW 状态列。（登录日志详情/source、feedback `environment`、D-5、商品营销字段、H-CHANNEL-23 前置②、H-CHANNEL-18 所需列/索引按「2026-12-26 数据库列补充许可」可新增，不再单独等列许可；字段集合与业务口径仍按对应项先裁决。）P8/B3 名称快照列、affiliate 本金快照列、商品营销字段、mail 用途/订阅、feedback environment/附件引用计数、登录日志 source/detail 等，可由此前只看「是否加列」改为按「领域模型 / 模块解耦」一并评审；已有明确裁定的排除面不自动重开。
- **本批只设计、后续批次实现**：跨 owner 概览只读端口（billing / task / assets / identity 各自 `api/`，不建 analytics 包）；邮件用途词表与订阅日报；diagnostics 合同；各前端列表筛选控件 / 存储子页签 / 登录日志详情投影。（`payment / billing / affiliate` 的 `int64` microcredits 生产侧已落，见 §7.2 状态注记与 §11.2 行；残余仅 billing `api/` 金额上限常量。）
- **本批落档 / 集成面**：D1–D5 由 L-CHANNEL-BACKEND 落代码与生成物，L-FRONTEND-FOLLOW 串行跟随；`H-INTEG-07` 已完成（13 个 policy 相关文件遗留注释口径清零并销项，守卫侧不动）；移交状态只在 `admin-handoff-2026-12-24.md` 更新，本条为索引不记状态。
- **2026-12-26 数据库列补充许可**：为运行性能与查询效率，允许在必要且有明确查询场景/收益依据时新增数据库列与索引；新增列须归唯一 owner、迁移按域前缀、SQLite/PostgreSQL 双目标验证，含默认值/回填/回滚或兼容方案，并同步契约 DTO/生成物；派生或冗余列须注明来源、更新点与一致性校验，禁止第二写者。该许可只解锁新增必要列/索引，不等于恢复老项目表结构、不复活已裁定删除/冻结/排除字段（含 H-CHANNEL-23 三列、外观排除项、call-log 请求/响应正文明文列等），也不预建无消费字段。**可用于**：D-5 对账互斥/失败态列与索引；商品营销字段列（先字段集合裁决）；登录日志详情/source 所需可索引列（R3 仍纯前端抽屉，不新增单条后端路由）；H-CHANNEL-23 前置② `storage_locations` 可读 `bucket` 列；feedback `environment` 字段化/附件引用计数列；H-CHANNEL-18 必要统计辅助列或索引（仍不建 analytics 包）。**2026-12-26 列口径修订**：后续口径已把增列理由扩展为含数据结构化 / 状态建模 / 演进 / 跨模块解耦；领域模型明确时可按下一段前瞻设计结构化列，不再以「当前无消费」一刀切否决；无 owner / 无业务语义凑数列仍禁止。
- **数据模型与模块解耦口径（2026-12-26 补充）**：增列不只为了运行性能/查询效率，也可以是为了数据结构化、体系化和未来功能演进；数据模型设计要贴近并体现不同业务模块的解耦。新增列的合法理由包括：①性能/查询效率；②领域数据结构化与状态建模；③未来功能演进扩展点；④跨模块解耦（以 ID/业务键/事件快照隔离，而非跨域 join/FK/双写）。边界：每列归唯一 owner；核心事实/状态/类别/用途/来源/版本/租约/失败信息用强类型列/命名枚举/索引，可查询字段不塞进无约束 JSON；JSON 仅用于不可查询的非核心快照且必须在领域层解析，`api/` 不出 `*JSON string`；跨域只存 ID/业务键或本域事件时刻快照，快照注明来源与语义、不当作别域当前真源；不建跨域外键、不直读别域表、不出现第二写者；派生/读模型列注明更新点与校验方式。允许在领域模型概念明确时前瞻性设计结构化列（owner/语义/迁移/DTO/演进路径清楚），不再以“当前无消费”一刀切否决；但禁止无业务语义的凑数列、宽表堆字段、复活已裁定删除/冻结/排除字段（H-CHANNEL-23 三列、call-log 正文明文列、外观排除项等）。新增列仍须：迁移按域前缀、SQLite/PostgreSQL 双目标、默认值/回填/回滚或兼容方案、DTO 读写分型与生成物同步。

## 12. 邮件域管理面收拢裁决与落地（2026-12-28）

> 对应老仓 `/admin/settings/email`、`/admin/email-logs`、`/auth/notification-settings` 与 `profile-pane` 消费日报订阅；本轮按「归属 + 字段集合」裁决并落地管理面收拢，R-04 ④ 中模板 HTML / 订阅日报仍按 §11.3「后续批次」不预建假开关。

### 12.1 归属裁决（唯一 owner，不建第二真源）

| 设置面 / 能力 | owner | 裁决与证据 |
| --- | --- | --- |
| SMTP 配置读写、测试发信、投递日志与 24h 统计、90 天清理 | `capability/mail` | 已有 `mail_config` / `email_logs`（`00054_mail.sql`、`00070_mail.sql`）、`surface/http` 四端点与 `api.Mail` 六方法；用途闭合集本轮补 `email_changed` / `consumption_report` 至 7 类（对齐旧仓 `auth/email.go:449-455`），生成物字节不变 |
| 注册邮箱域名白名单 `email_domain_whitelist` | `capability/mail`（存储仍在 `policysettings` KV） | `guard-ledger.txt` 已登记 owner=mail；后台读写从 F 组 `access` 表单并入 M 组 `mail-settings` 同页（对齐老仓 `/admin/settings/email` 第 3 节），单写入口 + revision CAS；mail 投递准入仍经装配闭包只读该键 |
| 注册/验证码门禁与限流：`sms_email_registration` / `require_email_on_register` / `verification_code_enabled` / `email_code_per_hour` / `login_ip_per_ten_minutes`、用户 `email` / `email_verified_at` / 换邮箱流程 | `capability/identity` | 语义为身份准入与凭据绑定，不是邮件投递；mail 不接管，前端不迁出 `access` / `identity-policy` / `profile` |
| 邮件模板 HTML、用户邮件订阅 `user_notification_settings`、消费日报调度 | 待立项（mail + 业务侧） | R-04 ④ 已裁定订阅日报另立项；无日报消费链路时 account 通知开关维持 disabled 外壳，不造假写回执 |
| 登录日志 `method=email`、反馈联系邮箱、订单邮箱、公告图片投递边 | 原 owner | 只读引用或已裁定不做（R-04 ⑦ 维持 D-4 URL 模型）；不并入 mail |

### 12.2 后台路由收拢

导航分组新增 `'M' admin.group.mail`（邮件服务），`ADMIN_CONFIGS` 以两个真实子路由构成邮件二级目录，取代原 `/admin/email-logs` 与 SettingsCenter 内嵌 `email`；域名准入按用户复核裁定并入邮件设置同页，布局与行为对齐老仓 `/admin/settings/email`（命令条 + 三段卡片 + 统一保存），不改后端契约：

| 前端路由（声明 id） | 承接旧页面 | 后端端点（不变） | 声明/接线要点 |
| --- | --- | --- | --- |
| `/admin/mail/settings`（`mail-settings`） | `/admin/settings/email`（含域名白名单段） | `GET/PATCH /admin/settings/email`、`POST /admin/settings/email/test`、`GET/PUT /admin/settings/email_domain_whitelist`（policysettings CAS） | 专用 `MailSettingsPanel` 渲染三段同页；`EMAIL_FIELDS` 含 `allowedDomains` textarea（`policyKey: 'email_domain_whitelist'`），密码 `kind: 'password'` 不参与 dirty、不回显；一次「保存设置」按 dirty 分轴写 `saveEmailConfig` + `savePolicySetting`，数组↔逗号映射由装配层承担，不新增 `mapperFor` key 分支 |
| `/admin/mail/logs`（`mail-logs`） | `/admin/email-logs` | `GET /admin/email-logs` | `listEmailLogs` 接查询对象（keyword/status/page/pageSize），`ConfigList` 声明式筛选条 + `last_24h` 三态计数与失败告警提示 |

### 12.3 验收与遗留

- 验收：`go build ./...`、`go test -count=1 ./capability/mail/...`、`go run ./scripts/arch --quiet`（0 findings）、前端 `bun run verify`（i18n:check 4756 keys × 2 / typecheck / 2423 pass / build / guard / size）全绿。
- 遗留：D2 测试信限流仍单实例、D4/D5 传输阶段埋点、D6 模板 HTML、D7 用户订阅与消费日报、D8 域名准入与邮件设置同页收拢已销；后端 HTTP 路径保持 `/admin/settings/email` 与 `/admin/email-logs`，不为前端目录重组另造一套端点。