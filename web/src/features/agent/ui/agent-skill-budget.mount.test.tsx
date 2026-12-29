import { describe, expect, test } from 'bun:test'
import { win } from './test-dom.test'
import zh from '../messages/zh-CN'
import en from '../messages/en-US'
import type { AgentStoreApi } from '../model/store'
import type { SkillSummary } from '../model/types'
import type { AgentPorts, AgentTransport } from '../api/ports'

/**
 * 技能库弹窗 / 设置视图 / 面板与整页宿主：
 * - defaults ∪ selected 去重计数与预算；默认 / 锁定技能自动生效且无移除入口；
 * - 单条与总计 chars/tokens、16,000 超限告警、合成预览与正文缺失提示；
 * - app 注入的 onNavigate：弹窗 / 设置“去 /skills 管理”触发目标 `/skills`。
 */

function fmt(value: number): string {
  return new Intl.NumberFormat('zh-CN').format(value)
}

function zhText(key: keyof typeof zh, params: Record<string, string | number> = {}): string {
  return zh[key].replace(/\{([a-zA-Z0-9_]+)\}/g, (whole, name: string) => {
    const value = params[name]
    return value === undefined ? whole : String(value)
  })
}

async function waitFor(check: () => boolean, timeoutMs = 3000): Promise<void> {
  const { act } = await import('react')
  const start = Date.now()
  while (!check()) {
    if (Date.now() - start > timeoutMs) throw new Error('waitFor timeout')
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 10))
    })
  }
}

async function click(element: Element | null | undefined): Promise<void> {
  const { act } = await import('react')
  expect(element).not.toBeNull()
  await act(async () => {
    ;(element as HTMLElement).click()
  })
}

async function setInputValue(input: Element | null, value: string): Promise<void> {
  const { act } = await import('react')
  expect(input).not.toBeNull()
  const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!
  await act(async () => {
    setter.call(input, value)
    input!.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
  })
}

const DEFAULT_SKILL: SkillSummary = {
  id: 'skill.default',
  label: 'Default Skill',
  description: 'Always on',
  locked: true,
  source: 'default',
  version: 'v1',
  instructions: 'D'.repeat(100),
  bytes: 100,
  estimatedTokens: 31,
}

const USER_SKILL_A: SkillSummary = {
  id: 'skill.user-a',
  label: 'User Alpha',
  description: 'Selectable alpha',
  locked: false,
  source: 'installed',
  version: 'v2',
  instructions: 'A'.repeat(200),
  bytes: 200,
  estimatedTokens: 57,
}

const USER_SKILL_B: SkillSummary = {
  id: 'skill.user-b',
  label: 'User Beta',
  description: 'Selectable beta',
  locked: false,
  source: 'installed',
  instructions: 'B'.repeat(40),
  bytes: 40,
}

const MISSING_SKILL: SkillSummary = {
  id: 'skill.missing',
  label: 'Missing Body',
  description: 'No instructions loaded',
  locked: false,
  source: 'installed',
}

const HEAVY_DEFAULT: SkillSummary = {
  id: 'skill.heavy',
  label: 'Heavy Default',
  description: 'Over-budget default',
  locked: true,
  source: 'default',
  version: 'v1',
  instructions: 'x'.repeat(16500),
  bytes: 16500,
}

type BudgetKey = `agent.skills.budget.${string}`

function budgetText(key: BudgetKey, params: Record<string, string | number> = {}): string {
  return zhText(key as keyof typeof zh, params)
}

function expectedSummary(n: number, chars: number, tokens: number): string {
  return budgetText('agent.skills.budget.summary', {
    n,
    chars: fmt(chars),
    limit: fmt(16000),
    tokens: fmt(tokens),
  })
}

function expectedTotal(chars: number, tokens: number): string {
  return budgetText('agent.skills.budget.total', {
    chars: fmt(chars),
    limit: fmt(16000),
    tokens: fmt(tokens),
  })
}

function expectedItem(chars: number, tokens: number): string {
  return budgetText('agent.skills.budget.item', { chars: fmt(chars), tokens: fmt(tokens) })
}

