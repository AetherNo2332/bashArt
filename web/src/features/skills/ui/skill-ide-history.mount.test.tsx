import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import en from '../messages/en-US'
import type { SkillFilesSnapshot, SkillsPorts } from '../model/ports'
import type { SkillItem, SkillPackageFile, SkillVersionSummary } from '../model/types'

/**
 * 技能工作台历史版本 UX 挂载回归：真实 SkillIdePage + useIdeSession 状态机，
 * 端口全部为内存 fake；覆盖版本列表 / 只读预览 / 脏草稿确认 / 回滚刷新与失败路径。
 */

const win = new Window({ url: 'http://localhost:5274/skills/s1/edit' })
const scope = globalThis as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.DocumentFragment = win.DocumentFragment
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.PointerEvent = win.PointerEvent
scope.FocusEvent = win.FocusEvent
scope.CustomEvent = win.CustomEvent
scope.NodeFilter = win.NodeFilter
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.HTMLDivElement = win.HTMLDivElement
scope.HTMLTextAreaElement = win.HTMLTextAreaElement
scope.requestAnimationFrame = (callback: (time: number) => void) => setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver

class StubMutationObserver {
  observe() {}
  disconnect() {}
  unobserve() {}
}
scope.MutationObserver = (win.MutationObserver ?? StubMutationObserver) as unknown as typeof MutationObserver

beforeAll(async () => {
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('en-US')
})

function fmt(template: string, params: Record<string, string | number> = {}): string {
  return template.replace(/\{([a-zA-Z0-9_]+)\}/g, (whole, name: string) => {
    const value = params[name]
    return value === undefined ? whole : String(value)
  })
}

function file(path: string, content: string): SkillPackageFile {
  return {
    path,
    content,
    language: 'markdown',
    sizeBytes: new TextEncoder().encode(content).byteLength,
    modifiedAt: 1,
  }
}

const V3_CURRENT: SkillVersionSummary = {
  id: 'ver-3',
  versionLabel: 'v3',
  summary: 'current snapshot',
  createdAt: 3000,
}
const V2: SkillVersionSummary = {
  id: 'ver-2',
  versionLabel: 'v2',
  summary: 'previous snapshot',
  createdAt: 2000,
}
const V1: SkillVersionSummary = {
  id: 'ver-1',
  versionLabel: 'v1',
  summary: 'first snapshot',
  createdAt: 1000,
}
const V4: SkillVersionSummary = {
  id: 'ver-4',
  versionLabel: 'v4',
  summary: 'rollback snapshot',
  createdAt: 4000,
}

const CURRENT_FILES = [file('SKILL.md', 'current content')]
const V2_FILES = [file('SKILL.md', 'history v2'), file('refs/guide.md', 'guide v2')]
const V1_FILES = [file('SKILL.md', 'history v1')]
const VERSION_FILES: Record<string, SkillPackageFile[]> = {
  'ver-3': CURRENT_FILES,
  'ver-2': V2_FILES,
  'ver-1': V1_FILES,
}

function makeDetail(overrides: Partial<SkillItem> = {}): SkillItem {
  return {
    id: 's1',
    name: 'Demo Skill',
    author: 'user-1',
    category: '',
    libraryCategoryId: '',
    summary: '',
    description: '',
    kind: 'user',
    status: 'published',
    isPrivate: true,
    isAdded: false,
    isFavorite: false,
    likeCount: 0,
    addedCount: 0,
    isOwner: true,
    revision: 1,
    versions: [V3_CURRENT, V2, V1],
    createdAt: 0,
    updatedAt: 0,
    files: [],
    ...overrides,
  }
}

interface Deferred<T> {
  promise: Promise<T>
  resolve: (value: T | PromiseLike<T>) => void
  reject: (reason?: unknown) => void
}

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T | PromiseLike<T>) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

