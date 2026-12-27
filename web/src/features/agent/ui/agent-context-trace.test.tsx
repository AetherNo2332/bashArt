import { describe, expect, test } from 'bun:test'
import { win } from './test-dom.test'
import type { AgentTraceRow, AgentTraceStats, AgentUsageBucket } from '../model/types'

interface TraceInput {
  stats: AgentTraceStats
  rows: AgentTraceRow[]
}

async function renderTrace(props: TraceInput) {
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
  await act(async () => {
    root.render(createElement(AgentContextTrace, { ...props, onBack: () => {} }))
  })
  return {
    container,
    act,
    async unmount() {
      await act(async () => root.unmount())
      container.remove()
    },
  }
}

function bucket(overrides: Partial<AgentUsageBucket> = {}): AgentUsageBucket {
  return {
    steps: 0,
    inputTokens: 0,
    outputTokens: 0,
    cacheCountableInputTokens: 0,
    ...overrides,
  }
}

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
      // 旧数据没有 usageBreakdown：不渲染分项区（保持旧 UI），可统计输入按未知展示。
      expect(container.querySelector('[data-trace-breakdown]')).toBeNull()
      expect(text).toContain('可统计输入')
      expect(text).toContain('未知/未上报')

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
      // 明确上报的命中率（含 0）照常画柱；旧行 cacheHitRatio 是数字，不进入未知态。
      expect(container.querySelectorAll('[data-trace-chart="cache"] [data-trace-bar]').length).toBe(2)
      expect(
        [...container.querySelectorAll('[data-trace-chart="cache"] [data-trace-bar]')].every(
          (bar) => bar.getAttribute('data-trace-cache-known') === 'true',
        ),
      ).toBe(true)
      expect(container.querySelectorAll('[data-trace-cache-fill]').length).toBe(2)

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

  test('usageBreakdown 存在时展示会话/压缩分项、可统计输入与按分项口径的命中率', async () => {
    const rows: AgentTraceRow[] = [
      {
        id: 'run:r2',
        runId: 'r2',
        modelId: 'deepseek-v4.1-flash',
        used: 36_000,
        inputTokens: 36_000,
        outputTokens: 700,
        cached: 20_000,
        cacheWriteTokens: 4_000,
        cacheHitRatio: 20_000 / 30_000,
        at: Date.parse('2026-12-26T16:12:00Z'),
        phase: 'after',
        usageBreakdown: {
          chat: bucket({
            steps: 2,
            inputTokens: 30_000,
            outputTokens: 500,
            cached: 20_000,
            cacheWriteTokens: 4_000,
            cacheCountableInputTokens: 30_000,
          }),
          compaction: bucket({
            steps: 1,
            inputTokens: 6_000,
            outputTokens: 200,
            cached: 0,
            cacheWriteTokens: 0,
          }),
        },
      },
      {
        id: 'run:r1',
        runId: 'r1',
        modelId: 'deepseek-v4.1-flash',
        used: 8_000,
        inputTokens: 8_000,
        outputTokens: 100,
        cached: 0,
        cacheWriteTokens: 8_000,
        cacheHitRatio: 0,
        at: Date.parse('2026-12-26T16:11:00Z'),
        phase: 'after',
        usageBreakdown: {
          chat: bucket({
            steps: 1,
            inputTokens: 8_000,
            outputTokens: 100,
            cached: 0,
            cacheWriteTokens: 8_000,
            cacheCountableInputTokens: 8_000,
          }),
          compaction: bucket(),
        },
      },
    ]
    const stats: AgentTraceStats = {
      requests: 2,
      totalUsed: 44_000,
      cacheHitRatio: 20_000 / 38_000,
      usageBreakdown: {
        chat: bucket({
          steps: 3,
          inputTokens: 38_000,
          outputTokens: 600,
          cached: 20_000,
          cacheWriteTokens: 12_000,
          cacheCountableInputTokens: 38_000,
        }),
        compaction: bucket({
          steps: 1,
          inputTokens: 6_000,
          outputTokens: 200,
          cached: 0,
          cacheWriteTokens: 0,
        }),
      },
    }
    const view = await renderTrace({ stats, rows })
    const { container, act } = view
    try {
      const text = container.textContent ?? ''
      // 保留总消耗/输出展示，新增可统计输入（会话 38K；压缩步骤未上报缓存字段 → 0 不进分母）。
      expect(text).toContain('44K')
      expect(text).toContain('800')
      expect(text).toContain('可统计输入')
      expect(text).toContain('38K')
      expect(text).toContain('52.6%')
      expect(text).toContain('用量分项')
      expect(text).toContain('缓存命中率只按上报了缓存字段的步骤计算')

      const statsBreakdown = container.querySelector('[data-trace-breakdown="stats"]')
      expect(statsBreakdown).not.toBeNull()
      const chatBucket = statsBreakdown!.querySelector('[data-trace-breakdown-bucket="chat"]')!
      const compactionBucket = statsBreakdown!.querySelector('[data-trace-breakdown-bucket="compaction"]')!
      expect(chatBucket.textContent).toContain('会话调用')
      expect(chatBucket.textContent).toContain('模型步骤')
      expect(chatBucket.textContent).toContain('38K')
      expect(chatBucket.textContent).toContain('600')
      expect(chatBucket.textContent).toContain('20K')
      expect(chatBucket.textContent).toContain('12K')
      expect(chatBucket.textContent).toContain('52.6%')
      expect(compactionBucket.textContent).toContain('压缩调用')
      expect(compactionBucket.textContent).toContain('6K')
      expect(compactionBucket.textContent).toContain('200')
      // 压缩步骤未上报 cached_tokens：可统计输入 0 → 命中率未知，不能显示 0%。
      expect(compactionBucket.textContent).toContain('未知/未上报')
      expect(compactionBucket.textContent).not.toContain('0%')

      // 行级命中率：r2 = 20K / 30K（压缩桶无可统计输入，不进分母）→ 66.7%；r1 明确 0 → 0%。
      const rowButtons = [...container.querySelectorAll<HTMLButtonElement>('button[aria-expanded]')]
      expect(rowButtons[0]!.textContent).toContain('66.7%')
      expect(rowButtons[1]!.textContent).toContain('0%')

      // 缓存图：r2 按 66.7% 画柱；r1 明确 0% 画 0 高柱（不是未知）。
      const cacheTab = [...container.querySelectorAll('button')].find((btn) =>
        (btn.textContent ?? '').includes('缓存'),
      )
      await act(async () => cacheTab?.click())
      const cacheChart = container.querySelector('[data-trace-chart="cache"]')!
      const r2Bar = cacheChart.querySelector('[data-trace-bar="run:r2"]')!
      const r1Bar = cacheChart.querySelector('[data-trace-bar="run:r1"]')!
      expect(r2Bar.getAttribute('data-trace-cache-known')).toBe('true')
      expect(r2Bar.getAttribute('title')).toContain('66.7%')
      expect(r1Bar.getAttribute('data-trace-cache-known')).toBe('true')
      expect(r1Bar.getAttribute('title')).toContain('0%')
      const r2Fill = r2Bar.querySelector('[data-trace-cache-fill]') as HTMLElement | null
      const r1Fill = r1Bar.querySelector('[data-trace-cache-fill]') as HTMLElement | null
      expect(r2Fill).not.toBeNull()
      expect(r1Fill).not.toBeNull()
      expect(Number.parseFloat(r2Fill!.style.height)).toBeGreaterThan(60)
      expect(r1Fill!.style.height).toBe('0%')

      // 展开最新行：行内分项同样展示，压缩桶命中率未知。
      await act(async () => rowButtons[0]!.click())
      const rowBreakdown = container.querySelector('[data-trace-breakdown="row"]')
      expect(rowBreakdown).not.toBeNull()
      const rowChat = rowBreakdown!.querySelector('[data-trace-breakdown-bucket="chat"]')!
      const rowCompaction = rowBreakdown!.querySelector('[data-trace-breakdown-bucket="compaction"]')!
      expect(rowChat.textContent).toContain('30K')
      expect(rowChat.textContent).toContain('20K')
      expect(rowChat.textContent).toContain('4K')
      expect(rowChat.textContent).toContain('500')
      expect(rowCompaction.textContent).toContain('6K')
      expect(rowCompaction.textContent).toContain('200')
      expect(rowCompaction.textContent).toContain('未知/未上报')
      expect(rowCompaction.textContent).not.toContain('0%')
    } finally {
      await view.unmount()
    }
  })

  test('命中率未知不画柱也不显示 0%：旧行 null 与可统计输入为 0（即使 cached 是 0）', async () => {
    const rows: AgentTraceRow[] = [
      {
        id: 'run:zero',
        runId: 'zero',
        modelId: 'deepseek-v4.1-flash',
        used: 5_000,
        inputTokens: 5_000,
        outputTokens: 50,
        cached: 0,
        cacheWriteTokens: 0,
        // 即使旧字段被写成 0，可统计输入为 0 时命中率仍是未知。
        cacheHitRatio: 0,
        at: Date.parse('2026-12-26T16:12:00Z'),
        phase: 'after',
        usageBreakdown: {
          chat: bucket({
            steps: 1,
            inputTokens: 5_000,
            outputTokens: 50,
            cached: 0,
            cacheWriteTokens: 0,
            cacheCountableInputTokens: 0,
          }),
          compaction: bucket(),
        },
      },
      {
        id: 'run:legacy',
        runId: 'legacy',
        modelId: 'deepseek-v4.1-flash',
        used: 1_000,
        inputTokens: 1_000,
        outputTokens: 10,
        cacheHitRatio: null,
        at: Date.parse('2026-12-26T16:11:00Z'),
        phase: 'after',
      },
    ]
    const stats: AgentTraceStats = {
      requests: 2,
      totalUsed: 6_000,
      // 旧汇总字段同样不能把缺值当 0%。
      cacheHitRatio: 0,
      usageBreakdown: {
        chat: bucket({
          steps: 2,
          inputTokens: 6_000,
          outputTokens: 60,
          cached: 0,
          cacheWriteTokens: 0,
          cacheCountableInputTokens: 0,
        }),
        compaction: bucket(),
      },
    }
    const view = await renderTrace({ stats, rows })
    const { container, act } = view
    try {
      const text = container.textContent ?? ''
      expect(text).toContain('未知/未上报')
      expect(text).not.toContain('0%')
      expect(text).not.toContain('0.0%')
      const rowButtons = [...container.querySelectorAll<HTMLButtonElement>('button[aria-expanded]')]
      expect(rowButtons.length).toBe(2)
      for (const button of rowButtons) {
        expect(button.textContent).toContain('未知/未上报')
      }

      const cacheTab = [...container.querySelectorAll('button')].find((btn) =>
        (btn.textContent ?? '').includes('缓存'),
      )
      await act(async () => cacheTab?.click())
      const bars = [...container.querySelectorAll('[data-trace-chart="cache"] [data-trace-bar]')]
      expect(bars.length).toBe(2)
      for (const bar of bars) {
        expect(bar.getAttribute('data-trace-cache-known')).toBe('false')
        expect(bar.getAttribute('title')).toContain('未知/未上报')
        expect(bar.querySelector('[data-trace-cache-fill]')).toBeNull()
        expect(bar.querySelector('[data-trace-cache-track]')?.textContent).toContain('–')
      }

      // 汇总卡与分项同样未知：可统计输入 0，不画 0% 柱也不写 0%。
      const statsBreakdown = container.querySelector('[data-trace-breakdown="stats"]')
      expect(statsBreakdown).not.toBeNull()
      const chatBucket = statsBreakdown!.querySelector('[data-trace-breakdown-bucket="chat"]')!
      expect(chatBucket.textContent).toContain('未知/未上报')
      expect(chatBucket.textContent).not.toContain('0%')
    } finally {
      await view.unmount()
    }
  })
})
