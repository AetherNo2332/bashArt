import type { FieldDeclaration } from './field-declarations'
import { declarationsFor, modelFieldDeclaration } from './field-declarations'
import type { CanvasNode, NodeType } from './types'

/**
 * 模型能力视图（canvas 域自有窄类型）。
 *
 * 支持哪些 ratio / resolution / quality / voice 等是**模型自身的能力事实**，
 * 归 logicalmodel 发布修订所有；canvas 不维护候选清单，只经注入的
 * `CanvasModelCatalogPort` 读取并按字段 key 投影到面板。
 */
export interface CanvasModelCapabilityOption {
  values: readonly string[]
  default?: string
  min?: number
  max?: number
  step?: number
}

export interface CanvasModelCapability {
  modelRef: string
  capability: string
  options: Readonly<Record<string, CanvasModelCapabilityOption>>
}

/** 模型目录候选（值 = 公共模型 code，节点 `settings.model` 写它）。 */
export interface CanvasModelChoice {
  ref: string
  id: string
  code: string
  name: string
  capability: string
  enabled: boolean
}

/** 字段当前可用的候选取值：静态 values 或当前模型能力按字段 key 取。 */
export function fieldOptionsFor(
  field: FieldDeclaration,
  capability: CanvasModelCapability | undefined,
): readonly string[] {
  if (field.optionsFrom === 'capability') {
    return capability?.options[field.key]?.values ?? []
  }
  return field.values ?? []
}

/** 字段当前生效默认值（仅展示；不写回）：能力默认 → 声明静态默认。 */
export function fieldDisplayDefault(
  field: FieldDeclaration,
  capability: CanvasModelCapability | undefined,
): string | undefined {
  if (field.optionsFrom === 'capability') {
    const fromCapability = capability?.options[field.key]?.default
    if (fromCapability !== undefined && fromCapability !== '') return fromCapability
  }
  return field.defaultValue !== undefined && field.defaultValue !== '' ? field.defaultValue : undefined
}

/** 节点当前选择的模型引用（字段由声明 `optionsFrom=modelCatalog` 标识，不写字段名字面量）。 */
export function modelRefOfNode(node: Pick<CanvasNode, 'type' | 'fields' | 'settings'>): string | undefined {
  const field = modelFieldDeclaration(node.type)
  if (!field) return undefined
  const raw = node.settings[field.key] ?? node.fields[field.key]
  return typeof raw === 'string' && raw.trim() !== '' ? raw.trim() : undefined
}

/** 某节点类型是否支持模型选择（按声明派生）。 */
export function nodeTypeUsesModel(type: NodeType): boolean {
  return modelFieldDeclaration(type) !== undefined
}

/** 一条与目标模型能力不兼容的当前设定值（前端切模型预检；服务端写核仍做最终校验）。 */
export interface CanvasCapabilityConflict {
  key: string
  value: string
}

const SENTINEL_VALUES = new Set(['', 'auto', 'any'])
const DIMENSION_KEYS = new Set(['size', 'ratio'])

/**
 * 切模型前用目标模型能力检查节点当前 A 类设定：
 * 目标模型也支持的返回值保持原样；任一项不支持则返回冲突，由前端直接报错并阻止切换。
 * 规则与后端写核一致：空 / auto / any 保留；sizeSource=reference 时跳过尺寸键；
 * 能力未声明该维度或 values 为空表示不限。
 */
export function capabilityIncompatibilities(
  node: Pick<CanvasNode, 'type' | 'fields' | 'settings'>,
  target: CanvasModelCapability,
): CanvasCapabilityConflict[] {
  const skipDimensions = node.settings['sizeSource'] === 'reference'
  const conflicts: CanvasCapabilityConflict[] = []
  for (const field of declarationsFor(node.type)) {
    if (field.optionsFrom !== 'capability') continue
    if (skipDimensions && DIMENSION_KEYS.has(field.key)) continue
    const raw = node.settings[field.key] ?? node.fields[field.key]
    const value = typeof raw === 'string' ? raw : typeof raw === 'number' ? String(raw) : undefined
    if (value === undefined || SENTINEL_VALUES.has(value)) continue
    const option = target.options[field.key]
    if (!option || option.values.length === 0) continue
    if (!option.values.includes(value)) conflicts.push({ key: field.key, value })
  }
  return conflicts.sort((a, b) => a.key.localeCompare(b.key))
}