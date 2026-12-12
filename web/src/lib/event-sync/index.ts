/** 通用事件对齐模块公共出口。领域无关：不含任何业务事件名或业务类型。 */
export type {
    CatchUpState,
    CommitInput,
    CommitOutcome,
    CommitPort,
    Cursor,
    Envelope,
    EventLog,
    EventSync,
    EventSyncOptions,
    Freshness,
    InitialState,
    LocksPort,
    Page,
    ReadOptions,
    ReduceEffect,
    ReduceOutcome,
    ReduceResult,
    ResetHandler,
    ResetReason,
    ResetRequest,
    ScopeKey,
    Snapshot,
    Watermark,
} from "./contracts";
export { compareCursor, cursorFromEnvelope, isAfterCursor, mergeCursorMax, normalizeCursor } from "./cursor";
export { createEventSync, EventSyncBlockedError, EventSyncPageInconsistentError } from "./factory";
