import { describe, expect, test } from 'bun:test'
import { win } from './test-dom.test'
import type { AgentPorts, AgentTransport } from '../api/ports'
import type { AgentPanelAdapter } from '../model/run-request/contract'
import type { AgentStoreApi } from '../model/store'
import type {
  AgentPanelDeclaration,
  AgentRunRequest,
  RefSelection,
  SkillSummary,
} from '../model/types'

/**
 * 输入器 `/` 技能结构化选择与 chip 呈现：
 * - `/` / `/ali` 候选中排除默认、锁定与已选用户技能；
 * - 选中后只写入会话 `skillIds` 并从草稿移除触发 token，不写 `@[skill:…]`；
 * - 默认 / 锁定技能显示为不可移除 chip，用户 chip 通过 X 移出；
 * - 发送时选中用户技能进入请求 `refs(kind=skill)`（adapter 映射为 `skill_ids`）。
 */

const SKILLS: SkillSummary[] = [
  { id: 'sk-default', label: '默认分镜', description: '默认技能', locked: true, source: 'default' },
  { id: 'sk-locked', label: '锁定镜头', description: '只读技能', locked: true, source: 'installed' },
  { id: 'sk-align', label: 'Align 对齐镜头', description: '统一景别', locked: false, source: 'installed' },
  { id: 'sk-tone', label: '调色', description: '统一色调', locked: false, source: 'installed' },
]

interface Mounted {
  container: HTMLDivElement
  store: AgentStoreApi
  sends: Array<{ sessionId: string; request: AgentRunRequest }>
  typeDraft: (text: string) => Promise<void>
  click: (selector: string) => Promise<void>
  candidateIds: () => string[]
  chipIds: () => string[]
  waitFor: (check: () => boolean, timeoutMs?: number) => Promise<void>
  cleanup: () => Promise<void>
}

async function mountComposer(
  options: {
    initialSkillIds?: string[]
    skills?: SkillSummary[]
    declaration?: AgentPanelDeclaration
    adapter?: AgentPanelAdapter
    scopeId?: string
    selections?: readonly RefSelection[]
  } = {},
): Promise<Mounted> {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { createAgentStore } = await import('../model/store')
  const { useAgentConversation } = await import('../hooks/use-agent-conversation')
  const { AgentComposer } = await import('./agent-composer')
  const { platformAdapter } = await import('../model/run-request/platform')
  const { platformPanelDeclaration } = await import('../model/configs/platform')
  const declaration = options.declaration ?? platformPanelDeclaration
  const adapter = options.adapter ?? platformAdapter

  await initI18n()
  const skills = options.skills ?? SKILLS
  const store = createAgentStore()
  store.getState().setSkills([...skills])
  if (options.initialSkillIds) store.getState().setSkillIds(options.initialSkillIds)

  const sends: Array<{ sessionId: string; request: AgentRunRequest }> = []
  const transport: AgentTransport = {
    async openSession() {
      throw new Error('openSession must not be called by composer tests')
    },
    async sendMessage(sessionId, request) {
      sends.push({ sessionId, request })
      return {
        sessionId: sessionId || 's-test',
        messageId: 'm-user',
        messages: [
          {
            id: 'm-user',
            kind: 'user',
            author: 'user',
            text: request.prompt,
            reasoning: [],
            toolCalls: [],
            attachments: [],
            createdAt: 1,
          },
        ],
        conflicts: [],
      }
    },
    async *subscribeEvents() {},
    async decideApproval() {},
    async listModels() {
      return []
    },
    async listSkills() {
      return [...skills]
    },
    async listSessions() {
      return []
    },
  }
  const ports: AgentPorts = { transport, accountScope: 'u-test' }

  function Harness() {
    const conversation = useAgentConversation({
      ports,
      adapter,
      declaration,
      ...(options.scopeId !== undefined ? { scopeId: options.scopeId } : {}),
      ...(options.selections !== undefined ? { selections: options.selections } : {}),
      store,
    })
    return createElement(AgentComposer, {
      conversation,
      config: null,
      models: [],
      skills,
    })
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const container = host as unknown as HTMLDivElement
  const root = createRoot(container)
  await act(async () => {
    root.render(createElement(Harness))
  })

  const typeDraft = async (text: string) => {
    const textarea = container.querySelector('[data-agent-composer] textarea') as HTMLTextAreaElement | null
    expect(textarea).not.toBeNull()
    const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
    await act(async () => {
      setter.call(textarea, text)
      textarea!.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
    })
  }

  const click = async (selector: string) => {
    const element = container.querySelector(selector)
    expect(element).not.toBeNull()
    await act(async () => {
      ;(element as HTMLElement).click()
    })
  }

  const candidateIds = () =>
    [...container.querySelectorAll<HTMLElement>('[data-composer-candidates] [data-candidate-id]')].map(
      (node) => node.getAttribute('data-candidate-id') ?? '',
    )
  const chipIds = () =>
    [...container.querySelectorAll<HTMLElement>('[data-agent-skill-chips] [data-skill-chip]')].map(
      (node) => node.getAttribute('data-skill-chip') ?? '',
    )

  const waitFor = async (check: () => boolean, timeoutMs = 2000) => {
    const start = Date.now()
    while (!check()) {
      if (Date.now() - start > timeoutMs) throw new Error('waitFor timeout')
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 10))
      })
    }
  }

  return {
    container,
    store,
    sends,
    typeDraft,
    click,
    candidateIds,
    chipIds,
    waitFor,
    async cleanup() {
      await act(async () => {
        root.unmount()
      })
      container.remove()
      host.remove()
    },
  }
}

