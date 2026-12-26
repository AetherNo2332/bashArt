import { describe, expect, test } from 'bun:test'
import { win } from './test-dom.test'

describe('AgentContextRing', () => {
  test('低占比显示最小可见圆角弧线与居中三行文案（<1% 已用 / 剩余 >99%）', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { AgentContextRing } = await import('./agent-context-ring')

    await initI18n()
    await changeLocale('zh-CN')

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)
    try {
      await act(async () => {
        root.render(
          createElement(AgentContextRing, {
            usage: {
              measured: true,
              used: 283,
              budget: 131072,
              remaining: 130789,
              cacheHitRatio: 384 / 455,
              breakdown: [],
              source: 'provider',
            },
          }),
        )
      })

      const trigger = container.querySelector('[data-agent-context-ring]') as HTMLButtonElement | null
      expect(trigger).not.toBeNull()
      const circles = trigger?.querySelectorAll('circle') ?? []
      expect(circles.length).toBe(2)
      const progress = circles[1]!
      const circumference = Number(progress.getAttribute('stroke-dasharray'))
      const dashOffset = Number(progress.getAttribute('stroke-dashoffset'))
      expect(progress.getAttribute('stroke-linecap')).toBe('round')
      expect((circumference - dashOffset) / circumference).toBeGreaterThanOrEqual(0.039)

      await act(async () => {
        trigger!.click()
      })
      const popoverText = win.document.body.textContent ?? ''
      expect(popoverText).toContain('上下文窗口：')
      expect(popoverText).toContain('<1% 已用（剩余 >99%）')
      expect(popoverText).toContain('已用 283 Token，共 131.1K')
      expect(popoverText).not.toContain('查看完整轨迹')
      expect(popoverText).not.toContain('84.3956')
    } finally {
      await act(async () => {
        root.unmount()
      })
      container.remove()
    }
  })

  test('常规占比显示百分比与剩余百分比；未测量态仅显示两行简洁文案', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { AgentContextRing } = await import('./agent-context-ring')

    await initI18n()
    await changeLocale('zh-CN')

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)
    try {
      await act(async () => {
        root.render(
          createElement(AgentContextRing, {
            usage: {
              measured: true,
              used: 74_000,
              budget: 258_000,
              remaining: 184_000,
              cacheHitRatio: null,
              breakdown: [],
              source: 'provider',
            },
          }),
        )
      })
      const trigger = container.querySelector('[data-agent-context-ring]') as HTMLButtonElement
      await act(async () => {
        trigger.click()
      })
      let text = win.document.body.textContent ?? ''
      expect(text).toContain('29% 已用（剩余 71%）')
      expect(text).toContain('已用 74K Token，共 258K')

      await act(async () => {
        root.render(
          createElement(AgentContextRing, {
            usage: {
              measured: false,
              used: 0,
              budget: 0,
              remaining: 0,
              cacheHitRatio: null,
              breakdown: [],
            },
          }),
        )
      })
      text = win.document.body.textContent ?? ''
      expect(text).toContain('上下文窗口：')
      expect(text).toContain('尚未测量')
      expect(text).not.toContain('0 / 0')
      expect(win.document.body.querySelector('[role="progressbar"]')).toBeNull()
    } finally {
      await act(async () => {
        root.unmount()
      })
      container.remove()
    }
  })
})