interface PortsSetup {
  detail?: SkillItem | null
  readSkillFiles?: () => Promise<SkillFilesSnapshot>
  getSkillDetail?: () => Promise<SkillItem | null>
  readVersionFiles?: (versionId: string) => Promise<SkillFilesSnapshot>
  saveSkillFiles?: (
    skillId: string,
    files: SkillPackageFile[],
    baseVersionId: string,
  ) => Promise<{ revision: string; conflict: boolean } | null>
}

function buildPorts(setup: PortsSetup = {}) {
  const calls = {
    readSkillFiles: 0,
    getSkillDetail: 0,
    readVersionFiles: [] as Array<{ skillId: string; versionId: string }>,
    saveFiles: [] as Array<{ skillId: string; files: SkillPackageFile[]; baseVersionId: string }>,
  }
  const ports: SkillsPorts = {
    available: true,
    accountScope: 'user-1',
    listSkills: async () => ({
      items: [],
      total: 0,
      counts: { public: 0, mine: 0, created: 0, favorites: 0 },
    }),
    getSkillDetail: async () => {
      calls.getSkillDetail += 1
      if (setup.getSkillDetail) return setup.getSkillDetail()
      return setup.detail !== undefined ? setup.detail : makeDetail()
    },
    installSkill: async () => null,
    installSkillZip: async () => null,
    inspectSkillZipBundle: async () => ({ items: [] }),
    installSkillZipBundle: async () => ({ items: [], succeeded: 0, failed: 0 }),
    updateSkill: async () => false,
    updateSkillStatus: async () => ({ status: 'draft', revision: 1 }),
    deleteSkill: async () => undefined,
    toggleFavorite: async (_id, fav) => fav,
    toggleAdded: async (_id, added) => added,
    setLibraryCategory: async (_id, cat) => ({ libraryCategoryId: cat }),
    listCategories: async () => [],
    createCategory: async (name) => ({ id: 'c', name, scope: 'personal', count: 0 }),
    deleteCategory: async () => undefined,
    readSkillFiles: async () => {
      calls.readSkillFiles += 1
      if (setup.readSkillFiles) return setup.readSkillFiles()
      return { versionId: 'ver-3', files: CURRENT_FILES }
    },
    readSkillVersionFiles: async (skillId, versionId) => {
      calls.readVersionFiles.push({ skillId, versionId })
      if (setup.readVersionFiles) return setup.readVersionFiles(versionId)
      return { versionId, files: VERSION_FILES[versionId] ?? [] }
    },
    saveSkillFiles: async (skillId, files, baseVersionId) => {
      calls.saveFiles.push({ skillId, files, baseVersionId })
      if (setup.saveSkillFiles) return setup.saveSkillFiles(skillId, files, baseVersionId)
      return { revision: 'ver-new', conflict: false }
    },
  }
  return { ports, calls }
}

type Ell = HTMLElement

