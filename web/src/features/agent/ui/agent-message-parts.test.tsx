import { beforeAll, describe, expect, test } from 'bun:test'
import type { ReactNode } from 'react'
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

test('生成审批只提供一组决定按钮，确认只提交一次', async () => {
  const { AgentApprovalCard } = await import('./agent-approval-card')
  const decisions: string[] = []
  const part = await mount(
    <AgentApprovalCard connected approval={{
      approvalId: 'a', title: 'workbench.image.generate', generationRequired: true,
      generation: { kind: 'image', model: 'demo', resolution: '1024x1024', amountMicrocredits: 1000, prompt: '海边日落' },
      objects: [{ opId: 'op', label: 'image generation', decision: 'pending' }], reason: '', decided: false,
    }} onDecide={(decision) => decisions.push(decision)} />,
  )
  try {
    const buttons = Array.from(part.host.querySelectorAll('button'))
    expect(buttons.map((button) => button.textContent)).toEqual(['补充原因', '跳过', '开始生成'])
    expect(part.host.textContent).toContain('海边日落')
    expect(part.host.textContent).not.toContain('workbench.')
    await actClick(buttons[2]!)
    expect(decisions).toEqual(['allow'])
  } finally { await part.cleanup() }
})

test('无效媒体报价禁用唯一的生成入口，保留跳过', async () => {
  const { AgentApprovalCard } = await import('./agent-approval-card')
  const part = await mount(
    <AgentApprovalCard
      connected
      approval={{
        approvalId: 'a', title: 'workbench.image.generate', generationRequired: true,
        objects: [{ opId: 'op', label: 'image', decision: 'pending' }], reason: '', decided: false,
      }}
      onDecide={() => {}}
    />,
  )
  try {
    const buttons = Array.from(part.host.querySelectorAll('button'))
    expect(buttons.find((b) => b.textContent === '开始生成')?.disabled).toBe(true)
    expect(buttons.find((b) => b.textContent === '跳过')?.disabled).toBe(false)
    expect(buttons.at(-1)?.disabled).toBe(true)
  } finally {
    await part.cleanup()
  }
})

test('阅读技能和查看目录使用名称与文件数，实时和历史记录均隐藏回执与文件正文', async () => {
  const { AgentActivityGroup } = await import('./agent-activity-group')
  const read = (path: string, offset = 0) =>
    JSON.stringify({ skill_id: 'private-id', version_id: 'private-version', path, offset, content: 'private-body' })
  for (const live of [true, false]) {
    const part = await mount(<AgentActivityGroup reasoning={[]} live={live}
      skills={[{ id: 'private-id', label: '影视技能合集', description: '', locked: false }]}
      tools={[
        { id: '1', toolName: 'skill.file.list', status: 'done', summary: '{"skill_id":"private-id","total_files":193}' },
        { id: '2', toolName: 'skill.file.read', status: 'done', summary: read('SKILL.md') },
        { id: '3', toolName: 'skill.file.read', status: 'done', summary: read('skills/ai-film-router/SKILL.md') },
        { id: '4', toolName: 'skill.file.read', status: 'failed', error: 'not found; 193 files -> skill.file.list' },
        { id: '5', toolName: 'skill.file.read', status: 'done', summary: '{"skill_id":"private-id"' },
        { id: '6', toolName: 'skill.file.read', status: 'done', summary: read('references/source.md', 80) },
      ]} />)
    try {
      const trigger = part.host.querySelector('button')
      expect(trigger?.textContent).toContain('阅读技能')
      if (!live) await actClick(trigger)
      const text = part.host.textContent
      for (const label of ['查看技能目录', '193 个文件', '影视技能合集', 'ai-film-router', '继续阅读', 'references/source.md', '找不到技能文件']) {
        expect(text).toContain(label)
      }
      expect(text).not.toMatch(/private-|skill_id|skill\.file|读取清单/)
    } finally { await part.cleanup() }
  }
})

test('模型查询与报价只显示摘要，结果独立于轨迹折叠状态', async () => {
  const { AgentActivityGroup } = await import('./agent-activity-group')
  const part = await mount(<AgentActivityGroup reasoning={[]} live={false} tools={[
    {id:'a', toolName:'workbench.generation.models', status:'done', summary:'{"models":{"internal-model":{}}}'},
    {id:'b', toolName:'workbench.generation.quote', status:'done', summary:'{"amount_microcredits":1000}'},
    {id:'c', toolName:'workbench.image.generate', status:'done', mediaTask:{kind:'image',taskId:'t1', status:'queued'}},
  ]} />)
  try {
    expect(part.host.querySelector('[data-agent-media-task]')).not.toBeNull()
    await actClick(part.host.querySelector('button'))
    expect(part.host.textContent).toContain('1 个匹配模型')
    expect(part.host.textContent).toContain('1,000 微积分')
    expect(part.host.textContent).not.toContain('internal-model')
    expect(part.host.textContent).not.toContain('workbench.')
  } finally { await part.cleanup() }
})

