import { describe, expect, test } from 'bun:test'
import { win } from './test-dom.test'
import type { AgentMessage, CompactionState } from '../model/types'

async function renderNotice(compaction: CompactionState, locale: 'zh-CN' | 'en-US' = 'zh-CN') {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { AgentCompactionNotice } = await import('./agent-compaction-notice')
  await initI18n()
  await changeLocale(locale)
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const container = host as unknown as HTMLDivElement
  const root = createRoot(container)
  await act(async () => {
    root.render(createElement(AgentCompactionNotice, { compaction }))
  })
  return {
    container,
    act,
    async unmount() {
      await act(async () => root.unmount())
      container.remove()
      if (locale !== 'zh-CN') await changeLocale('zh-CN')
    },
  }
}

describe('AgentCompactionNotice', () => {
  test('自动压缩进行中：LoaderCircle 动效、status 可访问性，只用中性自动压缩徽章且不外露 text/meta', async () => {
    const view = await renderNotice({
      status: 'running',
      automatic: true,
      text: '不应出现的摘要',
      meta: '内部提示词',
    })
    try {
      const notice = view.container.querySelector('[data-agent-compaction-notice]')!
      expect(notice).not.toBeNull()
      expect(notice.getAttribute('role')).toBe('status')
      expect(notice.getAttribute('aria-live')).toBe('polite')
      expect(notice.getAttribute('data-compaction-status')).toBe('running')
      expect(notice.getAttribute('data-compaction-automatic')).toBe('true')
      expect(notice.textContent).toContain('正在整理上下文')
      expect(notice.textContent).toContain('自动压缩')
      expect(notice.textContent).not.toContain('结构化检查点')
      expect(notice.textContent).not.toContain('保底检查点')
      expect(notice.textContent).not.toContain('不应出现的摘要')
      expect(notice.textContent).not.toContain('内部提示词')
      expect(notice.querySelector('.animate-spin')).not.toBeNull()
      expect(notice.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true')
    } finally {
      await view.unmount()
    }
  })

  test('自动压缩已确认：done 文案与中性徽章，非 spinner，不渲染空 text/meta', async () => {
    const view = await renderNotice({
      status: 'done',
      automatic: true,
      text: '不应出现的摘要',
      meta: '内部提示词',
    })
    try {
      const notice = view.container.querySelector('[data-agent-compaction-notice]')!
      expect(notice.getAttribute('role')).toBe('status')
      expect(notice.getAttribute('aria-live')).toBe('polite')
      expect(notice.getAttribute('data-compaction-status')).toBe('done')
      expect(notice.textContent).toContain('上下文整理完成')
      expect(notice.textContent).toContain('自动压缩')
      expect(notice.textContent).not.toContain('结构化检查点')
      expect(notice.textContent).not.toContain('保底检查点')
      expect(notice.textContent).not.toContain('不应出现的摘要')
      expect(notice.textContent).not.toContain('内部提示词')
      expect(notice.querySelector('.animate-spin')).toBeNull()
      expect(notice.querySelector('svg')?.getAttribute('class') ?? '').toContain('text-muted')
    } finally {
      await view.unmount()
    }
  })

  test('自动压缩失败：alert/assertive、错误色与错误文案，非 spinner，不泄露摘要或内部提示词', async () => {
    const view = await renderNotice({
      status: 'failed',
      automatic: true,
      text: '不应出现的摘要',
      meta: '内部提示词',
    })
    try {
      const notice = view.container.querySelector('[data-agent-compaction-notice]')!
      expect(notice.getAttribute('role')).toBe('alert')
      expect(notice.getAttribute('aria-live')).toBe('assertive')
      expect(notice.getAttribute('data-compaction-status')).toBe('failed')
      expect(notice.textContent).toContain('上下文压缩失败')
      expect(notice.textContent).toContain('自动压缩')
      expect(notice.textContent).not.toContain('不应出现的摘要')
      expect(notice.textContent).not.toContain('内部提示词')
      expect(notice.textContent).not.toContain('结构化检查点')
      expect(notice.textContent).not.toContain('保底检查点')
      expect(notice.querySelector('.animate-spin')).toBeNull()
      expect(notice.querySelector('svg')?.getAttribute('class') ?? '').toContain('text-danger')
    } finally {
      await view.unmount()
    }
  })

  test('自动压缩已取消：cancelled 文案与静默图标，非 spinner、非错误色', async () => {
    const view = await renderNotice({ status: 'cancelled', automatic: true, text: '' })
    try {
      const notice = view.container.querySelector('[data-agent-compaction-notice]')!
      expect(notice.getAttribute('role')).toBe('status')
      expect(notice.getAttribute('aria-live')).toBe('polite')
      expect(notice.getAttribute('data-compaction-status')).toBe('cancelled')
      expect(notice.textContent).toContain('上下文压缩已取消')
      expect(notice.textContent).toContain('自动压缩')
      expect(notice.textContent).not.toContain('结构化检查点')
      expect(notice.textContent).not.toContain('保底检查点')
      expect(notice.querySelector('.animate-spin')).toBeNull()
      expect(notice.querySelector('svg')?.getAttribute('class') ?? '').toContain('text-faint')
    } finally {
      await view.unmount()
    }
  })

  test('旧 demo（未设 automatic）保留结构化/保底检查点徽章与演示文案', async () => {
    const structured = await renderNotice({
      status: 'done',
      mode: 'structured',
      text: '已写入结构化检查点',
      meta: '演示说明',
    })
    try {
      const notice = structured.container.querySelector('[data-agent-compaction-notice]')!
      expect(notice.getAttribute('data-compaction-automatic')).toBeNull()
      expect(notice.textContent).toContain('上下文整理完成')
      expect(notice.textContent).toContain('结构化检查点')
      expect(notice.textContent).toContain('已写入结构化检查点')
      expect(notice.textContent).toContain('演示说明')
    } finally {
      await structured.unmount()
    }

    const fallback = await renderNotice({
      status: 'done',
      mode: 'fallback',
      text: '已写入保底检查点',
    })
    try {
      const notice = fallback.container.querySelector('[data-agent-compaction-notice]')!
      expect(notice.textContent).toContain('保底检查点')
      expect(notice.textContent).toContain('已写入保底检查点')
    } finally {
      await fallback.unmount()
    }

    const running = await renderNotice({ status: 'running', text: '正在生成演示检查点' })
    try {
      const notice = running.container.querySelector('[data-agent-compaction-notice]')!
      expect(notice.textContent).toContain('压缩中')
      expect(notice.textContent).toContain('正在生成演示检查点')
      expect(notice.querySelector('.animate-spin')).not.toBeNull()
    } finally {
      await running.unmount()
    }
  })

  test('英文四态文案与徽章同步', async () => {
    const cases: [CompactionState['status'], string][] = [
      ['running', 'Compacting context'],
      ['done', 'Context compacted'],
      ['failed', 'Context compaction failed'],
      ['cancelled', 'Context compaction cancelled'],
    ]
    for (const [status, title] of cases) {
      const view = await renderNotice({ status, automatic: true, text: '' }, 'en-US')
      try {
        const notice = view.container.querySelector('[data-agent-compaction-notice]')!
        expect(notice.textContent).toContain(title)
        expect(notice.textContent).toContain('Auto compaction')
        expect(notice.textContent).not.toContain('Structured checkpoint')
        expect(notice.textContent).not.toContain('Fallback checkpoint')
      } finally {
        await view.unmount()
      }
    }
  })

  test('同一次压缩只渲染一个通知（由 message.compaction 驱动）', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { AgentMessageList } = await import('./agent-message-list')
    await initI18n()
    await changeLocale('zh-CN')

    const message: AgentMessage = {
      id: 'm-compaction',
      kind: 'assistant',
      author: 'agent',
      text: '',
      reasoning: [],
      toolCalls: [],
      attachments: [],
      createdAt: 1,
      streaming: false,
      compaction: { status: 'failed', automatic: true, text: '' },
    }
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)
    try {
      await act(async () => {
        root.render(
          createElement(AgentMessageList, {
            messages: [message],
            onRetryMessage: () => {},
            connected: true,
          }),
        )
      })
      const notices = container.querySelectorAll('[data-agent-compaction-notice]')
      expect(notices.length).toBe(1)
      expect(notices[0]!.textContent).toContain('上下文压缩失败')
      expect(notices[0]!.textContent).toContain('自动压缩')
      expect(container.textContent).not.toContain('结构化检查点')
    } finally {
      await act(async () => root.unmount())
      container.remove()
    }
  })
})
