import type { StateCreator } from 'zustand'
import { documentFromView, emptyDocument, withReceiptRevision } from './document'
import { emptyInstallState, installBatch, installSnapshot, type InstallState } from './install'
import type {
  CanvasView,
  ChangeBatch,
  Command,
  Cursor,
  ReasonCode,
  Receipt,
} from './types'
import type { CanvasDocument } from './document'
import type { CanvasStoreState, ConflictEntry, PendingOp, SyncStatus } from './store'

/**
 * 会话切片：快照 / 订阅事件 / 回执水位 / 在途命令 / 连接状态。
 *
 * 一条不变量：**只有这三处能推进会话真源**（快照、权威事件、回执水位），
 * 其余切片（草稿、冲突、UI）只读写自己的字段，不碰 document / revision / cursor。
 */
export interface SessionSlice {
  document: CanvasDocument
  lastRevision: number
  cursor: Cursor | null
  lastBatchFinal: boolean
  gapDetected: boolean
  headMismatch: boolean
  status: SyncStatus
  error: string | null
  pending: Record<string, PendingOp>
  /** 提交失败但可重试的命令（同 OpID 重放，服务端幂等）。 */
  failedOps: Record<string, Command>

  resetSession(canvasId: string): void
  installSnapshot(view: CanvasView): void
  installChanges(batch: ChangeBatch): void
  applyReceipt(command: Command, receipt: Receipt, now: number): void
  beginPending(command: Command, now: number): void
  settlePending(opId: string): void
  failPending(opId: string, error: string): void
  clearFailedOp(opId: string): void
  setStatus(status: SyncStatus, error?: string | null): void
  setHeadMismatch(value: boolean): void
}

let conflictSeq = 0

/** 冲突 id 序号：写在这里是因为回执里的冲突也由本切片落账。 */
export function nextConflictId(): string {
  conflictSeq += 1
  return `c${conflictSeq}`
}

function receiptConflicts(
  receipt: Receipt,
  now: number,
): ConflictEntry[] {
  return receipt.conflicts.map((conflict) => {
    if (conflict.type === 'superseded') {
      return {
        id: nextConflictId(),
        kind: 'superseded' as const,
        nodeId: conflict.nodeId,
        path: conflict.path,
        serverVersion: conflict.serverVersion,
        createdAt: now,
      }
    }
    return {
      id: nextConflictId(),
      kind: 'blocked' as const,
      nodeId: conflict.nodeId,
      ...(conflict.path === undefined ? {} : { path: conflict.path }),
      reason: (conflict.reason ?? 'unknown') as ReasonCode | 'unknown',
      createdAt: now,
    }
  })
}

function installStateOf(state: CanvasStoreState): InstallState {
  return {
    document: state.document,
    lastRevision: state.lastRevision,
    cursor: state.cursor,
    lastBatchFinal: state.lastBatchFinal,
    gapDetected: state.gapDetected,
  }
}

function dirtyKeySet(drafts: Record<string, unknown>): Set<string> {
  return new Set(Object.keys(drafts))
}

