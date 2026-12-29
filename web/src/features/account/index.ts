/**
 * account 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/account'`。
 */

export { SettingsPage } from './ui/settings-page'
export { createUnavailableAccountPorts } from './api/unavailable'

export type {
  AccountFeedbackPort,
  AccountPorts,
  AccountWriteResult,
  FeedbackListResult,
  FeedbackSubmitResult,
} from './model/ports'
export { microcreditsToCredits } from './model/format'
export { resolveStorageGrantStatus } from './model/storage-grant'
export { feedbackAttachmentKind } from './model/validation'
export type {
  AccountFeatureFlags,
  AccountFeedbackDraft,
  AccountPreferences,
  AccountProfile,
  AccountStorageGrantEntry,
  AccountStorageGrantStatus,
  AccountStorageUsage,
  AccountUserOSSConfig,
  AccountUserOSSDraft,
  AccountUserOSSProbe,
  AccountUserOSSSettings,
  FeedbackCategory,
  FeedbackDraft,
  FeedbackItem,
  FeedbackStatus,
  MemoryItem,
  ModelDefaultOption,
  ModelScope,
  ModelUnit,
  PromptTemplate,
  WalletBalance,
  WalletLedgerEntry,
} from './model/types'
