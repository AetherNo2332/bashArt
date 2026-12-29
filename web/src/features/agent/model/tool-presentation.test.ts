import { describe, expect, test } from 'bun:test'
import { toolCategory, CATEGORY_KEY, STATUS_KEY, STATUS_TONE } from './tool-presentation'
import type { ToolStatus } from './tool-presentation'
import type { ToolCallEntry, ToolCategory } from './types'

function call(overrides: Partial<ToolCallEntry> = {}): ToolCallEntry {
  return {
    id: 't1',
    toolName: 'unknown_tool',
    status: 'done',
    ...overrides,
  }
}

describe('toolCategory', () => {
  test('Home 生成工具区分图片与视频', () => {
    expect(CATEGORY_KEY[toolCategory(call({ toolName: 'workbench.image.generate' }))]).toBe('agent.mediaTask.image')
    expect(CATEGORY_KEY[toolCategory(call({ toolName: 'workbench.video.generate' }))]).toBe('agent.mediaTask.video')
  })

  test('显式声明的类别优先', () => {
    expect(toolCategory(call({ category: 'vision' }))).toBe<ToolCategory>('vision')
  })

  test('按工具名推断类别，未知回落 other', () => {
    expect(toolCategory(call({ toolName: 'read_canvas_state' }))).toBe('read')
    expect(toolCategory(call({ toolName: 'describe_image' }))).toBe('vision')
    expect(toolCategory(call({ toolName: 'create_node' }))).toBe('create')
    expect(toolCategory(call({ toolName: 'connect_nodes' }))).toBe('operate')
    expect(toolCategory(call({ toolName: 'note_memory' }))).toBe('info')
    expect(toolCategory(call({ toolName: 'mystery_tool' }))).toBe('other')
  })

  test('类别 / 状态映射 key 与 tone 覆盖全部取值', () => {
    const categories: ToolCategory[] = ['read', 'info', 'vision', 'create', 'operate', 'other']
    for (const category of categories) {
      expect(CATEGORY_KEY[category]).toMatch(/^agent\.message\.tool\.category\./)
    }
    const statuses: ToolStatus[] = ['running', 'done', 'failed', 'noop', 'rejected', 'pending']
    for (const status of statuses) {
      expect(STATUS_KEY[status]).toBeTruthy()
      expect(STATUS_TONE[status]).toBeTruthy()
    }
  })
})
