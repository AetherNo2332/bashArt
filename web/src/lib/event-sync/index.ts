/** 通用事件对齐模块公共出口。领域无关：不含任何业务事件名或业务类型。 */
export type {
    CatchUpState,
    Cursor,
    Envelope,
    EventLog,
    EventSync,
    EventSyncOptions,
    Freshness,
    Page,
    ReadOptions,
    ReduceResult,
    ScopeKey,
    Snapshot,
    Watermark,
} from "./contracts";
export {
    compareCursor,
    cursorFromEnvelope,
    isAfterCursor,
    mergeCursorMax,
    normalizeCursor,
} from "./cursor";
export { createEventSync } from "./factory";
