/**
 * ecommerce 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/ecommerce'`，不得深层 import。
 */

export { EcommercePage } from './ui/ecommerce-page'
export type { EcommercePageProps } from './ui/ecommerce-page'

export { createUnavailableEcommercePorts, UnavailablePortError } from './api/unavailable-ports'

export type { EcommercePorts } from './model/ports'

export type {
  EcommerceCreativeOptions,
  EcommerceDraft,
  EcommerceDirection,
  EcommerceOutput,
  EcommerceOutputStatus,
  EcommercePlatformOption,
  EcommerceProjectSummary,
  EcommerceQuote,
  EcommerceReferenceItem,
  EcommerceReferenceMethod,
  EcommerceReferenceRef,
  EcommerceReferenceRole,
  EcommerceRound,
  EcommerceSceneOption,
  EcommerceReviewItem,
  EcommerceUrlParams,
} from './model/types'

export type { DraftIssue, OutputFilter, SummaryRow, SummaryRowId } from './model/rules'
