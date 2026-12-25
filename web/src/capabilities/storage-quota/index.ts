/**
 * storage-quota 能力包门面：只再导出合同类型、端口轴与适配器工厂，供 `app/` 装配注入。
 *
 * 纪律（§7.12 / §7.13）：
 * - 不含 JSX / React；不 import features、app、services、shared 或其它能力包实现；
 * - 跨能力协作经 `app/` 装配注入；消费方只取本包自有类型。
 */

export * from './contracts'
export {
  STORAGE_QUOTA_POLICY_FIELDS,
  type StorageQuotaPolicy,
  type StorageQuotaPolicyEnvelopeWire,
  type StorageQuotaPolicyFieldKey,
  type StorageQuotaPolicyFieldSpec,
  type StorageQuotaPolicyOverride,
  type StorageQuotaPolicyOverrideWire,
  type StorageQuotaPolicyPlan,
  type StorageQuotaPolicyPlanWire,
  type StorageQuotaPolicySnapshot,
  type StorageQuotaPolicyWire,
} from './policy'
export * from './ports'
export {
  createStorageQuotaAdapter,
  type StorageQuotaAdapter,
  type StorageQuotaAdapterDeps,
} from './adapter'
