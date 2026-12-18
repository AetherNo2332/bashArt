/**
 * canvas 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/canvas'`。
 */

export { CanvasPage } from './ui/canvas-page'
export { CanvasLibraryPage, type CanvasLibraryPageProps } from './ui/canvas-library-page'
export { createCanvasHttpTransport } from './api/http-transport'
export { createUnavailableCanvasLibraryPorts } from './api/canvas-library-unavailable'
export { filterAndSortCanvases } from './model/library'

export type {
  CanvasCreateResult,
  CanvasLibraryFailureReason,
  CanvasLibraryQuery,
  CanvasSort,
  CanvasSummary,
  CanvasWriteResult,
} from './model/library'

export type {
  CanvasClock,
  CanvasFileSink,
  CanvasLibraryCommandPort,
  CanvasLibraryPorts,
  CanvasLibraryReadPort,
  CanvasProjectionStore,
  CanvasSessionPorts,
  CanvasTransport,
  CanvasViewportPreferenceStore,
  FieldDraft,
  VisualEdge,
} from './model/ports'

export type {
  CanvasNode,
  CanvasView,
  ChangeBatch,
  ChangeOp,
  Command,
  Cursor,
  DerivedEdge,
  FieldRecord,
  FieldValue,
  FieldWrite,
  HeadInfo,
  KnownNodeType,
  NodeCreate,
  NodeType,
  ReasonCode,
  Receipt,
  ReceiptConflict,
  RuntimeRecord,
  SettingRecord,
  Slot,
  SlotWrite,
  Surface,
} from './model/types'

export { CanvasTransportError, toCursor } from './model/types'
export { isWritableField, resolveDefault, findDeclaration } from './model/field-declarations'
export { parseNodeType } from './model/document'