import { useCallback, useEffect, useMemo, useState } from 'react'
import type {
  EcommerceDeliveryPort,
  EcommerceFailure,
  EcommerceGenerationPort,
  EcommerceNavigationPort,
  EcommerceResult,
} from '../model/ports'
import type { OutputFilter } from '../model/rules'
import { countOutputsByStatus, emptyOutputFilter, filterRounds } from '../model/rules'
import type { EcommerceOutput, EcommerceRound } from '../model/types'

/**
 * 作品画廊读模型：轮次列表 / 状态筛选 / 关键词经生成端口读取，本地持有筛选状态。
 * 动作按轴拆分：重试 / 取消归生成端口；ZIP / 长图归交付端口；视频工作台 / 资产库归
 * 导航端口。动作全部返回可分类结果，不用 boolean / null 吞失败。
 *
 * 后端未接入（B-04 task 能力包）时列表为空，对应轴动作 disabled。
 */
export interface EcommerceRoundsApi {
  rounds: EcommerceRound[]
  filter: OutputFilter
  setFilter: (patch: Partial<OutputFilter>) => void
  statusCounts: Record<EcommerceOutput['status'], number>
  reload: () => void
  retry: (roundId: string) => Promise<EcommerceResult<EcommerceRound>>
  cancel: (roundId: string) => Promise<EcommerceResult<void>>
  downloadZip: (roundId: string) => Promise<EcommerceResult<void>>
  downloadLongImage: (roundId: string) => Promise<EcommerceResult<void>>
  openVideoWorkbench: (roundId: string) => Promise<EcommerceResult<void>>
  openAssetLibrary: () => Promise<EcommerceResult<void>>
  generationUnavailable: boolean
  deliveryUnavailable: boolean
  navigationUnavailable: boolean
}

const unavailableFailure: EcommerceFailure = { reason: 'unavailable' }

function unknownFailure(reason: unknown): EcommerceFailure {
  return {
    reason: 'unknown',
    message: reason instanceof Error ? reason.message : undefined,
  }
}

async function callVoid(
  action: (signal?: AbortSignal) => Promise<EcommerceResult<void>>,
): Promise<EcommerceResult<void>> {
  try {
    return await action()
  } catch (reason) {
    return { ok: false, failure: unknownFailure(reason) }
  }
}

export function useEcommerceRounds(
  generation?: EcommerceGenerationPort,
  delivery?: EcommerceDeliveryPort,
  navigation?: EcommerceNavigationPort,
): EcommerceRoundsApi {
  const [rounds, setRounds] = useState<EcommerceRound[]>([])
  const [filter, setFilterState] = useState<OutputFilter>(emptyOutputFilter())

  const reload = useCallback(() => {
    if (!generation) {
      setRounds([])
      return
    }
    const controller = new AbortController()
    generation
      .listRounds(controller.signal)
      .then((list) => {
        if (!controller.signal.aborted) setRounds(list)
      })
      .catch(() => {
        // 列表读失败保持上一次结果；缺口由 unavailable 状态与空态文案表达。
      })
    return () => controller.abort()
  }, [generation])

  useEffect(() => {
    const dispose = reload()
    return dispose ?? undefined
  }, [reload])

  const setFilter = useCallback((patch: Partial<OutputFilter>) => {
    setFilterState((prev) => ({ ...prev, ...patch }))
  }, [])

  const retry = useCallback(
    async (roundId: string): Promise<EcommerceResult<EcommerceRound>> => {
      if (!generation) return { ok: false, failure: unavailableFailure }
      try {
        const result = await generation.retry(roundId)
        if (result.ok) reload()
        return result
      } catch (reason) {
        return { ok: false, failure: unknownFailure(reason) }
      }
    },
    [generation, reload],
  )

  const cancel = useCallback(
    async (roundId: string): Promise<EcommerceResult<void>> => {
      if (!generation) return { ok: false, failure: unavailableFailure }
      const result = await callVoid((signal) => generation.cancel(roundId, signal))
      if (result.ok) reload()
      return result
    },
    [generation, reload],
  )

  const downloadZip = useCallback(
    async (roundId: string): Promise<EcommerceResult<void>> => {
      if (!delivery) return { ok: false, failure: unavailableFailure }
      return callVoid((signal) => delivery.downloadZip(roundId, signal))
    },
    [delivery],
  )

  const downloadLongImage = useCallback(
    async (roundId: string): Promise<EcommerceResult<void>> => {
      if (!delivery) return { ok: false, failure: unavailableFailure }
      return callVoid((signal) => delivery.downloadLongImage(roundId, signal))
    },
    [delivery],
  )

  const openVideoWorkbench = useCallback(
    async (roundId: string): Promise<EcommerceResult<void>> => {
      if (!navigation) return { ok: false, failure: unavailableFailure }
      return callVoid((signal) => navigation.openVideoWorkbench(roundId, signal))
    },
    [navigation],
  )

  const openAssetLibrary = useCallback(async (): Promise<EcommerceResult<void>> => {
    if (!navigation) return { ok: false, failure: unavailableFailure }
    return callVoid((signal) => navigation.openAssetLibrary(signal))
  }, [navigation])

  const filtered = useMemo(() => filterRounds(rounds, filter), [rounds, filter])
  const statusCounts = useMemo(
    () => countOutputsByStatus(rounds.flatMap((round) => round.outputs)),
    [rounds],
  )

  return {
    rounds: filtered,
    filter,
    setFilter,
    statusCounts,
    reload,
    retry,
    cancel,
    downloadZip,
    downloadLongImage,
    openVideoWorkbench,
    openAssetLibrary,
    generationUnavailable: generation === undefined,
    deliveryUnavailable: delivery === undefined,
    navigationUnavailable: navigation === undefined,
  }
}
