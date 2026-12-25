import { useCallback, useEffect, useRef, useState } from 'react'
import type { MessageKey } from '@/i18n'
import type { AdminPorts } from '../model/ports'
import type { AdminPerformanceSnapshot, AdminProcessSnapshot } from '../model/types'

/** 系统性能页 Notice 描述符；文案在渲染期经 t(messageKey, params) 求值，不落译文。 */
export interface SystemPerformanceNotice {
  tone: 'warning' | 'danger'
  messageKey: MessageKey
  params?: Record<string, string>
}

type LoadStatus = 'loading' | 'ready' | 'unavailable'

export interface SystemPerformanceController {
  status: LoadStatus
  /** 完整快照；后端 503 时为 null（绝不用零值快照冒充健康）。 */
  snapshot: AdminPerformanceSnapshot | null
  /** 进程子集（含装配摘要）；完整快照不可用时仍展示这一份。 */
  process: AdminProcessSnapshot | null
  notice: SystemPerformanceNotice | null
  reload: () => void
}

/**
 * 系统性能只读面板 hook（observability 能力包）：
 *
 * - 读轴：先读完整快照；成功即整份展示；
 * - 回退：完整快照分类失败（503）时改读 `/process` 子集，页面只展示进程与装配摘要，
 *   并以 Notice 说明哪条上游不可用（携带后端 wire code），不把缺失指标画成 0；
 * - 子集也读不到 → unavailable 空态；
 * - 无写动作、无自动刷新（G37 禁轮询），只有手工 reload。
 */
export function useSystemPerformance(ports: AdminPorts): SystemPerformanceController {
  const [status, setStatus] = useState<LoadStatus>('loading')
  const [snapshot, setSnapshot] = useState<AdminPerformanceSnapshot | null>(null)
  const [process, setProcess] = useState<AdminProcessSnapshot | null>(null)
  const [notice, setNotice] = useState<SystemPerformanceNotice | null>(null)
  const aliveRef = useRef(true)

  useEffect(() => {
    // StrictMode 会挂载 → 清理 → 再挂载：每次挂载都要复位存活标记，
    // 否则首次清理置 false 后异步读轴结果全被丢弃，页面永久停在加载态。
    aliveRef.current = true
    return () => {
      aliveRef.current = false
    }
  }, [])

  const load = useCallback(async () => {
    setStatus('loading')
    setNotice(null)
    let result
    try {
      result = await ports.getSystemPerformance()
    } catch {
      result = { ok: false as const, kind: 'unknown', message: '', code: '' }
    }
    if (!aliveRef.current) return
    if (result.ok) {
      setSnapshot(result.snapshot)
      setProcess(result.snapshot)
      setStatus('ready')
      return
    }

    let subset: AdminProcessSnapshot | null
    try {
      subset = await ports.getSystemPerformanceProcess()
    } catch {
      subset = null
    }
    if (!aliveRef.current) return
    setSnapshot(null)
    if (subset === null) {
      setProcess(null)
      setStatus('unavailable')
      return
    }
    setProcess(subset)
    setStatus('ready')
    const wireCode = result.code ?? ''
    setNotice({
      tone: 'warning',
      messageKey: 'admin.systemPerformance.notice.partial',
      params: { code: wireCode !== '' ? wireCode : result.kind },
    })
  }, [ports])

  useEffect(() => {
    void load()
  }, [load])

  const reload = useCallback(() => {
    void load()
  }, [load])

  return { status, snapshot, process, notice, reload }
}
