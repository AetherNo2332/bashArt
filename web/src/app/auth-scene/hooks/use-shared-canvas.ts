import { useCallback, useEffect, useState } from 'react'
import type { AuthPorts, SharedCanvasSummary } from '../api/ports'
import type { AuthFailure } from '../model/types'

export type SharedCanvasStatus = 'loading' | 'ready' | 'error'

export interface SharedCanvasState {
  status: SharedCanvasStatus
  share: SharedCanvasSummary | null
  error: AuthFailure | null
  reload: () => void
}

/**
 * 公开分享页数据：经端口按 token 读取只读画布摘要。
 * 分享合同与 B-01/B-02 未对齐前，unavailable 端口返回未接入结果，页面给空态占位。
 */
export function useSharedCanvas(ports: AuthPorts, token: string): SharedCanvasState {
  const [status, setStatus] = useState<SharedCanvasStatus>('loading')
  const [share, setShare] = useState<SharedCanvasSummary | null>(null)
  const [error, setError] = useState<AuthFailure | null>(null)

  const reload = useCallback(() => {
    setStatus('loading')
    ports
      .loadSharedCanvas(token)
      .then((outcome) => {
        if (outcome.ok) {
          setShare(outcome.share)
          setError(null)
          setStatus('ready')
        } else {
          setError(outcome.failure)
          setStatus('error')
        }
      })
      .catch((failure: AuthFailure) => {
        setError(failure)
        setStatus('error')
      })
  }, [ports, token])

  useEffect(() => {
    reload()
  }, [reload])

  return { status, share, error, reload }
}
