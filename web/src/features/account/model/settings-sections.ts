import type { AccountFeatureFlags } from './types'

/**
 * 设置分组注册表：左导航四组 + 11 个分组。
 *
 * 声明单一真源：导航分组、深链解析、门控可见性都从这份注册表派生，
 * 不在 UI 里另写一份 section → 文案 / 开关映射。
 */

export const SETTING_SECTION_IDS = [
  'profile',
  'wallet',
  'preferences',
  'models',
  'prompts',
  'agent-memory',
  'channels',
  'runninghub',
  'storage',
  'ark-assets',
  'feedbacks',
  'diagnostics',
] as const

export type SettingSectionId = (typeof SETTING_SECTION_IDS)[number]

export type SectionGroupId = 'general' | 'creation' | 'integrations' | 'support'

export interface SectionGroup {
  id: SectionGroupId
  sections: readonly SettingSectionId[]
}

export const SECTION_GROUPS: readonly SectionGroup[] = [
  { id: 'general', sections: ['profile', 'wallet', 'preferences'] },
  { id: 'creation', sections: ['models', 'prompts', 'agent-memory'] },
  { id: 'integrations', sections: ['channels', 'runninghub', 'storage', 'ark-assets'] },
  { id: 'support', sections: ['feedbacks', 'diagnostics'] },
] as const

/** 受功能开关门控的分组：开关关闭时整组入口隐藏。 */
const GATED_SECTIONS: Partial<Record<SettingSectionId, keyof AccountFeatureFlags>> = {
  wallet: 'creditsEnabled',
  channels: 'customChannelsEnabled',
  models: 'frontendModelsEnabled',
  runninghub: 'runningHubEnabled',
  'ark-assets': 'arkAssetsEnabled',
}

export function isKnownSection(value: string): value is SettingSectionId {
  return (SETTING_SECTION_IDS as readonly string[]).includes(value)
}

export function isSectionEnabled(section: SettingSectionId, flags: AccountFeatureFlags): boolean {
  const flagKey = GATED_SECTIONS[section]
  return flagKey === undefined || flags[flagKey]
}

/** 深链解析：非法 / 未启用的分组回落到 profile。 */
export function resolveSection(
  raw: string | null | undefined,
  flags: AccountFeatureFlags,
): SettingSectionId {
  if (raw !== null && raw !== undefined && isKnownSection(raw) && isSectionEnabled(raw, flags)) {
    return raw
  }
  return 'profile'
}

/** 按门控过滤后的可见分组顺序表。 */
export function visibleSections(flags: AccountFeatureFlags): SettingSectionId[] {
  return SETTING_SECTION_IDS.filter((section) => isSectionEnabled(section, flags))
}
