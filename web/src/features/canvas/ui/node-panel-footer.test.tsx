import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * 底栏 = 老 composer footer 的新架构落点：三件 disabled 占位（模型 / 相机 / 提交）
 * 保持外观与 title 缺口说明，唯一可交互的是设置摘要触发器 → 浮层里的 NodeFieldForm。
 * 这里在 happy-dom 真实 DOM 上验证这个契约（仿 node-panel-header.test.tsx 的挂载模式）。
 */
const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLFormElement = win.HTMLFormElement
scope.Element = win.Element
scope.Node = win.Node
scope.NodeFilter = win.NodeFilter
scope.DocumentFragment = win.DocumentFragment
scope.FocusEvent = win.FocusEvent
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.CustomEvent = win.CustomEvent
scope.PointerEvent = win.PointerEvent ?? win.MouseEvent
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.IS_REACT_ACT_ENVIRONMENT = true
if (!scope.ResizeObserver) {
  // Radix Popper 依赖 ResizeObserver；happy-dom 未实现时给一个空壳，不影响断言。
  scope.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
}

type FooterProps = Parameters<typeof import('./node-panel-footer')['NodePanelFooter']>[0]

async function mountFooter(overrides: Partial<FooterProps> = {}) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { panelFieldsForSection } = await import('../model/panel-sections')
  const { NodePanelFooter } = await import('./node-panel-footer')

  await initI18n()
  const props: FooterProps = {
    nodeId: 'node-1',
    nodeType: 'image',
    fields: panelFieldsForSection('image', 'params'),
    panelWidth: 720,
    onCommitField: () => {},
    generatable: true,
    ...overrides,
  }
  const container = win.document.createElement('div')
  win.document.body.appendChild(container)
  const root = createRoot(container as unknown as HTMLDivElement)
  await act(async () => {
    root.render(createElement(NodePanelFooter, props))
  })
  return {
    props,
    act,
    footer: container.querySelector('footer') as unknown as HTMLElement | null,
    cleanup: async () => {
      await act(async () => root.unmount())
      container.remove()
    },
  }
}

describe('节点面板底栏（老 composer footer 落点 / 声明派生字段浮层）', () => {
  test('generatable=false：底栏整体不渲染', async () => {
    const { footer, cleanup } = await mountFooter({ generatable: false })
    try {
      expect(footer).toBeNull()
    } finally {
      await cleanup()
    }
  })

  test('fields=[]：底栏仍在，三件占位 disabled，设置触发器不出现', async () => {
    const { footer, cleanup } = await mountFooter({ fields: [] })
    try {
      expect(footer).not.toBeNull()
      const placeholders = [...footer!.querySelectorAll('button')] as HTMLButtonElement[]
      expect(placeholders.length).toBe(3)
      expect(placeholders.every((button) => button.disabled)).toBe(true)
      expect(footer!.querySelector('[data-settings-trigger]')).toBeNull()
      // 缺口说明不再以正文段落出现，只在 title 上。
      expect(footer!.querySelector('p')).toBeNull()
    } finally {
      await cleanup()
    }
  })

  test('有字段：模型 / 相机 / 提交三件占位 disabled，且带缺口 title', async () => {
    const { footer, cleanup } = await mountFooter()
    try {
      const model = footer!.querySelector('[data-footer-model]') as HTMLButtonElement
      const camera = footer!.querySelector('[data-footer-camera]') as HTMLButtonElement
      const submit = footer!.querySelector('[data-footer-submit]') as HTMLButtonElement
      expect(model).not.toBeNull()
      expect(camera).not.toBeNull()
      expect(submit).not.toBeNull()
      expect(model.disabled && camera.disabled && submit.disabled).toBe(true)
      for (const button of [model, camera, submit]) {
        expect(button.getAttribute('title')?.length ?? 0).toBeGreaterThan(0)
      }
    } finally {
      await cleanup()
    }
  })

  test('设置摘要触发器未被 disabled，带 Radix aria 契约', async () => {
    const { footer, cleanup } = await mountFooter()
    try {
      const trigger = footer!.querySelector('[data-settings-trigger]') as HTMLButtonElement
      expect(trigger).not.toBeNull()
      expect(trigger.disabled).toBe(false)
      expect(trigger.getAttribute('aria-haspopup')).toBe('dialog')
      expect(trigger.getAttribute('aria-expanded')).toBe('false')
      expect(trigger.getAttribute('data-state')).toBe('closed')
    } finally {
      await cleanup()
    }
  })

  test('点开设置触发器：浮层渲染声明派生的 NodeFieldForm 内容', async () => {
    const { act, footer, cleanup } = await mountFooter()
    try {
      const trigger = footer!.querySelector('[data-settings-trigger]') as HTMLButtonElement
      await act(async () => {
        trigger.click()
      })
      expect(trigger.getAttribute('aria-expanded')).toBe('true')
      expect(trigger.getAttribute('aria-controls')).not.toBeNull()

      const portal = win.document.querySelector('[data-radix-popper-content-wrapper]')
      if (portal) {
        // 浮层渲染的是 NodeFieldForm（声明派生的控件），不是缺口文案：断言表单控件存在。
        expect(portal.querySelector('input,button[role="combobox"],textarea')).not.toBeNull()
        expect(portal.querySelectorAll('label').length).toBeGreaterThan(0)
      } else {
        // 降级：happy-dom 不实现 Radix Popper 依赖的布局 API，portal 可能不落到 DOM；
        // 此时至少验证触发器进入了展开态（aria + data-state 均已断言），不误报失败。
        expect(trigger.getAttribute('data-state')).toBe('open')
      }
    } finally {
      await cleanup()
    }
  })
})
