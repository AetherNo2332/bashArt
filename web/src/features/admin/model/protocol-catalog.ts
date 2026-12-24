/**
 * 协议目录纯逻辑：按能力 / 关键字筛选、按厂商分组、选择合法性与加载失败分类文案。
 * 无 IO、无 React、无译文；协议目录数据全部来自 `ProtocolMetadataDTO[]`（服务端事实）。
 */

import type { MessageKey } from '@/i18n'
import type { ProtocolMetadataDTO } from '@/capabilities/protocol'

/** 协议是否服务于指定能力；能力为空表示不限。 */
export function protocolSupportsCapability(protocol: ProtocolMetadataDTO, capability: string): boolean {
  const normalized = capability.trim().toLowerCase()
  if (normalized === '') return true
  return protocol.categories.some((category) => category.trim().toLowerCase() === normalized)
}

/** 关键字匹配：协议名、厂商标识、协议 id 与描述（大小写不敏感）。 */
export function protocolMatchesKeyword(protocol: ProtocolMetadataDTO, keyword: string): boolean {
  const query = keyword.trim().toLowerCase()
  if (query === '') return true
  return [protocol.id, protocol.name, protocol.vendor, protocol.description ?? ''].some((field) =>
    field.toLowerCase().includes(query),
  )
}

export interface ProtocolCatalogQuery {
  keyword: string
  capability: string
  /** 是否包含已停用协议；默认只展示启用协议。 */
  includeDisabled?: boolean
}

export interface ProtocolVendorGroup {
  /** 厂商标识；空串表示协议未声明 vendor，由视图层给出兜底文案。 */
  vendor: string
  items: ProtocolMetadataDTO[]
}

function compareProtocols(left: ProtocolMetadataDTO, right: ProtocolMetadataDTO): number {
  const byName = left.name.localeCompare(right.name)
  return byName !== 0 ? byName : left.id.localeCompare(right.id)
}

/** 按条件筛选并按厂商分组（厂商字典序、组内按名称排序）；不修改入参。 */
export function selectProtocolCatalog(
  protocols: readonly ProtocolMetadataDTO[],
  query: ProtocolCatalogQuery,
): ProtocolVendorGroup[] {
  const includeDisabled = query.includeDisabled === true
  const buckets = new Map<string, ProtocolMetadataDTO[]>()
  for (const protocol of protocols) {
    if (!includeDisabled && !protocol.enabled) continue
    if (!protocolSupportsCapability(protocol, query.capability)) continue
    if (!protocolMatchesKeyword(protocol, query.keyword)) continue
    const vendor = protocol.vendor.trim()
    const bucket = buckets.get(vendor)
    if (bucket) bucket.push(protocol)
    else buckets.set(vendor, [protocol])
  }
  return [...buckets.entries()]
    .sort(([left], [right]) => left.localeCompare(right))
    .map(([vendor, items]) => ({ vendor, items: [...items].sort(compareProtocols) }))
}

/** 当前能力下已启用协议（扁平、按名称排序）：用于选择器快速列表与默认候选。 */
export function selectProtocolsForCapability(
  protocols: readonly ProtocolMetadataDTO[],
  capability: string,
): ProtocolMetadataDTO[] {
  return protocols
    .filter((protocol) => protocol.enabled && protocolSupportsCapability(protocol, capability))
    .sort(compareProtocols)
}

/**
 * 选定协议的问题分类：
 * - 协议 id 为空 → `'empty'`；
 * - 目录为空（加载失败 / 尚未到达）→ null（无法判定，不伪造不可用结论）；
 * - 目录非空时依次判：不存在 / 已停用 / 不支持当前能力。
 */
export function protocolSelectionIssue(
  protocols: readonly ProtocolMetadataDTO[],
  capability: string,
  protocolId: string,
): 'empty' | 'not_found' | 'disabled' | 'capability_mismatch' | null {
  if (protocolId.trim() === '') return 'empty'
  if (protocols.length === 0) return null
  const protocol = protocols.find((item) => item.id === protocolId.trim())
  if (!protocol) return 'not_found'
  if (!protocol.enabled) return 'disabled'
  if (!protocolSupportsCapability(protocol, capability)) return 'capability_mismatch'
  return null
}

function isFieldSpec(value: unknown): boolean {
  return (
    typeof value === 'object' &&
    value !== null &&
    !Array.isArray(value) &&
    typeof (value as Record<string, unknown>).control === 'string' &&
    typeof (value as Record<string, unknown>).kind === 'string'
  )
}

/** 协议声明的能力字段数量（标量声明 + references / parameters 嵌套声明），用于卡片摘要。 */
export function protocolFieldCount(protocol: ProtocolMetadataDTO): number {
  const spec = protocol.capabilities
  if (!spec) return 0
  let count = 0
  for (const value of Object.values(spec)) {
    if (isFieldSpec(value)) {
      count += 1
      continue
    }
    if (typeof value === 'object' && value !== null) {
      for (const nested of Object.values(value as Record<string, unknown>)) {
        if (isFieldSpec(nested)) count += 1
      }
    }
  }
  return count
}

/** 协议目录加载失败的分类化描述；`kind` 来自 `ProtocolError.kind`，未知归 unknown。 */
export interface ProtocolCatalogFailure {
  kind: string
  message: string
}

/** 把控制器透传的错误（字符串消息或分类化错误对象）归一为失败描述；无错误返回 null。 */
export function protocolCatalogFailure(error: unknown): ProtocolCatalogFailure | null {
  if (error === null || error === undefined) return null
  if (typeof error === 'string') {
    const message = error.trim()
    return message === '' ? null : { kind: 'unknown', message }
  }
  if (typeof error === 'object') {
    const shaped = error as Partial<{ kind: unknown; message: unknown }>
    const kind = typeof shaped.kind === 'string' && shaped.kind !== '' ? shaped.kind : 'unknown'
    const message = typeof shaped.message === 'string' ? shaped.message : ''
    return { kind, message }
  }
  return null
}

const PROTOCOL_FAILURE_KEYS: Record<string, MessageKey> = {
  unauthenticated: 'admin.channelWorkspace.protocolPicker.error.unauthenticated',
  forbidden: 'admin.channelWorkspace.protocolPicker.error.forbidden',
  unavailable: 'admin.channelWorkspace.protocolPicker.error.unavailable',
  network: 'admin.channelWorkspace.protocolPicker.error.network',
  aborted: 'admin.channelWorkspace.protocolPicker.error.network',
  invalid: 'admin.channelWorkspace.protocolPicker.error.invalid',
  conflict: 'admin.channelWorkspace.protocolPicker.error.conflict',
  unknown: 'admin.channelWorkspace.protocolPicker.error.unknown',
}

/** 协议目录加载失败 kind → 分类文案 key；未登记的 kind 归 unknown。 */
export function protocolFailureKey(kind: string): MessageKey {
  return PROTOCOL_FAILURE_KEYS[kind] ?? PROTOCOL_FAILURE_KEYS.unknown ?? 'admin.channelWorkspace.protocolPicker.error.unknown'
}
