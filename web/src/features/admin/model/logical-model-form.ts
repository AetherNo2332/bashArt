import type {
  AdminRow,
  LogicalModelDetailView,
  LogicalModelDraft,
  LogicalPriceSKUDraft,
  LogicalRouteDraft,
  LogicalSimulationIntent,
} from './types'

export type LogicalCapability = 'text' | 'image' | 'video' | 'audio'
export const LOGICAL_CAPABILITIES: readonly LogicalCapability[] = ['text', 'image', 'video', 'audio']

export interface InputConstraint { min: number; max: number }
export interface OptionConstraint {
  values?: unknown[]
  min?: number | null
  max?: number | null
  step?: number | null
}
export interface ResolutionPreset { name: string; width: number; height: number }
export interface CapabilitySpec {
  version: number
  capability: string
  operations: string[]
  inputs?: Record<string, InputConstraint>
  options?: Record<string, OptionConstraint>
  resolutions?: ResolutionPreset[]
}

/** 表单内 SKU 草稿：选择器以 JSON 文本编辑，提交前再解析为对象；结构仍与 `LogicalPriceSKUDraft` 对齐。 */
export interface LogicalPriceSKUFormDraft extends Omit<LogicalPriceSKUDraft, 'selector'> {
  selectorJson: string
}

export interface LogicalModelFormDraft extends LogicalModelDraft {
  capabilitySpecJson: string
  defaultOptionsJson: string
  routes: LogicalRouteDraft[]
  priceSkus: LogicalPriceSKUFormDraft[]
}

export type LogicalFormErrorReason =
  | 'required'
  | 'invalid_json'
  | 'invalid_shape'
  | 'invalid_range'
  | 'empty_routes'
  | 'invalid_sku'
  | 'unsupported_default'

export interface LogicalFormError { field: string; reason: LogicalFormErrorReason }

export function emptyCapabilitySpec(capability: string): CapabilitySpec {
  const operation = capability === 'text' ? 'chat' : capability === 'audio' ? 'text_to_audio' : `text_to_${capability}`
  return { version: 1, capability, operations: [operation], inputs: {}, options: {}, resolutions: [] }
}

export function newLogicalModelDraft(sortOrder = 0): LogicalModelFormDraft {
  return {
    code: '', name: '', icon: '', description: '', capability: 'image', enabled: true,
    sortOrder, pricePolicy: 'channel', billingMode: 'fixed_request',
    unitPriceMicrocredits: 0, inputTokenPriceMicrocredits: 0, outputTokenPriceMicrocredits: 0,
    cachedTokenPriceMicrocredits: 0, cacheWriteTokenPriceMicrocredits: 0,
    capabilitySpecJson: JSON.stringify(emptyCapabilitySpec('image'), null, 2),
    defaultOptionsJson: '{}', routes: [], priceSkus: [],
  }
}

export function parseJsonObject(raw: string): Record<string, unknown> | null {
  try {
    const value: unknown = JSON.parse(raw)
    return value !== null && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : null
  } catch { return null }
}

export function parseCapabilitySpecValue(value: unknown): CapabilitySpec | null {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null
  const spec = value as Record<string, unknown>
  if (typeof spec.capability !== 'string' || !Array.isArray(spec.operations)) return null
  if (!spec.operations.every((item) => typeof item === 'string' && item.trim() !== '')) return null
  return value as CapabilitySpec
}

export function parseCapabilitySpec(raw: string): CapabilitySpec | null {
  const value = parseJsonObject(raw)
  return parseCapabilitySpecValue(value)
}

function nonNegativeInteger(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0
}

