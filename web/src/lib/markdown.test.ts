import { describe, expect, test } from 'bun:test'
import { isSafeHref, parseInline, parseMarkdown } from './markdown'

describe('受限 Markdown 解析', () => {
  test('空 / 空白输入返回空块序列', () => {
    expect(parseMarkdown('')).toEqual([])
    expect(parseMarkdown('   \n\n ')).toEqual([])
    expect(parseMarkdown(null)).toEqual([])
  })

  test('标题层级与段落', () => {
    const blocks = parseMarkdown('# 标题\n\n正文一段')
    expect(blocks).toHaveLength(2)
    expect(blocks[0]).toMatchObject({ kind: 'heading', level: 1 })
    expect(blocks[1]).toMatchObject({ kind: 'paragraph' })
  })

  test('无序与有序列表', () => {
    const ul = parseMarkdown('- 甲\n- 乙')
    expect(ul[0]).toMatchObject({ kind: 'list', ordered: false })
    expect(ul[0]?.kind === 'list' ? ul[0].items : []).toHaveLength(2)

    const ol = parseMarkdown('1. 甲\n2. 乙')
    expect(ol[0]).toMatchObject({ kind: 'list', ordered: true })
  })

  test('引用、分隔线与围栏代码', () => {
    const blocks = parseMarkdown('> 引用\n\n---\n\n```ts\nconst a = 1\n```')
    expect(blocks.map((block) => block.kind)).toEqual(['quote', 'hr', 'code'])
    expect(blocks[2]).toMatchObject({ kind: 'code', language: 'ts', text: 'const a = 1' })
  })

  test('行内 code / strong / em / 链接与转义', () => {
    const inline = parseInline('a `b` **c** *d* [e](https://x.y) \\*f\\*')
    const kinds = inline.map((node) => node.kind)
    expect(kinds).toContain('code')
    expect(kinds).toContain('strong')
    expect(kinds).toContain('em')
    expect(kinds).toContain('link')
    const link = inline.find((node) => node.kind === 'link')
    expect(link && link.kind === 'link' ? link.href : '').toBe('https://x.y')
  })

  test('换行变成硬换行', () => {
    const inline = parseInline('a\nb')
    expect(inline.map((node) => node.kind)).toEqual(['text', 'break', 'text'])
  })

  test('危险协议不放行，只保留标签文字（不可点）', () => {
    expect(isSafeHref('javascript:alert(1)')).toBe(false)
    expect(isSafeHref('data:text/html;base64,AAAA')).toBe(false)
    expect(isSafeHref('vbscript:msgbox')).toBe(false)
    expect(isSafeHref('https://a.b/c')).toBe(true)
    expect(isSafeHref('mailto:a@b.c')).toBe(true)
    expect(isSafeHref('/canvas/x')).toBe(true)
    expect(isSafeHref('//evil.example')).toBe(false)

    const inline = parseInline('[点我](javascript:alert(1))')
    expect(inline.some((node) => node.kind === 'link')).toBe(false)
    const text = inline.map((node) => (node.kind === 'text' ? node.text : '')).join('')
    expect(text).toContain('点我')
  })

  test('表格与内联 HTML 不解析：按段落原文显示', () => {
    const table = parseMarkdown('| a | b |\n| - | - |\n| 1 | 2 |')
    expect(table.every((block) => block.kind === 'paragraph')).toBe(true)
    const html = parseMarkdown('<img src=x onerror=alert(1)>')
    expect(html[0]).toMatchObject({ kind: 'paragraph' })
    expect(JSON.stringify(html)).not.toContain('kind":"link"')
  })
})