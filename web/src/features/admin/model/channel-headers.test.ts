import { describe, expect, test } from 'bun:test'
import {
  CHANNEL_HEADER_ISSUE_KEYS,
  MAX_CHANNEL_HEADERS,
  buildChannelHeadersJson,
  headerIssueKey,
  isSensitiveHeaderName,
  maskHeaderValue,
  parseChannelHeadersJson,
  validateChannelHeaders,
  type ChannelHeaderIssueCode,
  type ChannelHeaderRow,
} from './channel-headers'

function row(name: string, value: string): ChannelHeaderRow {
  return { name, value }
}

describe('channel-headers 纯逻辑', () => {
  test('合法行归一：名称与值 trim、大小写不敏感保留原键名、敏感头计数', () => {
    const result = validateChannelHeaders([
      row(' x-b ', ' 2 '),
      row('X-Api-Key', 'secret-value'),
      row('X-Custom-Header', 'plain'),
    ])
    expect(result).toEqual({
      ok: true,
      headers: { 'x-b': '2', 'X-Api-Key': 'secret-value', 'X-Custom-Header': 'plain' },
      sensitiveCount: 1,
    })
  })

  test('规范 headers_json：按名称小写字典序稳定排序，空草稿 / 空白行不提交', () => {
    const built = buildChannelHeadersJson([row('x-b', '2'), row('X-Api-Key', 'k')])
    expect(built).toEqual({
      ok: true,
      headers: { 'X-Api-Key': 'k', 'x-b': '2' },
      headersJson: '{"X-Api-Key":"k","x-b":"2"}',
      sensitiveCount: 1,
    })
    const empty = buildChannelHeadersJson([row('', ''), row('   ', '   ')])
    expect(empty).toEqual({ ok: true, headers: {}, headersJson: undefined, sensitiveCount: 0 })
    expect(buildChannelHeadersJson([])).toEqual({
      ok: true,
      headers: {},
      headersJson: undefined,
      sensitiveCount: 0,
    })
  })

  test('空 key：有值无名报 empty_name，完全空白行忽略', () => {
    const result = validateChannelHeaders([row('', 'orphan-value'), row('', '')])
    expect(result).toEqual({
      ok: false,
      rowIssues: [{ rowIndex: 0, code: 'empty_name' }],
      formIssue: null,
    })
  })

  test('非法头名：空格、冒号、非 ASCII 名称均拒绝', () => {
    expect(validateChannelHeaders([row('Bad Name', 'v')])).toEqual({
      ok: false,
      rowIssues: [{ rowIndex: 0, code: 'invalid_name' }],
      formIssue: null,
    })
    expect(validateChannelHeaders([row('X:Y', 'v')])).toEqual({
      ok: false,
      rowIssues: [{ rowIndex: 0, code: 'invalid_name' }],
      formIssue: null,
    })
    expect(validateChannelHeaders([row('非法头', 'v')])).toEqual({
      ok: false,
      rowIssues: [{ rowIndex: 0, code: 'invalid_name' }],
      formIssue: null,
    })
  })

  test('重复 key：大小写不敏感，第二行报 duplicate_name', () => {
    const result = validateChannelHeaders([row('X-Api-Key', 'a'), row('x-api-key', 'b')])
    expect(result).toEqual({
      ok: false,
      rowIssues: [{ rowIndex: 1, code: 'duplicate_name' }],
      formIssue: null,
    })
  })

  test('值类型：非字符串值报 invalid_value（行草稿与 JSON 解析两条路径）', () => {
    const badRow = { name: 'X-Test', value: 42 } as unknown as ChannelHeaderRow
    expect(validateChannelHeaders([badRow])).toEqual({
      ok: false,
      rowIssues: [{ rowIndex: 0, code: 'invalid_value' }],
      formIssue: null,
    })
    const noValue = { name: '', value: 7 } as unknown as ChannelHeaderRow
    expect(validateChannelHeaders([noValue])).toEqual({
      ok: false,
      rowIssues: [{ rowIndex: 0, code: 'invalid_value' }],
      formIssue: null,
    })
    expect(parseChannelHeadersJson('{"X-Test":42}')).toEqual({ ok: false, code: 'invalid_value' })
  })

  test('值内容：控制字符与换行报 control_char', () => {
    expect(validateChannelHeaders([row('X-Test', 'ok')]).ok).toBe(true)
    const result = validateChannelHeaders([row('X-Test', 'line1\nline2')])
    expect(result).toEqual({
      ok: false,
      rowIssues: [{ rowIndex: 0, code: 'control_char' }],
      formIssue: null,
    })
    const bell = validateChannelHeaders([row('X-Test', 'a\u0007b')])
    expect(bell).toEqual({
      ok: false,
      rowIssues: [{ rowIndex: 0, code: 'control_char' }],
      formIssue: null,
    })
  })

  test('长度与数量上限：超数量 / 名称过长 / 值过长 / 总字节超限分类拒绝', () => {
    const tooMany = Array.from({ length: MAX_CHANNEL_HEADERS + 1 }, (_, index) => row(`X-H-${index}`, 'v'))
    expect(validateChannelHeaders(tooMany)).toEqual({ ok: false, rowIssues: [], formIssue: 'too_many' })

    const longName = validateChannelHeaders([row(`X-${'a'.repeat(130)}`, 'v')])
    expect(longName).toEqual({ ok: false, rowIssues: [{ rowIndex: 0, code: 'too_long' }], formIssue: null })

    const longValue = validateChannelHeaders([row('X-Long', 'a'.repeat(4097))])
    expect(longValue).toEqual({ ok: false, rowIssues: [{ rowIndex: 0, code: 'too_long' }], formIssue: null })

    const bigRows = Array.from({ length: 5 }, (_, index) => row(`X-Big-${index}`, 'a'.repeat(4000)))
    const total = validateChannelHeaders(bigRows)
    expect(total.ok).toBe(false)
    if (!total.ok) expect(total.formIssue).toBe('total_too_large')
  })

  test('敏感头标记与脱敏建议：常见凭证头命中，普通头不命中', () => {
    expect(isSensitiveHeaderName('Authorization')).toBe(true)
    expect(isSensitiveHeaderName('proxy-authorization')).toBe(true)
    expect(isSensitiveHeaderName('Cookie')).toBe(true)
    expect(isSensitiveHeaderName('X-Api-Key')).toBe(true)
    expect(isSensitiveHeaderName('X-Auth-Token')).toBe(true)
    expect(isSensitiveHeaderName('X-Custom-Header')).toBe(false)
    expect(isSensitiveHeaderName('Content-Type')).toBe(false)
    expect(isSensitiveHeaderName('   ')).toBe(false)
    expect(maskHeaderValue('sk-secret')).toBe('••••••')
    expect(maskHeaderValue('')).toBe('')
  })

  test('headers_json 解析：合法回填、空串空行、非法 JSON / 形状 / 头名分类拒绝', () => {
    expect(parseChannelHeadersJson('')).toEqual({ ok: true, rows: [], headers: {}, sensitiveCount: 0 })
    expect(parseChannelHeadersJson('{"Authorization":"Bearer x","X-A":"1"}')).toEqual({
      ok: true,
      rows: [row('Authorization', 'Bearer x'), row('X-A', '1')],
      headers: { Authorization: 'Bearer x', 'X-A': '1' },
      sensitiveCount: 1,
    })
    expect(parseChannelHeadersJson('{bad')).toEqual({ ok: false, code: 'invalid_json' })
    expect(parseChannelHeadersJson('[]')).toEqual({ ok: false, code: 'invalid_shape' })
    expect(parseChannelHeadersJson('"text"')).toEqual({ ok: false, code: 'invalid_shape' })
    expect(parseChannelHeadersJson('{"Bad Key":"1"}')).toEqual({ ok: false, code: 'invalid_name' })
    expect(parseChannelHeadersJson('null')).toEqual({ ok: false, code: 'invalid_shape' })
  })

  test('分类化错误码映射到 i18n key（无缺失）', () => {
    const codes: ChannelHeaderIssueCode[] = [
      'too_many',
      'empty_name',
      'invalid_name',
      'duplicate_name',
      'invalid_value',
      'control_char',
      'too_long',
      'total_too_large',
      'serialize_failed',
    ]
    for (const code of codes) {
      expect(headerIssueKey(code)).toBe(CHANNEL_HEADER_ISSUE_KEYS[code])
      expect(headerIssueKey(code).startsWith('admin.channelWorkspace.headers.error.')).toBe(true)
    }
  })

  test('序列化失败：JSON.stringify 抛错时返回 serialize_failed，不假成功', () => {
    const json = JSON as unknown as { stringify: typeof JSON.stringify }
    const original = json.stringify
    try {
      json.stringify = (() => {
        throw new Error('boom')
      }) as typeof JSON.stringify
      expect(buildChannelHeadersJson([row('X-A', '1')])).toEqual({
        ok: false,
        rowIssues: [],
        formIssue: 'serialize_failed',
      })
    } finally {
      json.stringify = original
    }
  })
})
