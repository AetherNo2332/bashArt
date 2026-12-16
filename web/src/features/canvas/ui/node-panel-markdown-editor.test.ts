import { describe, expect, test } from 'bun:test'
import { isMarkdownSplitWide, MARKDOWN_SPLIT_MIN_WIDTH } from './node-panel-markdown-editor'

describe('Markdown 编辑区分栏降级谓词', () => {
  test('达到阈值做源码 | 预览两栏', () => {
    expect(isMarkdownSplitWide(MARKDOWN_SPLIT_MIN_WIDTH)).toBe(true)
    expect(isMarkdownSplitWide(640)).toBe(true)
  })

  test('低于阈值降级为源码 / 预览切换', () => {
    expect(isMarkdownSplitWide(320)).toBe(false)
    expect(isMarkdownSplitWide(MARKDOWN_SPLIT_MIN_WIDTH - 1)).toBe(false)
  })

  test('未测到宽度时按宽栏处理（首次布局前不闪窄栏）', () => {
    expect(isMarkdownSplitWide(undefined)).toBe(true)
  })
})
