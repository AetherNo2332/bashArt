/**
 * workbench 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/workbench'`，不得深层 import。
 */

export { WorkbenchPage, ImageWorkbenchPage, VideoWorkbenchPage } from './ui/workbench-page'

export type {
  WorkbenchActionOutcome,
  WorkbenchAssetsPort,
  WorkbenchCatalogPort,
  WorkbenchGenerationPort,
  WorkbenchNavigationPort,
  WorkbenchOutputPort,
  WorkbenchQuotePort,
  WorkbenchReferenceOutcome,
  WorkbenchReferencePort,
  WorkbenchSubmitOutcome,
} from './model/ports'

export type {
  WorkbenchFailure,
  WorkbenchFailureReason,
  WorkbenchBatchItem,
  WorkbenchBatchStatus,
  WorkbenchDraft,
  WorkbenchKind,
  WorkbenchOutput,
  WorkbenchPromptPreset,
  WorkbenchQuote,
  WorkbenchScene,
  WorkbenchSlot,
  WorkbenchSlotKind,
  WorkbenchSlotRef,
} from './model/types'
