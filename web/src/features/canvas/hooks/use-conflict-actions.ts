import { useCallback, useRef } from 'react'
import { buildDraftExport } from '../model/draft-export'
import { FlightRef, flightKey } from '../model/flight'
import type { CanvasSessionPorts } from '../model/ports'
import { useCanvasStore } from '../model/store'
import type { FieldValue } from '../model/types'
import type { ConflictActionId } from '../model/conflicts'
import { useCanvasCommands } from './use-canvas-commands'

/**
 * 冲突三动作（每类冲突都有明确 UI 行为，禁止吞成"保存成功"）。
 * 所有动作都经 flight ref 防重复提交；二次确认在 UI 侧（ConflictBar）。
 */
export function useConflictActions(canvasId: string, ports: CanvasSessionPorts) {
  const flight = useRef(new FlightRef())
  const commands = useCanvasCommands(canvasId, ports)

  const run = useCallback(
    async (conflictId: string, action: ConflictActionId, work: () => Promise<void> | void) => {
      const key = flightKey(conflictId, action)
      if (!flight.current.tryStart(key)) return
      try {
        await work()
        useCanvasStore.getState().dismissConflict(conflictId)
      } finally {
        flight.current.finish(key)
      }
    },
    [],
  )

  const acceptServer = useCallback(
    (conflict: { id: string; nodeId: string; path?: string }) =>
      run(conflict.id, 'accept-server', () => {
        const store = useCanvasStore.getState()
        if (conflict.path) store.clearDraft(conflict.nodeId, conflict.path)
        else store.clearNodeDrafts(conflict.nodeId)
      }),
    [run],
  )

  const reread = useCallback(
    (conflict: { id: string }) =>
      run(conflict.id, 'reread', async () => {
        const view = await ports.transport.read(canvasId)
        useCanvasStore.getState().installSnapshot(view)
      }),
    [canvasId, ports, run],
  )

  const retryDraft = useCallback(
    (conflict: { id: string; nodeId: string; path?: string }) =>
      run(conflict.id, 'retry-draft', () => {
        const state = useCanvasStore.getState()
        if (conflict.path) {
          const draft = state.drafts[`${conflict.nodeId}:${conflict.path}`]
          if (draft) {
            commands.commitField(conflict.nodeId, conflict.path, draft.value)
            return
          }
          for (const [opId, command] of Object.entries(state.failedOps)) {
            if (command.fieldWrites.some((write) => write.nodeId === conflict.nodeId)) {
              commands.retryFailed(opId)
              return
            }
          }
          return
        }
        for (const [opId, command] of Object.entries(state.failedOps)) {
          if (
            command.creates.some((create) => create.type === 'text') ||
            command.deletes.includes(conflict.nodeId) ||
            command.fieldWrites.some((write) => write.nodeId === conflict.nodeId)
          ) {
            commands.retryFailed(opId)
            return
          }
        }
      }),
    [commands, run],
  )

  const forceRetry = useCallback(
    (conflict: { id: string; nodeId: string }) =>
      run(conflict.id, 'force-retry', () => {
        const state = useCanvasStore.getState()
        const values: Record<string, FieldValue> = {}
        for (const [key, draft] of Object.entries(state.drafts)) {
          if (draft.nodeId === conflict.nodeId) values[draft.path] = draft.value
        }
        if (Object.keys(values).length > 0) commands.commitFields(conflict.nodeId, values)
      }),
    [commands, run],
  )

  const exportDraft = useCallback(
    (conflict: { id: string }) =>
      run(conflict.id, 'export-draft', () => {
        const state = useCanvasStore.getState()
        const bundle = buildDraftExport({
          canvasId,
          revision: state.document.revision,
          nodes: state.document.nodes,
          drafts: state.drafts,
          conflicts: state.conflicts,
          now: ports.clock.now(),
        })
        ports.files.save(bundle.filename, bundle.content, bundle.mime)
      }),
    [canvasId, ports, run],
  )

  return { acceptServer, reread, retryDraft, forceRetry, exportDraft }
}