async function mountPage(ports: SkillsPorts) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { MemoryRouter } = await import('react-router-dom')
  const { DeviceProvider } = await import('@/shared/device/device-context')
  const { createFakeDevicePorts } = await import('@/foundation/device')
  const { TooltipProvider } = await import('@/shared/ui/tooltip')
  const { SkillIdePage } = await import('./skill-ide-page')

  const hostNode = win.document.createElement('div')
  win.document.body.appendChild(hostNode)
  const host = hostNode as unknown as Ell
  const root = createRoot(host as unknown as HTMLDivElement)
  let mounted = true
  const flush = async (times = 4) => {
    for (let i = 0; i < times; i += 1) {
      await act(async () => {
        await Promise.resolve()
      })
    }
  }
  await act(async () => {
    root.render(
      createElement(
        DeviceProvider,
        { ports: createFakeDevicePorts() },
        createElement(
          TooltipProvider,
          null,
          createElement(MemoryRouter, null, createElement(SkillIdePage, { skillId: 's1', ports })),
        ),
      ),
    )
  })
  await flush()

  const q = (selector: string): Ell | null =>
    host.querySelector(selector) as unknown as Ell | null
  const dialog = (): Ell | null =>
    win.document.querySelector('[role="dialog"]') as unknown as Ell | null
  const textarea = (): HTMLTextAreaElement | null => {
    const el = host.querySelector('textarea')
    return el === null ? null : (el as unknown as HTMLTextAreaElement)
  }
  const buttonByText = (container: ParentNode, text: string): HTMLButtonElement | undefined => {
    const buttons = Array.from(container.querySelectorAll('button')) as unknown as HTMLButtonElement[]
    return buttons.find((button) => (button.textContent ?? '').trim() === text)
  }
  const versionButton = (versionId: string): HTMLButtonElement | null => {
    const el = host.querySelector(`[data-version-id="${versionId}"]`)
    return el === null ? null : (el as unknown as HTMLButtonElement)
  }
  const click = async (target: unknown): Promise<void> => {
    if (!target) throw new Error('click target missing')
    await act(async () => {
      ;(target as HTMLButtonElement).click()
    })
  }
  const setTextarea = async (value: string): Promise<void> => {
    const el = textarea()
    if (el === null) throw new Error('textarea missing')
    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
      setter.call(el, value)
      el.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
    })
  }
  const unmount = async (): Promise<void> => {
    if (!mounted) return
    mounted = false
    await act(async () => {
      root.unmount()
    })
    host.remove()
  }
  return {
    host,
    act,
    flush,
    q,
    dialog,
    textarea,
    buttonByText,
    versionButton,
    click,
    setTextarea,
    unmount,
  }
}

