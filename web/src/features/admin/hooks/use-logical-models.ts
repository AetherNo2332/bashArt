import { useCallback, useEffect, useRef, useState } from 'react'
import type { AdminActionResult, AdminPorts } from '../model/ports'
import type { AdminChannelModelRecord, AdminRow, LogicalModelDetailView, LogicalSimulationIntent, LogicalSimulationResult } from '../model/types'
import { channelModelFromRow } from '../model/channel-workspace'
import { validateLogicalModelDraft, type LogicalModelFormDraft } from '../model/logical-model-form'
import { capabilitySpecFromJson } from '../model/logical-capability-view'
import type { CapabilitySpec } from '../model/capability-specs'

export interface LogicalDefinitionResult {
  ok: boolean
  kind: string
  message: string
  completed: string[]
  failedStep: string
  modelId: string
}

function failure(err: unknown): { kind: string; message: string } {
  const value = err as { kind?: string; message?: string }
  return { kind: value?.kind ?? 'unknown', message: value?.message ?? '' }
}

export function useLogicalModels(ports: AdminPorts) {
  const [rows, setRows] = useState<AdminRow[]>([])
  const [channelModels, setChannelModels] = useState<AdminChannelModelRecord[]>([])
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const sequence = useRef(0)

  const reload = useCallback(async () => {
    const current = ++sequence.current
    setLoading(true); setError('')
    try {
      const [models, channels] = await Promise.all([ports.listLogicalModels(), ports.listModels()])
      if (current !== sequence.current) return
      setRows(models?.rows ?? [])
      setChannelModels(channels.rows.map(channelModelFromRow))
    } catch (err) {
      if (current === sequence.current) setError(failure(err).message)
    } finally { if (current === sequence.current) setLoading(false) }
  }, [ports])

  useEffect(() => { void reload(); return () => { sequence.current += 1 } }, [reload])

  const run = useCallback(async (fn: () => Promise<AdminActionResult>): Promise<AdminActionResult> => {
    setBusy(true)
    try { return await fn() } finally { setBusy(false) }
  }, [])

  const toggle = useCallback(async (row: AdminRow) => run(async () => {
    const id = String(row.id)
    const detail = await ports.getLogicalModelDetail(id)
    if (!detail) return { ok: false, kind: 'unavailable', message: '' }
    const base = detail.model
    return ports.updateLogicalModel(id, {
      code: base.code, name: base.name, icon: base.icon, description: base.description,
      capability: base.capability, enabled: !base.enabled, sortOrder: base.sortOrder,
      pricePolicy: base.pricePolicy, billingMode: base.billingMode,
      unitPriceMicrocredits: base.unitPriceMicrocredits, inputPriceMicrocredits: base.inputPriceMicrocredits,
      outputPriceMicrocredits: base.outputPriceMicrocredits, cachedPriceMicrocredits: base.cachedPriceMicrocredits,
      cacheWritePriceMicrocredits: base.cacheWritePriceMicrocredits,
    })
  }), [ports, run])

  const archive = useCallback(async (id: string) => run(() => ports.archiveLogicalModel(id)), [ports, run])

  const loadDetail = useCallback(async (id: string): Promise<LogicalModelDetailView | null> => {
    try { return await ports.getLogicalModelDetail(id) } catch (err) { setError(failure(err).message); return null }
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
      const base = {
        code: draft.code.trim(), name: draft.name.trim(), icon: draft.icon.trim(), description: draft.description.trim(),
        capability: draft.capability, enabled: draft.enabled, sortOrder: draft.sortOrder,
        pricePolicy: draft.pricePolicy, billingMode: draft.billingMode,
        unitPriceMicrocredits: draft.unitPriceMicrocredits, inputPriceMicrocredits: draft.inputPriceMicrocredits,
        outputPriceMicrocredits: draft.outputPriceMicrocredits, cachedPriceMicrocredits: draft.cachedPriceMicrocredits,
        cacheWritePriceMicrocredits: draft.cacheWritePriceMicrocredits,
      }
      const modelResult = await (id
        ? ports.updateLogicalModel(id, base)
        : ports.createLogicalModel({ ...base, enabled: false }))
      if (!modelResult.ok) return fail('model', modelResult, modelId)
      if (!id) modelId = modelResult.key ?? ''
      completed.push('model')

      const revision = await ports.publishLogicalRevision(modelId, { capabilitySpecJson: draft.capabilitySpecJson, defaultOptionsJson: draft.defaultOptionsJson })
      if (!revision.ok) return fail('revision', revision, modelId)
      const revisionId = revision.key ?? ''
      completed.push('revision')

      for (const [index, route] of draft.routes.entries()) {
        const result = await ports.saveLogicalRoute({ ...route, id: undefined, logicalModelRevisionId: revisionId })
        if (!result.ok) return fail(`route.${index}`, result, modelId)
      }
      completed.push('routes')
      for (const [index, sku] of draft.priceSkus.entries()) {
        const result = await ports.saveLogicalPriceSKU({ ...sku, id: undefined, logicalModelRevisionId: revisionId })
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

export interface LogicalModelSummaryState {
  spec: CapabilitySpec | null
  status: 'loading' | 'ready' | 'error'
}

/**
 * 列表行能力规格摘要的惰性读取：列表 API 不携带 `capabilitySpecJson`，按当前可见行
 * 逐行读详情解析；按 `id#revision` 缓存，避免每渲染重复请求。
 *
 * 详情读取失败 / 无修订时降级为空摘要（`spec: null`），不阻塞列表；竞态由序号守卫丢弃。
 */
export function useLogicalModelSummaries(ports: AdminPorts, rows: readonly AdminRow[]): Record<string, LogicalModelSummaryState> {
  const [states, setStates] = useState<Record<string, LogicalModelSummaryState>>({})
  const cacheRef = useRef(new Map<string, LogicalModelSummaryState>())
  const sequenceRef = useRef(0)

  useEffect(() => {
    const current = ++sequenceRef.current
    let cancelled = false
    const keys = rows.map((row) => ({ id: String(row.id), revision: String(row.revision ?? '') }))
    for (const { id, revision } of keys) {
      const cached = cacheRef.current.get(`${id}#${revision}`)
      if (cached) setStates((prev) => (prev[id] === cached ? prev : { ...prev, [id]: cached }))
    }
    void Promise.all(keys.map(async ({ id, revision }) => {
      const cacheKey = `${id}#${revision}`
      if (cacheRef.current.has(cacheKey)) return
      setStates((prev) => (prev[id] ? prev : { ...prev, [id]: { spec: null, status: 'loading' } }))
      try {
        const detail = await ports.getLogicalModelDetail(id)
        if (cancelled || current !== sequenceRef.current) return
        const state: LogicalModelSummaryState = {
          spec: detail ? capabilitySpecFromJson(detail.revision?.capabilitySpecJson) : null,
          status: 'ready',
        }
        cacheRef.current.set(cacheKey, state)
        setStates((prev) => ({ ...prev, [id]: state }))
      } catch {
        if (cancelled || current !== sequenceRef.current) return
        const state: LogicalModelSummaryState = { spec: null, status: 'error' }
        cacheRef.current.set(cacheKey, state)
        setStates((prev) => ({ ...prev, [id]: state }))
      }
    }))
    return () => { cancelled = true }
  }, [ports, rows])

  return states
}
