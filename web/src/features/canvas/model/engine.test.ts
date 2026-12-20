import { describe, expect, test } from 'bun:test'
import { resolveDrawingEditor } from './engine'

describe('画布编辑器引擎选择', () => {
  test('excalidraw 映射到自研折线编辑器分支', () => {
    expect(resolveDrawingEditor('excalidraw')).toBe('built-in-strokes')
  })

  test('tldraw 映射到待接入占位分支，不落到未打包编辑器', () => {
    expect(resolveDrawingEditor('tldraw')).toBe('tldraw-pending')
  })
})
