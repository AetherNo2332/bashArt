/**
 * policysettings 能力包门面：只再导出合同类型、端口轴与适配器工厂，供 `app/` 装配注入。
 *
 * 纪律（§7.12 / §7.13）：
 * - 不含 JSX / React；不 import features、app、services、shared 或其它能力包实现；
 * - 跨能力协作经 `app/` 装配注入；消费方只取本包自有类型。
 */

export * from './contracts'
export * from './ports'
export {
  ALLOW_USER_S3_SHAPE,
  POLICY_SETTING_SHAPES,
  RESPONSE_INTERCEPTION_SHAPE,
  SITE_APPEARANCE_SHAPE,
  STORAGE_SYSTEM_SHAPE,
  policyShapeToRow,
  policyShapeToValue,
  type ObjectPolicyShape,
  type PolicyShape,
  type PolicyShapeField,
  type PolicyShapeFieldKind,
  type PolicyShapeRow,
  type PolicyShapeValue,
  type ScalarBoolPolicyShape,
} from './policy'
export {
  createPolicySettingsAdapter,
  type PolicySettingsAdapter,
  type PolicySettingsAdapterDeps,
} from './adapter'
