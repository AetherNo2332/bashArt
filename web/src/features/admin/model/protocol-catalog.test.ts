import { describe, expect, test } from 'bun:test'
import {
  protocolCatalogFailure,
  protocolFailureKey,
  protocolFieldCount,
  protocolMatchesKeyword,
  protocolSelectionIssue,
  protocolSupportsCapability,
  selectProtocolCatalog,
  selectProtocolsForCapability,
} from './protocol-catalog'
import type { ProtocolMetadataDTO } from '@/capabilities/protocol'

function protocol(overrides: Partial<ProtocolMetadataDTO> & { id: string }): ProtocolMetadataDTO {
  return {
    version: '1.0.0',
    name: overrides.id,
    vendor: 'vendor',
    categories: ['text'],
    scopes: ['admin.system-channel'],
    enabled: true,
    ...overrides,
  }
}

const PROTOCOLS: ProtocolMetadataDTO[] = [
  protocol({ id: 'openai', name: 'OpenAI Chat', vendor: 'openai', categories: ['text', 'image'], description: 'OpenAI protocol' }),
  protocol({ id: 'seedance', name: 'Seedance', vendor: 'bytedance', categories: ['video'] }),
  protocol({ id: 'kling', name: 'Kling', vendor: 'kuaishou', categories: ['video'], enabled: false }),
  protocol({ id: 'anthropic', name: 'Anthropic', vendor: 'anthropic', categories: ['text'] }),
  protocol({ id: 'doubao-video', name: 'Doubao Video', vendor: 'bytedance', categories: ['video'] }),
]

describe('协议目录筛选与分组', () => {
  test('按能力过滤且默认排除停用协议', () => {
    expect(selectProtocolsForCapability(PROTOCOLS, 'video').map((item) => item.id)).toEqual([
      'doubao-video',
      'seedance',
    ])
    expect(selectProtocolsForCapability(PROTOCOLS, 'image').map((item) => item.id)).toEqual(['openai'])
    expect(selectProtocolsForCapability(PROTOCOLS, '').length).toBe(4)
  })

  test('按厂商分组：厂商与组内均按名称排序，同厂商聚合', () => {
    const groups = selectProtocolCatalog(PROTOCOLS, { keyword: '', capability: 'video' })
    expect(groups.map((group) => group.vendor)).toEqual(['bytedance'])
    expect(groups[0]?.items.map((item) => item.id)).toEqual(['doubao-video', 'seedance'])
  })

  test('关键字命中的字段覆盖名称 / 厂商 / id / 描述，大小写不敏感', () => {
    expect(protocolMatchesKeyword(PROTOCOLS[0]!, 'openai')).toBe(true)
    expect(protocolMatchesKeyword(PROTOCOLS[0]!, 'PROTOCOL')).toBe(true)
    expect(protocolMatchesKeyword(PROTOCOLS[1]!, 'seed')).toBe(true)
    expect(protocolMatchesKeyword(PROTOCOLS[1]!, 'openai')).toBe(false)
    const groups = selectProtocolCatalog(PROTOCOLS, { keyword: 'bytedance', capability: '' })
    expect(groups).toHaveLength(1)
    expect(groups[0]?.items.map((item) => item.id)).toEqual(['doubao-video', 'seedance'])
  })

  test('includeDisabled 时包含已停用协议', () => {
    const groups = selectProtocolCatalog(PROTOCOLS, {
      keyword: '',
      capability: 'video',
      includeDisabled: true,
    })
    const ids = groups.flatMap((group) => group.items.map((item) => item.id)).sort()
    expect(ids).toEqual(['doubao-video', 'kling', 'seedance'])
  })

  test('未知能力或空关键字无命中时返回空数组', () => {
    expect(selectProtocolCatalog(PROTOCOLS, { keyword: '', capability: 'audio' })).toEqual([])
    expect(protocolSupportsCapability(PROTOCOLS[0]!, 'IMAGE')).toBe(true)
  })
})

describe('协议选择合法性与失败分类', () => {
  test('选定协议问题分类：空 / 不存在 / 已停用 / 能力不匹配 / 合法', () => {
    expect(protocolSelectionIssue(PROTOCOLS, 'video', '')).toBe('empty')
    expect(protocolSelectionIssue(PROTOCOLS, 'video', 'missing')).toBe('not_found')
    expect(protocolSelectionIssue(PROTOCOLS, 'video', 'kling')).toBe('disabled')
    expect(protocolSelectionIssue(PROTOCOLS, 'video', 'openai')).toBe('capability_mismatch')
    expect(protocolSelectionIssue(PROTOCOLS, 'video', 'seedance')).toBeNull()
  })

  test('目录为空时不伪造问题结论；协议 id 为空仍判定为空', () => {
    expect(protocolSelectionIssue([], 'video', 'seedance')).toBeNull()
    expect(protocolSelectionIssue([], 'video', '  ')).toBe('empty')
  })

  test('错误归一：字符串消息归 unknown，分类错误保留 kind，空值返回 null', () => {
    expect(protocolCatalogFailure('')).toBeNull()
    expect(protocolCatalogFailure(null)).toBeNull()
    expect(protocolCatalogFailure('boom')).toEqual({ kind: 'unknown', message: 'boom' })
    expect(protocolCatalogFailure({ kind: 'forbidden', message: 'denied' })).toEqual({
      kind: 'forbidden',
      message: 'denied',
    })
    expect(protocolCatalogFailure({ message: 'no kind' })).toEqual({ kind: 'unknown', message: 'no kind' })
  })

  test('失败 kind 映射到分类文案 key，未知 kind 归 unknown', () => {
    expect(protocolFailureKey('unauthenticated')).toBe('admin.channelWorkspace.protocolPicker.error.unauthenticated')
    expect(protocolFailureKey('network')).toBe('admin.channelWorkspace.protocolPicker.error.network')
    expect(protocolFailureKey('weird')).toBe('admin.channelWorkspace.protocolPicker.error.unknown')
  })

  test('统计协议声明的能力字段数量（含嵌套 references / parameters）', () => {
    const withSpec = protocol({
      id: 'rich',
      capabilities: {
        resolutions: { control: 'select', kind: 'resolution', values: ['720p', '1080p'] },
        references: { image: { control: 'number', kind: 'reference' } },
        parameters: {
          quality: { control: 'select', kind: 'quality' },
          duration: { control: 'number', kind: 'duration' },
        },
      },
    })
    expect(protocolFieldCount(withSpec)).toBe(4)
    expect(protocolFieldCount(protocol({ id: 'plain' }))).toBe(0)
  })
})
