/**
 * 能力规格纯逻辑：从渠道模型 `capability_config_json` 推导规格、多来源合并、
 * 按来源归一 / 修复历史通配（`*`）范围、覆盖度校验、来源错误分类、默认参数清理。
 *
 * 无 IO、无 React、无译文；错误一律返回分类码，文案由渲染层按码取 i18n。
 * 类型 / 空规格 / JSON 解析规则复用 `logical-model-form` 与 `channel-model-form`，
 * 不在此复制第二份等价规则。
 */

import type { AdminChannelModelRecord } from './types'
import {
  parseCapabilitySpecJson,
  type CapabilitySpecErrorReason,
  type CapabilitySpecOptionConstraint,
  type CapabilitySpecValue,
} from './channel-model-form'
import {
  emptyCapabilitySpec,
  type CapabilitySpec,
  type InputConstraint,
  type OptionConstraint,
  type ResolutionPreset,
} from './logical-model-form'

export type {
  CapabilitySpec,
  InputConstraint,
  OptionConstraint,
  ResolutionPreset,
}

// ---------------------------------------------------------------------------
// 标量与通配符原语
// ---------------------------------------------------------------------------

function normalizeScalar(value: unknown): unknown {
  if (typeof value === 'string' && value.startsWith('string:')) return value.slice('string:'.length)
  return value
}

/** 展示 / 比较用归一化标量：去掉 `string:` 前缀（保留类型）。 */
export function normalizeSpecScalar(value: unknown): unknown {
  return normalizeScalar(value)
}

function scalarKey(value: unknown): string {
  const normalized = normalizeScalar(value)
  return `${typeof normalized}:${String(normalized)}`
}

function uniqueScalars(values: readonly unknown[]): unknown[] {
  const byKey = new Map<string, unknown>()
  for (const value of values) {
    const key = scalarKey(value)
    if (!byKey.has(key)) byKey.set(key, value)
  }
  return [...byKey.values()]
}

/** 约束的值域含通配符 `*`（历史「允许自定义」范围）。 */
export function isWildcardConstraint(constraint: OptionConstraint | undefined): boolean {
  return (constraint?.values ?? []).some((value) => normalizeScalar(value) === '*')
}

function approximatelyInteger(value: number): boolean {
  return Math.abs(value - Math.round(value)) < 1e-9
}

function isPrimitiveScalar(value: unknown): boolean {
  return (
    typeof value === 'string' ||
    typeof value === 'boolean' ||
    (typeof value === 'number' && Number.isFinite(value))
  )
}

// ---------------------------------------------------------------------------
// 渠道模型来源推导
// ---------------------------------------------------------------------------

export interface CapabilitySourceParseError {
  reason: CapabilitySpecErrorReason
  field?: string
}

export interface ChannelModelCapabilitySource {
  spec: CapabilitySpec | null
  error: CapabilitySourceParseError | null
}

function isFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value)
}

function normalizeOption(constraint: CapabilitySpecOptionConstraint | undefined): OptionConstraint {
  if (!constraint || typeof constraint !== 'object') return {}
  const option: OptionConstraint = {}
  if (Array.isArray(constraint.values)) {
    option.values = constraint.values.filter(isPrimitiveScalar)
  }
  if (isFiniteNumber(constraint.min)) option.min = constraint.min
  if (isFiniteNumber(constraint.max)) option.max = constraint.max
  if (isFiniteNumber(constraint.step)) option.step = constraint.step
  return option
}

