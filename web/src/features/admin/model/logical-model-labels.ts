/**
 * 逻辑模型：后端路由原因 / 可用性错误 token → i18n key 的唯一策略表（纯数据 / 纯函数）。
 *
 * token 来自后端 `capability/logicalmodel/api/contract.go`（RouteReason* / Availability*）；
 * 本文件只持有 admin 域自己的文案 key 映射，不构成第二份判定清单。
 * 未登记 token 由视图层原样展示（显式暴露，不猜译名、不静默隐藏）。
 */

import type { MessageKey } from '@/i18n'

const REASON_LABEL_KEYS: Readonly<Record<string, MessageKey>> = {
  route_disabled: 'admin.logicalModel.reason.routeDisabled',
  route_weight_invalid: 'admin.logicalModel.reason.routeWeightInvalid',
  channel_model_unavailable: 'admin.logicalModel.reason.channelModelUnavailable',
  channel_disabled: 'admin.logicalModel.reason.channelDisabled',
  channel_model_disabled: 'admin.logicalModel.reason.channelModelDisabled',
  group_channel_denied: 'admin.logicalModel.reason.groupChannelDenied',
  capability_spec_source_conflict: 'admin.logicalModel.reason.capabilitySpecSourceConflict',
  intent_not_covered: 'admin.logicalModel.reason.intentNotCovered',
  no_available_route: 'admin.logicalModel.reason.noAvailableRoute',
  no_published_revision: 'admin.logicalModel.reason.noPublishedRevision',
  model_disabled: 'admin.logicalModel.reason.modelDisabled',
  channel_read_failed: 'admin.logicalModel.reason.channelReadFailed',
  group_policy_unavailable: 'admin.logicalModel.reason.groupPolicyUnavailable',
  intent_not_supported: 'admin.logicalModel.reason.intentNotSupported',
}

/** 路由原因 token → 文案 key；未登记返回 undefined，视图层原样展示 token。 */
export function routeReasonLabelKey(token: string): MessageKey | undefined {
  return REASON_LABEL_KEYS[token]
}

/** 列表可用性错误 token → 文案 key；与路由原因共用同一策略表（同名 token 复用同一 key）。 */
export function availabilityReasonLabelKey(token: string): MessageKey | undefined {
  return REASON_LABEL_KEYS[token]
}

/** 后端 reason 串按逗号拆分为 token 列表（去空白、去空项）。 */
export function splitReasonTokens(reason: string): string[] {
  return reason.split(',').map((item) => item.trim()).filter((item) => item !== '')
}