describe('AgentComposer / 技能候选与 chip', () => {
  test('输入 / 出现可选用户技能候选；/ali 过滤后选中写入 skillIds、清空草稿且不写 @[skill:', async () => {
    const page = await mountComposer()
    try {
      await page.typeDraft('/')
      expect(page.candidateIds()).toEqual(['sk-align', 'sk-tone'])
      expect(page.container.querySelector('[data-candidate-id="sk-default"]')).toBeNull()
      expect(page.container.querySelector('[data-candidate-id="sk-locked"]')).toBeNull()

      await page.typeDraft('/ali')
      expect(page.candidateIds()).toEqual(['sk-align'])
      await page.click('[data-candidate-id="sk-align"]')

      expect(page.store.getState().skillIds).toEqual(['sk-align'])
      expect(page.store.getState().draft).toBe('')
      const textarea = page.container.querySelector('[data-agent-composer] textarea') as HTMLTextAreaElement
      expect(textarea.value).toBe('')
      expect(textarea.value).not.toContain('@[skill:')
      expect(page.container.querySelector('[data-composer-candidates]')).toBeNull()

      expect(page.chipIds()).toEqual(['sk-default', 'sk-locked', 'sk-align'])
      expect(page.container.querySelector('[data-skill-chip="sk-align"]')?.textContent).toContain('对齐镜头')
      expect(page.container.querySelector('[data-skill-chip="sk-default"]')?.hasAttribute('data-skill-locked')).toBe(
        true,
      )
      expect(page.container.querySelector('[data-skill-chip="sk-default"] [data-skill-remove]')).toBeNull()
      expect(page.container.querySelector('[data-skill-chip="sk-locked"] [data-skill-remove]')).toBeNull()
      expect(page.container.querySelector('[data-skill-chip="sk-align"] [data-skill-remove]')).not.toBeNull()
    } finally {
      await page.cleanup()
    }
  })

  test('重复选同 id 不重复；已选用户技能不再出现在候选；用户 chip 可 X 移除而默认 / 锁定不可移除', async () => {
    const page = await mountComposer({ initialSkillIds: ['sk-tone'] })
    try {
      expect(page.chipIds()).toEqual(['sk-default', 'sk-locked', 'sk-tone'])
      await page.typeDraft('/')
      expect(page.candidateIds()).toEqual(['sk-align'])

      await page.click('[data-candidate-id="sk-align"]')
      expect(page.store.getState().skillIds).toEqual(['sk-tone', 'sk-align'])

      // 重复选中同一 id 幂等（store action 不再借用 toggle 的反转语义）。
      const { act } = await import('react')
      await act(async () => {
        page.store.getState().selectSkill('sk-align')
      })
      expect(page.store.getState().skillIds).toEqual(['sk-tone', 'sk-align'])

      await page.typeDraft('/')
      expect(page.candidateIds()).toEqual([])

      // 移除 chip 只改结构化选中态，不改写草稿。
      await page.typeDraft('保留正文')
      await page.click('[data-skill-remove="sk-align"]')
      expect(page.store.getState().skillIds).toEqual(['sk-tone'])
      expect(page.store.getState().draft).toBe('保留正文')
      expect((page.container.querySelector('textarea') as HTMLTextAreaElement).value).toBe('保留正文')
      expect(page.chipIds()).toEqual(['sk-default', 'sk-locked', 'sk-tone'])
      expect(page.container.querySelector('[data-skill-chip="sk-align"]')).toBeNull()

      await page.click('[data-skill-remove="sk-tone"]')
      expect(page.store.getState().skillIds).toEqual([])
      expect(page.chipIds()).toEqual(['sk-default', 'sk-locked'])
      expect(page.store.getState().skillIds).not.toContain('sk-default')
      expect(page.store.getState().skillIds).not.toContain('sk-locked')

      // 移除后的用户技能重新可添加；默认 / 锁定技能仍不进入候选。
      await page.typeDraft('/')
      expect(page.candidateIds()).toEqual(['sk-align', 'sk-tone'])
      expect(page.container.querySelector('[data-candidate-id="sk-default"]')).toBeNull()
      expect(page.container.querySelector('[data-candidate-id="sk-locked"]')).toBeNull()
    } finally {
      await page.cleanup()
    }
  })

  test('仅有默认 / 锁定技能时 / 无候选，且完整显示不可移除 chip', async () => {
    const page = await mountComposer({
      skills: SKILLS.filter((skill) => skill.locked || skill.source === 'default'),
    })
    try {
      expect(page.chipIds()).toEqual(['sk-default', 'sk-locked'])
      expect(page.container.querySelectorAll('[data-skill-remove]')).toHaveLength(0)
      await page.typeDraft('/')
      expect(page.candidateIds()).toEqual([])
      expect(page.container.querySelector('[data-composer-candidates]')?.textContent).not.toContain('默认分镜')
    } finally {
      await page.cleanup()
    }
  })

  test('草稿前导正文与空格保留：帮我写 /ali 选中后只移除 /ali，单独 / 选中后清空', async () => {
    const first = await mountComposer()
    try {
      await first.typeDraft('帮我写 /ali')
      await first.click('[data-candidate-id="sk-align"]')
      expect(first.store.getState().skillIds).toEqual(['sk-align'])
      expect(first.store.getState().draft).toBe('帮我写 ')
      expect((first.container.querySelector('textarea') as HTMLTextAreaElement).value).toBe('帮我写 ')
      expect(first.store.getState().draft).not.toContain('@[skill:')
      // 触发 token 位于末尾：移除后光标落在剩余草稿末尾。
      await first.waitFor(() => {
        const textarea = first.container.querySelector('textarea') as HTMLTextAreaElement
        return textarea.selectionStart === 4 && textarea.selectionEnd === 4
      })
    } finally {
      await first.cleanup()
    }

    const lone = await mountComposer()
    try {
      await lone.typeDraft('/')
      await lone.click('[data-candidate-id="sk-align"]')
      expect(lone.store.getState().skillIds).toEqual(['sk-align'])
      expect(lone.store.getState().draft).toBe('')
      expect((lone.container.querySelector('textarea') as HTMLTextAreaElement).value).toBe('')
    } finally {
      await lone.cleanup()
    }
  })
})