/** 松散解析结果 → `CapabilitySpec` 规范形状；形状不符的条目丢弃，不伪造默认事实。 */
function normalizeSpec(value: CapabilitySpecValue, fallbackCapability: string): CapabilitySpec {
  const capability =
    typeof value.capability === 'string' && value.capability.trim() !== ''
      ? value.capability
      : fallbackCapability
  const parsedOperations = Array.isArray(value.operations)
    ? value.operations.filter((op): op is string => typeof op === 'string' && op.trim() !== '')
    : []
  // 渠道来源的 operations 为空表示不限制生成方式（后端 capabilityguard 同口径的通配），
  // 不能套用新模型默认操作模板，否则会把通配来源误判成只支持某一操作。
  const operations = parsedOperations
  const inputs: Record<string, InputConstraint> = {}
  for (const [name, constraint] of Object.entries(value.inputs ?? {})) {
    if (name.trim() === '' || constraint === null || typeof constraint !== 'object') continue
    const min = Number(constraint.min)
    const max = Number(constraint.max)
    if (Number.isSafeInteger(min) && Number.isSafeInteger(max) && min >= 0 && max >= min) {
      inputs[name] = { min, max }
    }
  }
  const options: Record<string, OptionConstraint> = {}
  for (const [name, constraint] of Object.entries(value.options ?? {})) {
    if (name.trim() === '') continue
    options[name] = normalizeOption(constraint)
  }
  const resolutions: ResolutionPreset[] = Array.isArray(value.resolutions)
    ? value.resolutions
        .filter((preset) => preset !== null && typeof preset === 'object')
        .map((preset) => ({
          name: String(preset.name ?? ''),
          width: Number(preset.width),
          height: Number(preset.height),
        }))
        .filter((preset) => preset.name !== '' && Number.isSafeInteger(preset.width) && preset.width > 0
          && Number.isSafeInteger(preset.height) && preset.height > 0)
    : []
  return { version: 1, capability, operations, inputs, options, resolutions }
}

/**
 * 从渠道模型记录推导能力规格：解析复用 `parseCapabilitySpecJson`，
 * 空串按空规格处理；非法 JSON / 形状不符返回分类错误，不伪造规格。
 */
export function capabilitySpecFromChannelModel(
  record: AdminChannelModelRecord,
): ChannelModelCapabilitySource {
  const parsed = parseCapabilitySpecJson(record.capabilityConfigJson)
  if (!parsed.ok) {
    return {
      spec: null,
      error: parsed.field !== undefined
        ? { reason: parsed.reason, field: parsed.field }
        : { reason: parsed.reason },
    }
  }
  return { spec: normalizeSpec(parsed.spec, record.capability), error: null }
}

// ---------------------------------------------------------------------------
// 多来源合并
// ---------------------------------------------------------------------------

function widestInputRange(constraints: readonly InputConstraint[]): InputConstraint {
  const sorted = [...constraints].sort((a, b) => a.min - b.min || a.max - b.max)
  const merged: InputConstraint[] = []
  for (const constraint of sorted) {
    const previous = merged.at(-1)
    if (previous && constraint.min <= previous.max + 1) {
      previous.max = Math.max(previous.max, constraint.max)
    } else {
      merged.push({ ...constraint })
    }
  }
  return merged.reduce((best, current) => {
    const bestSize = best.max - best.min
    const currentSize = current.max - current.min
    return currentSize > bestSize || (currentSize === bestSize && current.min < best.min) ? current : best
  })
}

function constraintBreadth(constraint: OptionConstraint): number {
  if (Array.isArray(constraint.values)) return constraint.values.length
  if (typeof constraint.min !== 'number' || typeof constraint.max !== 'number') return 0
  if (!constraint.step) return constraint.max - constraint.min + 1
  return Math.floor((constraint.max - constraint.min) / constraint.step + 1e-9) + 1
}

function preferredSourceConstraint(constraints: OptionConstraint[]): OptionConstraint {
  return constraints.reduce((best, current) =>
    constraintBreadth(current) > constraintBreadth(best) ? current : best,
  )
}

