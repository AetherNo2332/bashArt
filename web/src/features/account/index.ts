/**
 * account 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/account'`。
 */

export { SettingsPage } from './ui/settings-page'
export { ReferralPage } from './ui/referral-page'
export { createUnavailableAccountPorts } from './api/unavailable'

export type { AccountPorts } from './model/ports'
export type {
  AccountFeatureFlags,
  AccountPreferences,
  AccountProfile,
  FeedbackItem,
  FeedbackStatus,
  MemoryItem,
  ModelDefaultOption,
  ModelScope,
  ModelUnit,
  PromptTemplate,
  ReferralOverview,
  ReferralRecord,
  ReferralRecordKind,
  ReferralRecordPage,
} from './model/types'