describe('AgentComposer / 结构化技能进入发送请求', () => {
  test('选中用户技能后发送：请求 refs 携带 skill ref，prompt 不含字面 token 或默认技能', async () => {
    const page = await mountComposer()
    try {
      await page.typeDraft('帮我写 /ali')
      await page.click('[data-candidate-id="sk-align"]')
      expect(page.store.getState().draft).toBe('帮我写 ')

      await page.typeDraft('写一段开场分镜')
      const submit = page.container.querySelector('[data-agent-composer] button[aria-busy]') as HTMLButtonElement | null
      expect(submit).not.toBeNull()
      expect(submit?.disabled).toBe(false)
      await page.click('[data-agent-composer] button[aria-busy]')
      await page.waitFor(() => page.sends.length === 1)

      const request = page.sends[0]!.request
      expect(request.prompt).toBe('写一段开场分镜')
      expect(request.refs).toEqual([{ kind: 'skill', refId: 'sk-align', label: 'Align 对齐镜头' }])
      expect(request.refs.some((ref) => ref.kind === 'skill' && ref.refId === 'sk-default')).toBe(false)
      expect(request.refs.some((ref) => ref.kind === 'skill' && ref.refId === 'sk-locked')).toBe(false)
      expect(JSON.stringify(request)).not.toContain('@[skill:')
    } finally {
      await page.cleanup()
    }
  })

  test('移除用户 chip 后发送：该技能不再进入请求 refs', async () => {
    const page = await mountComposer({ initialSkillIds: ['sk-align', 'sk-tone'] })
    try {
      await page.click('[data-skill-remove="sk-align"]')
      expect(page.store.getState().skillIds).toEqual(['sk-tone'])

      await page.typeDraft('只保留调色')
      await page.click('[data-agent-composer] button[aria-busy]')
      await page.waitFor(() => page.sends.length === 1)

      const request = page.sends[0]!.request
      expect(request.prompt).toBe('只保留调色')
      expect(request.refs).toEqual([{ kind: 'skill', refId: 'sk-tone', label: '调色' }])
    } finally {
      await page.cleanup()
    }
  })
})