function mergeOptionConstraint(
  constraints: OptionConstraint[],
  sourceSpecs: readonly CapabilitySpec[],
  name: string,
): OptionConstraint {
  if (constraints.some(isWildcardConstraint)) {
    return { values: uniqueScalars(constraints.flatMap((item) => item.values ?? [])) }
  }
  if (constraints.every((item) => Array.isArray(item.values))) {
    return { values: uniqueScalars(constraints.flatMap((item) => item.values ?? [])) }
  }
  const minimums = constraints.map((item) => item.min).filter((v): v is number => typeof v === 'number')
  const maximums = constraints.map((item) => item.max).filter((v): v is number => typeof v === 'number')
  const steps = constraints
    .map((item) => item.step)
    .filter((v): v is number => typeof v === 'number' && v > 0)
  if (minimums.length && maximums.length) {
    const candidate: OptionConstraint = { min: Math.min(...minimums), max: Math.max(...maximums) }
    if (steps.length) candidate.step = Math.min(...steps)
    if (optionConstraintCovered(candidate, name, sourceSpecs)) return candidate
  }
  const enumValues = uniqueScalars(constraints.flatMap((item) => item.values ?? []))
  if (enumValues.length && optionConstraintCovered({ values: enumValues }, name, sourceSpecs)) {
    return { values: enumValues }
  }
  return preferredSourceConstraint(constraints)
}

function mergeResolutions(specs: readonly CapabilitySpec[]): ResolutionPreset[] {
  const seen = new Map<string, ResolutionPreset>()
  for (const preset of specs.flatMap((spec) => spec.resolutions ?? [])) {
    if (typeof preset.name !== 'string' || preset.name.trim() === '') continue
    const key = `${preset.name}:${preset.width}:${preset.height}`
    if (!seen.has(key)) seen.set(key, preset)
  }
  return [...seen.values()]
}

/**
 * 合并多来源规格：operations 取并集，inputs 取最宽覆盖区间，
 * options 取值域并集 / 数值范围合并，resolutions 按名称去重合并；
 * 能力不匹配的来源不参与合并。无匹配来源时返回该能力的空规格。
 */
export function mergeCapabilitySpecs(
  capability: string,
  specs: readonly CapabilitySpec[],
): CapabilitySpec {
  const matching = specs.filter((spec) => spec.capability === capability)
  if (matching.length === 0) return emptyCapabilitySpec(capability)
  const result = emptyCapabilitySpec(capability)
  result.operations = [...new Set(matching.flatMap((spec) => spec.operations))]

  const inputs: Record<string, InputConstraint> = {}
  const inputNames = [...new Set(matching.flatMap((spec) => Object.keys(spec.inputs ?? {})))]
  for (const name of inputNames) {
    const constraints = matching
      .map((spec) => spec.inputs?.[name])
      .filter((c): c is InputConstraint => Boolean(c))
    if (constraints.length > 0) inputs[name] = widestInputRange(constraints)
  }

  const options: Record<string, OptionConstraint> = {}
  const optionNames = [...new Set(matching.flatMap((spec) => Object.keys(spec.options ?? {})))]
  for (const name of optionNames) {
    const constraints = matching
      .map((spec) => spec.options?.[name])
      .filter((c): c is OptionConstraint => Boolean(c))
    if (constraints.length > 0) options[name] = mergeOptionConstraint(constraints, matching, name)
  }

  result.inputs = inputs
  result.options = options
  result.resolutions = mergeResolutions(matching)
  return result
}

// ---------------------------------------------------------------------------
// 覆盖度校验原语
// ---------------------------------------------------------------------------

/** 值是否落在约束内（通配约束视为包含任意值）。 */
export function constraintIncludes(constraint: OptionConstraint, value: unknown): boolean {
  if (isWildcardConstraint(constraint)) return true
  if (Array.isArray(constraint.values)) {
    return constraint.values.some((item) => scalarKey(item) === scalarKey(value))
  }
  if (typeof value !== 'number') return false
  if (typeof constraint.min === 'number' && value < constraint.min - 1e-9) return false
  if (typeof constraint.max === 'number' && value > constraint.max + 1e-9) return false
  if (!constraint.step || typeof constraint.min !== 'number') return true
  return approximatelyInteger((value - constraint.min) / constraint.step)
}

