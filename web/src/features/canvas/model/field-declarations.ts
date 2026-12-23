import artifact from './generated/node-declarations.json'
import type { FieldRecord, FieldValue, NodeType, SettingRecord, Surface } from './types'

/**
 * 字段声明**适配器**（不是声明源）。
 *
 * 清单来自 `modules/canvas/node` 的声明表，由后端 `node/declgen_test.go` 单向生成
 * `./generated/node-declarations.json`；本文件只负责把生成物转成前端读的形状。
 *
 * **禁止手写第二份**：任何 key / path / 枚举 / 默认值 / 读写面都只能出现在生成物里。
 * 加类型、加字段的唯一入口是后端 `declarations`，然后重生成：
 * `cd modules/canvas && UPDATE_NODE_DECLARATIONS=1 go test ./node -run TestDeclarationArtifactCurrent`
 * —— 不重生成，后端 `TestDeclarationArtifactCurrent` 与前端 `guard declaration-mirror` 都会红。
 *
 * 未声明类型（`convert` / `unknown`）故意留空表：不猜字段，扁平 key 全进
 * `groupFieldsByDomain` 的 `undeclared` 供观测。
 */

export type FieldDomain = 'structural' | 'content' | 'setting' | 'runtime'

/**
 * 候选来源（来自声明 `optionsFrom`）：
 * - `capability`：当前节点所选模型的发布能力（`modelCapability.options[field.key]`）；
 * - `modelCatalog`：logicalmodel 公共模型目录（节点 `model` 字段）。
 * 缺省 = 静态枚举 `values`（canvas 自持的 B 类开关，如 sizeSource）。
 */
export type FieldOptionsFrom = 'capability' | 'modelCatalog'

export type FieldKind = 'string' | 'number' | 'bool' | 'enum' | 'json'

/**
 * 面板控件形状（来自声明的 `control`）。前端只按它分派控件，
 * **不再用字段名字面量判断**"该用文本框还是多行"——那是第二份字段清单。
 */
export type FieldControl =
  | 'text'
  | 'longtext'
  | 'number'
  | 'select'
  | 'ratio'
  | 'stepper'
  | 'switch'
  | 'none'

/** 参考/关联字段约束（来自生成物 v3 的 `ref` 块）。 */
export interface FieldRefDeclaration {
  /** 输入槽位（references）或归属关联（scopeId）。 */
  kind: 'slot' | 'scope'
  /** 仅 slot：槽位可接受的 Kind。 */
  accept?: readonly string[]
  /** 仅 slot：允许的 Source.Type。 */
  sources?: readonly string[]
  /** 仅 slot：允许的 Role（空串表示无角色）。 */
  roles?: readonly string[]
  /** 仅 slot：槽位数上限；0 = 不限。 */
  max?: number
  /** 仅 scope：归属目标必须是 frame / submap 容器。 */
  containerTarget?: boolean
}

export interface FieldDeclaration {
  /** 扁平暴露 key，也是 Command.path 的唯一合法取值。 */
  key: string
  /** 存储路径（服务端细节，前端不得拼写）。 */
  path: string
  domain: FieldDomain
  kind: FieldKind
  /** 编辑控件形状；`none` 表示不在面板编辑（运行域回写、笔迹、归属事实）。 */
  control: FieldControl
  /** 外部候选来源；缺省 = 静态 `values`。外部来源时 `values` 必为空。 */
  optionsFrom?: FieldOptionsFrom
  values?: readonly string[]
  /** 字符串化默认值；缺省表示无默认。 */
  defaultValue?: string
  required?: boolean
  readers: readonly Surface[]
  writers: readonly Surface[]
  /** 参考/关联约束；普通值字段为 undefined。 */
  ref?: FieldRefDeclaration
}

/** 生成物 v4 的形状（与后端 `node/declgen_test.go` 的 artifactDoc 对应）。 */
interface GeneratedField {
  key: string
  path: string
  domain: FieldDomain
  kind: FieldKind
  control: FieldControl
  optionsFrom?: FieldOptionsFrom
  values?: readonly string[]
  defaultValue?: string
  required?: boolean
  readers: readonly Surface[]
  writers: readonly Surface[]
  ref?: FieldRefDeclaration
}

interface GeneratedType {
  type: string
  container: boolean
  /** 类型作为引用源能提供的槽位 Kind；未列出 = 不能被引用。 */
  offers?: string
  fields: readonly GeneratedField[]
}

interface GeneratedArtifact {
  version: number
  types: readonly GeneratedType[]
}

const GENERATED = artifact as unknown as GeneratedArtifact

const EMPTY_FIELDS: readonly FieldDeclaration[] = []

/** 生成物 → 类型 → 字段表。只装真实声明过的类型。 */
const DECLARED_TABLES: Record<string, readonly FieldDeclaration[]> = Object.fromEntries(
  GENERATED.types.map((entry) => [entry.type, entry.fields as readonly FieldDeclaration[]]),
)

/** 类型 → offers 声明（未登记为 undefined，调用方 fail-closed，不猜）。 */
const OFFERS_BY_TYPE: Record<string, string> = Object.fromEntries(
  GENERATED.types.map((entry) => [entry.type, entry.offers ?? '']),
)