describe('AgentComposer / 业务 scope 的发送形状与技能选择', () => {
  const CANVAS_DECLARATION: AgentPanelDeclaration = {
    configId: 'canvas',
    businessType: 'canvas',
    definitionId: 'canvas.default',
    scope: { kind: 'canvas', id: 'canvas-42' },
    enabled: true,
  }
  const DRAMA_EPISODE_DECLARATION: AgentPanelDeclaration = {
    configId: 'drama',
    businessType: 'drama',
    definitionId: 'drama.analysis',
    scope: { kind: 'drama_episode', id: 'episode-9' },
    enabled: true,
  }
  const WORK_LOCATOR: RefSelection = { kind: 'drama', refId: 'work-7', label: 'work-7' }

  test('canvas 声明：scope 为 canvas/<id>，默认技能 chip 生效，选中技能进入 refs(skill)', async () => {
    const { canvasAdapter } = await import('../model/run-request/canvas')
    const page = await mountComposer({ declaration: CANVAS_DECLARATION, adapter: canvasAdapter })
    try {
      expect(page.chipIds()).toEqual(['sk-default', 'sk-locked'])
      await page.typeDraft('/ali')
      await page.click('[data-candidate-id="sk-align"]')
      expect(page.chipIds()).toEqual(['sk-default', 'sk-locked', 'sk-align'])
      await page.typeDraft('画布开场分镜')
      await page.click('[data-agent-composer] button[aria-busy]')
      await page.waitFor(() => page.sends.length === 1)
      const request = page.sends[0]!.request
      expect(request.scope).toEqual({ kind: 'canvas', id: 'canvas-42' })
      expect(request.refs).toEqual([{ kind: 'skill', refId: 'sk-align', label: 'Align 对齐镜头' }])
      expect(request.refs.some((ref) => ref.kind === 'skill' && ref.refId === 'sk-default')).toBe(false)
    } finally {
      await page.cleanup()
    }
  })

  test('drama 分集声明：scope 为 drama_episode/<剧集 id>，作品 locator 与技能 ref 同时上送', async () => {
    const { dramaAdapter } = await import('../model/run-request/drama')
    const page = await mountComposer({
      declaration: DRAMA_EPISODE_DECLARATION,
      adapter: dramaAdapter,
      scopeId: 'episode-9',
      selections: [WORK_LOCATOR],
    })
    try {
      expect(page.chipIds()).toEqual(['sk-default', 'sk-locked'])
      await page.typeDraft('/ali')
      await page.click('[data-candidate-id="sk-align"]')
      await page.typeDraft('分析这一集的镜头')
      await page.click('[data-agent-composer] button[aria-busy]')
      await page.waitFor(() => page.sends.length === 1)
      const request = page.sends[0]!.request
      expect(request.scope).toEqual({ kind: 'drama_episode', id: 'episode-9' })
      expect(request.refs).toEqual([WORK_LOCATOR, { kind: 'skill', refId: 'sk-align', label: 'Align 对齐镜头' }])
      expect(request.definitionId).toBe('drama.analysis')
    } finally {
      await page.cleanup()
    }
  })
})
