import { describe, expect, test } from 'bun:test'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { BADGE_CONFIG, BADGE_MOTION, emptyLabelKeyFor, inferNodeStatusKind } from './node-status'
import type { CanvasNode, NodeType } from './types'

/**
 * 节点状态轴（模型层）：判定分支 + 文案键 + 角标形态声明。
 *
 * 动效真源在 styles.css（keyframes 与动效类），本文件只持有类名，
 * 这里断言两边对得上，且节奏与旧的组件内联样式一致。
 */

const here = dirname(fileURLToPath(import.meta.url))
const styles = readFileSync(join(here, '..', '..', '..', 'styles.css'), 'utf8')

/** 取一段 CSS 声明块（含表头），用于断言真源里确实有这条规则。 */
function cssBlock(css: string, header: string): string {
  const start = css.indexOf(header)
  if (start < 0) return ''
  let depth = 0
  for (let i = css.indexOf('{', start); i < css.length; i += 1) {
    if (css[i] === '{') depth += 1
    else if (css[i] === '}') {
      depth -= 1
      if (depth === 0) return css.slice(start, i + 1)
    }
  }
  return ''
}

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

describe('inferNodeStatusKind 状态归类（角标取数的入口）', () => {
  test('running/loading → loading，error → error', () => {
    expect(inferNodeStatusKind(nodeWith({ status: 'running' }))).toBe('loading')
    expect(inferNodeStatusKind(nodeWith({ status: 'loading' }))).toBe('loading')
    expect(inferNodeStatusKind(nodeWith({ status: 'error' }))).toBe('error')
  })

  test('审核 / 离线标记各自归类', () => {
    expect(inferNodeStatusKind(nodeWith({ moderation: 'rejected' }))).toBe('moderation')
    expect(inferNodeStatusKind(nodeWith({ offline: true }))).toBe('offline')
  })

  test('未知类型 → unknown', () => {
    expect(inferNodeStatusKind(nodeWith({}, 'unknown'))).toBe('unknown')
  })

  test('无运行态、已知类型 → null（走内容体，不显示角标）', () => {
    expect(inferNodeStatusKind(nodeWith({ status: 'idle' }))).toBeNull()
    expect(inferNodeStatusKind(nodeWith({}))).toBeNull()
  })

  test('status 非字符串按无运行态处理', () => {
    expect(inferNodeStatusKind(nodeWith({ status: 1 }))).toBeNull()
  })

  test('优先级：status 先于审核 / 离线标记', () => {
    expect(inferNodeStatusKind(nodeWith({ status: 'error', moderation: 'rejected' }))).toBe('error')
    expect(inferNodeStatusKind(nodeWith({ moderation: 'rejected', offline: true }))).toBe('moderation')
  })
})

describe('emptyLabelKeyFor 空态占位文案（按节点类型）', () => {
  test('各类型取自己的空态文案', () => {
    expect(emptyLabelKeyFor('text')).toBe('canvas.node.empty.text')
    expect(emptyLabelKeyFor('image')).toBe('canvas.node.empty.image')
    expect(emptyLabelKeyFor('video')).toBe('canvas.node.empty.video')
    expect(emptyLabelKeyFor('audio')).toBe('canvas.node.empty.audio')
    expect(emptyLabelKeyFor('draw')).toBe('canvas.node.empty.draw')
    expect(emptyLabelKeyFor('frame')).toBe('canvas.node.empty.frame')
    expect(emptyLabelKeyFor('submap')).toBe('canvas.node.empty.submap')
  })

  test('未知类型走类型显示名，未登记类型兜底空态文案', () => {
    expect(emptyLabelKeyFor('unknown')).toBe('canvas.node.unknown')
    expect(emptyLabelKeyFor('convert' as NodeType)).toBe('canvas.node.empty.text')
  })
})

describe('角标形态声明', () => {
  test('loading 6px 圆点，success 实心成功色', () => {
    expect(BADGE_CONFIG.loading.shape).toBe('dot')
    expect(BADGE_CONFIG.loading.className).toBe('bg-info-soft text-info')
    expect(BADGE_CONFIG.loading.labelKey).toBe('canvas.node.loading')
    expect(BADGE_CONFIG.success.shape).toBe('icon')
    expect(BADGE_CONFIG.success.className).toContain('bg-success')
    expect(BADGE_CONFIG.success.className).toContain('text-inverse')
    expect(BADGE_CONFIG.success.labelKey).toBe('canvas.node.media.ready')
  })

  test('pill 形：所有角标共用 rounded-full 由组件施加（此处仅校验语义配色 token）', () => {
    expect(BADGE_CONFIG.error.className).toContain('bg-danger-soft')
    expect(BADGE_CONFIG.locked.className).toContain('bg-line-subtle')
  })
})

describe('动效真源在 styles.css（组件只引用全局类）', () => {
  test('loading 圆点 1.4s ease-in-out 无限脉冲', () => {
    expect(BADGE_MOTION.loading.className).toBe('bc-node-badge-pulse')
    expect(cssBlock(styles, '.bc-node-badge-pulse')).toContain(
      'animation: bc-status-pulse 1.4s ease-in-out infinite',
    )
    const keyframes = cssBlock(styles, 'keyframes bc-status-pulse')
    expect(keyframes).toContain('opacity: 0.35')
    expect(keyframes).toContain('opacity: 1')
  })

  test('success 实心 chip 2.4s ease-out done-chip', () => {
    expect(BADGE_MOTION.success.className).toBe('bc-node-badge-done')
    expect(cssBlock(styles, '.bc-node-badge-done')).toContain(
      'animation: bc-done-chip 2.4s var(--motion-ease-out) both',
    )
    const keyframes = cssBlock(styles, 'keyframes bc-done-chip')
    expect(keyframes).toContain('translateY(-4px) scale(0.92)')
    expect(keyframes).toContain('translateY(-2px)')
  })
})
