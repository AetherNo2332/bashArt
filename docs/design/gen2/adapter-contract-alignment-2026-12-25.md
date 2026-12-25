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

- **现状**：DB 全部 `BIGINT`；`billing` / `affiliate` / `payment` / `task` 的 `api/` 用 `math/big.Int` 承载 microcredits；`channeladmin` / `logicalmodel` / `affiliate/bonus` 用 `int64`；`billing/store` 频繁 `big.Int`↔`int64` 互转；`assembly` 里两个重复 helper（`bigFromInt64` 8 处调用、`bigOfInt64` 4 处调用）；前端金额字段本来就是 `number`。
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

- **现状**：后端 `api/` 多个字段是 `*JSON string`（DB JSON 列的字符串原样透传到 DTO）：`channeladmin`（`models_json` / `retired_models_json` / `headers_json` / `tags_json` / `capability_config_json` / `selector_json` / `token_price_rules_json` 等）、`logicalmodel`（`legacy_model_ids_json` / `capability_spec_json` / `default_options_json` / `selector_json` / `model_overrides_json` 等）、`task`（`input_json` / `plan_json` / `capabilities_json` / `result_json`）、`generation`（`spec_json`）、`assets`（`location.go` 的 `ValueJSON`）。`policysettings` 已用 `json.RawMessage`（是对象不是字符串），是现成范式。前端 admin 表单按文本框暴露 `_json` 字符串（约 13 处）。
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

- **现状**：同一概念四套命名：`logical_models`（`00016:19-23`）用 `unit_price_microcredits` / `input_price_microcredits` / `output_price_microcredits` / `cached_price_microcredits` / `cache_write_price_microcredits`；`logical_model_price_skus`（`00016:74-77`）用 `unit_price_microcredits` / `input_token_price_microcredits` / `output_token_price_microcredits` / `cached_token_price_microcredits`；`channel_models`（`00015:44-48`）与 `billing_orders`（`00006:24-28`）用 `*_token_price_microcredits` 五件套；`logicalmodel/api/contract.go` 两套 DTO 并存（`:93-96` 短名 vs `:160-163` `*TokenPriceMicrocredits`）；前端同一份 admin adapter 里「输入价」两处两个名字（`:1309` `input_price_microcredits` vs `:1350` `input_token_price_microcredits`）。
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

### 8.5 金额 `big.Int` → `int64`（对照 §7.2）

| 项 | 形态 | 判别 | 理由与证据 | 预留 owner/里程碑 |
| --- | --- | --- | --- | --- |
| billing api `big.Int` 金额字段 | 金额字段类型 | 保留 | 本仓 `billing/api/contract.go:8,375-379,458,469`（73 处 `big.Int` 引用，§7.2 已列）；store / order / pricing / wallet / records 转换点见 §7.2 影响面。老项目模型侧即 `int64`（`credit_cost.go:8-11`）。§7.2 A：Stage 1 统一 `int64` microcredits，DB `BIGINT` 不动，删 `big.Int` 与转换 helper。 | — |
| affiliate api `big.Int`（bonus / commission / commissionlisting / credit / referral） | 金额字段类型 | 保留 | 本仓 `affiliate/api/bonus.go:49,62,83`、`commission.go:34,43,49`、`commissionlisting.go:22,24`、`credit.go:23`、`referral.go:20,46`。seam 消费中；随 §7.2 A 统一 `int64`。 | — |
| payment api `big.Int` | 金额字段类型 | 保留 | 本仓 `payment/api/contract.go:300,335,417,424,435`。seam 消费中；随 §7.2 A 统一 `int64`。 | — |
| task api `big.Int` | 金额字段类型 | 保留 | 本仓 `task/api/contract.go`（2 处）、`task/api/deps.go:60`（`RestoreCharge` 金额入参）。随 §7.2 A 统一 `int64`。 | — |

### 8.6 跨能力同形 DTO 收敛（对照 §2 证据 + §3.3）

