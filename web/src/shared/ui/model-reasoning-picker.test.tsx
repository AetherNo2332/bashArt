import { describe, expect, test } from 'bun:test'
import { createElement, useState } from 'react'
import { Window } from 'happy-dom'
import type { ReasoningLevel } from '@/lib/reasoning-levels'

const win = new Window({ url: 'http://localhost:5273/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.SVGElement = win.SVGElement
scope.Element = win.Element
scope.Node = win.Node
scope.NodeFilter = win.NodeFilter
scope.Event = win.Event
scope.CustomEvent = win.CustomEvent
scope.EventTarget = win.EventTarget
scope.FocusEvent = win.FocusEvent
scope.PointerEvent = win.PointerEvent ?? win.MouseEvent
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.DocumentFragment = win.DocumentFragment
scope.MutationObserver = win.MutationObserver
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver

async function mountPicker(initialModel = 'm1', initialLevel: ReasoningLevel = 'high') {
  const { act } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { ModelReasoningPicker } = await import('./model-reasoning-picker')

  await initI18n()
  await changeLocale('zh-CN')

  const models = [
    {
      id: 'm1',
      label: 'DeepSeek V4.1 Flash',
      reasoning: { supported: true, levels: ['low', 'high', 'max'], default: 'high' },
    },
    {
      id: 'm2',
      label: 'Plain Model',
      reasoning: { supported: false, levels: [] },
    },
  ]

  function Harness() {
    const [modelId, setModelId] = useState(initialModel)
    const [level, setLevel] = useState<ReasoningLevel>(initialLevel)
    return createElement(ModelReasoningPicker, {
      models,
      modelId,
      reasoningLevel: level,
      onModelChange: setModelId,
      onReasoningChange: setLevel,
      modelPlaceholder: '选择模型',
      modelUnavailableLabel: '无可用模型',
      modelAriaLabel: '对话模型',
      reasoningAriaLabel: '推理强度',
    })
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(createElement(Harness))
  })

  const click = async (el: unknown) => {
    expect(el).not.toBeNull()
    await act(async () => {
      ;(el as { dispatchEvent(event: Event): boolean }).dispatchEvent(
        new win.MouseEvent('click', { bubbles: true }) as unknown as Event,
      )
      await Promise.resolve()
    })
  }

  const keydown = async (el: unknown, key: string) => {
    expect(el).not.toBeNull()
    await act(async () => {
      ;(el as { dispatchEvent(event: Event): boolean }).dispatchEvent(
        new win.KeyboardEvent('keydown', { key, bubbles: true }) as unknown as Event,
      )
      await Promise.resolve()
    })
  }

  const cleanup = async () => {
    await act(async () => {
      root.unmount()
    })
    host.remove()
    win.document.body.innerHTML = ''
  }

  return { host, click, keydown, cleanup }
}

describe('ModelReasoningPicker', () => {
  test('单触发器合并展示模型与推理强度，无闪电与 ∞ 按钮，支持极限档星尘动画与键盘微调', async () => {
    const view = await mountPicker('m1', 'high')
    try {
      const trigger = view.host.querySelector('[aria-label="对话模型 / 推理强度"]')
      expect(trigger).not.toBeNull()
      expect(view.host.querySelectorAll('button').length).toBe(1)
      expect(trigger?.textContent).toContain('DeepSeek V4.1 Flash')
      expect(trigger?.textContent).toContain('深入')

      await view.click(trigger)
      const slider = win.document.querySelector('[role="slider"]')
      expect(slider).not.toBeNull()
      expect(slider?.getAttribute('aria-valuetext')).toBe('深入')
      expect(win.document.querySelector('[aria-label="切换开启或关闭推理"]')).toBeNull()
      expect(win.document.querySelector('[aria-label="切换至极限档"]')).toBeNull()
      expect(win.document.body.textContent).not.toContain('使用额度消耗更快')

      // 键盘 End 直达极限档，呈现流动星尘与消耗提示。
      await view.keydown(slider, 'End')
      expect(win.document.querySelector('[role="slider"]')?.getAttribute('aria-valuetext')).toBe('极限')
      expect(win.document.querySelectorAll('.bc-reasoning-sparkle').length).toBeGreaterThan(0)
      expect(win.document.body.textContent).toContain('使用额度消耗更快')

      // 键盘 Left 退回深入，Home 归零。
      await view.keydown(win.document.querySelector('[role="slider"]'), 'ArrowLeft')
      expect(win.document.querySelector('[role="slider"]')?.getAttribute('aria-valuetext')).toBe('深入')
      await view.keydown(win.document.querySelector('[role="slider"]'), 'Home')
      expect(win.document.querySelector('[role="slider"]')?.getAttribute('aria-valuetext')).toBe('关闭')
    } finally {
      await view.cleanup()
    }
  })

  test('气泡内切换模型列表，选择无推理模型后自动收起并更新唯一触发器', async () => {
    const view = await mountPicker('m1', 'high')
    try {
      await view.click(view.host.querySelector('[aria-label="对话模型 / 推理强度"]'))
      const dialog = win.document.querySelector('[role="dialog"]')
      const modelSwitch = [...(dialog?.querySelectorAll('button') ?? [])].find((b) =>
        (b.textContent ?? '').includes('DeepSeek V4.1 Flash'),
      )
      await view.click(modelSwitch ?? null)
      const options = [...win.document.querySelectorAll('[role="option"]')]
      expect(options.length).toBe(2)
      expect(options[0]?.getAttribute('aria-selected')).toBe('true')

      await view.click(options[1] ?? null)
      expect(win.document.querySelector('[role="slider"]')).toBeNull()
      expect(view.host.querySelector('[aria-label="对话模型 / 推理强度"]')?.textContent).toContain('Plain Model')
    } finally {
      await view.cleanup()
    }
  })
})
