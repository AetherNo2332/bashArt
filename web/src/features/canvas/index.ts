/**
 * canvas 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/canvas'`。
 */

export { CanvasPage } from './ui/canvas-page'
export { createCanvasHttpTransport } from './api/http-transport'

export type {
  CanvasClock,
  CanvasFileSink,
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