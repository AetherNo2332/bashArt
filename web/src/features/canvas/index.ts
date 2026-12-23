/**
 * canvas 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/canvas'`。
 */

export { CanvasPage } from './ui/canvas-page'
export { CanvasLibraryPage, type CanvasLibraryPageProps } from './ui/canvas-library-page'
export { createCanvasHttpTransport } from './api/http-transport'
export { createCanvasHttpLibraryPorts } from './api/canvas-library-http'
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
  CanvasDrawingEngine,
  CanvasFileSink,
  CanvasLibraryCommandPort,
  CanvasLibraryPorts,
  CanvasLibraryReadPort,
  CanvasModelCatalogPort,
  CanvasSessionPorts,
  CanvasTransport,
  CanvasViewportPreferenceStore,
  FieldDraft,
} from './model/ports'

export type {
  CanvasModelCapability,
  CanvasModelCapabilityOption,
  CanvasModelChoice,
} from './model/model-capability'

export { CanvasPortsProvider, useCanvasPorts } from './hooks/use-canvas-ports'
export { resolveDrawingEditor, type CanvasDrawingEditorKind } from './model/engine'

export type {
  CanvasNode,
  CanvasView,
  ChangeBatch,
  ChangeOp,
  Command,
  Cursor,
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
  Surface,
} from './model/types'

export { CanvasTransportError, toCursor } from './model/types'
export { isWritableField, resolveDefault, findDeclaration } from './model/field-declarations'
export { parseNodeType } from './model/document'
export { evaluateSlotBinding, type SlotBindingReason } from './model/constraint-slots'
export { evaluateFieldWrite, type FieldWriteReason } from './model/constraint-fields'