import { describe, expect, test } from 'bun:test'
import { BADGE_CONFIG, BADGE_MOTION, inferNodeStatusKind } from './node-status-content'
import type { CanvasNode } from '../model/types'

/**
 * 状态角标外观锁定：对照老 NodeStatusBadge（canvas-node.tsx:880-903）与
 * .canvas-node-status-chip 系列 CSS（globals.css:14424-14488）。
 */

function nodeWith(runtime: Record<string, unknown>, type: CanvasNode['type'] = 'image'): CanvasNode {
  return {
    id: 'n1',
    type,
    rawType: type,
    scopeId: null,
    version: 1,
    fields: { x: 0, y: 0, width: 200, height: 160 },
    settings: {},
    runtime,
    slots: {},
  }
}

describe('角标动效（老 globals.css:14452-14488）', () => {
  test('loading 6px 圆点 1.4s ease-in-out 无限脉冲', () => {
    expect(BADGE_CONFIG.loading.shape).toBe('dot')
    expect(BADGE_MOTION.loading.name).toBe('bc-status-pulse')
    expect(BADGE_MOTION.loading.style.animationDuration).toBe('1.4s')
    expect(BADGE_MOTION.loading.style.animationTimingFunction).toBe('ease-in-out')
    expect(BADGE_MOTION.loading.style.animationIterationCount).toBe('infinite')
  })

  test('success 实心成功色 + 2.4s ease-out done-chip', () => {
    expect(BADGE_CONFIG.success.shape).toBe('icon')
    expect(BADGE_CONFIG.success.className).toContain('bg-success')
    expect(BADGE_CONFIG.success.className).toContain('text-inverse')
    expect(BADGE_MOTION.success.name).toBe('bc-done-chip')
    expect(BADGE_MOTION.success.style.animationDuration).toBe('2.4s')
    expect(BADGE_MOTION.success.style.animationFillMode).toBe('both')
  })

  test('pill 形：所有角标共用 rounded-full 由组件施加（此处仅校验语义配色 token）', () => {
    expect(BADGE_CONFIG.error.className).toContain('bg-danger-soft')
    expect(BADGE_CONFIG.locked.className).toContain('bg-line-subtle')
  })
})

describe('inferNodeStatusKind 状态归类（角标取数的入口）', () => {
  test('running/loading → loading，error → error', () => {
    expect(inferNodeStatusKind(nodeWith({ status: 'running' }))).toBe('loading')
    expect(inferNodeStatusKind(nodeWith({ status: 'loading' }))).toBe('loading')
    expect(inferNodeStatusKind(nodeWith({ status: 'error' }))).toBe('error')
  })

  test('无运行态、已知类型 → null（走内容体，不显示角标）', () => {
    expect(inferNodeStatusKind(nodeWith({ status: 'idle' }))).toBeNull()
  })
})
