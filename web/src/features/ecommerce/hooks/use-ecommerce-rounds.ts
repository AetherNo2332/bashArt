import { useCallback, useEffect, useMemo, useState } from 'react'
import type { EcommercePorts } from '../model/ports'
import type { OutputFilter } from '../model/rules'
import { countOutputsByStatus, emptyOutputFilter, filterRounds } from '../model/rules'
import type { EcommerceOutput, EcommerceRound } from '../model/types'

/**
 * 作品画廊读模型：轮次列表 / 状态筛选 / 关键词经端口读取，本地持有筛选状态。
 * 后端未接入（B-04 task 能力包）时列表为空，所有产物操作 disabled。
 *
 * 动作失败不抛到视图：未接入端口返回明确错误，由 `unavailable` 状态统一标注缺口；
 * 真实链路的取消 / 重试 / 下载 / 交接由装配层注入的适配器实现。
 */
export interface EcommerceRoundsApi {
  rounds: EcommerceRound[]
  filter: OutputFilter
  setFilter: (patch: Partial<OutputFilter>) => void
  reload: () => void
  retry: (roundId: string) => void
  cancel: (roundId: string) => void
  downloadZip: (roundId: string) => void
  downloadLongImage: (roundId: string) => void
  openVideoWorkbench: (roundId: string) => void
  openAssetLibrary: () => void
  statusCounts: Record<EcommerceOutput['status'], number>
  unavailable: boolean
}

export function useEcommerceRounds(ports: EcommercePorts): EcommerceRoundsApi {
  const [rounds, setRounds] = useState<EcommerceRound[]>([])
  const [filter, setFilterState] = useState<OutputFilter>(emptyOutputFilter())

  const reload = useCallback(() => {
    if (!ports.available) return
    const controller = new AbortController()
    ports.generation
      .listRounds(controller.signal)
      .then((list) => {
        if (!controller.signal.aborted) setRounds(list)
      })
      .catch(() => {
        // 列表读失败保持上一次结果；缺口由 unavailable 状态与空态文案表达。
      })
    return () => controller.abort()
  }, [ports])

  useEffect(() => {
    const dispose = reload()
    return dispose ?? undefined
  }, [reload])

  const setFilter = useCallback((patch: Partial<OutputFilter>) => {
    setFilterState((prev) => ({ ...prev, ...patch }))
  }, [])

  const retry = useCallback(
    (roundId: string) => {
      void ports.generation.retry(roundId).then(() => reload()).catch(() => undefined)
    },
    [ports, reload],
  )

  const cancel = useCallback(
    (roundId: string) => {
      void ports.generation.cancel(roundId).then(() => reload()).catch(() => undefined)
    },
    [ports, reload],
  )

  const downloadZip = useCallback(
    (roundId: string) => {
      void ports.generation.downloadZip(roundId).catch(() => undefined)
    },
    [ports],
  )

  const downloadLongImage = useCallback(
    (roundId: string) => {
      void ports.generation.downloadLongImage(roundId).catch(() => undefined)
    },
    [ports],
  )

  const openVideoWorkbench = useCallback(
    (roundId: string) => {
      void ports.generation.openVideoWorkbench(roundId).catch(() => undefined)
    },
    [ports],
  )

  const openAssetLibrary = useCallback(() => {
    void ports.generation.openAssetLibrary().catch(() => undefined)
  }, [ports])

  const filtered = useMemo(() => filterRounds(rounds, filter), [rounds, filter])
  const statusCounts = useMemo(
    () => countOutputsByStatus(rounds.flatMap((round) => round.outputs)),
    [rounds],
  )

  return {
    rounds: filtered,
    filter,
    setFilter,
    reload,
    retry,
    cancel,
    downloadZip,
    downloadLongImage,
    openVideoWorkbench,
    openAssetLibrary,
    statusCounts,
    unavailable: !ports.available,
  }
}
