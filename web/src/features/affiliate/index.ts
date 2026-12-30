/**
 * affiliate 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/affiliate'`。
 */

export { ReferralPage } from './ui/referral-page'
export { createUnavailableAffiliatePorts } from './api/unavailable'
export { REFERRAL_PAGE_SIZE } from './hooks/use-referral'
export { microcreditsToCredits } from './model/format'

export type { AffiliatePorts } from './model/ports'
export type {
  ReferralOverview,
  ReferralRecord,
  ReferralRecordKind,
  ReferralRecordPage,
  ReferralStats,
} from './model/types'