/** 容器权威：来自后端 `containerTypes`，不再用"没有 scopeId"反推。 */
const CONTAINER_TYPES: ReadonlySet<string> = new Set(
  GENERATED.types.filter((entry) => entry.container).map((entry) => entry.type),
)

export function declarationsFor(type: NodeType): readonly FieldDeclaration[] {
  return DECLARED_TABLES[type] ?? EMPTY_FIELDS
}

export function isContainerType(type: NodeType): boolean {
  return CONTAINER_TYPES.has(type)
}

export function findDeclaration(type: NodeType, key: string): FieldDeclaration | undefined {
  return declarationsFor(type).find((field) => field.key === key)
}

/** 取类型的模型引用字段（声明 `optionsFrom=modelCatalog`）；没有则该类型不携带模型选择。 */
export function modelFieldDeclaration(type: NodeType): FieldDeclaration | undefined {
  return declarationsFor(type).find((field) => field.optionsFrom === 'modelCatalog')
}

export function isKnownField(type: NodeType, key: string): boolean {
  return findDeclaration(type, key) !== undefined
}

/**
 * 取类型的输入槽位声明（references 字段的 ref 块）。
 * 未声明 slot 字段 / 未知类型 → undefined，调用方按 fail-closed 处理。
 */
export function slotDeclarationFor(type: NodeType): FieldRefDeclaration | undefined {
  return declarationsFor(type).find((field) => field.ref?.kind === 'slot')?.ref
}

/** 类型作为引用源能提供的槽位 Kind；未登记 → undefined（不猜）。 */
export function offeredKindOfType(type: NodeType): string | undefined {
  const kind = OFFERS_BY_TYPE[type]
  return kind === '' ? undefined : kind
}

/**
 * 目标类型是否接受某槽位 Kind。
 * 未声明 slot 字段 → undefined；有声明且未限定 accept → true；限定后按词表判定。
 */
export function acceptsSlotKind(type: NodeType, kind: string): boolean | undefined {
  const declaration = slotDeclarationFor(type)
  if (!declaration) return undefined
  if (!declaration.accept || declaration.accept.length === 0) return true
  return declaration.accept.includes(kind)
}

/** 该操作面可写的扁平 key 清单（UI 候选枚举只从这里来）。 */
export function writableKeys(type: NodeType, surface: Surface): readonly string[] {
  return declarationsFor(type)
    .filter((field) => field.writers.includes(surface))
    .map((field) => field.key)
}

export function isWritableField(type: NodeType, key: string, surface: Surface): boolean {
  const declaration = findDeclaration(type, key)
  return declaration !== undefined && declaration.writers.includes(surface)
}

/** 按 Domain 分组（读视图的 `fields` / `settings` / `runtime` 摆放口径，唯一映射）。 */
export function groupFieldsByDomain(
  type: NodeType,
  flat: FieldRecord,
): { fields: FieldRecord; settings: SettingRecord; runtime: FieldRecord; undeclared: string[] } {
  const fields: FieldRecord = {}
  const settings: SettingRecord = {}
  const runtime: FieldRecord = {}
  const undeclared: string[] = []
  for (const [key, value] of Object.entries(flat)) {
    const declaration = findDeclaration(type, key)
    if (!declaration) {
      // 未声明 key 不丢弃、不猜测语义：留在 fields 供观测，同时登记给调用方。
      fields[key] = value
      undeclared.push(key)
      continue
    }
    if (declaration.domain === 'setting') settings[key] = value
    else if (declaration.domain === 'runtime') runtime[key] = value
    else fields[key] = value
  }
  return { fields, settings, runtime, undeclared }
}

/**
 * 静态默认值（来自生成物；不替代服务端能力默认）。
 * 几何字段在生成物里没有默认值——新建节点的 x / y / width / height 由 `NodePlacement` 给，
 * 不再由前端猜一份 320×168。
 */
export function createFieldDefaults(type: NodeType): FieldRecord {
  const result: FieldRecord = {}
  for (const field of declarationsFor(type)) {
    if (field.domain === 'runtime') continue
    if (field.defaultValue === undefined || field.defaultValue === '') continue
    result[field.key] =
      field.kind === 'number'
        ? Number(field.defaultValue)
        : field.kind === 'bool'
          ? field.defaultValue === 'true'
          : field.defaultValue
  }
  return result
}

/** 默认值解析顺序的唯一入口（capability > 静态 > 空）。本轮静态层来自生成物。 */
export function resolveDefault(type: NodeType, key: string, capabilityDefault?: string): FieldValue {
  if (capabilityDefault !== undefined && capabilityDefault !== '') return capabilityDefault
  const declaration = findDeclaration(type, key)
  if (!declaration) return null
  if (declaration.defaultValue === undefined || declaration.defaultValue === '') return null
  if (declaration.kind === 'number') return Number(declaration.defaultValue)
  if (declaration.kind === 'bool') return declaration.defaultValue === 'true'
  return declaration.defaultValue
}