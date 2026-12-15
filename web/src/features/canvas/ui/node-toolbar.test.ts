import { describe, expect, test } from 'bun:test'
import type { CanvasNode } from '../model/types'
import {
  clampToolbarCenter,
  shouldShowNodeToolbar,
  toolbarLevelFor,
} from './node-toolbar'

function fixtureNode(over: Partial<CanvasNode> = {}): CanvasNode {
  return {
    id: 'n1',
    type: 'text',
    rawType: 'text',
    scopeId: null,
    version: 1,
    fields: { x: 0, y: 0, width: 300, height: 200, locked: false },
    settings: {},
    runtime: {},
    slots: {},
    ...over,
  }
}

describe('toolbarLevelFor 紧凑档', () => {
  test('宽节点全量档，窄节点收次级动作，中间档只留图标', () => {
    expect(toolbarLevelFor(400)).toBe(0)
    expect(toolbarLevelFor(300)).toBe(1)
    expect(toolbarLevelFor(100)).toBe(2)
  })
})

describe('clampToolbarCenter 水平夹取', () => {
  test('中点在容器内保持原值', () => {
    expect(clampToolbarCenter(100, 160, 800)).toBe(100)
  })

  test('贴左边缘时夹到半边宽', () => {
    expect(clampToolbarCenter(10, 160, 800)).toBe(80)
  })

  test('贴右边缘时夹到容器宽减半', () => {
    expect(clampToolbarCenter(790, 160, 800)).toBe(720)
  })
})

describe('shouldShowNodeToolbar 触发谓词', () => {
  const base = { node: fixtureNode(), dragging: false, editableFocus: false }

  test('单选非容器浮出', () => {
    expect(shouldShowNodeToolbar({ ...base, selection: ['n1'] })).toBe(true)
  })

  test('多选不浮出', () => {
    expect(shouldShowNodeToolbar({ ...base, selection: ['n1', 'n2'] })).toBe(false)
  })

  test('选中的不是本节点不浮出', () => {
    expect(shouldShowNodeToolbar({ ...base, selection: ['n2'] })).toBe(false)
  })

  test('frame / submap 容器不浮出', () => {
    expect(
      shouldShowNodeToolbar({ ...base, selection: ['n1'], node: fixtureNode({ type: 'frame' }) }),
    ).toBe(false)
    expect(
      shouldShowNodeToolbar({ ...base, selection: ['n1'], node: fixtureNode({ type: 'submap' }) }),
    ).toBe(false)
  })

  test('拖拽中不浮出', () => {
    expect(shouldShowNodeToolbar({ ...base, selection: ['n1'], dragging: true })).toBe(false)
  })

  test('面板输入聚焦时不浮出', () => {
    expect(shouldShowNodeToolbar({ ...base, selection: ['n1'], editableFocus: true })).toBe(false)
  })
})
