/**
 * storage-quota.policy 管理员策略文档合同（对齐后端 `capability/storagequota` 的
 * `/storage-quota/admin/policy*` 接线）。
 *
 * 口径：
 * - 响应统一 `{"policy": {...snake_case...}, "revision": N}`；PUT body
 *   `{"policy": {...}, "expected_revision": N}`；reset body `{"expected_revision": N}`（可空）；
 * - 标量叶子为容量字节 / 宽限天数；校验区间与缺省归一由后端负责，前端不套默认值、不做区间归一；
 * - `plans`（计划档位）/ `overrides`（用户覆盖）是嵌套集合，元素级形状由各自的
 *   wire / 投影合同与适配器元素映射负责（可选覆盖容量缺省不下发），不属于标量字段清单；
 * - 标量叶子元数据（wire 名）以 `STORAGE_QUOTA_POLICY_FIELDS` 为唯一真源：
 *   适配器映射从它派生，不再在框架层另写一份字段清单。
 */

/** 策略文档 wire（后端 storagequota policy DTO 的 json tag 逐字对齐）。 */
export interface StorageQuotaPolicyWire {
  default_base_bytes: number
  grace_period_days: number
  daily_upload_bytes: number
  max_upload_bytes: number
  max_user_bytes: number
  plans: StorageQuotaPolicyPlanWire[]
  overrides: StorageQuotaPolicyOverrideWire[]
}

/** 策略读 / 写 / 重置响应 wire：`{ policy, revision }`（revision 为乐观并发版本）。 */
export interface StorageQuotaPolicyEnvelopeWire {
  policy: StorageQuotaPolicyWire
  revision: number
}

/** 计划档位容量 wire（后端 `PlanCapacity`，经 `plansWire` 投影）。 */
export interface StorageQuotaPolicyPlanWire {
  plan_code: string
  base_bytes: number
}

/** 单用户容量覆盖 wire（后端 `UserCapacityOverride`；未设置的可选容量字段不下发）。 */
export interface StorageQuotaPolicyOverrideWire {
  user_id: string
  base_bytes?: number
  max_bytes?: number
}

/** 存储配额策略文档投影（字段与后端 `StorageQuotaPolicy` 对齐，字节口径原样保留）。 */
export interface StorageQuotaPolicy {
  defaultBaseBytes: number
  gracePeriodDays: number
  dailyUploadBytes: number
  maxUploadBytes: number
  maxUserBytes: number
  plans: StorageQuotaPolicyPlan[]
  overrides: StorageQuotaPolicyOverride[]
}

/** 计划档位容量投影：计划代码 → 基础容量（字节）。 */
export interface StorageQuotaPolicyPlan {
  planCode: string
  baseBytes: number
}

/** 单用户容量覆盖投影：可选容量字段为 null 表示不覆盖。 */
export interface StorageQuotaPolicyOverride {
  userId: string
  baseBytes: number | null
  maxBytes: number | null
}

/** 策略快照：文档 + 乐观并发版本 revision（保存 / 重置按 expected_revision 做 CAS）。 */
export interface StorageQuotaPolicySnapshot {
  policy: StorageQuotaPolicy
  revision: number
}

/** 策略文档标量叶子的 key（camelCase 投影名；嵌套集合 `plans` / `overrides` 不在此列）。 */
export type StorageQuotaPolicyFieldKey =
  | 'defaultBaseBytes'
  | 'gracePeriodDays'
  | 'dailyUploadBytes'
  | 'maxUploadBytes'
  | 'maxUserBytes'

/** 标量叶子对应的 wire 名（嵌套集合 `plans` / `overrides` 不在此列）。 */
export type StorageQuotaPolicyWireFieldKey =
  | 'default_base_bytes'
  | 'grace_period_days'
  | 'daily_upload_bytes'
  | 'max_upload_bytes'
  | 'max_user_bytes'

/**
 * 一条标量叶子字段的元数据：camelCase 投影名 + wire 名。
 * 区间 / 默认值归后端策略规则，前端不在此镜像；面板表单的录入单位与换算见 admin 域。
 */
export interface StorageQuotaPolicyFieldSpec {
  key: StorageQuotaPolicyFieldKey
  wireKey: StorageQuotaPolicyWireFieldKey
}

/** 策略标量字段清单（顺序即后端文档字段顺序；嵌套集合见上方元素合同）。 */
export const STORAGE_QUOTA_POLICY_FIELDS: readonly StorageQuotaPolicyFieldSpec[] = [
  { key: 'defaultBaseBytes', wireKey: 'default_base_bytes' },
  { key: 'gracePeriodDays', wireKey: 'grace_period_days' },
  { key: 'dailyUploadBytes', wireKey: 'daily_upload_bytes' },
  { key: 'maxUploadBytes', wireKey: 'max_upload_bytes' },
  { key: 'maxUserBytes', wireKey: 'max_user_bytes' },
]
