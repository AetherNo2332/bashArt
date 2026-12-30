# 存储容量策略裁决（2026-12-22）

> 范围：`capability/storagequota` 内的容量策略轴（基础容量 / 分组·套餐 / 用户覆盖 / 购买叠加 / 默认值与宽限配置），对应旧仓取证 `F:\Trae projects\open-ai-canvas`（只读，本仓未改旧仓）。新仓 Q8 拆分后 `assets` 不再拥有配额（见 `assets-capability-positioning-2026-12-22.md`）。
>
> **2026-12-27 口径注（X13）**：文中「`policysettings/api` 镜像 DTO 与 `storagequota/api` 字段一一对应」为历史方案，镜像 DTO 已在 `bbebd9324` 退场；不再维持任何同形 DTO，判定见 `admin-rulings-2026-12-24.md` §1 X13。

## 1. 旧仓取证（open-ai-canvas）

| 维度 | 旧仓事实 | 证据（旧仓相对路径:行） |
| --- | --- | --- |
| 有效容量公式 | `total = min(MaxUserBytes=1<<50, base + Σ生效 grants)`，基础与购买/赠送**求和叠加**，非替换优先级 | `backend/internal/app/storage_capacity.go:21,66-80` |
| 基础容量来源 | 全局单一策略字段 `runtime_policy.resource.storedFileGB`（GB，默认 20）；无 env 覆盖 | `backend/internal/platform/runtime_policy.go:80,196` |
| 分组/套餐/等级 | **无**（`UserGroup` 仅折扣/兑换/渠道/模型覆盖，无容量字段） | `backend/internal/model/models_user_group.go:26-41` |
| 用户级覆盖 | **无独立覆盖列**；`User` 模型无 quota/capacity 字段 | `backend/internal/model/models_identity.go:5-25` |
| 购买/赠送 | 同一 `user_storage_grants` 账本，`source=payment\|admin`，多笔叠加、各自到期 | `backend/internal/model/models_storage.go:7-34`；`backend/internal/repository/storage_grants.go:17-20` |
| 配置存放 | `system_settings` 表键 `runtime_policy`（ValueJSON 四块 resource/storage/task/request） | `backend/internal/platform/runtime_policy.go:15,164-169,406-424` |
| 管理面 | `GET/POST /api/admin/runtime-policy`（含 reset/self-use）；`GET /api/admin/users/:id/storage`、`POST .../storage-grants`、`POST /api/admin/storage-grants/:id/revoke` | `backend/internal/handler/admin_setting_routes.go:138-183`；`backend/internal/handler/storage_grants.go:25-75` |
| 宽限期 | **硬编码 7 天**，不可配；超额起点落 `user_storage_states.over_limit_since` | `backend/internal/app/storage_capacity.go:17-19,93-137` |
| 超限/只读两档 | 宽限期内拦上传/生成（`storage_capacity_exceeded`）；宽限结束只读守卫 403 `storage_read_only` | `backend/internal/app/upload_quota.go:58-60,135-137`；`backend/internal/handler/storage_guard.go:72-85` |
| 日预算 | `resource.dailyUploadMB` 默认 2048，UTC 自然日按 user+day 累计 | `backend/internal/platform/runtime_policy.go:79,195`；`backend/internal/repository/repository_storage_resources.go:97-114` |
| 单文件上限 | 普通上传 `resourceUploadMB` 默认 50MB；生成文件 `generatedFileMB` 默认 64MB | `backend/internal/platform/runtime_policy.go:77-78,193-194` |
| 分片会话 | TTL 90min、每用户 32 会话（硬编码） | `backend/internal/handler/resource_upload_session.go:27-28,167` |
| 用量口径 | 仅 `status=ready` 资源按 provider/endpoint/bucket/object_key 去重后 MAX(size) 求和 | `backend/internal/repository/repository_storage_resources.go:126-141` |
| 购买入账幂等 | `reference_key = payment:<provider>:<merchantOrderNo>` 唯一，重复发放返回冲突 | `backend/internal/repository/payment.go:319-327,356-376` |
| 前端 | 策略页 `runtime-policy-settings-page.tsx:24-44`；用户容量面板 `admin-user-storage-panel.tsx:12-148`；用户侧 `/api/resources/storage-usage`、`/storage-grants` | `web/src/pages/admin/settings/runtime-policy-settings-page.tsx:24-44`；`web/src/pages/admin/components/admin-user-storage-panel.tsx:12-148`；`backend/internal/handler/user_data.go:195-207`；`backend/internal/handler/storage_grants.go:12-24` |