function expectedOver(over: number): string {
  return budgetText('agent.skills.budget.over', { limit: fmt(16000), over: fmt(over) })
}

function expectedNote(): string {
  return budgetText('agent.skills.budget.note', { limit: fmt(16000) })
}

function expectedMissing(n: number): string {
  return budgetText('agent.skills.budget.missing', { n })
}

describe('agent 技能预算 / 管理文案双语同步', () => {
  test('新增 key 在 zh-CN 与 en-US 都存在且占位符一致', () => {
    const keys = [
      'agent.settings.budgetTitle',
      'agent.skills.manage',
      'agent.skills.budget.summary',
      'agent.skills.budget.total',
      'agent.skills.budget.item',
      'agent.skills.budget.itemMissing',
      'agent.skills.budget.note',
      'agent.skills.budget.over',
      'agent.skills.budget.missing',
      'agent.skills.budget.previewToggle',
      'agent.skills.budget.previewLabel',
      'agent.skills.budget.previewHint',
      'agent.skills.budget.previewTruncated',
      'agent.skills.budget.previewEmpty',
    ] as const
    const placeholders = (value: string) =>
      Array.from(value.matchAll(/\{([a-zA-Z0-9_]+)\}/g), (match) => match[1]).sort()
    for (const key of keys) {
      expect(typeof zh[key]).toBe('string')
      expect(typeof en[key]).toBe('string')
      expect(placeholders(en[key])).toEqual(placeholders(zh[key]))
    }
  })
})