describe('AgentActivityGroup 统一过程折叠与动效状态', () => {
  test('进行态默认带 Shimmer 扫光且有详情时自动展开；用户可手动收起', async () => {
    const { AgentActivityGroup } = await import('./agent-activity-group')
    const now = Date.now()
    const part = await mount(
      <AgentActivityGroup
        reasoning={[{ id: 'r1', text: '正在规划镜头', streaming: true }]}
        tools={[{ id: 't1', toolName: 'read_canvas', status: 'running', summary: '读取画布节点' }]}
        live
        startedAt={now - 12_500}
      />,
    )
    try {
      const button = part.host.querySelector('button')
      expect(button?.getAttribute('aria-expanded')).toBe('true')
      expect(button?.textContent).toContain('已工作')
      expect(button?.textContent).toContain('读取画布节点')
      expect(part.host.querySelector('.animate-agent-sheen')).not.toBeNull()
      expect(part.host.textContent).toContain('正在规划镜头')

      await actClick(button)
      expect(button?.getAttribute('aria-expanded')).toBe('false')
    } finally {
      await part.cleanup()
    }
  })

  test('live 切换为完成态时停止扫光、定格总耗时并自动折叠，二次展开后保持展开', async () => {
    const { AgentActivityGroup } = await import('./agent-activity-group')
    const { act } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { DeviceProvider } = await import('@/shared/device/device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as Parameters<typeof createRoot>[0])
    const startedAt = 1_700_000_000_000
    const completedAt = startedAt + 20_000
    const render = async (live: boolean) => {
      await act(async () => {
        root.render(
          <DeviceProvider ports={createFakeDevicePorts()}>
            <AgentActivityGroup
              reasoning={[{ id: 'r1', text: '推理结论' }]}
              tools={[{ id: 't1', toolName: 'list_nodes', status: live ? 'running' : 'done', summary: '读取列表' }]}
              live={live}
              startedAt={startedAt}
              completedAt={live ? undefined : completedAt}
            />
          </DeviceProvider>,
        )
      })
    }

    try {
      await render(true)
      expect(host.querySelector('button')?.getAttribute('aria-expanded')).toBe('true')
      expect(host.querySelector('.animate-agent-sheen')).not.toBeNull()

      await render(false)
      const button = host.querySelector('button')
      expect(button?.getAttribute('aria-expanded')).toBe('false')
      expect(host.querySelector('.animate-agent-sheen')).toBeNull()
      expect(button?.textContent).toContain('已工作 20s')
      expect(button?.textContent).toContain('读取清单')

      await actClick(button)
      expect(button?.getAttribute('aria-expanded')).toBe('true')
      expect(host.textContent).toContain('推理结论')
    } finally {
      await act(async () => root.unmount())
      host.remove()
    }
  })

  test('无详情且无耗时时：进行态显示思考中扫光行，历史无时间戳不渲染伪造秒数', async () => {
    const { AgentActivityGroup } = await import('./agent-activity-group')
    const waiting = await mount(
      <AgentActivityGroup reasoning={[]} tools={[]} live />,
    )
    try {
      expect(waiting.host.querySelector('button')).toBeNull()
      expect(waiting.host.textContent).toContain('思考中…')
      expect(waiting.host.querySelector('.animate-agent-sheen')).not.toBeNull()
    } finally {
      await waiting.cleanup()
    }

    const noTimestamps = await mount(
      <AgentActivityGroup
        reasoning={[]}
        tools={[{ id: 't1', toolName: 'list_nodes', status: 'done', summary: '读取列表' }]}
        live={false}
      />,
    )
    try {
      expect(noTimestamps.host.textContent).not.toContain('已工作')
      expect(noTimestamps.host.textContent).toContain('已完成步骤')
      expect(noTimestamps.host.textContent).toContain('读取清单')
      expect(noTimestamps.host.querySelector('button')?.getAttribute('aria-expanded')).toBe('false')
    } finally {
      await noTimestamps.cleanup()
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