**旧仓没有、新仓需补**：① 分组/套餐/等级容量分层（旧仓无）；② 用户级显式覆盖（旧仓无，仅有 grant 生命周期）；③ 宽限期天数可配（旧仓硬编码 7 天）；④ 策略的声明单一真源与管理员读写入口（旧仓为手写表单字段表）；⑤ 与其它配额（结构化/任务/日志数量字节）解耦——协议：新仓 `storagequota` 只守存储容量轴，其余配额不迁入本包。

## 2. 裁决（新仓）

1. **归属**：归 `capability/storagequota/policy`（storagequota 内的独立策略子包，一条能力轴「容量策略求值与唯一真源」）；不新建独立 capability，不放进 `assets`，不把策略字段并回 `storagequota/api` 常量。理由：按 §2.1「一条能力轴」——容量策略只服务存储容量这一个域内消费者（storagequota 自身求值），与「存储容量合同与唯一账本」同属一条能力轴的下游规则；独立子包（平铺 `policy/` + `internal/` + 门面）保持纯求值可单测、可单独演进；持久化键由 `policysettings` 承载（见 3），不把策略表塞回 assets。
2. **求值顺序（新仓）**：
   ```text
   base(user) = UserOverride.BaseBytes   // 若存在用户级覆盖
              else TierPlan[plan(user)].BaseBytes  // 若用户归属套餐/分组（旧仓无，新仓补）
              else Policy.DefaultBaseBytes          // 默认基础容量（来自策略，不再用 20GiB 常量兜底）
   total(user) = min(Policy.MaxUserBytes, base(user) + Σ生效 grants)
   生效 grant := revoked_at IS NULL AND starts_at <= now AND (expires_at IS NULL OR expires_at > now)
   ```
   - 旧仓求值 = `min(1<<50, 全局基础 + Σ生效 grants)`；新仓保持「基础 + 购买/赠送叠加」语义不变，只把「全局基础」升级为「默认基础（策略）→ 套餐/分组 → 用户覆盖」的解析链；策略未配置时默认值仍取现有 `DefaultBaseBytes = 20GiB`（迁移期等价）。
   - 宽限期 `GracePeriodDays` 默认 7 天，纳入策略可配；日预算 `DailyUploadBytes` 默认 20GiB、单文件上限 `MaxUploadBytes`、`MaxUserBytes` 封顶 1PiB 纳入同一策略文档（旧仓同名默认值见上表）。
   - 「用户套餐/分组」来源经注入端口 `PlanResolver func(ctx, userID) (planCode string, error)`；未注入时返回空 → 回落默认基础（不改变旧行为）。
3. **持久化与管理员入口**：
   - 策略文档为单一 JSON 值，经 `policysettings` 持久化（键 `storage.quota_policy`，类型化 API：读取（缺省返回默认策略）/保存（CAS revision+范围校验+未知字段拒绝）/重置默认），由 `assembly/` 注入 `storagequota` 的 `policy` 端口；`BaseBytes/PlanBytes` 求值只在 `storagequota/policy` 内实现，policysettings 只做存储与校验（不复制求值、不持有 20GiB 基础语义以外的第二份默认策略）。
   - 合同从 `storagequota/api` 出：`PolicyAdmin.GetPolicy / SavePolicy / ResetPolicy`、`PolicyReader`（模块内部求值 `EffectiveBase`/`EffectiveCapacity`）+ 管理员 HTTP：`GET/PUT /storage-quota/admin/policy`、`POST /storage-quota/admin/policy/reset`（管理员鉴权：未登录 401、非管理员 403），响应 masked（无 secret 字段，本身无凭证）并回显 revision；`GET /storage-quota/admin/users/{id}/storage` 的 `base_bytes/effective_bytes` 按用户策略解析结果返回。
   - 用户覆盖 / 套餐档通过 policy 文档内 `overrides[]`（`userID → baseBytes?/maxBytes?`）与 `plans[]`（`planCode → baseBytes`）表达并随 policy JSON 持久化（旧仓无此概念，新仓补最小集）。
