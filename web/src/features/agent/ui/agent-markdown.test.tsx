import { describe, expect, test } from 'bun:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { AgentMarkdown } from './agent-markdown'

describe('AgentMarkdown', () => {
  test('renders heading, table, and trailing paragraph in source order', () => {
    const source = [
      '## 一、技能索引',
      '',
      '| 名称 | 入口 |',
      '| --- | --- |',
      '| `ai-film-router` | **SKILL.md** |',
      '',
      '后续说明段落。',
    ].join('\n')

    const html = renderToStaticMarkup(<AgentMarkdown source={source} />)
    const headingIdx = html.indexOf('一、技能索引')
    const tableIdx = html.indexOf('<table')
    const afterIdx = html.indexOf('后续说明段落。')

    expect(headingIdx).toBeGreaterThan(-1)
    expect(tableIdx).toBeGreaterThan(headingIdx)
    expect(afterIdx).toBeGreaterThan(tableIdx)
    expect(html).toContain('<code')
    expect(html).toContain('<strong')
  })

  test('renders checked task items as checked and leaves unchecked items unchecked', () => {
    const source = ['- [x] 已完成', '- [X] 也已完成', '- [ ] 待处理'].join('\n')
    const html = renderToStaticMarkup(<AgentMarkdown source={source} />)
    const checkedMatches = html.match(/checked=""/g) ?? []
    expect(checkedMatches.length).toBe(2)
    expect(html).toContain('待处理')
  })

  test('does not parse pipe lines inside fenced code blocks as tables', () => {
    const source = ['```md', '| col | val |', '| --- | --- |', '| a | b |', '```'].join('\n')
    const html = renderToStaticMarkup(<AgentMarkdown source={source} />)
    expect(html).toContain('<pre')
    expect(html).not.toContain('<table')
  })

  test('does not emit blinking caret classes when streaming', () => {
    const html = renderToStaticMarkup(<AgentMarkdown source="你好世界" streaming />)
    expect(html).not.toContain('animate-agent-caret')
    expect(html).toContain('animate-agent-delta-in')
    expect(html).toContain('你好世界')
  })
})
