import { describe, expect, test } from 'bun:test'
import { renderCsv, sanitizeCsvField } from './csv'

describe('foundation/csv sanitizeCsvField', () => {
  const cases: ReadonlyArray<readonly [string, string]> = [
    ['', ''],
    ['plain', 'plain'],
    ['=HYPERLINK("http://x")', '\'=HYPERLINK("http://x")'],
    ['  +1', '\'  +1'],
    ['\uFEFF-1', '\'\uFEFF-1'],
    ['@mail', '\'@mail'],
    ['a\tb', '\'a\tb'],
    ['a\rb', '\'a\rb'],
    ['a\nb', '\'a\nb'],
    ['   ', '   '],
    ['\u0001=x', '\'\u0001=x'],
    ['\u3000-1', '\'\u3000-1'],
  ]

  for (const [input, want] of cases) {
    test(`${JSON.stringify(input)} → ${JSON.stringify(want)}`, () => {
      expect(sanitizeCsvField(input)).toBe(want)
    })
  }

  test('全空白串保留原样不前缀', () => {
    expect(sanitizeCsvField('   ')).toBe('   ')
  })
})

describe('foundation/csv renderCsv', () => {
  test('公式净化 + 逗号引号 + 换行字段保留 + 行尾换行', () => {
    const result = renderCsv(
      [
        ['id', 'note'],
        ['=cmd', 'plain, comma'],
        ['a', 'line\nbreak'],
      ],
      0,
    )
    expect(result.ok).toBe(true)
    if (!result.ok) return
    expect(result.value).toContain("'=cmd")
    expect(result.value).toContain('"plain, comma"')
    expect(result.value).toContain("'line")
    expect(result.value.endsWith('\n')).toBe(true)
  })

  test('引号字段转义为 ""', () => {
    const result = renderCsv([['say "hi"']], 0)
    expect(result.ok).toBe(true)
    if (!result.ok) return
    expect(result.value).toBe('"say ""hi"""\n')
  })

  test('字面量 \\. 按 Go csv 规则加引号', () => {
    const slashDot = `${String.fromCharCode(92)}.`
    const result = renderCsv([[slashDot]], 0)
    expect(result.ok).toBe(true)
    if (!result.ok) return
    expect(result.value).toBe(`"${slashDot}"\n`)
  })

  test('空 rows 返回空串', () => {
    expect(renderCsv([], 0)).toEqual({ ok: true, value: '' })
  })

  test('maxRows 超限返回 too_many_rows 且不产出', () => {
    const rows = [['a'], ['b'], ['c']]
    expect(renderCsv(rows, 2)).toEqual({ ok: false, error: 'too_many_rows' })
    expect(renderCsv(rows, 0).ok).toBe(true)
  })
})