export function validateLogicalModelDraft(draft: LogicalModelFormDraft): LogicalFormError[] {
  const errors: LogicalFormError[] = []
  if (!draft.name.trim()) errors.push({ field: 'name', reason: 'required' })
  if (!draft.code.trim()) errors.push({ field: 'code', reason: 'required' })
  if (!LOGICAL_CAPABILITIES.includes(draft.capability as LogicalCapability)) errors.push({ field: 'capability', reason: 'invalid_shape' })
  const spec = parseCapabilitySpec(draft.capabilitySpecJson)
  if (!spec) errors.push({ field: 'capabilitySpecJson', reason: 'invalid_json' })
  else {
    if (spec.capability !== draft.capability) errors.push({ field: 'capabilitySpecJson', reason: 'invalid_shape' })
    if (spec.operations.length === 0) errors.push({ field: 'capabilitySpecJson', reason: 'required' })
    for (const [name, input] of Object.entries(spec.inputs ?? {})) {
      if (!nonNegativeInteger(input.min) || !nonNegativeInteger(input.max) || input.min > input.max) {
        errors.push({ field: `inputs.${name}`, reason: 'invalid_range' })
      }
    }
    for (const resolution of spec.resolutions ?? []) {
      if (!resolution.name || !nonNegativeInteger(resolution.width) || !nonNegativeInteger(resolution.height)) {
        errors.push({ field: 'resolutions', reason: 'invalid_shape' })
      }
    }
  }
  const defaults = parseJsonObject(draft.defaultOptionsJson)
  if (!defaults) errors.push({ field: 'defaultOptionsJson', reason: 'invalid_json' })
  else if (spec) {
    const declaredOptions = spec.options ?? {}
    for (const [key, value] of Object.entries(defaults)) {
      const constraint = declaredOptions[key]
      if (!constraint) {
        errors.push({ field: `defaults.${key}`, reason: 'unsupported_default' })
        continue
      }
      // `*` 是能力匹配通配符，不可作为默认参数发送给模型；显式拒绝，不静默替换。
      const normalized = typeof value === 'string' && value.startsWith('string:') ? value.slice('string:'.length) : value
      if (normalized === '*') {
        errors.push({ field: `defaults.${key}`, reason: 'unsupported_default' })
        continue
      }
      if (Array.isArray(constraint.values) && !constraint.values.some((allowed) => allowed === value)) {
        errors.push({ field: `defaults.${key}`, reason: 'unsupported_default' })
      }
      if (typeof value === 'number' && (typeof constraint.min === 'number' && value < constraint.min || typeof constraint.max === 'number' && value > constraint.max)) {
        errors.push({ field: `defaults.${key}`, reason: 'invalid_range' })
      }
    }
  }
  if (draft.enabled && !draft.routes.some((route) => route.enabled && route.weight > 0)) errors.push({ field: 'routes', reason: 'empty_routes' })
  for (const route of draft.routes) {
    if (!route.channelModelId || !nonNegativeInteger(route.priority) || !Number.isSafeInteger(route.weight) || route.weight < 1) errors.push({ field: 'routes', reason: 'invalid_shape' })
  }
  for (const sku of draft.priceSkus) {
    const selector = sku.selectorJson.trim() === '' || parseJsonObject(sku.selectorJson) !== null
    if (!sku.code.trim() || !selector || [sku.unitPriceMicrocredits, sku.inputTokenPriceMicrocredits, sku.outputTokenPriceMicrocredits, sku.cachedTokenPriceMicrocredits].some((price) => !nonNegativeInteger(price))) {
      errors.push({ field: 'priceSkus', reason: 'invalid_sku' })
    }
  }
  return errors
}

export function logicalModelDraftFromDetail(detail: LogicalModelDetailView): LogicalModelFormDraft {
  const model = detail.model
  return {
    code: model.code, name: model.name, icon: model.icon, description: model.description,
    capability: model.capability, enabled: model.enabled, sortOrder: model.sortOrder,
    pricePolicy: model.pricePolicy, billingMode: model.billingMode,
    unitPriceMicrocredits: model.unitPriceMicrocredits,
    inputTokenPriceMicrocredits: model.inputTokenPriceMicrocredits,
    outputTokenPriceMicrocredits: model.outputTokenPriceMicrocredits,
    cachedTokenPriceMicrocredits: model.cachedTokenPriceMicrocredits,
    cacheWriteTokenPriceMicrocredits: model.cacheWriteTokenPriceMicrocredits,
    capabilitySpecJson: JSON.stringify(detail.revision?.capabilitySpec ?? emptyCapabilitySpec(model.capability), null, 2),
    defaultOptionsJson: JSON.stringify(detail.revision?.defaultOptions ?? {}, null, 2),
    routes: detail.routes.map((route) => ({
      id: route.id,
      logicalModelRevisionId: route.revisionId ?? '',
      channelModelId: route.channelModelId,
      enabled: route.enabled,
      priority: route.priority,
      weight: route.weight,
    })),
    priceSkus: detail.priceSkus.map((sku) => ({
      id: sku.id, logicalModelRevisionId: detail.revision?.id ?? '', code: sku.code, name: sku.name,
      selectorKey: sku.selectorKey, selectorJson: JSON.stringify(sku.selector ?? {}), billingMode: sku.billingMode,
      unitPriceMicrocredits: sku.unitPrice, inputTokenPriceMicrocredits: sku.inputPrice,
      outputTokenPriceMicrocredits: sku.outputPrice, cachedTokenPriceMicrocredits: sku.cachedPrice,
      priority: sku.priority, enabled: sku.enabled,
    })),
  }
}

