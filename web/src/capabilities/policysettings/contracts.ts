/**
 * policysettings 能力包对外合同（对齐 `backend/capability/policysettings/surface/http`）。
 *
 * - 挂在根路径 `/admin/settings` 与 `/admin/settings/{key}`；
 * - PUT 请求体是策略值的原始 JSON（不包 `{ value }`）。
 */

export interface PolicySettingRecord {
  key: string
  value: unknown
  updated_by: string
  created_at: string
  updated_at: string
  revision: number
}

export interface PolicySettingStored {
  status: string
  key: string
  revision: number
}

export type PolicySettingsErrorCode =
  | 'forbidden'
  | 'method'
  | 'invalid'
  | 'conflict'
  | 'not_found'
  | 'aborted'
  | 'network'
  | 'unknown'

export interface PolicySettingsError {
  kind: PolicySettingsErrorCode
  status: number
  code: string
  message: string
}
