import { describe, expect, test } from 'bun:test'
import { win } from './test-dom.test'

describe('AgentContextTrace', () => {
  test('仅展示真实运行级字段、渲染趋势柱状图且无占位空字段', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { AgentContextTrace } = await import('./agent-context-trace')

    await initI18n()
    await changeLocale('zh-CN')

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)
    try {
      await act(async () => {
        root.render(
          createElement(AgentContextTrace, {
            stats: {
              requests: 2,
              totalUsed: 1366,
              cacheHitRatio: 512 / 1366,
            },
            rows: [
              {
                id: 'run:r2',
                runId: 'r2',
                modelId: 'deepseek-v4.1-flash',
                used: 966,
                inputTokens: 966,
                outputTokens: 141,
                cached: 512,
                cacheWriteTokens: 0,
                cacheHitRatio: 512 / 966,
                at: Date.parse('2026-12-26T16:11:45Z'),
                phase: 'after',
              },
              {
                id: 'run:r1',
                runId: 'r1',
                modelId: 'deepseek-v4.1-flash',
                used: 400,
                inputTokens: 400,
                outputTokens: 8,
                cached: 0,
                cacheHitRatio: 0,
                at: Date.parse('2026-12-26T16:11:20Z'),
                phase: 'after',
              },
            ],
            onBack: () => {},
          }),
        )
      })

      const text = container.textContent ?? ''
      expect(text).toContain('运行轮次')
      expect(text).toContain('累计输入 Token')
      expect(text).toContain('累计输出 Token')
      expect(text).toContain('总缓存命中')
      expect(text).toContain('1.4K')
      expect(text).toContain('149')
      expect(text).toContain('37.5%')
      expect(text).toContain('53%')
      expect(text).not.toContain('锚点增量')
      expect(text).not.toContain('系统提示 Token')
      expect(text).not.toContain('协议外壳字节')
      expect(text).not.toContain('收到模型请求后显示轨迹')

      const chart = container.querySelector('[data-trace-chart="tokens"]')
      expect(chart).not.toBeNull()
      const bars = chart?.querySelectorAll('[data-trace-bar]') ?? []
      expect(bars.length).toBe(2)
      // 升序：左侧为 #1 (r1)，右侧为 #2 (r2)
      expect(bars[0]!.getAttribute('data-trace-bar')).toBe('run:r1')
      expect(bars[1]!.getAttribute('data-trace-bar')).toBe('run:r2')

      // 切换缓存模式
      const cacheTab = [...container.querySelectorAll('button')].find((btn) =>
        (btn.textContent ?? '').includes('缓存'),
      )
      await act(async () => {
        cacheTab?.click()
      })
      expect(container.querySelector('[data-trace-chart="cache"]')).not.toBeNull()

      // 展开首行明细（r2）
      const rowBtn = [...container.querySelectorAll<HTMLButtonElement>('button[aria-expanded]')][0]!
      await act(async () => {
        rowBtn.click()
      })
      const expandedText = container.textContent ?? ''
      expect(expandedText).toContain('r2')
      expect(expandedText).toContain('缓存命中 Token')
      expect(expandedText).toContain('512')
      expect(expandedText).toContain('缓存写入 Token')
      expect(expandedText).not.toContain('系统提示 Token')
      expect(expandedText).not.toContain('工具 Schema Token')
    } finally {
      await act(async () => root.unmount())
      container.remove()
    }
  })
})
