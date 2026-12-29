/**
 * creation 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/creation'`，不得深层 import。
 */

export { HomePage } from './ui/home-page'
export { CreatePage } from './ui/create-page'
export { WelcomePage } from './ui/welcome-page'

export { createUnavailableCreationPorts, UnavailablePortError } from './api/unavailable-ports'

export type { CreationPorts } from './model/ports'

export type {
  HomeAgentModelOption,
  HomeAgentModelReasoning,
  HomeAgentReasoningLevel,
  HomeAgentStartOptions,
} from './model/home-agent-model'

export type {
  CanvasHandoff,
  ConversationSummary,
  CreationMessage,
  CreationMode,
  GenerationResult,
  HistoryBucketKey,
  ModelOption,
  QuoteEstimate,
  ReferenceItem,
  ResultKind,
  SubmissionRequest,
  TemplateCategory,
  TemplateItem,
} from './model/types'

export { filterTemplates } from './model/catalog'
export {
  EMPTY_INSPIRATION_CATALOG,
  filterInspirations,
  INSPIRATION_FAVORITES_KEY,
  parseFavoriteIds,
  safeExternalUrl,
  serializeFavoriteIds,
  toggleFavoriteId,
} from './model/inspirations'
export type {
  InspirationCatalog,
  InspirationCategoryFilter,
  InspirationItem,
  InspirationPorts,
  InspirationSource,
} from './model/inspirations'
export { groupHistory, searchHistory, sortHistory } from './model/history'
export {
  canSubmitDraft,
  CREATION_MODES,
  isCreationMode,
  normalizePrompt,
  shotRailFromMessages,
  unavailableQuote,
} from './model/session'