export const createSessionSlice: StateCreator<CanvasStoreState, [], [], SessionSlice> = (set, get) => ({
  document: emptyDocument(''),
  lastRevision: 0,
  cursor: null,
  lastBatchFinal: false,
  gapDetected: false,
  headMismatch: false,
  status: 'loading',
  error: null,
  pending: {},
  failedOps: {},

  resetSession(canvasId) {
    const document = emptyDocument(canvasId)
    const install = emptyInstallState(document)
    set({
      document,
      lastRevision: install.lastRevision,
      cursor: null,
      lastBatchFinal: false,
      gapDetected: false,
      headMismatch: false,
      status: 'loading',
      error: null,
      pending: {},
      failedOps: {},
      drafts: {},
      serverChangedWhileDirty: {},
      conflicts: [],
      viewEdges: [],
      visualEdges: [],
      selection: [],
      selectedEdgeId: null,
    })
  },

  installSnapshot(view) {
    const state = get()
    const install = installSnapshot(installStateOf(state), view)
    const selection = state.selection.filter((id) => install.document.nodes[id] !== undefined)
    set({
      document: install.document,
      lastRevision: install.lastRevision,
      cursor: install.cursor,
      lastBatchFinal: install.lastBatchFinal,
      gapDetected: install.gapDetected,
      headMismatch: false,
      status: 'live',
      error: null,
      viewEdges: view.edges,
      selection: selection.length === state.selection.length ? state.selection : selection,
    })
  },

  installChanges(batch) {
    const state = get()
    const outcome = installBatch(
      installStateOf(state),
      batch,
      dirtyKeySet(state.drafts),
      state.document.canvasId,
    )
    if (outcome.kind === 'installed') {
      const document = outcome.state.document

      // 只在真有变更时复制对应切片，未受影响切片的引用保持不变：
      // 订阅者按切片 / 节点引用选择器比较，不会因无关事件重渲染。
      let serverChangedWhileDirty = state.serverChangedWhileDirty
      for (const key of outcome.deferred) {
        if (serverChangedWhileDirty === state.serverChangedWhileDirty) {
          serverChangedWhileDirty = { ...state.serverChangedWhileDirty }
        }
        serverChangedWhileDirty[key] = true
      }

      let drafts = state.drafts
      for (const key of outcome.touched) {
        const draft = drafts[key]
        if (!draft?.committedOpId) continue
        // 权威事件已安装该字段，且对应 op 已不在途：草稿使命结束。
        if (state.pending[draft.committedOpId]) continue
        if (drafts === state.drafts) drafts = { ...state.drafts }
        delete drafts[key]
        if (key in serverChangedWhileDirty) {
          if (serverChangedWhileDirty === state.serverChangedWhileDirty) {
            serverChangedWhileDirty = { ...state.serverChangedWhileDirty }
          }
          delete serverChangedWhileDirty[key]
        }
      }

      const viewEdges = state.viewEdges.filter(
        (edge) =>
          document.nodes[edge.from] !== undefined && document.nodes[edge.to] !== undefined,
      )
      const selection = state.selection.filter((id) => document.nodes[id] !== undefined)

      set({
        document,
        lastRevision: outcome.state.lastRevision,
        cursor: outcome.state.cursor,
        lastBatchFinal: outcome.state.lastBatchFinal,
        gapDetected: outcome.state.gapDetected,
        headMismatch: false,
        serverChangedWhileDirty,
        drafts,
        viewEdges: viewEdges.length === state.viewEdges.length ? state.viewEdges : viewEdges,
        selection: selection.length === state.selection.length ? state.selection : selection,
        status: outcome.state.gapDetected ? 'degraded' : 'live',
        error: null,
      })
      return
    }
    if (outcome.kind === 'ignored') return
    set({
      status: 'error',
      error: `${outcome.reason}: ${outcome.detail}`,
    })
  },

  applyReceipt(command, receipt, now) {
    const state = get()
    const pending = { ...state.pending }
    delete pending[command.opId]
    const nextConflicts = receiptConflicts(receipt, now)
    const document = withReceiptRevision(state.document, receipt)
    set({
      // 只推进"命令基线"（document.revision → 下一次 baseRevision），
      // **不推进安装水位**：事件是安装的唯一权威，回执若同时抬高 `lastRevision`，
      // 同 revision 的权威事件会被当成 stale 丢弃，创建出来等事件回放的节点就永远装不上。
      document,
      pending,
      conflicts: nextConflicts.length > 0 ? [...state.conflicts, ...nextConflicts] : state.conflicts,
      status: 'live',
      error: null,
    })
  },

  beginPending(command, now) {
    set((state) => {
      const failedOps = { ...state.failedOps }
      delete failedOps[command.opId]
      return {
        pending: { ...state.pending, [command.opId]: { command, startedAt: now } },
        failedOps,
      }
    })
  },

  settlePending(opId) {
    set((state) => {
      const pending = { ...state.pending }
      delete pending[opId]
      return { pending }
    })
  },

  failPending(opId, error) {
    set((state) => {
      const pending = { ...state.pending }
      const command = pending[opId]?.command
      delete pending[opId]
      const failedOps = command ? { ...state.failedOps, [opId]: command } : state.failedOps
      return { pending, failedOps, status: 'error', error }
    })
  },

  clearFailedOp(opId) {
    set((state) => {
      const failedOps = { ...state.failedOps }
      delete failedOps[opId]
      return { failedOps }
    })
  },

  setStatus(status, error = null) {
    set({ status, error })
  },

  setHeadMismatch(value) {
    set({ headMismatch: value })
  },
})