| 项 | 形态 | 判别 | 理由与证据 | 预留 owner/里程碑 |
| --- | --- | --- | --- | --- |
| `Principal`：task / project 副本 | seam 主体副本 | 保留 | 真源 `foundation/identity/identity.go:36`。副本：`task/api/contract.go:32`（assembly seam `agentworker_execution.go:81,87,433` 消费）、`modules/project/api/contract.go:67`（`assembly/platform.go:111`、`platform_drama.go:58-60` 消费）。按 §3.3 收敛为端口直引 `identity.Principal`，Stage 1/3 落地。 | — |
| `Principal`：workbench 副本 | seam 主体副本 | 延后 | 副本 `modules/workbench/api/contract.go:29`。workbench 整体暂缓待产品形态重设计（H-EXCL-03；`todo:75`），本批不动；重设计批次再随 identity 真源收敛。 | workbench 重设计批次 |
| `QuotaStatus`：assets 副本 ↔ storagequota | 读模型镜像 | 保留 | `assets/api/quota.go:15-27` 镜像 `storagequota/api/contract.go:73-85`；assets seam 消费中。按 §3.3 端口直引 storagequota DTO，删同形副本。 | — |
| `ReserveRequest` / `Reservation`：assets ↔ storagequota | 上传预约镜像 | 保留 | `assets/api/resourcemanager.go:126-134`（`Reservation`）、`quota.go:30-34`（`ReserveRequest`）镜像 `storagequota/api/contract.go:212-227`。同上收敛。 | — |
| `ReserveRequest`：billing / task 计费 seam | 计费 seam 形状（价格快照 / `Then` 回调） | 保留 | `billing/api/contract.go:936-996`（含冻结价格快照 + `Then func(tx.Tx) error`）；`task/api/contract.go:192-217`（平摊价格事实，回调另作参数）。两形都不是纯值形状，不能并表；先按 §3.4 做字段集合裁决，再定共享中性形状，不强行合并。 | — |
| `SettleRequest` / `Order`：billing；task `Order` 投影 | 计费 seam + 读投影 | 保留 | `billing/api/contract.go:1002-1009`（`SettleRequest`）、`:848`（`Order`）；`task/api/contract.go:542-553`（task 侧订单证据投影）。task 投影端口直引 billing DTO 或裁决共享投影形状。 | — |
| `StorageGrantRequest`：payment ↔ storagequota `IssueGrantRequest` | 发放 seam 镜像 | 保留 | `payment/api/contract.go:445-456` 注释明示镜像 storagequota 发放合同；assembly seam 映射。收敛后直引 storagequota DTO。 | — |
| `CommissionRequest`：affiliate / payment | 佣金 seam 镜像 | 保留 | `affiliate/api/commission.go:30-36`；`payment/api/contract.go:432-436`。字段集合有差异（affiliate 带 `ReferrerUserID` / `CommissionBPS`）；裁决后定共享面，不先并表。 | — |
| `PlatformStorage`：policysettings runtime → assembly 两份投影 → 前端 camelCase | 三份结构（含接线侧投影） | 保留 | 源 `policysettingsapi.PlatformStorageRuntime`；assembly `PlatformStorageSnapshot`（`assembly/storage_snapshot.go:18-34`）、`PlacementDriverConfig`（`:39-55`）；前端 `policysettings/contracts.ts:117-119,140-142` + `adapter.ts:234-236,282-284,307-309`。assembly 两份是实现边接线投影（明文密钥只在接线侧，不出现在公开读模型），保留接线适配；非密事实的单一真源随 Stage 1/3 裁决，密钥形状不下沉 `foundation/`。 | — |

### 8.7 策略 / 能力字段（对照 §7.6 清单）