describe('SkillIdePage 版本历史与只读预览', () => {
  test('版本列表来自详情并区分当前/历史；预览只读且返回当前后保存沿用当前基线', async () => {
    const { ports, calls } = buildPorts()
    const view = await mountPage(ports)
    try {
      // 版本列表由 getSkillDetail(...).versions 驱动。
      const list = view.q('[data-ide-version-list]')
      expect(list).not.toBeNull()
      expect(list?.getAttribute('aria-label')).toBe(en['skills.ide.versions.ariaLabel'])
      expect(view.host.textContent).toContain(en['skills.ide.versions.title'])
      const renderedIds = Array.from(view.host.querySelectorAll('[data-version-id]')).map((el) =>
        el.getAttribute('data-version-id'),
      )
      expect(renderedIds).toEqual(['ver-3', 'ver-2', 'ver-1'])

      const current = view.versionButton('ver-3')!
      const history = view.versionButton('ver-2')!
      const oldest = view.versionButton('ver-1')!
      expect(current.getAttribute('data-version-current')).toBe('true')
      expect(current.getAttribute('data-version-active')).toBe('false')
      expect(current.getAttribute('data-version-kind')).toBe('current')
      expect(current.getAttribute('aria-current')).toBe('true')
      expect(current.querySelector('[data-version-current-marker]')).not.toBeNull()
      expect(history.getAttribute('data-version-current')).toBe('false')
      expect(history.getAttribute('data-version-kind')).toBe('history')
      expect(oldest.getAttribute('data-version-current')).toBe('false')
      expect(history.querySelector('[data-version-current-marker]')).toBeNull()
      expect(current.textContent).toContain('v3')
      expect(history.textContent).toContain('v2')
      expect(history.textContent).toContain('previous snapshot')

      expect(view.textarea()?.value).toBe('current content')
      expect(view.textarea()?.disabled).toBe(false)
      const saveButton = () => view.buttonByText(view.host, en['skills.ide.action.save'])!
      expect(saveButton().disabled).toBe(true)
      expect(view.host.textContent).toContain(en['skills.ide.status.clean'])

      // 选择历史版本：调用 readSkillVersionFiles，进入只读预览。
      await view.click(history)
      await view.flush()
      expect(calls.readVersionFiles).toEqual([{ skillId: 's1', versionId: 'ver-2' }])
      const banner = view.q('[data-ide-version-banner]')
      expect(banner).not.toBeNull()
      expect(banner?.getAttribute('data-preview-version-id')).toBe('ver-2')
      expect(view.q('[data-ide-version-previewing]')?.textContent).toBe(
        fmt(en['skills.ide.versions.previewing'], { version: 'v2' }),
      )
      expect(view.textarea()?.value).toBe('history v2')
      expect(view.textarea()?.disabled).toBe(true)
      expect(saveButton().disabled).toBe(true)
      expect(view.buttonByText(view.host, en['skills.ide.action.discardAll'])?.disabled).toBe(true)
      const newFileButton = view.q(`button[aria-label="${en['skills.ide.file.new']}"]`) as unknown as HTMLButtonElement
      expect(newFileButton.disabled).toBe(true)
      expect(view.host.textContent).toContain(en['skills.ide.status.readonly'])
      expect(view.host.textContent).toContain('guide.md')
      expect(view.versionButton('ver-2')?.getAttribute('data-version-active')).toBe('true')
      expect(view.versionButton('ver-2')?.getAttribute('aria-pressed')).toBe('true')
      expect(view.versionButton('ver-3')?.getAttribute('data-version-current')).toBe('true')
      expect(view.versionButton('ver-1')?.getAttribute('data-version-active')).toBe('false')

      // 历史快照内切换文件仍是只读预览。
      const guide = view.buttonByText(view.host, 'guide.md')
      expect(guide).toBeDefined()
      await view.click(guide)
      expect(view.textarea()?.value).toBe('guide v2')
      expect(view.textarea()?.disabled).toBe(true)
      expect(calls.saveFiles).toHaveLength(0)

      // 返回当前编辑快照：草稿/编辑器恢复，不调用任何写入。
      const back = view.q('[data-ide-version-back]') as unknown as HTMLButtonElement
      await view.click(back)
      await view.flush()
      expect(view.q('[data-ide-version-banner]')).toBeNull()
      expect(view.textarea()?.value).toBe('current content')
      expect(view.textarea()?.disabled).toBe(false)
      expect(view.versionButton('ver-2')?.getAttribute('data-version-active')).toBe('false')
      expect(calls.readVersionFiles).toHaveLength(1)

      // 编辑并保存：baseVersionId 必须仍是 readSkillFiles 的当前基线 ver-3。
      await view.setTextarea('edited current')
      expect(view.textarea()?.value).toBe('edited current')
      expect(view.host.textContent).toContain(fmt(en['skills.ide.status.unsaved'], { count: 1 }))
      expect(saveButton().disabled).toBe(false)
      await view.click(saveButton())
      await view.flush()
      expect(calls.saveFiles).toHaveLength(1)
      expect(calls.saveFiles[0]?.skillId).toBe('s1')
      expect(calls.saveFiles[0]?.baseVersionId).toBe('ver-3')
      expect(calls.saveFiles[0]?.files.find((f) => f.path === 'SKILL.md')?.content).toBe('edited current')
      expect(view.textarea()?.value).toBe('edited current')
      expect(saveButton().disabled).toBe(true)
    } finally {
      await view.unmount()
    }
  })

  test('脏草稿切换：确认框先于读取；取消保留草稿；加载失败保留草稿并提示；成功后才丢弃进入预览', async () => {
    const pending: Array<{ versionId: string; deferred: Deferred<SkillFilesSnapshot> }> = []
    const { ports, calls } = buildPorts({
      readVersionFiles: (versionId) => {
        const d = deferred<SkillFilesSnapshot>()
        pending.push({ versionId, deferred: d })
        return d.promise
      },
    })
    const view = await mountPage(ports)
    try {
      await view.setTextarea('my unsaved draft')
      expect(view.textarea()?.value).toBe('my unsaved draft')
      expect(view.host.textContent).toContain(fmt(en['skills.ide.status.unsaved'], { count: 1 }))

      // 点击历史版本：未确认前不读取、不丢弃草稿，弹出确认框。
      await view.click(view.versionButton('ver-2'))
      await view.flush()
      expect(calls.readVersionFiles).toHaveLength(0)
      const unsavedDialog = view.dialog()
      expect(unsavedDialog).not.toBeNull()
      expect(unsavedDialog?.textContent).toContain(en['skills.ide.versions.unsavedSwitchTitle'])
      expect(unsavedDialog?.textContent).toContain(
        fmt(en['skills.ide.versions.unsavedSwitchBody'], { version: 'v2' }),
      )
      expect(view.textarea()?.value).toBe('my unsaved draft')
      expect(view.q('[data-ide-version-banner]')).toBeNull()

      // 取消：草稿原样保留，无历史读取。
      const cancel = view.buttonByText(unsavedDialog!, en['skills.common.cancel'])
      expect(cancel).toBeDefined()
      await view.click(cancel)
      await view.flush()
      expect(view.dialog()).toBeNull()
      expect(calls.readVersionFiles).toHaveLength(0)
      expect(view.textarea()?.value).toBe('my unsaved draft')
      expect(view.textarea()?.disabled).toBe(false)
      expect(view.host.textContent).toContain(fmt(en['skills.ide.status.unsaved'], { count: 1 }))

      // 再次选择并确认；在读取在途期间草稿仍未丢弃。
      await view.click(view.versionButton('ver-2'))
      await view.flush()
      const secondDialog = view.dialog()
      expect(secondDialog).not.toBeNull()
      await view.click(view.buttonByText(secondDialog!, en['skills.ide.versions.unsavedSwitchConfirm']))
      await view.flush()
      expect(view.dialog()).toBeNull()
      expect(calls.readVersionFiles).toEqual([{ skillId: 's1', versionId: 'ver-2' }])
      expect(pending).toHaveLength(1)
      expect(view.q('[data-ide-version-banner]')).toBeNull()
      expect(view.textarea()?.value).toBe('my unsaved draft')
      expect(view.textarea()?.disabled).toBe(false)
      expect(view.versionButton('ver-2')?.getAttribute('data-version-pending')).toBe('true')

      // 加载失败：保留草稿与当前快照，显示 loadFailed，不进入伪空预览。
      await view.act(async () => {
        pending[0]!.deferred.reject(new Error('load historical failed'))
      })
      await view.flush()
      const loadError = view.q('[data-ide-version-error="load_failed"]')
      expect(loadError).not.toBeNull()
      expect(loadError?.textContent).toBe(en['skills.ide.versions.loadFailed'])
      expect(view.q('[data-ide-version-banner]')).toBeNull()
      expect(view.textarea()?.value).toBe('my unsaved draft')
      expect(view.textarea()?.disabled).toBe(false)
      expect(view.host.textContent).toContain(fmt(en['skills.ide.status.unsaved'], { count: 1 }))
      expect(view.versionButton('ver-2')?.getAttribute('data-version-active')).toBe('false')

      // 重试并成功：此时才丢弃草稿并进入只读预览。
      await view.click(view.versionButton('ver-2'))
      await view.flush()
      const retryDialog = view.dialog()
      expect(retryDialog).not.toBeNull()
      await view.click(view.buttonByText(retryDialog!, en['skills.ide.versions.unsavedSwitchConfirm']))
      await view.flush()
      expect(pending).toHaveLength(2)
      await view.act(async () => {
        pending[1]!.deferred.resolve({ versionId: 'ver-2', files: V2_FILES })
      })
      await view.flush()
      expect(view.q('[data-ide-version-error]')).toBeNull()
      const banner = view.q('[data-ide-version-banner]')
      expect(banner?.getAttribute('data-preview-version-id')).toBe('ver-2')
      expect(view.textarea()?.value).toBe('history v2')
      expect(view.textarea()?.disabled).toBe(true)
      expect(view.host.textContent).toContain(en['skills.ide.status.readonly'])

      // 返回当前：草稿确实已被丢弃，回到服务器当前快照。
      await view.click(view.q('[data-ide-version-back]'))
      await view.flush()
      expect(view.q('[data-ide-version-banner]')).toBeNull()
      expect(view.textarea()?.value).toBe('current content')
      expect(view.textarea()?.disabled).toBe(false)
      expect(view.host.textContent).toContain(en['skills.ide.status.clean'])
    } finally {
      await view.unmount()
    }
  })

  test('过期预览响应被忽略：连续切换历史版本只展示最后一次选择', async () => {
    const pending: Array<{ versionId: string; deferred: Deferred<SkillFilesSnapshot> }> = []
    const { ports, calls } = buildPorts({
      readVersionFiles: (versionId) => {
        const d = deferred<SkillFilesSnapshot>()
        pending.push({ versionId, deferred: d })
        return d.promise
      },
    })
    const view = await mountPage(ports)
    try {
      await view.click(view.versionButton('ver-2'))
      await view.click(view.versionButton('ver-1'))
      expect(calls.readVersionFiles.map((c) => c.versionId)).toEqual(['ver-2', 'ver-1'])
      expect(view.versionButton('ver-1')?.getAttribute('data-version-pending')).toBe('true')

      // 最新请求先返回：展示 ver-1 预览。
      await view.act(async () => {
        pending[1]!.deferred.resolve({ versionId: 'ver-1', files: V1_FILES })
      })
      await view.flush()
      expect(view.q('[data-ide-version-banner]')?.getAttribute('data-preview-version-id')).toBe('ver-1')
      expect(view.textarea()?.value).toBe('history v1')

      // 较早请求迟到：不得覆盖最新预览。
      await view.act(async () => {
        pending[0]!.deferred.resolve({ versionId: 'ver-2', files: V2_FILES })
      })
      await view.flush()
      expect(view.q('[data-ide-version-banner]')?.getAttribute('data-preview-version-id')).toBe('ver-1')
      expect(view.textarea()?.value).toBe('history v1')
      expect(view.textarea()?.disabled).toBe(true)
      expect(view.versionButton('ver-1')?.getAttribute('data-version-active')).toBe('true')
      expect(view.versionButton('ver-2')?.getAttribute('data-version-active')).toBe('false')
      expect(view.q('[data-ide-version-error]')).toBeNull()
    } finally {
      await view.unmount()
    }
  })

  test('非 owner 仍可只读浏览历史版本；回滚按钮禁用且不产生写入', async () => {
    const { ports, calls } = buildPorts({ detail: makeDetail({ isOwner: false }) })
    const view = await mountPage(ports)
    try {
      expect(view.textarea()?.disabled).toBe(true)
      expect(view.versionButton('ver-2')).not.toBeNull()

      await view.click(view.versionButton('ver-2'))
      await view.flush()
      expect(calls.readVersionFiles).toEqual([{ skillId: 's1', versionId: 'ver-2' }])
      expect(view.q('[data-ide-version-banner]')?.getAttribute('data-preview-version-id')).toBe('ver-2')
      expect(view.textarea()?.value).toBe('history v2')
      expect(view.textarea()?.disabled).toBe(true)
      const rollbackButton = view.q('[data-ide-version-rollback]') as unknown as HTMLButtonElement
      expect(rollbackButton.disabled).toBe(true)
      await view.click(rollbackButton)
      await view.flush()
      expect(view.dialog()).toBeNull()
      expect(calls.saveFiles).toHaveLength(0)

      await view.click(view.q('[data-ide-version-back]'))
      await view.flush()
      expect(view.q('[data-ide-version-banner]')).toBeNull()
      expect(view.textarea()?.value).toBe('current content')
      expect(calls.saveFiles).toHaveLength(0)
    } finally {
      await view.unmount()
    }
  })
})