function optionValueSupported(value: unknown, constraints: OptionConstraint[]): boolean {
  return constraints.some((constraint) => constraintIncludes(constraint, value))
}

function inputConstraintCovered(
  candidate: InputConstraint,
  name: string,
  sourceSpecs: readonly CapabilitySpec[],
): boolean {
  let next = candidate.min
  while (next <= candidate.max) {
    let coveredUntil = next - 1
    for (const spec of sourceSpecs) {
      const constraint = spec.inputs?.[name] ?? { min: 0, max: 0 }
      if (constraint.min <= next && constraint.max >= next && constraint.max > coveredUntil) {
        coveredUntil = constraint.max
      }
    }
    if (coveredUntil < next) return false
    next = coveredUntil + 1
  }
  return true
}

function continuousOptionRangeCovered(
  minimum: number,
  maximum: number,
  constraints: OptionConstraint[],
): boolean {
  const ranges = constraints
    .filter((constraint) => typeof constraint.min === 'number' && typeof constraint.max === 'number' && !constraint.step)
    .map((constraint) => ({ min: constraint.min as number, max: constraint.max as number }))
    .sort((left, right) => left.min - right.min)
  let coveredUntil = minimum
  let started = false
  for (const range of ranges) {
    if (range.max < minimum - 1e-9) continue
    if (!started) {
      if (range.min > minimum + 1e-9) return false
      coveredUntil = Math.max(coveredUntil, range.max)
      started = true
    } else if (range.min <= coveredUntil + 1e-9) {
      coveredUntil = Math.max(coveredUntil, range.max)
    } else {
      break
    }
    if (coveredUntil >= maximum - 1e-9) return true
  }
  return false
}

function optionConstraintCovered(
  candidate: OptionConstraint,
  name: string,
  sourceSpecs: readonly CapabilitySpec[],
): boolean {
  const constraints = sourceSpecs
    .map((spec) => spec.options?.[name])
    .filter((c): c is OptionConstraint => Boolean(c))
  if (constraints.length === 0) return false
  if (constraints.some(isWildcardConstraint)) return true
  if (Array.isArray(candidate.values)) {
    return candidate.values.every((value) => optionValueSupported(value, constraints))
  }
  if (typeof candidate.min !== 'number' || typeof candidate.max !== 'number') return false
  if (Math.abs(candidate.max - candidate.min) < 1e-9) return optionValueSupported(candidate.min, constraints)
  const step = candidate.step
  if (step === undefined || step === null) return continuousOptionRangeCovered(candidate.min, candidate.max, constraints)
  if (step <= 0) return false
  const count = Math.floor((candidate.max - candidate.min) / step + 1e-9) + 1
  if (count <= 10_000) {
    for (let index = 0; index < count; index += 1) {
      if (!optionValueSupported(candidate.min + index * step, constraints)) return false
    }
    return true
  }
  const candidateMin = candidate.min
  const candidateMax = candidate.max
  return constraints.some((constraint) => {
    if (typeof constraint.min !== 'number' || typeof constraint.max !== 'number') return false
    if (constraint.min > candidateMin || constraint.max < candidateMax) return false
    if (!constraint.step) return true
    return (
      approximatelyInteger((candidateMin - constraint.min) / constraint.step) &&
      approximatelyInteger(step / constraint.step)
    )
  })
}

// ---------------------------------------------------------------------------
// 按来源归一 / 修复历史通配范围
// ---------------------------------------------------------------------------

/**
 * 用当前供应线路的合并规格修复历史 `*` 通配范围：
 * 选中值域裁剪到来源支持值；通配条目补回来源具体值；无来源覆盖的约束回落到来源约束。
 */