| 项 | 形态 | 判别 | 理由与证据 | 预留 owner/里程碑 |
| --- | --- | --- | --- | --- |
| `allow_user_s3`（policysettings 键） | 用户自带 S3 门控 | 保留 | 已接线消费：`assembly/slice1.go:837-838` → `assets/api/deps.go:403-407` → `assets/oss/oss.go:260-261`、`oss/internal/logic.go:80`；测试 `oss/oss_test.go:129`。老项目对应 `platform.AllowUserS3`（`oss.go:30`、`storage/settingsapp/write.go:74,100,111`）。已裁定做、已落地，保留既有 DTO。 | — |
| assets 调优三键 `transfer_timeout_seconds` / `error_body_kb` / `non_seekable_buffer_mb` | 驱动调优策略键 | 保留 | 已接线消费：`assembly/slice1.go:879-897` → `cmd/server/infra/storage.go:59-79` → `cmd/server/main.go:377-379`；测试 `infra/storage_tuning_test.go:31,65-72,79-80,97,131,201-202`。老项目对应 `runtime_policy.go:88,91-92,203-207,460,469,472`。已裁定做、已落地，保留。 | — |
| feedback `AttachmentLookup.ByIDs` | 未挂缝的附件读投影端口 | 延后 | 缝未接 Deps：`feedback/api/deps.go:40-46`（接口声明，`Deps` 字段 `:50-59` 不含它）；老项目反馈附件为上传链 + JSON 附件清单（`internal/feedback/service.go:20,78-85,128`），无 ByIDs 元数据读投影。裁定状态：未裁定（`todo:64,94`；设计推迟项）。fail-closed：裁定前不注入、不进公开 DTO；预留后续读投影批次。 | feedback 读投影批次（待用户裁定） |
| `runtime_policy` 遗留聚合键 | 已退场策略键 | 删除 | 生产代码零引用：后端 grep 仅余注释里的历史口径（如 `task/policy/internal/logic.go:17`、`assets/api/policy.go:15`、`provider/api/policy.go:8,14`、`identity/policy/internal/logic.go:13`）；`web/src` 零引用。键 / 类型 / 视图 / 默认 / 校验已退场（提交 `7ce653664`；守卫 G5-PS-RUNTIME-FREEZE 拦新增）。无字段 / DTO 保留。 | — |
| R2 `appearance.logoFrameEnabled` | 老站 Logo 外框开关 | 删除 | 已裁定 B 不迁（`todo:91`；rulings A0，`admin-rulings-2026-12-24.md:141`）。本仓零字段、零渲染点（grep `web/src` / 后端无 `logoFrameEnabled` / `brand-logo-frame` / `data-logo-frame-enabled`）。老项目确有该开关（`web/test/appearance-bootstrap.test.ts:59,63,68,100,107`、`styles/globals.css:1885`、`admin-ui.css:127` 起），但对齐裁决已排除，不补字段。 | — |
| R4 `providercatalog` 目录向导（浏览 / 刷新 / Key 校验 / 一键安装） | 后续能力（四端点 + 三步向导） | 延后 | 已裁定迁 B（`todo:50-56,93`；H-CHANNEL 组）。本仓已有骨架：`backend/capability/providercatalog/api/contract.go`、`assembly/providercatalog_adapters.go`、前端 `features/admin/ui/provider-catalog-wizard.tsx`（`channels-workspace.tsx:37,524`）。归 channel 专项里程碑；本批不扩字段、不预建无消费合同，新 DTO 按 §3.4 随专项出生。 | channel 专项会话 |

### 8.8 三项删列：已拍板延后冻结（2026-12-25）

以下三项与 §7.4 A 的删列建议冲突，§8 判 `延后`；**用户 2026-12-25 拍板：按建议延后冻结，本批不删列**，待下列前提满足后另裁再进 Stage 3：

1. **`resources.provider` 删列**：§7.4 A 建议删；本仓仍有 legacy 反查（`location.go:118-127`）、ByProvider 分组（`adminresources.go:161-172`、`store/sql.go:60-65`）与前端列 / 筛选（`panel.tsx:530,624,669`、`contracts.ts:294`）消费；老项目持久化并用于存储匹配（`models_project.go:44`、`oss.go:121`）。拍板点：是否先把 legacy 反查与 ByProvider / UI 切到 location 派生，再删事实列。
2. **`resources.bucket` 删列**：同上；另须先给 `storage_locations` 补可读 bucket 列（`00076_assets.sql:45-57`，bucket 当前在 `value_json` 内），否则读路径要解密快照文档。
3. **`resources.public_url` 删列**：§7.4 A 建议删；后端读路径与前端渲染零消费（仅 `admin-capability-ports.ts:722` 行映射），但老项目以 `publicUrl` 作直链兜底（`file-storage.ts:97`、`image-storage.ts:54,76`）。拍板点：确认 greenfield access 层签发 URL 已覆盖该可观察行为后再删。

### 8.9 判别补充说明

- **已清理项（非预留）**：`qiniuDefaultPresignTTL` 死常量（§7.6 #11）本仓已无引用，随 infra 批次清理，不属字段预留。
- **未在本节重复裁定的项**：§7.6 #3 `PublicAppearance`、#6 task 恢复写面（D-1）、#7 logicalmodel 分组前端 U9–U12 等已在 §7.6 表登记 owner / 里程碑，本节不重复；其 DTO 随各自里程碑按 §3.4 出生。
- **取样限制**：本节为定点 grep / 定点读，未全仓扫描；行号以 2026-12-25 工作区为准；老项目全程只读，未修改、未复制目录、未迁代码。