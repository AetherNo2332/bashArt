/**
 * identity.policy 管理员策略文档合同（对齐后端 `capability/identity` 的
 * `/identity/admin/policy*` 接线）。
 *
 * 口径：
 * - 响应统一 `{"policy": {...snake_case...}, "revision": N}`；PUT body
 *   `{"policy": {...}, "expected_revision": N}`；reset body `{"expected_revision": N}`（可空）；
 * - 每个叶子都是整数，`0` 表示缺省：后端在校验通过后按内置默认值归一化，
 *   越界 / 负数在持久化前被拒（400 `identity.invalid`），revision 过期是 409；
 * - 字段元数据（wire 名 / 区间 / 默认值）以 `IDENTITY_POLICY_FIELDS` 为唯一真源：
 *   适配器映射、域表单校验与面板控件都从它派生，不再在框架层另写一份字段清单。
 */

/** 策略文档 wire（后端 identity policy DTO 的 json tag 逐字对齐）。 */
export interface IdentityPolicyWire {
  register_per_hour: number
  email_code_per_hour: number
  login_ip_per_ten_minutes: number
  login_account_per_ten_minutes: number
}

/** 策略读 / 写 / 重置响应 wire：`{ policy, revision }`（revision 为乐观并发版本）。 */
export interface IdentityPolicyEnvelopeWire {
  policy: IdentityPolicyWire
  revision: number
}

/** 策略文档在能力包内的投影（camelCase，字段与 wire 一一对应）。 */
export interface IdentityPolicy {
  registerPerHour: number
  emailCodePerHour: number
  loginIpPerTenMinutes: number
  loginAccountPerTenMinutes: number
}

/** 策略文档的一条叶子的 key（camelCase 投影名）。 */
export type IdentityPolicyFieldKey = keyof IdentityPolicy

/** 策略快照：文档 + 乐观并发版本（保存 / 重置按 expected_revision 做 CAS）。 */
export interface IdentityPolicySnapshot {
  policy: IdentityPolicy
  revision: number
}

/**
 * 一条叶子字段的元数据：wire 名 + 允许区间 + 内置默认值。
 * `min` / `max` 对齐后端区间常量；`defaultValue` 对齐后端内置默认值，
 * 供面板提示「0 表示缺省时后端填充的值」，不在前端自行套用默认值。
 */
export interface IdentityPolicyFieldSpec {
  key: IdentityPolicyFieldKey
  wireKey: keyof IdentityPolicyWire
  min: number
  max: number
  defaultValue: number
}

/** 策略字段清单（顺序即后端文档字段顺序，面板按此渲染）。 */
export const IDENTITY_POLICY_FIELDS: readonly IdentityPolicyFieldSpec[] = [
  { key: 'registerPerHour', wireKey: 'register_per_hour', min: 1, max: 999999, defaultValue: 30 },
  { key: 'emailCodePerHour', wireKey: 'email_code_per_hour', min: 1, max: 999999, defaultValue: 60 },
  {
    key: 'loginIpPerTenMinutes',
    wireKey: 'login_ip_per_ten_minutes',
    min: 1,
    max: 999999,
    defaultValue: 50,
  },
  {
    key: 'loginAccountPerTenMinutes',
    wireKey: 'login_account_per_ten_minutes',
    min: 1,
    max: 999999,
    defaultValue: 10,
  },
]