4. **与 quota/宽限/只读的关系**：有效容量求值改读策略 `base(user)`；宽限期取策略 `gracePeriodDays`（默认 7）；超限/只读判定公式不变（`used > total` 记 `over_limit_since`；`now - over_limit_since >= grace` 即只读；回落到容量内清钟）；预约/日预算/单文件上限读策略对应字段（默认值保持现状等价）。测试必须覆盖：默认策略=旧行为；套餐覆盖基础；用户覆盖优先于套餐；购买叠加仍叠加在覆盖后的基础之上；`MaxUserBytes` 封顶；策略修改后新请求即生效（无需重启；缓存如需须在保存时失效）。
5. **遗留/债务**：旧仓 `runtime_policy` 的其它配额（结构化 256MB、任务数据 1GB、素材/画布/任务/日志数量）不迁入 storagequota，归属各自能力包另行裁决；前端策略配置页（B18c 范围）后续按本策略 API 接。

## 3. 验收锚点
- `go test ./capability/storagequota/... -count=1`（policy 纯求值、SQLite/policysettings 持久化、HTTP 管理员读写、默认等价旧行为、分组/覆盖/叠加/封顶、宽限可配）；
- `go test ./assembly/... -count=1`（注入 policy 后 `Status.EffectiveBytes` 按策略解析、`/storage-quota/admin/policy` 401/403/读写）；
- `go run ./scripts/arch --quiet` → `arch: OK (0 findings...)`。

## 4. 执行状态（2026-12-22 验收通过）
- **已落地**：`storagequota/policy`（`policy.go` + `internal/logic.go` + 窄测：默认 20GiB 等价、解析链 用户覆盖→套餐档→默认、叠加 grants 后按 `MaxUserBytes`/用户 `MaxBytes` 封顶、`GracePeriodDays` 可配 0..365 越界回落 7、校验与规范化）；`storagequota/api` 加 `StorageQuotaPolicy`/`PlanCapacity`/`UserCapacityOverride`/`PolicyAdmin`；`api/deps.go` 用 `Policy PolicyStore`（`Load/Save/Reset`）替换旧 `BaseBytes`，新增可选 `PlanResolver`（未注入时回落默认基础）；`quota`/`store` 快照与超限/清除 SQL 改按解析后的 `base(user)`/`grace` 求值；管理员 HTTP 三路由 `GET/PUT /storage-quota/admin/policy`、`POST /storage-quota/admin/policy/reset`（401 未登录 / 403 非管理员 / 400 非法 / 409 revision 冲突 / 200）。
- **持久化**：`policysettings` 新键 `storage.quota_policy`（`GetStorageQuotaPolicy/SaveStorageQuotaPolicy/ResetStorageQuotaPolicy`，复用 `system_settings` CAS + 同事务审计，未知字段拒绝）；`policysettings/api` 镜像 DTO 与 `storagequota/api` 字段一一对应，两侧互不 import。
- **装配**：`assembly/quota_policy_adapter.go` 用 `quotaPolicyStore`（实现 `storagequotaapi.PolicyStore`）在 policysettings 与 storagequota 两侧做字段一一映射 + 单行转发，`assembly/slice1.go` 已注入 `storagequota.New(Deps{..., Policy: ...})`；`assembly/quota_policy_adapter_test.go` 固定字段映射、revision 透传与 actor/expected_revision 转发。
- **验收**：`go test ./capability/storagequota/... ./capability/policysettings/... -count=1` 全绿、`go build ./...` exit 0、`go run ./scripts/arch --quiet` → `arch: OK (0 findings, no baseline, no exemptions)`。
- **遗留**：`PlanResolver` 尚无用户分组/套餐事实源，未注入（套餐档暂靠 `overrides[]` 生效）；`MaxUploadBytes` 尚未在准入层做单文件闸门（现承载于策略文档与校验）；日预算新仓默认 20GiB（对齐既有 `DailyUploadBudgetBytes`，旧仓 2048MiB 不迁）。