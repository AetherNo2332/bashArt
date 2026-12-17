import { useCallback, useEffect, useMemo, useState } from 'react'
import type {
  WorkbenchActionOutcome,
  WorkbenchGenerationPort,
  WorkbenchNavigationPort,
  WorkbenchOutputPort,
  WorkbenchReferenceOutcome,
  WorkbenchReferencePort,
  WorkbenchSubmitOutcome,
} from '../model/ports'
import type { BatchFilter } from '../model/rules'
import { classifyPortFailure, emptyBatchFilter, filterBatches } from '../model/rules'
import type {
  WorkbenchBatchItem,
  WorkbenchDraft,
  WorkbenchFailure,
  WorkbenchOutput,
} from '../model/types'

/**
 * 批次画廊读模型：批次列表 / 状态筛选 / 关键词经端口读取，本地持有筛选状态。
 * 各写动作（提交 / 重试 / 取消 / 下载 / 转参考图 / 跨域动作）返回判别联合结果，
 * 不用 boolean / null 吞掉失败；未接入轴返回 `unavailable` 分类失败。
 *
 * 后端未接入（B-04 task 能力包）时列表为空；真实链路的取消 / 重试 / 下载 /
 * 交接由装配层注入的适配器实现。
 */
export interface WorkbenchBatchesApi {
  batches: WorkbenchBatchItem[]
  filter: BatchFilter
  setFilter: (patch: Partial<BatchFilter>) => void
  reload: () => void
  submit: (draft: WorkbenchDraft) => Promise<WorkbenchSubmitOutcome>
  retry: (batchId: string) => Promise<WorkbenchActionOutcome>
  cancel: (batchId: string) => Promise<WorkbenchActionOutcome>
  download: (output: WorkbenchOutput) => Promise<WorkbenchActionOutcome>
  useAsReference: (output: WorkbenchOutput) => Promise<WorkbenchReferenceOutcome>
  makeVideo: (output: WorkbenchOutput) => Promise<WorkbenchActionOutcome>
  generationAvailable: boolean
  outputAvailable: boolean
  referenceAvailable: boolean
  navigationAvailable: boolean
}

function unavailableFailure(): WorkbenchFailure {
  return { reason: 'unavailable', message: null }
}

export function useWorkbenchBatches(ports: {
  generation?: WorkbenchGenerationPort
  output?: WorkbenchOutputPort
  reference?: WorkbenchReferencePort
  navigation?: WorkbenchNavigationPort
}): WorkbenchBatchesApi {
  const generation = ports.generation
  const output = ports.output
  const reference = ports.reference
  const navigation = ports.navigation

  const [batches, setBatches] = useState<WorkbenchBatchItem[]>([])
  const [filter, setFilterState] = useState<BatchFilter>(emptyBatchFilter())

  const reload = useCallback(() => {
    if (!generation) return
    const controller = new AbortController()
    generation
      .listBatches(controller.signal)
      .then((list) => {
        if (!controller.signal.aborted) setBatches(list)
      })
      .catch(() => {
        // 列表读失败保持上一次结果；缺口由 available 状态与空态文案表达。
      })
    return () => controller.abort()
  }, [generation])

  useEffect(() => {
    const dispose = reload()
    return dispose ?? undefined
  }, [reload])

  const setFilter = useCallback((patch: Partial<BatchFilter>) => {
    setFilterState((prev) => ({ ...prev, ...patch }))
  }, [])

  const submit = useCallback(
    async (draft: WorkbenchDraft): Promise<WorkbenchSubmitOutcome> => {
      if (!generation) return { ok: false, failure: unavailableFailure() }
      try {
        return await generation.submit(draft)
      } catch (reason: unknown) {
        return { ok: false, failure: classifyPortFailure(reason) }
      }
    },
    [generation],
  )

  const retry = useCallback(
    async (batchId: string): Promise<WorkbenchActionOutcome> => {
      if (!generation) return { ok: false, failure: unavailableFailure() }
      let outcome: WorkbenchActionOutcome
      try {
        outcome = await generation.retry(batchId)
      } catch (reason: unknown) {
        outcome = { ok: false, failure: classifyPortFailure(reason) }
      }
      if (outcome.ok) reload()
      return outcome
    },
    [generation, reload],
  )

  const cancel = useCallback(
    async (batchId: string): Promise<WorkbenchActionOutcome> => {
      if (!generation) return { ok: false, failure: unavailableFailure() }
      let outcome: WorkbenchActionOutcome
      try {
        outcome = await generation.cancel(batchId)
      } catch (reason: unknown) {
        outcome = { ok: false, failure: classifyPortFailure(reason) }
      }
      if (outcome.ok) reload()
      return outcome
    },
    [generation, reload],
  )

  const download = useCallback(
    async (out: WorkbenchOutput): Promise<WorkbenchActionOutcome> => {
      if (!output) return { ok: false, failure: unavailableFailure() }
      try {
        return await output.downloadOutput(out)
      } catch (reason: unknown) {
        return { ok: false, failure: classifyPortFailure(reason) }
      }
    },
    [output],
  )

  const useAsReference = useCallback(
    async (out: WorkbenchOutput): Promise<WorkbenchReferenceOutcome> => {
      if (!reference) return { ok: false, failure: unavailableFailure() }
      try {
        return await reference.useAsReference(out)
      } catch (reason: unknown) {
        return { ok: false, failure: classifyPortFailure(reason) }
      }
    },
    [reference],
  )

  const makeVideo = useCallback(
    async (out: WorkbenchOutput): Promise<WorkbenchActionOutcome> => {
      if (!navigation) return { ok: false, failure: unavailableFailure() }
      try {
        return await navigation.makeVideo(out)
      } catch (reason: unknown) {
        return { ok: false, failure: classifyPortFailure(reason) }
      }
    },
    [navigation],
  )

  const filtered = useMemo(() => filterBatches(batches, filter), [batches, filter])

  return {
    batches: filtered,
    filter,
    setFilter,
    reload,
    submit,
    retry,
    cancel,
    download,
    useAsReference,
    makeVideo,
    generationAvailable: generation !== undefined,
    outputAvailable: output !== undefined,
    referenceAvailable: reference !== undefined,
    navigationAvailable: navigation !== undefined,
  }
}
