import { beforeAll, describe, expect, test } from 'bun:test'
import { useState, type ReactNode } from 'react'
import { win } from './test-dom.test'

/**
 * 消息区部件窄测：折叠切换、状态徽标、选项回填、错误卡重试态、计划条折叠。
 * 会话 / 目录 / 审批缺口保持外壳，不造本地假提交链路。
 */

beforeAll(async () => {
  const { initI18n } = await import('@/i18n')
  await initI18n()
})

async function mount(element: ReactNode) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { DeviceProvider } = await import('@/shared/device/device-context')
  const { createFakeDevicePorts } = await import('@/foundation/device')
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as Parameters<typeof createRoot>[0])

  await act(async () => {
    root.render(createElement(DeviceProvider, { ports: createFakeDevicePorts() }, element))
  })

  const cleanup = async () => {
    await act(async () => root.unmount())
    host.remove()
  }
  return { host, cleanup }
}

describe('AgentReasoningGroup 折叠', () => {
  test('点击折叠行切换 aria-expanded 并显示正文', async () => {
    const { AgentReasoningGroup } = await import('./agent-reasoning-group')
    function Harness() {
      const [expanded, setExpanded] = useState(false)
      return (
        <AgentReasoningGroup
          entry={{ id: 'r1', text: '推理结论' }}
          expanded={expanded}
          onToggle={() => setExpanded((value) => !value)}
        />
      )
    }
    const part = await mount(<Harness />)
    try {
      const button = part.host.querySelector('button')
      expect(button?.getAttribute('aria-expanded')).toBe('false')
      await actClick(button)
      expect(button?.getAttribute('aria-expanded')).toBe('true')
      expect(part.host.textContent).toContain('推理结论')
    } finally {
      await part.cleanup()
    }
  })
})

describe('AgentToolCard 状态与类别', () => {
  test('done 不渲染状态徽标；vision 类别 chip 与摘要', async () => {
    const { AgentToolCard } = await import('./agent-tool-card')
    const part = await mount(
      <AgentToolCard
        call={{ id: 't1', toolName: 'vision_read', status: 'done', summary: '查看画面' }}
      />,
    )
    try {
      expect(part.host.textContent).not.toContain('已完成')
      expect(part.host.textContent).toContain('查看画面')
    } finally {
      await part.cleanup()
    }
  })

  test('failed 渲染危险状态徽标', async () => {
    const { AgentToolCard } = await import('./agent-tool-card')
    const part = await mount(
      <AgentToolCard call={{ id: 't2', toolName: 'node_create', status: 'failed', summary: '创建节点失败' }} />,
    )
    try {
      expect(part.host.textContent).toContain('失败')
    } finally {
      await part.cleanup()
    }
  })
})

describe('AgentQuestionBar 选项回填', () => {
  test('渲染编号卡片；点击回调收到对应标题', async () => {
    const { AgentQuestionBar } = await import('./agent-question-bar')
    const picked: string[] = []
    const part = await mount(
      <AgentQuestionBar
        options={[
          { label: '构思故事', detail: '主题、人物与冲突' },
          { label: '规划镜头', detail: '景别与节奏' },
        ]}
        onPick={(text) => picked.push(text)}
      />,
    )
    try {
      const buttons = part.host.querySelectorAll('button')
      expect(buttons).toHaveLength(2)
      expect(part.host.textContent).toContain('主题、人物与冲突')
      await actClick(buttons[1] ?? null)
      expect(picked).toEqual(['规划镜头'])
    } finally {
      await part.cleanup()
    }
  })
})

describe('AgentErrorCard 重试态', () => {
  test('canRetry=false 禁用；retrying 显示重试中并禁用', async () => {
    const { AgentErrorCard } = await import('./agent-error-card')
    const idle = await mount(
      <AgentErrorCard error={{ message: '出错了', severity: 'error' }} canRetry={false} onRetry={() => undefined} />,
    )
    try {
      const idleButton = idle.host.querySelector('button')
      expect(idleButton?.disabled).toBe(true)
    } finally {
      await idle.cleanup()
    }

    const busy = await mount(
      <AgentErrorCard
        error={{ message: '出错了', severity: 'error', retrying: true }}
        canRetry
        onRetry={() => undefined}
      />,
    )
    try {
      const busyButton = busy.host.querySelector('button')
      expect(busyButton?.disabled).toBe(true)
      expect(busy.host.textContent).toContain('重试中')
    } finally {
      await busy.cleanup()
    }
  })
})

describe('AgentPlanBar 折叠条', () => {
  test('头部计数与折叠切换', async () => {
    const { AgentPlanBar } = await import('./agent-plan-bar')
    const part = await mount(
      <AgentPlanBar
        steps={[
          { id: 's1', label: '读取素材', state: 'done' },
          { id: 's2', label: '生成画面', state: 'doing' },
        ]}
        stopped={false}
      />,
    )
    try {
      expect(part.host.textContent).toContain('1/2')
      const button = part.host.querySelector('button')
      expect(button?.getAttribute('aria-expanded')).toBe('true')
      await actClick(button)
      expect(button?.getAttribute('aria-expanded')).toBe('false')
    } finally {
      await part.cleanup()
    }
  })
})

describe('AgentMessageQueue 失败条目动作对齐', () => {
  test('failed 条目不显示撤回按钮，pending 条目保留撤回按钮', async () => {
    const { AgentMessageQueue } = await import('./agent-message-queue')
    const failed = await mount(
      <AgentMessageQueue
        queue={[{ id: 'q-fail', text: 'failed item', mode: 'queue', status: 'failed' }]}
        paused={false}
        onEdit={() => undefined}
        onPromote={() => undefined}
        onRemove={() => undefined}
        onTogglePause={() => undefined}
      />,
    )
    try {
      expect(failed.host.textContent).toContain('failed item')
      expect(failed.host.querySelector('[aria-label="移除"]')).toBeNull()
    } finally {
      await failed.cleanup()
    }

    const pending = await mount(
      <AgentMessageQueue
        queue={[{ id: 'q-pend', text: 'pending item', mode: 'queue', status: 'pending' }]}
        paused={false}
        onEdit={() => undefined}
        onPromote={() => undefined}
        onRemove={() => undefined}
        onTogglePause={() => undefined}
      />,
    )
    try {
      expect(pending.host.textContent).toContain('pending item')
      expect(pending.host.querySelector('[aria-label="移除"]')).not.toBeNull()
    } finally {
      await pending.cleanup()
    }
  })
})

async function actClick(element: unknown) {
  if (!element) throw new Error('click target missing')
  const { act } = await import('react')
  await act(async () => {
    ;(element as { dispatchEvent: (event: unknown) => void }).dispatchEvent(
      new win.MouseEvent('click', { bubbles: true }) as unknown as MouseEvent,
    )
  })
}