export function simulationIntentFromDetail(detail: LogicalModelDetailView): LogicalSimulationIntent | null {
  const spec = parseCapabilitySpecValue(detail.revision?.capabilitySpec)
  if (!spec) return null
  const input: Record<string, number> = {}
  for (const row of simulationInputRows(spec)) input[row.name] = row.defaultValue
  return { capability: spec.capability || detail.model.capability, operation: spec.operations[0] ?? '', input }
}

/** 模拟对话框按规格 `inputs` 声明派生的一条计数输入行（不生成 options 输入）。 */
export interface SimulationInputRow {
  name: string
  min: number
  max: number
  step: number
  /** 默认值取约束 min。 */
  defaultValue: number
}

/** 从规格 `inputs` 声明派生模拟计数输入行；顺序按规格声明顺序，未声明的键不出现。 */
export function simulationInputRows(spec: CapabilitySpec): SimulationInputRow[] {
  return Object.entries(spec.inputs ?? {}).map(([name, constraint]) => ({
    name,
    min: constraint.min,
    max: constraint.max,
    step: 1,
    defaultValue: constraint.min,
  }))
}

export function validateSimulationIntent(spec: CapabilitySpec, intent: LogicalSimulationIntent): string {
  if (!intent.operation || !spec.operations.includes(intent.operation)) return 'operation'
  const declared = spec.inputs ?? {}
  // 未在规格声明里的旧 input 键不得悄悄放过；声明的每个 input 都必须给出非负整数且落在区间内。
  for (const [name, count] of Object.entries(intent.input)) {
    const range = declared[name]
    if (!range) return `input.${name}`
    if (!nonNegativeInteger(count)) return `input.${name}`
    if (count < range.min || count > range.max) return `input.${name}`
  }
  for (const name of Object.keys(declared)) {
    if (!(name in intent.input)) return `input.${name}`
  }
  return ''
}

export function filterLogicalModels<T extends AdminRow>(rows: T[], keyword: string): T[] {
  const query = keyword.trim().toLowerCase()
  if (!query) return rows
  return rows.filter((row) => [row.name, row.code, row.capability].some((value) => String(value ?? '').toLowerCase().includes(query)))
}

export function pageLogicalModels<T>(rows: T[], page: number, pageSize: number): T[] {
  const safeSize = Math.max(1, pageSize)
  return rows.slice((Math.max(1, page) - 1) * safeSize, Math.max(1, page) * safeSize)
}

/** 列表状态归类：停用 > 能力配置需调整 > 线路价格需调整 > 暂无可用线路 > 可用。 */
export type LogicalModelStatusKey = 'disabled' | 'capabilitySource' | 'routeError' | 'noRoute' | 'available'

export function logicalModelStatus(row: AdminRow, availableRouteCount: number): LogicalModelStatusKey {
  if (row.status === 'disabled') return 'disabled'
  if (String(row.capabilitySourceError ?? '') !== '') return 'capabilitySource'
  if (String(row.routeError ?? '') !== '') return 'routeError'
  if (availableRouteCount === 0) return 'noRoute'
  return 'available'
}

/** 列表行内可用线路计数：启用且渠道 / 渠道模型均启用、无能力冲突。 */
export function availableRouteCount(row: AdminRow): number {
  const routes = Array.isArray(row.routeViews) ? (row.routeViews as Record<string, unknown>[]) : []
  return routes.filter((route) =>
    route.enabled === true && route.channelEnabled === true && route.channelModelEnabled === true && route.capabilityConflict !== true,
  ).length
}