export function normalizeCapabilitySpecForSources(
  value: CapabilitySpec | undefined,
  sourceSpecs: readonly CapabilitySpec[],
): CapabilitySpec | undefined {
  if (!value) return value
  const source = mergeCapabilitySpecs(value.capability, sourceSpecs)
  const options: Record<string, OptionConstraint> = {}
  for (const [name, selected] of Object.entries(value.options ?? {})) {
    const sourceConstraint = source.options?.[name]
    if (!sourceConstraint) {
      options[name] = selected
      continue
    }
    if (isWildcardConstraint(selected)) {
      if (Array.isArray(sourceConstraint.values)) {
        const values = uniqueScalars([...sourceConstraint.values, ...(selected.values ?? [])])
        if (values.length > 0) options[name] = { values }
      } else {
        options[name] = selected
      }
      continue
    }
    if (Array.isArray(selected.values) && Array.isArray(sourceConstraint.values)) {
      const filtered = selected.values.filter((v) =>
        sourceConstraint.values!.some((a) => scalarKey(a) === scalarKey(v)),
      )
      options[name] = filtered.length > 0 ? { values: filtered } : sourceConstraint
      continue
    }
    options[name] = optionConstraintCovered(selected, name, sourceSpecs) ? selected : sourceConstraint
  }
  const resolutions = (value.resolutions ?? []).length > 0 ? value.resolutions! : source.resolutions
  return { ...value, options, resolutions }
}

// ---------------------------------------------------------------------------
// 来源错误分类
// ---------------------------------------------------------------------------

export type CapabilitySourceError =
  | { reason: 'no_source' }
  | { reason: 'operation_missing' }
  | { reason: 'operation_unsupported'; operation: string }
  | { reason: 'input_uncovered'; name: string }
  | { reason: 'option_uncovered'; name: string }

/**
 * 校验当前规格是否被供应线路覆盖；通过返回 `undefined`，否则返回分类错误。
 * 来源中 operations 为空数组视为该线路不限制生成方式（通配）。
 */
export function capabilitySourceError(
  capability: string,
  sourceSpecs: readonly CapabilitySpec[],
  value?: CapabilitySpec,
): CapabilitySourceError | undefined {
  const matching = sourceSpecs.filter((spec) => spec.capability === capability)
  const current = value?.capability === capability ? value : emptyCapabilitySpec(capability)
  const currentOperations = current.operations
  if (matching.length === 0) return { reason: 'no_source' }
  if (currentOperations.length === 0 && matching.every((spec) => spec.operations.length > 0)) {
    return { reason: 'operation_missing' }
  }
  for (const operation of currentOperations) {
    const supported = matching.some((spec) => spec.operations.length === 0 || spec.operations.includes(operation))
    if (!supported) return { reason: 'operation_unsupported', operation }
  }
  for (const [name, constraint] of Object.entries(current.inputs ?? {})) {
    if (!inputConstraintCovered(constraint, name, matching)) return { reason: 'input_uncovered', name }
  }
  for (const [name, constraint] of Object.entries(current.options ?? {})) {
    if (!optionConstraintCovered(constraint, name, matching)) return { reason: 'option_uncovered', name }
  }
  return undefined
}

// ---------------------------------------------------------------------------
// 默认参数清理
// ---------------------------------------------------------------------------

/**
 * 清理默认参数：去掉规格未声明 / 约束不含的值；`*` 是能力匹配通配符，
 * 不可发送给模型，替换为值域首个具体值；其余标量按类型归一化并保留类型。
 */
export function sanitizeDefaults(
  spec: CapabilitySpec,
  defaults: Record<string, unknown> | undefined,
): Record<string, unknown> {
  const result: Record<string, unknown> = {}
  for (const [name, rawValue] of Object.entries(defaults ?? {})) {
    const constraint = spec.options?.[name]
    if (!constraint) continue
    // `*` 是能力匹配通配符，不可发送给模型；优先替换为值域首个具体值。
    if (normalizeScalar(rawValue) === '*') {
      const concrete = constraint.values?.find((item) => normalizeScalar(item) !== '*')
      if (concrete !== undefined) result[name] = normalizeScalar(concrete)
      continue
    }
    if (!constraintIncludes(constraint, rawValue)) continue
    result[name] = normalizeScalar(rawValue)
  }
  return result
}
