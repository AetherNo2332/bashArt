import { useCallback, useEffect, useRef, useState } from 'react'
import type { AdminActionResult, AdminPorts } from '../model/ports'
import type { AdminChannelModelRecord, AdminRow, LogicalModelDetailView, LogicalSimulationIntent, LogicalSimulationResult } from '../model/types'
import { channelModelFromRow } from '../model/channel-workspace'
import { parseCapabilitySpec, parseJsonObject, validateLogicalModelDraft, type LogicalModelFormDraft } from '../model/logical-model-form'

export interface LogicalDefinitionResult {
  ok: boolean
  kind: string
  message: string
  completed: string[]
  failedStep: string
  modelId: string
}

/** 分类化失败状态：kind 供 i18n 翻译主文案，message 为后端原始明细；空 message 不补空白文案。 */
export interface LogicalModelFailure { kind: string; message: string }

function failure(err: unknown): LogicalModelFailure {
  const value = err as { kind?: string; message?: string }
  return { kind: value?.kind ?? 'unknown', message: value?.message ?? '' }
}

export function useLogicalModels(ports: AdminPorts) {
  const [rows, setRows] = useState<AdminRow[]>([])
  const [channelModels, setChannelModels] = useState<AdminChannelModelRecord[]>([])
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<LogicalModelFailure | null>(null)
  const sequence = useRef(0)

  const reload = useCallback(async () => {
    const current = ++sequence.current
    setLoading(true); setError(null)
    try {
      const [models, channels] = await Promise.all([ports.listLogicalModels(), ports.listModels()])
      if (current !== sequence.current) return
      // 目录未接通（null）不是空目录：落显式 unavailable 错误态，不静默渲染空列表。
      if (models === null) {
        setError({ kind: 'unavailable', message: '' })
        return
      }
      setRows(models.rows)
      setChannelModels(channels.rows.map(channelModelFromRow))
    } catch (err) {
      if (current === sequence.current) setError(failure(err))
    } finally { if (current === sequence.current) setLoading(false) }
  }, [ports])

  useEffect(() => { void reload(); return () => { sequence.current += 1 } }, [reload])

  const run = useCallback(async (fn: () => Promise<AdminActionResult>): Promise<AdminActionResult> => {
    setBusy(true)
    try { return await fn() } finally { setBusy(false) }
  }, [])

  const toggle = useCallback(async (row: AdminRow) => run(async () => {
    const id = String(row.id)
    let detail: LogicalModelDetailView | null
    try {
      detail = await ports.getLogicalModelDetail(id)
    } catch (err) {
      // 读详情失败：分类化回执交给上层 Notice，不允许异常穿透成未处理 rejection。
      const failed = failure(err)
      return { ok: false, kind: failed.kind, message: failed.message }
    }
    if (!detail) return { ok: false, kind: 'unavailable', message: '' }
    const base = detail.model
    return ports.updateLogicalModel(id, {
      code: base.code, name: base.name, icon: base.icon, description: base.description,
      capability: base.capability, enabled: !base.enabled, sortOrder: base.sortOrder,
      pricePolicy: base.pricePolicy, billingMode: base.billingMode,
      unitPriceMicrocredits: base.unitPriceMicrocredits,
      inputTokenPriceMicrocredits: base.inputTokenPriceMicrocredits,
      outputTokenPriceMicrocredits: base.outputTokenPriceMicrocredits,
      cachedTokenPriceMicrocredits: base.cachedTokenPriceMicrocredits,
      cacheWriteTokenPriceMicrocredits: base.cacheWriteTokenPriceMicrocredits,
    })
  }), [ports, run])

  const archive = useCallback(async (id: string) => run(() => ports.archiveLogicalModel(id)), [ports, run])

  const loadDetail = useCallback(async (id: string): Promise<LogicalModelDetailView | null> => {
    try { return await ports.getLogicalModelDetail(id) } catch (err) { setError(failure(err)); return null }
  }, [ports])

  const simulate = useCallback(async (modelId: string, intent: LogicalSimulationIntent): Promise<LogicalSimulationResult> => {
    setBusy(true)
    try { return await ports.simulateLogicalModel(modelId, intent) }
    finally { setBusy(false) }
  }, [ports])

  const save = useCallback(async (id: string | null, draft: LogicalModelFormDraft): Promise<LogicalDefinitionResult> => {
    const completed: string[] = []
    const fail = (step: string, err: unknown, modelId = ''): LogicalDefinitionResult => ({ ok: false, ...failure(err), completed, failedStep: step, modelId })
    const errors = validateLogicalModelDraft(draft)
    if (errors.length > 0) return { ok: false, kind: 'invalid', message: `${errors[0]!.field}:${errors[0]!.reason}`, completed, failedStep: 'validate', modelId: id ?? '' }
    setBusy(true)
    let modelId = id ?? ''
    try {
      const previous = id ? await loadDetail(id) : null
      // 编辑既有模型时旧详情读取失败必须显式中止：不能把"读不到旧配置"当成"无旧配置"继续发布。
      if (id && !previous) {
        return { ok: false, kind: 'unavailable', message: '', completed, failedStep: 'load', modelId }
      }
      const base = {
        code: draft.code.trim(), name: draft.name.trim(), icon: draft.icon.trim(), description: draft.description.trim(),
        capability: draft.capability, enabled: draft.enabled, sortOrder: draft.sortOrder,
        pricePolicy: draft.pricePolicy, billingMode: draft.billingMode,
        unitPriceMicrocredits: draft.unitPriceMicrocredits,
        inputTokenPriceMicrocredits: draft.inputTokenPriceMicrocredits,
        outputTokenPriceMicrocredits: draft.outputTokenPriceMicrocredits,
        cachedTokenPriceMicrocredits: draft.cachedTokenPriceMicrocredits,
        cacheWriteTokenPriceMicrocredits: draft.cacheWriteTokenPriceMicrocredits,
      }
      const modelResult = await (id
        ? ports.updateLogicalModel(id, base)
        : ports.createLogicalModel({ ...base, enabled: false }))
      if (!modelResult.ok) return fail('model', modelResult, modelId)
      if (!id) modelId = modelResult.key ?? ''
      completed.push('model')

      const capabilitySpec = parseCapabilitySpec(draft.capabilitySpecJson)
      const defaultOptions = parseJsonObject(draft.defaultOptionsJson)
      const revision = await ports.publishLogicalRevision(modelId, {
        capabilitySpec: capabilitySpec as unknown,
        defaultOptions: defaultOptions ?? {},
      })
      if (!revision.ok) return fail('revision', revision, modelId)
      const revisionId = revision.key ?? ''
      completed.push('revision')

      for (const [index, route] of draft.routes.entries()) {
        const result = await ports.saveLogicalRoute({ ...route, id: undefined, logicalModelRevisionId: revisionId })
        if (!result.ok) return fail(`route.${index}`, result, modelId)
      }
      completed.push('routes')
      for (const [index, sku] of draft.priceSkus.entries()) {
        const parsedSelector = parseJsonObject(sku.selectorJson) ?? {}
        const skuFields = {
          id: sku.id, code: sku.code, name: sku.name, selectorKey: sku.selectorKey,
          selector: parsedSelector, billingMode: sku.billingMode,
          unitPriceMicrocredits: sku.unitPriceMicrocredits,
          inputTokenPriceMicrocredits: sku.inputTokenPriceMicrocredits,
          outputTokenPriceMicrocredits: sku.outputTokenPriceMicrocredits,
          cachedTokenPriceMicrocredits: sku.cachedTokenPriceMicrocredits,
          priority: sku.priority, enabled: sku.enabled,
        }
        const result = await ports.saveLogicalPriceSKU({ ...skuFields, id: undefined, logicalModelRevisionId: revisionId })
        if (!result.ok) return fail(`sku.${index}`, result, modelId)
      }
      completed.push('priceSkus')
      for (const route of previous?.routes ?? []) {
        const result = await ports.deleteLogicalRoute(route.id)
        if (!result.ok) return fail(`deleteRoute.${route.id}`, result, modelId)
      }
      for (const sku of previous?.priceSkus ?? []) {
        const result = await ports.deleteLogicalPriceSKU(sku.id)
        if (!result.ok) return fail(`deleteSku.${sku.id}`, result, modelId)
      }
      completed.push('cleanup')
      if (draft.enabled && !id) {
        const enabled = await ports.updateLogicalModel(modelId, { ...base, enabled: true })
        if (!enabled.ok) return fail('enable', enabled, modelId)
      }
      completed.push('enabled')
      await reload()
      return { ok: true, kind: '', message: '', completed, failedStep: '', modelId }
    } catch (err) { return fail('unknown', err, modelId) }
    finally { setBusy(false) }
  }, [ports, loadDetail, reload])

  return { rows, channelModels, loading, busy, error, reload, toggle, archive, loadDetail, simulate, save }
}
