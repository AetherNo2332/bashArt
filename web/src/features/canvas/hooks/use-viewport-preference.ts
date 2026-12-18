import { useCallback, useMemo } from 'react'
import type { CanvasSessionPorts } from '../model/ports'
import type { ViewportState } from '../model/viewport'
import { parseViewportPreference, serializeViewportPreference } from '../model/viewport-preference'

/**
 * 视口相机本机偏好的读取/写回接线（装配层端口 → 视口 hook）。
 *
 * - 读：CanvasPage 首次挂载时按 `(accountScope, canvasId)` 取 raw → 解析；坏数据回退 null
 *   （由 use-canvas-viewport 回退默认 pose），不阻塞画布打开；
 * - 写：只在视口提交帧（手势结束 / 离散缩放 / 适配）写回，不碰每帧 live 位姿，
 *   不进 store/commands/document（设计 §3.1 澄清②）。
 */
export interface ViewportPreferenceApi {
  initial: ViewportState | null
  onCommit(pose: ViewportState): void
}

export function useViewportPreference(ports: CanvasSessionPorts, canvasId: string): ViewportPreferenceApi {
  const { accountScope, viewportPreference } = ports
  const initial = useMemo(
    () => parseViewportPreference(viewportPreference.load(accountScope, canvasId)),
    [accountScope, viewportPreference, canvasId],
  )
  const onCommit = useCallback(
    (pose: ViewportState) => {
      viewportPreference.save(accountScope, canvasId, serializeViewportPreference(pose))
    },
    [accountScope, viewportPreference, canvasId],
  )
  return useMemo(() => ({ initial, onCommit }), [initial, onCommit])
}