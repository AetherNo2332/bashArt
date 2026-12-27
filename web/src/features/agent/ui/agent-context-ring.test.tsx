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

  test('估算态写“压缩完成，等待下一次实测”与约数、不画比例弧和百分比；provider 实测到达后退出', async () => {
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
              used: 23_185,
              budget: 96_000,
              remaining: 72_815,
              cacheHitRatio: null,
              breakdown: [],
              source: 'estimate',
            },
          }),
        )
      })
      let trigger = container.querySelector('[data-agent-context-ring]') as HTMLButtonElement
      expect(trigger.getAttribute('data-phase')).toBe('estimated')
      expect(trigger.getAttribute('aria-label')).toContain('上下文估算')
      expect(trigger.getAttribute('aria-label')).toContain('压缩完成，等待下一次实测')
      expect(trigger.getAttribute('aria-label')).toContain('23.2K / 96K')
      // 估算态不画比例弧：只有虚线估算环，没有占用进度弧。
      expect(trigger.querySelector('[data-ring-progress]')).toBeNull()
      expect(trigger.querySelector('[data-ring-estimated]')).not.toBeNull()
      expect(trigger.querySelector('svg')?.getAttribute('class') ?? '').not.toContain('animate-agent-ring-spin')

      await act(async () => {
        trigger.click()
      })
      let text = win.document.body.textContent ?? ''
      expect(text).toContain('压缩完成，等待下一次实测')
      expect(text).toContain('约 23.2K / 96K Token（估算值，不是精确占用）')
      expect(text).toContain('新一次模型实测到达后自动刷新')
      expect(text).not.toContain('已用（剩余')
      expect(text).not.toMatch(/\d+% 已用/)

      // 新的 provider 实测到达：自动退出估算态，恢复比例展示。
      await act(async () => {
        root.render(
          createElement(AgentContextRing, {
            usage: {
              measured: true,
              used: 57_348,
              budget: 96_000,
              remaining: 38_652,
              cacheHitRatio: null,
              breakdown: [],
              source: 'provider',
            },
          }),
        )
      })
      trigger = container.querySelector('[data-agent-context-ring]') as HTMLButtonElement
      expect(trigger.getAttribute('data-phase')).toBe('ok')
      expect(trigger.getAttribute('aria-label')).toContain('已用 57.3K / 96K Token')
      expect(trigger.querySelector('[data-ring-progress]')).not.toBeNull()
      expect(trigger.querySelector('[data-ring-estimated]')).toBeNull()
      text = win.document.body.textContent ?? ''
      expect(text).not.toContain('压缩完成，等待下一次实测')
      expect(text).toContain('60% 已用（剩余 40%）')
      expect(text).toContain('已用 57.3K Token，共 96K')
    } finally {
      await act(async () => {
        root.unmount()
      })
      container.remove()
    }
  })

  test('接近上限只提示接近上限；只有真实 compacting 运行状态才显示正在压缩并旋转圆环', async () => {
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
    const nearFull = {
      measured: true,
      used: 960,
      budget: 1000,
      remaining: 40,
      cacheHitRatio: null,
      breakdown: [],
      source: 'provider' as const,
    }
    try {
      await act(async () => {
        root.render(createElement(AgentContextRing, { usage: nearFull }))
      })
      let trigger = container.querySelector('[data-agent-context-ring]') as HTMLButtonElement
      // 96% 占用只是“接近上限”，不是压缩开始。
      expect(trigger.getAttribute('data-phase')).toBe('compress')
      expect(trigger.getAttribute('aria-label')).toContain('接近上限')
      expect(trigger.getAttribute('aria-label')).not.toContain('即将压缩')
      expect(trigger.getAttribute('aria-label')).not.toContain('正在压缩')
      expect(trigger.querySelector('svg')?.getAttribute('class') ?? '').not.toContain('animate-agent-ring-spin')

      await act(async () => {
        trigger.click()
      })
      expect(win.document.body.textContent ?? '').toContain('96% 已用（剩余 4%）')
      expect(win.document.body.textContent ?? '').not.toContain('即将压缩')

      // 真实 runStatus === 'compacting' 才进入压缩中：旋转圆环、aria-busy、文案同步。
      await act(async () => {
        root.render(createElement(AgentContextRing, { usage: nearFull, compacting: true }))
      })
      trigger = container.querySelector('[data-agent-context-ring]') as HTMLButtonElement
      expect(trigger.getAttribute('data-phase')).toBe('compacting')
      expect(trigger.getAttribute('aria-busy')).toBe('true')
      expect(trigger.getAttribute('aria-label')).toContain('正在压缩')
      expect(trigger.querySelector('svg')?.getAttribute('class') ?? '').toContain('animate-agent-ring-spin')
      expect(win.document.body.textContent ?? '').toContain('正在压缩')

      // 运行状态退出后回到“接近上限”，不再旋转。
      await act(async () => {
        root.render(createElement(AgentContextRing, { usage: nearFull, compacting: false }))
      })
      trigger = container.querySelector('[data-agent-context-ring]') as HTMLButtonElement
      expect(trigger.getAttribute('data-phase')).toBe('compress')
      expect(trigger.getAttribute('aria-busy')).toBeNull()
      expect(trigger.querySelector('svg')?.getAttribute('class') ?? '').not.toContain('animate-agent-ring-spin')
    } finally {
      await act(async () => {
        root.unmount()
      })
      container.remove()
    }
  })

  test('英文文案同步：估算态、接近上限与真实压缩中', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { AgentContextRing } = await import('./agent-context-ring')

    await initI18n()
    await changeLocale('en-US')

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
              used: 23_185,
              budget: 96_000,
              remaining: 72_815,
              cacheHitRatio: null,
              breakdown: [],
              source: 'estimate',
            },
          }),
        )
      })
      let trigger = container.querySelector('[data-agent-context-ring]') as HTMLButtonElement
      expect(trigger.getAttribute('data-phase')).toBe('estimated')
      expect(trigger.getAttribute('aria-label')).toContain('Context estimate')
      expect(trigger.getAttribute('aria-label')).toContain('waiting for the next measurement')
      await act(async () => {
        trigger.click()
      })
      let text = win.document.body.textContent ?? ''
      expect(text).toContain('Compaction done — waiting for the next measurement')
      expect(text).toContain('≈ 23.2K of 96K tokens (estimate, not exact usage)')
      expect(text).toContain('Refreshes automatically when the next model measurement arrives')
      expect(text).not.toMatch(/\d+% used/)

      const nearFull = {
        measured: true,
        used: 960,
        budget: 1000,
        remaining: 40,
        cacheHitRatio: null,
        breakdown: [],
        source: 'provider' as const,
      }
      await act(async () => {
        root.render(createElement(AgentContextRing, { usage: nearFull }))
      })
      trigger = container.querySelector('[data-agent-context-ring]') as HTMLButtonElement
      expect(trigger.getAttribute('data-phase')).toBe('compress')
      expect(trigger.getAttribute('aria-label')).toContain('Near capacity')
      expect(trigger.getAttribute('aria-label')).not.toContain('Compaction soon')
      text = win.document.body.textContent ?? ''
      expect(text).toContain('96% used (4% left)')
      expect(text).not.toContain('Compaction soon')

      await act(async () => {
        root.render(createElement(AgentContextRing, { usage: nearFull, compacting: true }))
      })
      trigger = container.querySelector('[data-agent-context-ring]') as HTMLButtonElement
      expect(trigger.getAttribute('data-phase')).toBe('compacting')
      expect(trigger.getAttribute('aria-label')).toContain('Compacting now')
      expect(trigger.querySelector('svg')?.getAttribute('class') ?? '').toContain('animate-agent-ring-spin')
    } finally {
      await act(async () => {
        root.unmount()
      })
      container.remove()
      await changeLocale('zh-CN')
    }
  })
})