async function mountModal(input: {
  store: AgentStoreApi
  onClose?: () => void
  onToggleSkill?: (id: string) => void
  onManageSkills?: () => void
  onNavigate?: (to: string) => void
}) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { AgentSkillLibraryModal } = await import('./agent-skill-library-modal')
  await initI18n()
  await changeLocale('zh-CN')
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(AgentSkillLibraryModal, {
        open: true,
        onClose: input.onClose ?? (() => undefined),
        store: input.store,
        ...(input.onToggleSkill ? { onToggleSkill: input.onToggleSkill } : {}),
        ...(input.onManageSkills ? { onManageSkills: input.onManageSkills } : {}),
        ...(input.onNavigate ? { onNavigate: input.onNavigate } : {}),
      }),
    )
  })
  const dialog = () => win.document.body.querySelector('[data-agent-skill-library]') as HTMLElement | null
  return {
    dialog,
    cleanup: async () => {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

async function mountSettings(input: {
  skills: SkillSummary[]
  initialSkillIds?: string[]
  onNavigate?: (to: string) => void
  onOpenSkills?: () => void
  onManageSkills?: () => void
}) {
  const { act, createElement, useState } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { AgentPanelSettings } = await import('./agent-panel-settings')
  await initI18n()
  await changeLocale('zh-CN')
  const toggleCalls: string[] = []
  const initialSkillIds = input.initialSkillIds ?? []
  function Harness() {
    const [skillIds, setSkillIds] = useState<string[]>(initialSkillIds)
    return createElement(AgentPanelSettings, {
      config: null,
      capabilities: { available: false, permissionModes: [], skills: [], writeTools: [] },
      bindings: { extensions: [] },
      sendMode: 'queue',
      onSendModeChange: () => undefined,
      reasoningLevel: 'off',
      onReasoningChange: () => undefined,
      permissionMode: 'request_approval',
      onPermissionChange: () => undefined,
      skillIds,
      skills: input.skills,
      models: [],
      modelId: undefined,
      onModelChange: () => undefined,
      onToggleSkill: (id: string) => {
        toggleCalls.push(id)
        setSkillIds((prev) => (prev.includes(id) ? prev.filter((entry) => entry !== id) : [...prev, id]))
      },
      onBack: () => undefined,
      onOpenSkills: input.onOpenSkills ?? (() => undefined),
      ...(input.onManageSkills ? { onManageSkills: input.onManageSkills } : {}),
      ...(input.onNavigate ? { onNavigate: input.onNavigate } : {}),
    })
  }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(createElement(Harness))
  })
  return {
    container: host as unknown as HTMLDivElement,
    toggleCalls,
    cleanup: async () => {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

function createFakeTransport(skills: SkillSummary[]): AgentTransport {
  return {
    async openSession() {
      return {
        sessionId: '',
        messages: [],
        approval: null,
        context: {
          measured: false,
          used: 0,
          budget: 0,
          remaining: 0,
          cacheHitRatio: null,
          breakdown: [],
        },
        capabilities: { available: false, permissionModes: [], skills: [], writeTools: [] },
        trace: { stats: { requests: 0, totalUsed: 0, cacheHitRatio: null }, rows: [] },
      }
    },
    async sendMessage() {
      return { messageId: 'm-1', messages: [], conflicts: [] }
    },
    async *subscribeEvents() {
      return
    },
    async decideApproval() {},
    async listModels() {
      return []
    },
    async listSkills() {
      return skills
    },
    async listSessions() {
      return []
    },
  }
}

async function mountPageHost(input: { skills: SkillSummary[]; onNavigate?: (to: string) => void }) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { DeviceProvider } = await import('@/shared/device/device-context')
  const { createFakeDevicePorts } = await import('@/foundation/device')
  const { TooltipProvider } = await import('@/shared/ui/tooltip')
  const { AgentPageHost } = await import('./agent-page-host')
  await initI18n()
  await changeLocale('zh-CN')
  const ports: AgentPorts = { transport: createFakeTransport(input.skills), accountScope: 'u-1' }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        DeviceProvider,
        { ports: createFakeDevicePorts() },
        createElement(
          TooltipProvider,
          null,
          createElement(AgentPageHost, {
            ports,
            ...(input.onNavigate ? { onNavigate: input.onNavigate } : {}),
          }),
        ),
      ),
    )
  })
  return {
    container: host as unknown as HTMLDivElement,
    cleanup: async () => {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

async function mountPanelHost(input: {
  skills: SkillSummary[]
  store: AgentStoreApi
  onNavigate?: (to: string) => void
}) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { DeviceProvider } = await import('@/shared/device/device-context')
  const { createFakeDevicePorts } = await import('@/foundation/device')
  const { TooltipProvider } = await import('@/shared/ui/tooltip')
  const { AgentPanelHost } = await import('./agent-panel-host')
  await initI18n()
  await changeLocale('zh-CN')
  const ports: AgentPorts = { transport: createFakeTransport(input.skills), accountScope: 'u-1' }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        DeviceProvider,
        { ports: createFakeDevicePorts() },
        createElement(
          TooltipProvider,
          null,
          createElement(AgentPanelHost, {
            ports,
            store: input.store,
            ...(input.onNavigate ? { onNavigate: input.onNavigate } : {}),
          }),
        ),
      ),
    )
  })
  return {
    container: host as unknown as HTMLDivElement,
    cleanup: async () => {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

describe('AgentSkillLibraryModal 技能预算与默认锁定', () => {
  test('defaults ∪ selected 去重计数/预算；默认技能无移除入口；选择/取消用户技能即时更新', async () => {
    const { createAgentStore } = await import('../model/store')
    const store = createAgentStore()
    // 模拟历史快照带回含 default 且重复的 skillIds：有效集合仍应是 defaults ∪ selected 去重。
    store.setState({
      skills: [DEFAULT_SKILL, USER_SKILL_A, USER_SKILL_B],
      skillIds: ['skill.default', 'skill.user-a', 'skill.default'],
    })
    const toggled: string[] = []
    const page = await mountModal({
      store,
      onToggleSkill: (id) => {
        toggled.push(id)
        store.getState().toggleSkill(id)
      },
    })
    try {
      const dialog = page.dialog()
      expect(dialog).not.toBeNull()
      const text = dialog!.textContent ?? ''
      expect(text).toContain(zhText('agent.skills.countDefault', { n: 1 }))
      expect(text).toContain(zhText('agent.skills.countEnabled', { n: 2 }))
      expect(text).toContain(zhText('agent.skills.countPending', { n: 1 }))

      const total = dialog!.querySelector('[data-agent-skill-budget-total]')
      expect(total?.textContent).toBe(expectedSummary(2, 300, 88))

      const defaultCard = dialog!.querySelector('[data-skill-id="skill.default"]') as HTMLElement | null
      expect(defaultCard).not.toBeNull()
      expect(defaultCard!.textContent).toContain(zhText('agent.skills.state.enabled'))
      expect(defaultCard!.textContent).toContain(zhText('agent.skills.defaultNote'))
      expect(defaultCard!.querySelector('[data-skill-budget="skill.default"]')?.textContent).toBe(expectedItem(100, 31))
      expect(defaultCard!.querySelectorAll('button').length).toBe(0)

      const alpha = dialog!.querySelector('[data-skill-id="skill.user-a"]') as HTMLElement | null
      const alphaToggle = alpha?.querySelector('[data-skill-toggle="skill.user-a"]')
      expect(alphaToggle?.textContent).toBe(zhText('agent.skills.state.enabled'))
      expect(alpha?.querySelector('[data-skill-budget="skill.user-a"]')?.textContent).toBe(expectedItem(200, 57))

      const beta = dialog!.querySelector('[data-skill-id="skill.user-b"]') as HTMLElement | null
      expect(beta?.querySelector('[data-skill-toggle="skill.user-b"]')?.textContent).toBe(zhText('agent.skills.state.add'))
      expect(beta?.querySelector('[data-skill-budget="skill.user-b"]')?.textContent).toBe(expectedItem(40, 10))

      // 取消用户技能后：store 里仍残留 default（且历史重复），有效集合只算一次默认技能。
      await click(alphaToggle)
      await waitFor(() => !store.getState().skillIds.includes('skill.user-a'))
      expect(dialog!.querySelector('[data-agent-skill-budget-total]')?.textContent).toBe(expectedSummary(1, 100, 31))
      expect(dialog!.querySelector('[data-skill-toggle="skill.user-a"]')?.textContent).toBe(zhText('agent.skills.state.add'))
      const defaultAfter = dialog!.querySelector('[data-skill-id="skill.default"]') as HTMLElement | null
      expect(defaultAfter?.querySelectorAll('button').length).toBe(0)
      expect(defaultAfter?.textContent).toContain(zhText('agent.skills.state.enabled'))

      // 选择另一个用户技能：有效集合与预算即时并入。
      await click(dialog!.querySelector('[data-skill-toggle="skill.user-b"]'))
      await waitFor(() => store.getState().skillIds.includes('skill.user-b'))
      expect(dialog!.querySelector('[data-agent-skill-budget-total]')?.textContent).toBe(expectedSummary(2, 140, 41))
      expect(dialog!.querySelector('[data-skill-toggle="skill.user-b"]')?.textContent).toBe(zhText('agent.skills.state.enabled'))

      // enabled tab：默认技能始终在列且保持 enabled；搜索过滤后仍如此。
      await click(dialog!.querySelector('[data-skill-tab="enabled"]'))
      const enabledIds = Array.from(dialog!.querySelectorAll('article[data-skill-id]')).map((node) =>
        node.getAttribute('data-skill-id'),
      )
      expect(enabledIds).toEqual(['skill.default', 'skill.user-b'])
      const defaultInEnabled = dialog!.querySelector('[data-skill-id="skill.default"]') as HTMLElement | null
      expect(defaultInEnabled?.querySelectorAll('button').length).toBe(0)
      expect(defaultInEnabled?.textContent).toContain(zhText('agent.skills.state.enabled'))

      await setInputValue(dialog!.querySelector('input[aria-label="' + zh['agent.skills.searchAria'] + '"]'), 'Default')
      const searchedIds = Array.from(dialog!.querySelectorAll('article[data-skill-id]')).map((node) =>
        node.getAttribute('data-skill-id'),
      )
      expect(searchedIds).toEqual(['skill.default'])
      const defaultSearched = dialog!.querySelector('[data-skill-id="skill.default"]') as HTMLElement | null
      expect(defaultSearched?.querySelectorAll('button').length).toBe(0)
      expect(defaultSearched?.textContent).toContain(zhText('agent.skills.state.enabled'))

      // 任何点击路径都未对默认技能 id 调用 toggle。
      expect(toggled).toEqual(['skill.user-a', 'skill.user-b'])
      expect(store.getState().skillIds).toContain('skill.default')
    } finally {
      await page.cleanup()
    }
  })

  test('超 16,000 字符告警、单条预算、缺失正文提示与“去 /skills 管理” onNavigate', async () => {
    const { createAgentStore } = await import('../model/store')
    const store = createAgentStore()
    store.setState({ skills: [HEAVY_DEFAULT, MISSING_SKILL], skillIds: ['skill.missing'] })
    const navigated: string[] = []
    let closes = 0
    let toggles = 0
    const page = await mountModal({
      store,
      onNavigate: (to) => navigated.push(to),
      onClose: () => {
        closes += 1
      },
      onToggleSkill: () => {
        toggles += 1
      },
    })
    try {
      const dialog = page.dialog()
      expect(dialog).not.toBeNull()
      expect(dialog!.querySelector('[data-agent-skill-budget-total]')?.textContent).toBe(expectedSummary(2, 16500, 4125))
      expect(dialog!.querySelector('[data-agent-skill-budget-over]')?.textContent).toBe(expectedOver(500))
      expect(dialog!.querySelector('[data-agent-skill-budget-missing]')?.textContent).toBe(expectedMissing(1))
      expect(dialog!.querySelector('[data-skill-budget="skill.heavy"]')?.textContent).toBe(expectedItem(16500, 4125))
      const missingBudget = dialog!.querySelector('[data-skill-budget="skill.missing"]')
      expect(missingBudget?.textContent).toBe(budgetText('agent.skills.budget.itemMissing'))
      expect(missingBudget?.textContent ?? '').not.toContain('0 字符')

      const heavyCard = dialog!.querySelector('[data-skill-id="skill.heavy"]') as HTMLElement | null
      expect(heavyCard?.querySelectorAll('button').length).toBe(0)
      expect(heavyCard?.textContent).toContain(zhText('agent.skills.state.enabled'))

      const manage = dialog!.querySelector('[data-agent-skills-manage]') as HTMLButtonElement | null
      expect(manage).not.toBeNull()
      expect(manage?.getAttribute('aria-label')).toBe(zhText('agent.skills.manage'))
      expect(manage?.textContent).toContain('/skills')
      expect(manage?.disabled).toBe(false)
      await click(manage)
      expect(closes).toBe(1)
      expect(navigated).toEqual(['/skills'])
      expect(toggles).toBe(0)
    } finally {
      await page.cleanup()
    }
  })

  test('同时注入 onManageSkills 与 onNavigate 时优先调用 onManageSkills', async () => {
    const { createAgentStore } = await import('../model/store')
    const store = createAgentStore()
    store.setState({ skills: [DEFAULT_SKILL], skillIds: [] })
    const navigated: string[] = []
    let managed = 0
    const page = await mountModal({
      store,
      onNavigate: (to) => navigated.push(to),
      onManageSkills: () => {
        managed += 1
      },
    })
    try {
      const manage = page.dialog()?.querySelector('[data-agent-skills-manage]')
      await click(manage)
      expect(managed).toBe(1)
      expect(navigated).toEqual([])
    } finally {
      await page.cleanup()
    }
  })
})

describe('AgentPanelSettings 技能预算与默认锁定', () => {
  test('默认行锁定且计入 enabled 计数；单条预算、总计/预览只按 defaults ∪ selected，勾选即时更新', async () => {
    const navigated: string[] = []
    let openClicks = 0
    const page = await mountSettings({
      skills: [DEFAULT_SKILL, USER_SKILL_A, USER_SKILL_B],
      // 历史会话可能带回 default 与重复项：union 去重后只算 2 个已启用。
      initialSkillIds: ['skill.default', 'skill.user-a', 'skill.user-a'],
      onNavigate: (to) => navigated.push(to),
      onOpenSkills: () => {
        openClicks += 1
      },
    })
    try {
      const container = page.container
      expect(container.textContent).toContain(zhText('agent.settings.enabledCount', { n: 2 }))

      const lockedRow = container.querySelector('[data-skill-locked="skill.default"]') as HTMLElement | null
      expect(lockedRow).not.toBeNull()
      expect(lockedRow?.textContent).toContain(zhText('agent.settings.defaultSkillNote'))
      expect(lockedRow?.querySelector('[data-skill-budget="skill.default"]')?.textContent).toBe(expectedItem(100, 31))
      expect(lockedRow?.querySelectorAll('button, [role="checkbox"]').length).toBe(0)

      const alphaRow = container.querySelector('[data-skill-id="skill.user-a"]') as HTMLElement | null
      expect(alphaRow?.getAttribute('role')).toBe('checkbox')
      expect(alphaRow?.getAttribute('aria-checked')).toBe('true')
      expect(alphaRow?.textContent).toContain(expectedItem(200, 57))

      const betaRow = container.querySelector('[data-skill-id="skill.user-b"]') as HTMLElement | null
      expect(betaRow?.getAttribute('aria-checked')).toBe('false')
      expect(betaRow?.textContent).toContain(expectedItem(40, 10))

      expect(container.querySelector('[data-agent-skill-budget-total]')?.textContent).toBe(expectedTotal(300, 88))
      expect(container.querySelector('[data-agent-skill-budget-note]')?.textContent).toBe(expectedNote())
      expect(container.querySelector('[data-agent-skill-budget-over]')).toBeNull()
      expect(container.querySelector('[data-agent-skill-budget-missing]')).toBeNull()

      const preview = () => container.querySelector('[data-agent-skill-budget-preview]')
      const details = container.querySelector('details')
      expect(details).not.toBeNull()
      expect(details?.querySelector('summary')?.textContent).toBe(zhText('agent.skills.budget.previewToggle'))
      expect(preview()?.getAttribute('aria-label')).toBe(zhText('agent.skills.budget.previewLabel'))
      expect(preview()?.textContent ?? '').toContain('## Default Skill (v1) [skill.default]\n' + 'D'.repeat(100))
      expect(preview()?.textContent ?? '').toContain('## User Alpha (v2) [skill.user-a]\n' + 'A'.repeat(200))
      expect(preview()?.textContent ?? '').not.toContain('User Beta')
      expect(container.querySelector('[data-agent-skill-budget-preview-truncated]')).toBeNull()

      // 取消勾选 User Alpha：只余默认技能，预览只含默认正文。
      await click(alphaRow)
      await waitFor(() => container.querySelector('[data-skill-id="skill.user-a"]')?.getAttribute('aria-checked') === 'false')
      expect(page.toggleCalls).toEqual(['skill.user-a'])
      expect(container.textContent).toContain(zhText('agent.settings.enabledCount', { n: 1 }))
      expect(container.querySelector('[data-agent-skill-budget-total]')?.textContent).toBe(expectedTotal(100, 31))
      expect(preview()?.textContent ?? '').toContain('## Default Skill (v1) [skill.default]')
      expect(preview()?.textContent ?? '').not.toContain('User Alpha')

      // 勾选 User Beta：默认 + User Beta，预算/预览同步并入；默认技能仍无任何切换入口。
      await click(betaRow)
      await waitFor(() => container.querySelector('[data-skill-id="skill.user-b"]')?.getAttribute('aria-checked') === 'true')
      expect(page.toggleCalls).toEqual(['skill.user-a', 'skill.user-b'])
      expect(container.textContent).toContain(zhText('agent.settings.enabledCount', { n: 2 }))
      expect(container.querySelector('[data-agent-skill-budget-total]')?.textContent).toBe(expectedTotal(140, 41))
      expect(preview()?.textContent ?? '').toContain('## User Beta [skill.user-b]\n' + 'B'.repeat(40))
      expect(container.querySelector('[data-skill-locked="skill.default"]')?.querySelectorAll('button, [role="checkbox"]').length).toBe(0)
      expect(page.toggleCalls).not.toContain('skill.default')

      const openButton = Array.from(container.querySelectorAll('button')).find((button) =>
        button.textContent?.includes(zhText('agent.settings.openLibrary')),
      )
      expect(openButton).not.toBeUndefined()
      await click(openButton)
      expect(openClicks).toBe(1)

      const manage = container.querySelector('[data-agent-skills-manage]') as HTMLButtonElement | null
      expect(manage).not.toBeNull()
      expect(manage?.getAttribute('aria-label')).toBe(zhText('agent.skills.manage'))
      await click(manage)
      expect(navigated).toEqual(['/skills'])
    } finally {
      await page.cleanup()
    }
  })

  test('超 16,000 字符告警、截断合成预览、缺失正文说明与 onManageSkills', async () => {
    const bigAlpha: SkillSummary = {
      ...USER_SKILL_A,
      instructions: 'a'.repeat(8000),
      bytes: 8000,
      estimatedTokens: 2000,
    }
    const smallBeta: SkillSummary = {
      ...USER_SKILL_B,
      instructions: 'b'.repeat(500),
      bytes: 500,
    }
    const heavyDefault: SkillSummary = {
      ...HEAVY_DEFAULT,
      instructions: 'x'.repeat(10000),
      bytes: 10000,
      estimatedTokens: 2500,
    }
    const navigated: string[] = []
    let managed = 0
    const page = await mountSettings({
      skills: [heavyDefault, bigAlpha, smallBeta, MISSING_SKILL],
      initialSkillIds: ['skill.user-a', 'skill.missing'],
      onNavigate: (to) => navigated.push(to),
      onManageSkills: () => {
        managed += 1
      },
    })
    try {
      const container = page.container
      expect(container.querySelector('[data-agent-skill-budget-total]')?.textContent).toBe(expectedTotal(18000, 4500))
      expect(container.querySelector('[data-agent-skill-budget-over]')?.textContent).toBe(expectedOver(2000))
      expect(container.querySelector('[data-agent-skill-budget-note]')).toBeNull()
      expect(container.querySelector('[data-agent-skill-budget-missing]')?.textContent).toBe(expectedMissing(1))
      expect(container.querySelector('[data-skill-budget="skill.heavy"]')?.textContent).toBe(expectedItem(10000, 2500))
      expect(container.querySelector('[data-skill-budget="skill.user-a"]')?.textContent).toBe(expectedItem(8000, 2000))
      expect(container.querySelector('[data-skill-budget="skill.missing"]')?.textContent).toBe(
        budgetText('agent.skills.budget.itemMissing'),
      )
      expect(container.querySelector('[data-skill-budget="skill.missing"]')?.textContent ?? '').not.toContain('0 字符')
      // 未选的 User Beta 只出现在单条信息中，不进入总计预算。
      expect(container.querySelector('[data-skill-id="skill.user-b"]')?.getAttribute('aria-checked')).toBe('false')
      expect(container.querySelector('[data-skill-budget="skill.user-b"]')?.textContent).toBe(expectedItem(500, 125))

      const preview = container.querySelector('[data-agent-skill-budget-preview]')
      expect(preview).not.toBeNull()
      expect(preview?.textContent ?? '').toHaveLength(16000)
      expect(preview?.textContent ?? '').toMatch(/^## Heavy Default \(v1\) \[skill\.heavy\]\n/)
      expect(container.querySelector('[data-agent-skill-budget-preview-truncated]')?.textContent).toBe(
        budgetText('agent.skills.budget.previewTruncated', { limit: fmt(16000) }),
      )
      expect(container.textContent).toContain(budgetText('agent.skills.budget.previewHint', { limit: fmt(16000) }))

      const manage = container.querySelector('[data-agent-skills-manage]')
      await click(manage)
      expect(managed).toBe(1)
      expect(navigated).toEqual([])
    } finally {
      await page.cleanup()
    }
  })
})

describe('技能预算与 /skills 导航在整页与浮窗宿主中的接线', () => {
  test('AgentPageHost：默认技能计入已启用、勾选更新总计，设置与弹窗“去管理”均触发 onNavigate(/skills)', async () => {
    const navigated: string[] = []
    const page = await mountPageHost({
      skills: [DEFAULT_SKILL, USER_SKILL_A, USER_SKILL_B],
      onNavigate: (to) => navigated.push(to),
    })
    try {
      const container = page.container
      await click(container.querySelector('[aria-label="' + zh['agent.header.settings'] + '"]'))
      await waitFor(() => (container.textContent ?? '').includes(zh['agent.settings.title']))
      await waitFor(() => (container.textContent ?? '').includes('Default Skill'))

      expect(container.textContent).toContain(zhText('agent.settings.enabledCount', { n: 1 }))
      expect(container.textContent).toContain(zhText('agent.settings.defaultSkillNote'))
      expect(container.querySelector('[data-agent-skill-budget-total]')?.textContent).toBe(expectedTotal(100, 31))
      expect(container.querySelector('[data-skill-locked="skill.default"]')?.querySelectorAll('button, [role="checkbox"]').length).toBe(0)

      const alphaCheckbox = Array.from(container.querySelectorAll('button[role="checkbox"]')).find((button) =>
        button.textContent?.includes('User Alpha'),
      )
      await click(alphaCheckbox)
      await waitFor(() => (container.textContent ?? '').includes(zhText('agent.settings.enabledCount', { n: 2 })))
      expect(container.querySelector('[data-agent-skill-budget-total]')?.textContent).toBe(expectedTotal(300, 88))

      const settingsManage = container.querySelector('[data-agent-skills-manage]')
      await click(settingsManage)
      expect(navigated).toEqual(['/skills'])

      const openLibrary = Array.from(container.querySelectorAll('button')).find((button) =>
        button.textContent?.includes(zh['agent.settings.openLibrary']),
      )
      await click(openLibrary)
      await waitFor(() => win.document.body.querySelector('[data-agent-skill-library]') !== null)
      const dialog = win.document.body.querySelector('[data-agent-skill-library]') as unknown as HTMLElement
      expect(dialog.querySelector('[data-agent-skill-budget-total]')?.textContent).toBe(expectedSummary(2, 300, 88))
      await click(dialog.querySelector('[data-agent-skills-manage]'))
      await waitFor(() => navigated.length === 2)
      expect(navigated).toEqual(['/skills', '/skills'])
      await waitFor(() => win.document.body.querySelector('[data-agent-skill-library]') === null)
    } finally {
      await page.cleanup()
    }
  })

  test('AgentPanelHost：Chrome 计数按 defaults ∪ selected；弹窗新增用户技能即时更新计数/预算并触发 onNavigate(/skills)', async () => {
    const { createAgentStore } = await import('../model/store')
    const store = createAgentStore()
    const navigated: string[] = []
    const page = await mountPanelHost({
      skills: [DEFAULT_SKILL, USER_SKILL_A, USER_SKILL_B],
      store,
      onNavigate: (to) => navigated.push(to),
    })
    try {
      const container = page.container
      const { act } = await import('react')
      await act(async () => {
        win.window.dispatchEvent(new win.KeyboardEvent('keydown', { key: 'j', ctrlKey: true, bubbles: true }))
      })
      await waitFor(() => container.querySelector('[data-agent-panel]')?.getAttribute('data-agent-open') === 'true')
      const skillsButton = () => container.querySelector('[aria-label="' + zh['agent.header.skills'] + '"]')
      await waitFor(() => skillsButton()?.getAttribute('data-skill-count') === '1')

      await click(skillsButton())
      await waitFor(() => win.document.body.querySelector('[data-agent-skill-library]') !== null)
      const dialog = () => win.document.body.querySelector('[data-agent-skill-library]') as HTMLElement | null
      expect(dialog()?.querySelector('[data-agent-skill-budget-total]')?.textContent).toBe(expectedSummary(1, 100, 31))
      expect(dialog()?.querySelector('[data-skill-id="skill.default"]')?.querySelectorAll('button').length).toBe(0)

      await click(dialog()!.querySelector('[data-skill-toggle="skill.user-a"]'))
      await waitFor(() => skillsButton()?.getAttribute('data-skill-count') === '2')
      await waitFor(
        () => dialog()?.querySelector('[data-agent-skill-budget-total]')?.textContent === expectedSummary(2, 300, 88),
      )
      expect(dialog()?.querySelector('[data-skill-id="skill.default"]')?.querySelectorAll('button').length).toBe(0)

      await click(dialog()!.querySelector('[data-agent-skills-manage]'))
      await waitFor(() => navigated.length === 1)
      expect(navigated).toEqual(['/skills'])
      await waitFor(() => dialog() === null)
    } finally {
      await page.cleanup()
    }
  })
})
