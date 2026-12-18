import { describe, expect, test } from 'bun:test'
import { reasoningPreview } from './reasoning-preview'

describe('reasoningPreview', () => {
  test('取最新一条非空条目首行', () => {
    const preview = reasoningPreview([
      { text: '第一条思路\n第二段' },
      { text: '' },
      { text: '最新一条结论' },
    ])
    expect(preview).toBe('最新一条结论')
  })

  test('剥除加粗、行内 code 与标题符号', () => {
    const preview = reasoningPreview([
      { text: '## **主题** 与 `代码` 标记' },
    ])
    expect(preview).toBe('主题 与 代码 标记')
  })

  test('超过 160 字截断并加省略号', () => {
    const long = '字'.repeat(200)
    const preview = reasoningPreview([{ text: long }])
    expect(preview.length).toBe(161)
    expect(preview.endsWith('…')).toBe(true)
  })

  test('全空返回空串', () => {
    expect(reasoningPreview([{ text: '' }, { text: '   ' }])).toBe('')
  })
})
