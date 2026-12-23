import { applyChangeOps, documentFromView, type CanvasDocument } from './document'
import type { AppliedSettingNote, CanvasView, ChangeBatch, Cursor } from './types'

/**
 * 订阅安装（消费侧七条不变量，docs/gen2/canvas2/06 §4）。
 *
 * ① 跨 scope 写入被拒：由 `canvasId` 不匹配直接拒绝整批；
 * ② 不覆盖未确认的本地编辑：命中的字段进 `deferred`，由 UI 保留草稿并提示；
 * ③ 首次恢复不重复安装：`revision <= lastRevision` 的批次丢弃；
 * ④ 远端新增不被本地数组遮蔽：合并以事件为准，不存在"本地整体覆盖"路径；
 * ⑤ 通知类事件不触发全量读：`node.notice` 只记录，不触发 read；
 * ⑥ 部分应用不得确认：任一 op 失败则整批回滚、水位与游标不前进，并置错误；
 * ⑦ 同字段覆盖可观测：按 revision 单调安装，不合并、不拼接。
 */
export interface InstallState {
  document: CanvasDocument
  /** 已安装的最高 revision（水位）。 */
  lastRevision: number
  cursor: Cursor | null
  lastBatchFinal: boolean
  /** 出现 revision 跳号：增量可能不完整，UI 必须可见。 */
  gapDetected: boolean
}

export type InstallOutcome =
  | {
      kind: 'installed'
      state: InstallState
      /** 与本地未提交草稿冲突的字段（`nodeId:path`）。 */
      deferred: string[]
      touched: string[]
      /** 本批权威事件携带的切模型归一标注（仅成功安装的批次产出）。 */
      notes: AppliedSettingNote[]
    }
  | { kind: 'ignored'; reason: 'stale-revision' | 'foreign-canvas'; state: InstallState }
  | { kind: 'failed'; reason: 'unorderable' | 'apply-failed'; detail: string; state: InstallState }

export function emptyInstallState(document: CanvasDocument): InstallState {
  return {
    document,
    lastRevision: document.revision,
    cursor: null,
    lastBatchFinal: false,
    gapDetected: false,
  }
}

export function installSnapshot(state: InstallState, view: CanvasView): InstallState {
  const document = documentFromView(view)
  return {
    document,
    lastRevision: view.revision,
    cursor: state.cursor,
    lastBatchFinal: false,
    gapDetected: false,
  }
}

export function installBatch(
  state: InstallState,
  batch: ChangeBatch,
  dirtyKeys: ReadonlySet<string> = new Set(),
  canvasId?: string,
): InstallOutcome {
  if (canvasId !== undefined && state.document.canvasId !== canvasId) {
    return { kind: 'ignored', reason: 'foreign-canvas', state }
  }
  if (batch.revision === undefined) {
    // 无法定序的帧不得推进水位，也不得"尽力安装"：静默安装会让本地顺序与服务端不可对账。
    return { kind: 'failed', reason: 'unorderable', detail: 'frame missing revision', state }
  }
  if (batch.revision <= state.lastRevision) {
    return { kind: 'ignored', reason: 'stale-revision', state }
  }

  const result = applyChangeOps(state.document, batch.ops)
  if (result.failures.length > 0) {
    return {
      kind: 'failed',
      reason: 'apply-failed',
      detail: result.failures.join('; '),
      state,
    }
  }

  const deferred = result.touched.filter((key) => dirtyKeys.has(key))
  const gapDetected = state.gapDetected || batch.revision - state.lastRevision > 1
  const notes: AppliedSettingNote[] = []
  for (const op of batch.ops) {
    if (op.type !== 'node.upsert' || op.notes === undefined) continue
    for (const note of op.notes) notes.push({ nodeId: op.nodeId, note })
  }

  return {
    kind: 'installed',
    state: {
      document: result.document,
      lastRevision: batch.revision,
      cursor: batch.cursor,
      lastBatchFinal: batch.final,
      gapDetected,
    },
    deferred,
    touched: result.touched,
    notes,
  }
}
