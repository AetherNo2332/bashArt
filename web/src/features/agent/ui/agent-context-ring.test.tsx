import { describe, expect, test } from 'bun:test'
import { win } from './test-dom.test'

describe('AgentContextRing', () => {
  test('低占比显示最小可见圆角弧线与 <1%，缓存命中率四舍五入到 1 位小数', async () => {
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
      expect(popoverText).toContain('<1%')
      expect(popoverText).toContain('84.4%')
      expect(popoverText).not.toContain('84.3956')
    } finally {
      await act(async () => {
        root.unmount()
      })
      container.remove()
    }
  })
})
