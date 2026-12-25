/**
 * assets.policy 管理员策略文档合同（对齐后端 `capability/assets/api/policy.go` 与
 * `surface/http/handler.go` 的 `/assets/admin/policy*` 接线）。
 *
 * 口径：
 * - 响应统一 `{"policy": {...snake_case...}, "revision": N}`；PUT body
 *   `{"policy": {...}, "expected_revision": N}`；reset body `{"expected_revision": N}`（可空）；
 * - 五个数值叶子在校验期必须落在 `[min, max]` 内（后端 `Min*` / `Max*`），`0` 不表示缺省：
 *   越界在持久化前被拒（400 `assets.invalid_policy`），revision 过期是 409
 *   `assets.revision_conflict`，策略端口未注入是 503 `assets.unavailable`；
 * - `recycle_bin_retention_days` 是**可空**叶子（后端 `*int` + `omitempty`）：缺失 / `null`
 *   表示沿用内置默认 30 天，显式 `0` 表示「永不清理」，显式值域 `[0, 365]`；
 * - 字段元数据（wire 名 / 区间 / 默认值 / 是否可空）以 `ASSETS_POLICY_FIELDS` 为唯一真源：
 *   适配器映射、域表单校验与面板控件都从它派生，不再在框架层另写一份字段清单。
 */

/** 策略文档 wire（后端 `api.AssetsPolicy` 的 json tag 逐字对齐）。 */
export interface AssetsPolicyWire {
  transfer_timeout_seconds: number
  access_url_ttl_seconds: number
  provider_access_url_ttl_seconds: number
  non_seekable_buffer_mb: number
  error_body_kb: number
  /** 可空叶子：后端 `*int` + `omitempty`，nil 时响应里不出现该键。 */
  recycle_bin_retention_days?: number | null
}

/** 策略读 / 写 / 重置响应 wire：`{ policy, revision }`（revision 为乐观并发版本）。 */
export interface AssetsPolicyEnvelopeWire {
  policy: AssetsPolicyWire
  revision: number
}

/** 策略文档在能力包内的投影（camelCase，字段与 wire 一一对应）。 */
export interface AssetsPolicy {
  transferTimeoutSeconds: number
  accessUrlTtlSeconds: number
  providerAccessUrlTtlSeconds: number
  nonSeekableBufferMb: number
  errorBodyKb: number
  /** `null` 表示不下发该叶子（后端按默认 30 天填充）；`0` 是显式「永不清理」。 */
  recycleBinRetentionDays: number | null
}

/** 策略文档的一条叶子的 key（camelCase 投影名）。 */
export type AssetsPolicyFieldKey = keyof AssetsPolicy

/** 策略快照：文档 + 乐观并发版本（保存 / 重置按 expected_revision 做 CAS）。 */
export interface AssetsPolicySnapshot {
  policy: AssetsPolicy
  revision: number
}

/**
 * 一条叶子字段的元数据：wire 名 + 允许区间 + 内置默认值 + 是否可空。
 * `min` / `max` 对齐后端 `api.Min*` / `api.Max*` 常量；`defaultValue` 对齐 `api.Default*`，
 * 供面板提示「该叶子留空时后端填充的值」，不在前端自行套用默认值。
 * `nullable` 为真时叶子可整条缺省（`null` = 不下发），否则必须落在区间内。
 */
export interface AssetsPolicyFieldSpec {
  key: AssetsPolicyFieldKey
  wireKey: keyof AssetsPolicyWire
  min: number
  max: number
  defaultValue: number
  nullable: boolean
}

/** 策略字段清单（顺序即后端文档字段顺序，面板按此渲染）。 */
export const ASSETS_POLICY_FIELDS: readonly AssetsPolicyFieldSpec[] = [
  {
    key: 'transferTimeoutSeconds',
    wireKey: 'transfer_timeout_seconds',
    min: 10,
    max: 3600,
    defaultValue: 120,
    nullable: false,
  },
  {
    key: 'accessUrlTtlSeconds',
    wireKey: 'access_url_ttl_seconds',
    min: 60,
    max: 86400,
    defaultValue: 14400,
    nullable: false,
  },
  {
    key: 'providerAccessUrlTtlSeconds',
    wireKey: 'provider_access_url_ttl_seconds',
    min: 300,
    max: 86400,
    defaultValue: 14400,
    nullable: false,
  },
  {
    key: 'nonSeekableBufferMb',
    wireKey: 'non_seekable_buffer_mb',
    min: 1,
    max: 999,
    defaultValue: 64,
    nullable: false,
  },
  {
    key: 'errorBodyKb',
    wireKey: 'error_body_kb',
    min: 1,
    max: 1024,
    defaultValue: 1,
    nullable: false,
  },
  {
    key: 'recycleBinRetentionDays',
    wireKey: 'recycle_bin_retention_days',
    min: 0,
    max: 365,
    defaultValue: 30,
    nullable: true,
  },
]
