import { useCallback, useEffect, useMemo, useState } from 'react'
import type { WorkbenchPorts } from '../model/ports'
import type { BatchFilter } from '../model/rules'
import { emptyBatchFilter, filterBatches } from '../model/rules'
import type { WorkbenchBatchItem, WorkbenchOutput, WorkbenchSlotRef } from '../model/types'

/**
 * 批次画廊读模型：批次列表 / 状态筛选 / 关键词经端口读取，本地持有筛选状态。
 * 后端未接入（B-04 task 能力包）时列表为空，所有产物操作 disabled。
 *
 * 动作失败不抛到视图：未接入端口返回明确错误，由 `unavailable` 状态统一标注缺口；
 * 真实链路的取消 / 重试 / 下载 / 交接由装配层注入的适配器实现。
 */
export interface WorkbenchBatchesApi {
  batches: WorkbenchBatchItem[]
  filter: BatchFilter
  setFilter: (patch: Partial<BatchFilter>) => void
  reload: () => void
  retry: (batchId: string) => void
  cancel: (batchId: string) => void
  download: (output: WorkbenchOutput) => void
  useAsReference: (output: WorkbenchOutput) => Promise<WorkbenchSlotRef | null>
  makeVideo: (output: WorkbenchOutput) => void
  unavailable: boolean
}

export function useWorkbenchBatches(ports: WorkbenchPorts): WorkbenchBatchesApi {
  const [batches, setBatches] = useState<WorkbenchBatchItem[]>([])
  const [filter, setFilterState] = useState<BatchFilter>(emptyBatchFilter())

  const reload = useCallback(() => {
    if (!ports.available) return
    const controller = new AbortController()
    ports.generation
      .listBatches(controller.signal)
      .then((list) => {
        if (!controller.signal.aborted) setBatches(list)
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

  const setFilter = useCallback((patch: Partial<BatchFilter>) => {
    setFilterState((prev) => ({ ...prev, ...patch }))
  }, [])

  const retry = useCallback(
    (batchId: string) => {
      void ports.generation.retry(batchId).then(() => reload()).catch(() => undefined)
    },
    [ports, reload],
  )

  const cancel = useCallback(
    (batchId: string) => {
      void ports.generation.cancel(batchId).then(() => reload()).catch(() => undefined)
    },
    [ports, reload],
  )

  const download = useCallback(
    (output: WorkbenchOutput) => {
      void ports.generation.downloadOutput(output).catch(() => undefined)
    },
    [ports],
  )

  const useAsReference = useCallback(
    async (output: WorkbenchOutput): Promise<WorkbenchSlotRef | null> => {
      try {
        return await ports.generation.useAsReference(output)
      } catch {
        return null
      }
    },
    [ports],
  )

  const makeVideo = useCallback(
    (output: WorkbenchOutput) => {
      void ports.generation.makeVideo(output).catch(() => undefined)
    },
    [ports],
  )

  const filtered = useMemo(() => filterBatches(batches, filter), [batches, filter])

  return {
    batches: filtered,
    filter,
    setFilter,
    reload,
    retry,
    cancel,
    download,
    useAsReference,
    makeVideo,
    unavailable: !ports.available,
  }
}