describe('SkillIdePage 回滚为新版本', () => {
  test('确认框 -> 重读历史文件 + 当前基线 CAS 保存 -> 刷新新当前与历史并退出预览', async () => {
    let readFilesCount = 0
    let detailCount = 0
    const { ports, calls } = buildPorts({
      readSkillFiles: async () => {
        readFilesCount += 1
        return readFilesCount === 1
          ? { versionId: 'ver-3', files: CURRENT_FILES }
          : { versionId: 'ver-4', files: V2_FILES }
      },
      getSkillDetail: async () => {
        detailCount += 1
        return makeDetail({
          revision: detailCount === 1 ? 1 : 2,
          versions: detailCount === 1 ? [V3_CURRENT, V2, V1] : [V4, V3_CURRENT, V2, V1],
        })
      },
      saveSkillFiles: async () => ({ revision: 'ver-4', conflict: false }),
    })
    const view = await mountPage(ports)
    try {
      await view.click(view.versionButton('ver-2'))
      await view.flush()
      expect(view.q('[data-ide-version-banner]')?.getAttribute('data-preview-version-id')).toBe('ver-2')
      expect(calls.readVersionFiles).toEqual([{ skillId: 's1', versionId: 'ver-2' }])

      // 回滚动作打开确认框，正文带目标版本；确认前不写入。
      const rollbackButton = view.q('[data-ide-version-rollback]') as unknown as HTMLButtonElement
      expect(rollbackButton.disabled).toBe(false)
      await view.click(rollbackButton)
      await view.flush()
      const rollbackDialog = view.dialog()
      expect(rollbackDialog).not.toBeNull()
      expect(rollbackDialog?.textContent).toContain(en['skills.ide.versions.rollbackConfirmTitle'])
      expect(rollbackDialog?.textContent).toContain(
        fmt(en['skills.ide.versions.rollbackConfirmBody'], { version: 'v2' }),
      )
      expect(calls.readVersionFiles).toHaveLength(1)
      expect(calls.saveFiles).toHaveLength(0)

      // 取消确认框：不写入、保持预览。
      await view.click(view.buttonByText(rollbackDialog!, en['skills.common.cancel']))
      await view.flush()
      expect(view.dialog()).toBeNull()
      expect(calls.readVersionFiles).toHaveLength(1)
      expect(calls.saveFiles).toHaveLength(0)
      expect(view.q('[data-ide-version-banner]')?.getAttribute('data-preview-version-id')).toBe('ver-2')

      // 再次打开并确认。
      await view.click(view.q('[data-ide-version-rollback]'))
      await view.flush()
      const confirmDialog = view.dialog()
      expect(confirmDialog).not.toBeNull()
      await view.click(view.buttonByText(confirmDialog!, en['skills.common.confirm']))
      await view.flush()

      // 回滚重读历史文件，再以当前基线 ver-3 做 CAS 保存；完成后 reload 当前快照与历史。
      expect(calls.readVersionFiles).toEqual([
        { skillId: 's1', versionId: 'ver-2' },
        { skillId: 's1', versionId: 'ver-2' },
      ])
      expect(calls.saveFiles).toHaveLength(1)
      expect(calls.saveFiles[0]).toEqual({
        skillId: 's1',
        files: V2_FILES,
        baseVersionId: 'ver-3',
      })
      expect(readFilesCount).toBe(2)
      expect(detailCount).toBe(2)
      expect(view.q('[data-ide-version-banner]')).toBeNull()
      expect(view.q('[data-ide-version-error]')).toBeNull()
      expect(view.textarea()?.value).toBe('history v2')
      expect(view.textarea()?.disabled).toBe(false)
      expect(view.host.textContent).toContain(en['skills.ide.status.clean'])

      // 新当前版本 v4 与旧历史版本都展示；历史版本仍保留、不被删除或改写。
      const renderedIds = Array.from(view.host.querySelectorAll('[data-version-id]')).map((el) =>
        el.getAttribute('data-version-id'),
      )
      expect(renderedIds).toEqual(['ver-4', 'ver-3', 'ver-2', 'ver-1'])
      expect(view.versionButton('ver-4')?.getAttribute('data-version-current')).toBe('true')
      expect(view.versionButton('ver-4')?.textContent).toContain('v4')
      expect(view.versionButton('ver-3')?.getAttribute('data-version-current')).toBe('false')
      expect(view.versionButton('ver-2')?.getAttribute('data-version-active')).toBe('false')
      expect(view.versionButton('ver-2')?.textContent).toContain('v2')
    } finally {
      await view.unmount()
    }
  })

  test('回滚 CAS 冲突：显示 rollbackFailed 冲突态，保留预览与当前基线，不伪造新当前版本', async () => {
    const { ports, calls } = buildPorts({
      saveSkillFiles: async (_skillId, files) => {
        if (files.some((f) => f.content === 'history v2')) return { revision: '', conflict: true }
        return { revision: 'ver-next', conflict: false }
      },
    })
    const view = await mountPage(ports)
    try {
      await view.click(view.versionButton('ver-2'))
      await view.flush()
      await view.click(view.q('[data-ide-version-rollback]'))
      await view.flush()
      const rollbackDialog = view.dialog()
      expect(rollbackDialog).not.toBeNull()
      await view.click(view.buttonByText(rollbackDialog!, en['skills.common.confirm']))
      await view.flush()

      expect(calls.saveFiles).toHaveLength(1)
      expect(calls.saveFiles[0]?.baseVersionId).toBe('ver-3')
      expect(calls.saveFiles[0]?.files).toEqual(V2_FILES)
      expect(calls.readSkillFiles).toBe(1)
      expect(calls.getSkillDetail).toBe(1)

      const error = view.q('[data-ide-version-error="rollback_conflict"]')
      expect(error).not.toBeNull()
      expect(error?.getAttribute('data-version-conflict')).toBe('true')
      expect(error?.textContent).toBe(en['skills.ide.versions.rollbackFailed'])
      // 仍停留在历史版本只读预览，不把历史内容冒充成新当前版本。
      expect(view.q('[data-ide-version-banner]')?.getAttribute('data-preview-version-id')).toBe('ver-2')
      expect(view.q('[data-ide-version-previewing]')?.textContent).toBe(
        fmt(en['skills.ide.versions.previewing'], { version: 'v2' }),
      )
      expect(view.textarea()?.value).toBe('history v2')
      expect(view.textarea()?.disabled).toBe(true)
      expect(Array.from(view.host.querySelectorAll('[data-version-id]')).map((el) =>
        el.getAttribute('data-version-id'),
      )).toEqual(['ver-3', 'ver-2', 'ver-1'])
      expect(view.versionButton('ver-3')?.getAttribute('data-version-current')).toBe('true')
      expect(view.versionButton('ver-2')?.getAttribute('data-version-active')).toBe('true')
      expect(view.dialog()).toBeNull()

      // 返回当前后基线仍为 ver-3；下一次普通保存不会误用历史版本号。
      await view.click(view.q('[data-ide-version-back]'))
      await view.flush()
      expect(view.q('[data-ide-version-banner]')).toBeNull()
      expect(view.textarea()?.value).toBe('current content')
      await view.setTextarea('after conflict draft')
      const saveButton = view.buttonByText(view.host, en['skills.ide.action.save'])!
      expect(saveButton.disabled).toBe(false)
      await view.click(saveButton)
      await view.flush()
      expect(calls.saveFiles).toHaveLength(2)
      expect(calls.saveFiles[1]?.baseVersionId).toBe('ver-3')
      expect(calls.saveFiles[1]?.files.find((f) => f.path === 'SKILL.md')?.content).toBe('after conflict draft')
    } finally {
      await view.unmount()
    }
  })
})
