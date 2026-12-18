import { useCallback, useEffect, useState } from 'react'
import { mapTransportError } from '../api/http-transport'
import type { CanvasSessionPorts } from '../model/ports'
import { loadVisualEdges } from '../model/projection'
import { useCanvasStore } from '../model/store'

/**
 * 会话装配：读快照 → 核对 head → 按游标订阅变更。
 * 事件是安装的唯一权威；回执只推进水位。
 */
export function useCanvasSession(
  canvasId: string,
  ports: CanvasSessionPorts,
): { retry: () => void } {
  const [attempt, setAttempt] = useState(0)
  const retry = useCallback(() => setAttempt((value) => value + 1), [])

  useEffect(() => {
    const store = useCanvasStore
    store.getState().resetSession(canvasId)
    const controller = new AbortController()

    void (async () => {
      try {
        const [view, head] = await Promise.all([
          ports.transport.read(canvasId, controller.signal),
          ports.transport.head(canvasId, controller.signal).catch(() => null),
        ])
        if (controller.signal.aborted) return
        store.getState().installSnapshot(view)
        // 零事件 ≠ 已追平：head 高于快照时必须显式标记，靠后续权威事件追平。
        if (head !== null && head.revision > view.revision) {
          store.getState().setHeadMismatch(true)
        }

        for await (const batch of ports.transport.changes(
          canvasId,
          store.getState().cursor,
          controller.signal,
        )) {
          if (controller.signal.aborted) break
          store.getState().installChanges(batch)
        }
        if (!controller.signal.aborted) {
          store.getState().setStatus('error', 'change stream ended')
        }
      } catch (error) {
        if (controller.signal.aborted) return
        store.getState().setStatus('error', mapTransportError(error).message)
      }
    })()

    return () => controller.abort()
  }, [canvasId, ports, attempt])

  useEffect(() => {
    let alive = true
    void loadVisualEdges(ports.projection, ports.accountScope, canvasId)
      .then((edges) => {
        if (alive) useCanvasStore.getState().setVisualEdges(edges)
      })
      .catch(() => {
        // 视觉边是本地投影，读失败不影响画布主链路。
      })
    return () => {
      alive = false
    }
  }, [canvasId, ports])

  return { retry }
}