import { describe, expect, test } from 'bun:test'
import { readFileSync, readdirSync } from 'node:fs'
import { dirname, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'
import { Window } from 'happy-dom'
import type { CanvasNode } from '../model/types'

/**
 * 节点状态渲染（ui 层）。
 *
 * 判定与文案键在 model/node-status.ts，动效真源在 styles.css，本层只渲染。
 * 这里锁两件事：渲染结果不变（class / 文案），以及 ui 层不再夹带映射表与内联样式。
 */

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.IS_REACT_ACT_ENVIRONMENT = true

const here = dirname(fileURLToPath(import.meta.url))
const canvasDir = join(here, '..')

/** 域内生产源文件（测试文件本身不算，避免自证）。 */
function sourceFiles(dir: string): string[] {
  const out: string[] = []
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name)
    if (entry.isDirectory()) out.push(...sourceFiles(full))
    else if (/\.(ts|tsx)$/.test(entry.name) && !/\.test\.(ts|tsx)$/.test(entry.name)) out.push(full)
  }
  return out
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

async function mountBadge(kind: 'loading' | 'error' | 'success' | 'locked') {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { NodeStatusBadge } = await import('./node-status-content')

  await initI18n({ areas: ['canvas'] })
  const container = win.document.createElement('div')
  win.document.body.appendChild(container)
  const root = createRoot(container as unknown as HTMLDivElement)
  await act(async () => {
    root.render(createElement(NodeStatusBadge, { kind }))
  })
  return {
    container,
    chip: container.querySelector('div') as unknown as HTMLElement,
    cleanup: async () => {
      await act(async () => root.unmount())
      container.remove()
    },
  }
}

async function mountContent(node: CanvasNode) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { NodeStatusContent } = await import('./node-status-content')

  await initI18n({ areas: ['canvas'] })
  const container = win.document.createElement('div')
  win.document.body.appendChild(container)
  const root = createRoot(container as unknown as HTMLDivElement)
  await act(async () => {
    root.render(createElement(NodeStatusContent, { node }))
  })
  return {
    container,
    cleanup: async () => {
      await act(async () => root.unmount())
      container.remove()
    },
  }
}

describe('状态角标渲染', () => {
  test('loading：圆点挂全局脉冲类，组件不再注入内联样式', async () => {
    const { container, chip, cleanup } = await mountBadge('loading')
    const dot = chip.querySelector('span') as unknown as HTMLElement
    expect(dot.className).toContain('bc-node-badge-pulse')
    expect(chip.className).toContain('bg-info-soft')
    expect(container.querySelectorAll('style').length).toBe(0)
    await cleanup()
  })

  test('success：整枚 chip 挂入场类，文案不变', async () => {
    const { chip, cleanup } = await mountBadge('success')
    const { t } = await import('@/i18n')
    expect(chip.className).toContain('bc-node-badge-done')
    expect(chip.className).toContain('bg-success')
    expect(chip.getAttribute('title')).toBe(t('canvas.node.media.ready'))
    expect(chip.textContent).toContain(t('canvas.node.media.ready'))
    await cleanup()
  })

  test('error / locked：无动效类', async () => {
    const error = await mountBadge('error')
    expect(error.chip.className).not.toContain('bc-node-badge')
    await error.cleanup()
    const locked = await mountBadge('locked')
    expect(locked.chip.className).not.toContain('bc-node-badge')
    await locked.cleanup()
  })
})

describe('状态内容体渲染', () => {
  test('空态：按节点类型取空态文案', async () => {
    const { container, cleanup } = await mountContent(nodeWith({}, 'image'))
    const { t } = await import('@/i18n')
    expect(container.textContent).toContain(t('canvas.node.empty.image'))
    await cleanup()
  })

  test('未知类型：走类型显示名', async () => {
    const { container, cleanup } = await mountContent(nodeWith({}, 'unknown'))
    const { t } = await import('@/i18n')
    expect(container.textContent).toContain(t('canvas.node.unknown'))
    await cleanup()
  })
})

describe('域内纯度：判定与映射表不在 ui 层，样式不在组件里', () => {
  // 探针在运行时拼装，避免本文件自身命中域内扫描。
  const keyframesNeedle = '@' + 'keyframes'
  const styleTagNeedle = '<' + 'style'

  test('canvas 域生产代码不含内联 keyframes / style 标签', () => {
    const offenders = sourceFiles(canvasDir).filter((file) => {
      const code = readFileSync(file, 'utf8')
      return code.includes(keyframesNeedle) || code.includes(styleTagNeedle)
    })
    expect(offenders.map((file) => relative(canvasDir, file))).toEqual([])
  })

  test('NodeType → MessageKey 映射表在域内只有 model/node-status.ts 一处（ui 层没有）', () => {
    const owners = sourceFiles(canvasDir).filter((file) =>
      /Record<\s*NodeType\s*,\s*MessageKey>/.test(readFileSync(file, 'utf8')),
    )
    expect(owners.map((file) => relative(canvasDir, file).split('\\').join('/'))).toEqual([
      'model/node-status.ts',
    ])
  })
})
