/**
 * 渠道工作区域内标签轴：机器可读状态 / 错误 kind → i18n key 的唯一映射。
 * 单一 owner：UI 只查表，不另写 key→文案分支；文案本体在 messages/{locale}.ts。
 */

import type { MessageKey } from '@/i18n'
import type { CapabilityFilter } from './channel-workspace'

/** 工作区视图 key → 显示名 i18n key 的覆写表（文案逐字沿用既有 key）；先查此处，未命中再退回承载配置的 titleKey。 */
export const CHANNEL_WORKSPACE_VIEW_KEYS: Record<string, MessageKey> = {
  channels: 'admin.channelWorkspace.viewChannels',
  models: 'admin.channelWorkspace.viewModels',
  'logical-models': 'admin.channelWorkspace.viewLogicalModels',
}

export const CHANNEL_WORKSPACE_FAILURE_KEYS: Record<string, MessageKey> = {
  invalid: 'admin.channelWorkspace.error.invalid',
  unauthenticated: 'admin.channelWorkspace.error.unauthenticated',
  forbidden: 'admin.channelWorkspace.error.forbidden',
  not_found: 'admin.channelWorkspace.error.not_found',
  conflict: 'admin.channelWorkspace.error.conflict',
  unavailable: 'admin.channelWorkspace.error.unavailable',
  route: 'admin.channelWorkspace.error.route',
  method: 'admin.channelWorkspace.error.method',
  aborted: 'admin.channelWorkspace.error.aborted',
  network: 'admin.channelWorkspace.error.network',
  unknown: 'admin.channelWorkspace.error.unknown',
}

export const CHANNEL_CAPABILITY_LABEL_KEYS: Record<string, MessageKey> = {
  text: 'admin.channelWorkspace.capability.text',
  image: 'admin.channelWorkspace.capability.image',
  video: 'admin.channelWorkspace.capability.video',
  audio: 'admin.channelWorkspace.capability.audio',
}

export const CHANNEL_STATUS_FILTER_KEYS = {
  all: 'admin.channelWorkspace.filter.statusAll',
  enabled: 'admin.channelWorkspace.filter.statusEnabled',
  disabled: 'admin.channelWorkspace.filter.statusDisabled',
} as const

export const MODEL_STATUS_FILTER_KEYS = {
  all: 'admin.channelWorkspace.filter.statusAll',
  enabled: 'admin.channelWorkspace.filter.statusAvailable',
  disabled: 'admin.channelWorkspace.filter.statusUnavailable',
  unhealthy: 'admin.channelWorkspace.filter.statusUnhealthy',
} as const

export const CAPABILITY_FILTER_KEYS: Record<CapabilityFilter, MessageKey> = {
  all: 'admin.channelWorkspace.filter.capabilityAll',
  text: 'admin.channelWorkspace.capability.text',
  image: 'admin.channelWorkspace.capability.image',
  video: 'admin.channelWorkspace.capability.video',
  audio: 'admin.channelWorkspace.capability.audio',
}

export function failureKey(kind: string): MessageKey {
  return CHANNEL_WORKSPACE_FAILURE_KEYS[kind] ?? 'admin.channelWorkspace.error.unknown'
}

export function capabilityKey(capability: string): MessageKey | null {
  return CHANNEL_CAPABILITY_LABEL_KEYS[capability] ?? null
}
