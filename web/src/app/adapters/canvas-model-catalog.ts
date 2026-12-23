import type {
  LogicalModelCatalogPort,
  LogicalModelDTO,
  LogicalModelRevisionDTO,
} from '@/capabilities/logicalmodel'
import type {
  CanvasModelCapability,
  CanvasModelCapabilityOption,
  CanvasModelCatalogPort,
  CanvasModelChoice,
} from '@/features/canvas'

/**
 * logicalmodel 公共目录 → canvas 模型目录 / 模型能力端口（装配层翻译）。
 *
 * 只读外部能力包事实：模型候选 = `/api/models` 行；能力候选 = 模型 active revision 的
 * `capability_spec_json`（options / resolutions）与 `default_options_json` 默认值。
 * 不缓存模型能力规则、不补造候选：解析失败 / 无修订一律抛错（调用方转 unavailable）。
 */

interface RawOptionConstraint {
  values?: unknown
  min?: unknown
  max?: unknown
  step?: unknown
}

interface RawResolutionPreset {
  name?: unknown
  width?: unknown
  height?: unknown
}

interface RawCapabilitySpec {
  capability?: unknown
  options?: Record<string, RawOptionConstraint>
  resolutions?: RawResolutionPreset[]
}

function stringValue(value: unknown): string | undefined {
  if (typeof value === 'string') return value.trim() === '' ? undefined : value
  if (typeof value === 'number' && Number.isFinite(value)) return String(value)
  if (typeof value === 'boolean') return String(value)
  return undefined
}

function numberValue(value: unknown): number | undefined {
  if (typeof value === 'number' && Number.isFinite(value)) return value
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value)
    return Number.isFinite(parsed) ? parsed : undefined
  }
  return undefined
}

function objectValue(raw: string, label: string): Record<string, unknown> {
  try {
    const parsed: unknown = JSON.parse(raw)
    if (typeof parsed === 'object' && parsed !== null && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>
    }
  } catch {
    // fallthrough to throw below
  }
  throw new Error(`canvas model catalog: ${label} is not a JSON object`)
}

/**
 * 解析模型已发布能力规格。导出供窄测直接验证 parser，不触碰网络。
 */
export function parseCanvasModelCapability(
  modelRef: string,
  modelCapability: string,
  revision: Pick<LogicalModelRevisionDTO, 'capability_spec_json' | 'default_options_json'>,
): CanvasModelCapability {
  const specRaw = revision.capability_spec_json?.trim() ?? ''
  if (specRaw === '') throw new Error(`canvas model catalog: ${modelRef} has no capability spec`)
  const spec = objectValue(specRaw, 'capability_spec_json') as RawCapabilitySpec
  const defaultsRaw = revision.default_options_json?.trim() ?? ''
  const defaults =
    defaultsRaw === '' || defaultsRaw === 'null' ? {} : objectValue(defaultsRaw, 'default_options_json')

  const options: Record<string, CanvasModelCapabilityOption> = {}
  const optionMap = typeof spec.options === 'object' && spec.options !== null ? spec.options : {}
  for (const [key, constraint] of Object.entries(optionMap)) {
    if (typeof constraint !== 'object' || constraint === null) continue
    const values: string[] = []
    const seen = new Set<string>()
    if (Array.isArray(constraint.values)) {
      for (const raw of constraint.values) {
        const value = stringValue(raw)
        if (value === undefined || seen.has(value)) continue
        seen.add(value)
        values.push(value)
      }
    }
    const option: CanvasModelCapabilityOption = {
      values,
      default: stringValue(defaults[key]),
      min: numberValue(constraint.min),
      max: numberValue(constraint.max),
      step: numberValue(constraint.step),
    }
    options[key] = option
  }

  if (!options['resolution'] && Array.isArray(spec.resolutions)) {
    const values: string[] = []
    for (const preset of spec.resolutions) {
      const name =
        stringValue(preset?.name) ??
        (numberValue(preset?.width) && numberValue(preset?.height)
          ? `${numberValue(preset.width)}x${numberValue(preset.height)}`
          : undefined)
      if (name && !values.includes(name)) values.push(name)
    }
    if (values.length > 0) {
      options['resolution'] = { values, default: stringValue(defaults['resolution']) }
    }
  }

  const capability = stringValue(spec.capability) ?? modelCapability
  if (Object.keys(options).length === 0) {
    throw new Error(`canvas model catalog: ${modelRef} capability spec has no options`)
  }
  return { modelRef, capability, options }
}

function toChoice(model: LogicalModelDTO): CanvasModelChoice {
  return {
    ref: model.code,
    id: model.id,
    code: model.code,
    name: model.name || model.code,
    capability: model.capability,
    enabled: model.enabled,
  }
}

export function createCanvasModelCatalogAdapter(
  catalog: Pick<LogicalModelCatalogPort, 'listCatalog' | 'getCatalogModel'>,
): CanvasModelCatalogPort {
  const byRef = new Map<string, LogicalModelDTO>()
  // 前端一次拉取，切换模型不再重复请求：目录列表与每个模型的能力各自缓存一个 in-flight promise。
  let catalogPromise: Promise<readonly LogicalModelDTO[]> | null = null
  const capabilityPromises = new Map<string, Promise<CanvasModelCapability>>()

  const remember = (models: readonly LogicalModelDTO[]) => {
    for (const model of models) {
      byRef.set(model.id, model)
      byRef.set(model.code, model)
    }
  }

  const loadCatalog = async (signal?: AbortSignal): Promise<readonly LogicalModelDTO[]> => {
    if (!catalogPromise) {
      catalogPromise = catalog
        .listCatalog(signal)
        .then((models) => {
          remember(models)
          return models
        })
        .catch((cause: unknown) => {
          catalogPromise = null
          throw cause
        })
    }
    return catalogPromise
  }

  const loadCapability = (
    ref: string,
    model: LogicalModelDTO,
    signal?: AbortSignal,
  ): Promise<CanvasModelCapability> => {
    const cacheKey = model.id || model.code
    const cached = capabilityPromises.get(cacheKey)
    if (cached) return cached.then((capability) => ({ ...capability, modelRef: ref }))
    const pending = (async () => {
      const detail = await catalog.getCatalogModel(model.code, signal)
      const revision = detail.revision
      if (!revision) throw new Error(`canvas model catalog: model ${ref} has no active revision`)
      return parseCanvasModelCapability(model.code, model.capability, revision)
    })()
    capabilityPromises.set(cacheKey, pending)
    pending.catch(() => {
      // 失败不缓存：下次调用（或另一个 signal）可以重新拉取；成功则整会话复用。
      if (capabilityPromises.get(cacheKey) === pending) capabilityPromises.delete(cacheKey)
    })
    return pending.then((capability) => ({ ...capability, modelRef: ref }))
  }

  return {
    async listModels(signal?: AbortSignal): Promise<CanvasModelChoice[]> {
      const models = await loadCatalog(signal)
      return models.map(toChoice)
    },

    async capability(modelRef: string, signal?: AbortSignal): Promise<CanvasModelCapability> {
      const ref = modelRef.trim()
      if (ref === '') throw new Error('canvas model catalog: empty model reference')
      let model = byRef.get(ref)
      if (!model) {
        await loadCatalog(signal)
        model = byRef.get(ref)
      }
      if (!model) throw new Error(`canvas model catalog: model ${ref} not found`)
      if (!model.enabled) throw new Error(`canvas model catalog: model ${ref} is disabled`)
      return loadCapability(ref, model, signal)
    },
  }
}