import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import { createUnavailableSkillsPorts } from '../api/unavailable'
import en from '../messages/en-US'
import zh from '../messages/zh-CN'
import type { SkillInstallSession } from '../hooks/use-skill-install'
import type { SkillsPorts } from '../model/ports'
import type {
  SkillLibraryCategory,
  SkillZipBundleCandidate,
  SkillZipBundleInstallItem,
  SkillZipBundleInstallResult,
  SkillZipBundlePreview,
} from '../model/types'

/**
 * 安装弹窗多技能包流程挂载测试：
 * - 选择本地 ZIP 后先 inspect；单候选走既有单技能安装端点，多候选展示清单；
 * - 清单展示名称 / 文件数 / 字节数 / 无效原因；无效项禁用未勾选，空选择禁用提交；
 * - 确认时仅提交选中 paths（含子目录 / 分类透传），不盲传；
 * - 批量结果逐项展示成功 / 失败原因，允许部分成功，不吞成单一 toast；
 * - inspect 失败 / 空归档 / 单候选无效时错误可见且不调用安装端点。
 */

const win = new Window({ url: 'http://localhost:5274/skills' })
/** 测试内把 happy-dom 窗口视为 DOM 类型面；运行期仍是 happy-dom 节点。 */
const doc = win.document as unknown as Document
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = doc
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.HTMLTextAreaElement = win.HTMLTextAreaElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLDivElement = win.HTMLDivElement
scope.SVGElement = win.SVGElement
scope.Element = win.Element
scope.Node = win.Node
scope.DocumentFragment = win.DocumentFragment
scope.Event = win.Event
scope.EventTarget = win.EventTarget
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.PointerEvent =
  (win as unknown as { PointerEvent?: typeof win.MouseEvent }).PointerEvent ?? win.MouseEvent
scope.FocusEvent = win.FocusEvent
scope.CustomEvent = win.CustomEvent
scope.NodeFilter = win.NodeFilter
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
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

function format(template: string, params: Record<string, string | number>): string {
  return template.replace(/\{([a-zA-Z0-9_]+)\}/g, (whole, name: string) => {
    const value = params[name]
    return value === undefined ? whole : String(value)
  })
}

function textOf(element: Element | null | undefined): string {
  return element?.textContent?.trim() ?? ''
}

function findByText<T extends Element = HTMLElement>(tag: string, text: string): T | null {
  const nodes = Array.from(doc.querySelectorAll(tag))
  return (nodes.find((node) => node.textContent?.trim() === text) as T | undefined) ?? null
}

async function waitFor<T>(
  read: () => T | null | undefined | false,
  label = 'condition',
  timeoutMs = 1500,
): Promise<T> {
  const { act } = await import('react')
  const deadline = Date.now() + timeoutMs
  for (;;) {
    const value = read()
    if (value) return value
    if (Date.now() > deadline) throw new Error(`waitFor timed out: ${label}`)
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 5))
    })
  }
}

async function click(element: Element | null | undefined): Promise<void> {
  if (!element) throw new Error('click target missing')
  const { act } = await import('react')
  await act(async () => {
    ;(element as HTMLElement).click()
  })
}

function candidate(overrides: Partial<SkillZipBundleCandidate> = {}): SkillZipBundleCandidate {
  return {
    path: 'skills/alpha',
    name: 'Alpha Skill',
    slug: 'alpha-skill',
    summary: 'Alpha summary',
    fileCount: 2,
    totalBytes: 128,
    valid: true,
    error: '',
    ...overrides,
  }
}

function outcome(
  item: SkillZipBundleCandidate,
  overrides: Partial<SkillZipBundleInstallItem> = {},
): SkillZipBundleInstallItem {
  return { ...item, skillId: '', success: true, ...overrides }
}

function makePorts(overrides: Partial<SkillsPorts>): SkillsPorts {
  return {
    ...createUnavailableSkillsPorts(),
    available: true,
    accountScope: 'user-1',
    ...overrides,
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

interface InstallHarness {
  session: () => SkillInstallSession
  unmount: () => Promise<void>
}

async function mountInstall(
  ports: SkillsPorts,
  options?: { onInstalled?: (skillId: string) => void; categories?: SkillLibraryCategory[] },
): Promise<InstallHarness> {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { useSkillInstall } = await import('../hooks/use-skill-install')
  const { SkillInstallModal } = await import('./skill-install-modal')
  const latest: { current: SkillInstallSession | null } = { current: null }
  function Harness() {
    const install = useSkillInstall(
      ports,
      options?.onInstalled ? { onInstalled: options.onInstalled } : undefined,
    )
    latest.current = install
    return createElement(SkillInstallModal, { install, categories: options?.categories ?? [] })
  }
  const host = doc.createElement('div')
  doc.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(createElement(Harness))
  })
  return {
    session: () => {
      if (!latest.current) throw new Error('install session not mounted')
      return latest.current
    },
    unmount: async () => {
      await act(async () => {
        root.unmount()
      })
      host.remove()
      doc.body.innerHTML = ''
    },
  }
}

async function openInstallModal(harness: InstallHarness): Promise<void> {
  const { act } = await import('react')
  await act(async () => {
    harness.session().openModal()
  })
  await waitFor(() => findByText('button', en['skills.install.mode.zip']), 'install modal open')
}

async function chooseZipMode(): Promise<void> {
  await click(findByText('button', en['skills.install.mode.zip']))
  await waitFor(() => doc.querySelector('input[type="file"]'), 'zip file input')
}

async function chooseZipFile(file: File): Promise<void> {
  const input = doc.querySelector('input[type="file"]') as HTMLInputElement | null
  if (!input) throw new Error('zip file input missing')
  Object.defineProperty(input, 'files', { value: [file], configurable: true })
  const { act } = await import('react')
  await act(async () => {
    input.dispatchEvent(new win.Event('change', { bubbles: true }) as unknown as Event)
  })
}

async function typeIntoInput(input: HTMLInputElement, value: string): Promise<void> {
  const { act } = await import('react')
  const setter = Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')?.set
  await act(async () => {
    setter?.call(input, value)
    input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
  })
}

describe('SkillInstallModal 多技能包检查与安装', () => {
  test('选择 ZIP 后先 inspect；单候选展示元数据并沿用单技能安装端点，不盲传', async () => {
    const { act } = await import('react')
    const pendingPreview = deferred<SkillZipBundlePreview>()
    const inspectCalls: Array<{ file: File; path?: string }> = []
    const singleCalls: Array<{ file: File; options: unknown }> = []
    const bundleCalls: string[] = []
    const installed: string[] = []
    const ports = makePorts({
      async inspectSkillZipBundle(file, options) {
        inspectCalls.push({
          file,
          ...(options?.path !== undefined ? { path: options.path } : {}),
        })
        return pendingPreview.promise
      },
      async installSkillZip(file, options) {
        singleCalls.push({ file, options })
        return { skillId: 'skill-installed' }
      },
      async installSkillZipBundle() {
        bundleCalls.push('called')
        throw new Error('bundle install must not be called for a single candidate')
      },
    })
    const harness = await mountInstall(ports, { onInstalled: (id) => installed.push(id) })
    try {
      await openInstallModal(harness)
      await chooseZipMode()
      const archive = new File(['PK-single'], 'single.zip', { type: 'application/zip' })
      await chooseZipFile(archive)
      await waitFor(() => doc.querySelector('[data-skill-install-inspect="inspecting"]'), 'inspecting')

      expect(inspectCalls).toHaveLength(1)
      expect(inspectCalls[0]?.file.name).toBe('single.zip')
      expect(inspectCalls[0]?.path).toBeUndefined()
      expect(textOf(doc.querySelector('[data-skill-install-inspect="inspecting"]'))).toBe(
        en['skills.install.inspect.inspecting'],
      )
      const submitButton = findByText<HTMLButtonElement>('button', en['skills.install.submit'])
      expect(submitButton?.disabled).toBe(true)
      expect(singleCalls).toHaveLength(0)
      expect(bundleCalls).toHaveLength(0)

      // 检查完成前直接调用 submit 也被拒绝：绝不盲传。
      let submittedBeforeInspect = true
      await act(async () => {
        submittedBeforeInspect = await harness.session().submit()
      })
      expect(submittedBeforeInspect).toBe(false)
      expect(doc.body.textContent).toContain(en['skills.install.error.inspectRequired'])
      expect(singleCalls).toHaveLength(0)
      expect(bundleCalls).toHaveLength(0)

      const preview: SkillZipBundlePreview = {
        items: [candidate({ name: 'Alpha Skill', fileCount: 3, totalBytes: 2048 })],
      }
      await act(async () => {
        pendingPreview.resolve(preview)
      })
      await waitFor(() => doc.querySelector('[data-skill-install-inspect="single"]'), 'single preview')
      const singleText = textOf(doc.querySelector('[data-skill-install-inspect="single"]'))
      expect(singleText).toContain('Alpha Skill')
      expect(singleText).toContain(format(en['skills.install.bundle.meta'], { files: 3, bytes: 2048 }))
      expect(singleText).toContain(
        format(en['skills.install.bundle.singleFound'], { name: 'Alpha Skill' }),
      )
      expect(doc.querySelector('[data-skill-install-inspect="bundle"]')).toBeNull()
      expect(doc.querySelector('[role="alert"]')).toBeNull()
      expect(singleCalls).toHaveLength(0)
      expect(bundleCalls).toHaveLength(0)

      const readySubmit = findByText<HTMLButtonElement>('button', en['skills.install.submit'])
      expect(readySubmit?.disabled).toBe(false)
      await click(readySubmit)
      await waitFor(() => !harness.session().open, 'modal closed after single install')

      expect(singleCalls).toHaveLength(1)
      expect(singleCalls[0]?.file.name).toBe('single.zip')
      expect(singleCalls[0]?.options).toEqual({
        categoryId: null,
        path: '',
        name: '',
        summary: '',
      })
      expect(bundleCalls).toHaveLength(0)
      expect(installed).toEqual(['skill-installed'])
    } finally {
      await harness.unmount()
    }
  })

  test('多候选清单展示名称/文件数/字节数/无效原因；无效项禁用未勾选；空选择禁用提交并拒绝提交', async () => {
    const { act } = await import('react')
    const inspectCalls: Array<{ file: File; path?: string }> = []
    const bundleCalls: string[] = []
    const preview: SkillZipBundlePreview = {
      items: [
        candidate({ path: 'skills/alpha', name: 'Alpha Skill', fileCount: 2, totalBytes: 128 }),
        candidate({
          path: 'skills/beta',
          name: 'Beta Skill',
          slug: 'beta-skill',
          fileCount: 5,
          totalBytes: 4096,
        }),
        candidate({
          path: 'skills/broken',
          name: 'Broken Skill',
          slug: 'broken-skill',
          fileCount: 260,
          totalBytes: 99999,
          valid: false,
          error: 'skill root exceeds the per-skill file limit',
        }),
      ],
    }
    const ports = makePorts({
      async inspectSkillZipBundle(file, options) {
        inspectCalls.push({
          file,
          ...(options?.path !== undefined ? { path: options.path } : {}),
        })
        return preview
      },
      async installSkillZip() {
        throw new Error('single install must not be called for a bundle')
      },
      async installSkillZipBundle() {
        bundleCalls.push('called')
        throw new Error('bundle install must wait for explicit confirmation')
      },
    })
    const harness = await mountInstall(ports)
    try {
      await openInstallModal(harness)
      await chooseZipMode()
      const archive = new File(['PK-multi'], 'multi.zip', { type: 'application/zip' })
      await chooseZipFile(archive)
      await waitFor(() => doc.querySelector('[data-skill-install-inspect="bundle"]'), 'bundle checklist')
      await click(doc.querySelector('[data-skill-split-zip]'))
      await waitFor(
        () => doc.querySelectorAll('[data-skill-bundle-item]').length === 3 ? true : null,
        'three candidates',
      )
      expect(inspectCalls).toHaveLength(1)
      expect(inspectCalls[0]?.file.name).toBe('multi.zip')
      expect(inspectCalls[0]?.path).toBeUndefined()
      expect(bundleCalls).toHaveLength(0)

      const checklistText = textOf(doc.querySelector('[data-skill-install-inspect="bundle"]'))
      expect(checklistText).toContain(
        format(en['skills.install.bundle.checklistTitle'], { count: 3 }),
      )
      expect(checklistText).toContain(
        format(en['skills.install.bundle.meta'], { files: 2, bytes: 128 }),
      )
      expect(checklistText).toContain(
        format(en['skills.install.bundle.meta'], { files: 5, bytes: 4096 }),
      )
      expect(checklistText).toContain(
        format(en['skills.install.bundle.invalidReason'], {
          reason: 'skill root exceeds the per-skill file limit',
        }),
      )
      expect(checklistText).toContain(
        format(en['skills.install.bundle.selectedSummary'], { selected: 2, total: 3 }),
      )

      const boxes = Array.from(
        doc.querySelectorAll<HTMLInputElement>('[data-skill-bundle-item] input[type="checkbox"]'),
      )
      expect(boxes).toHaveLength(3)
      expect(boxes.map((box) => box.checked)).toEqual([true, true, false])
      expect(boxes.map((box) => box.disabled)).toEqual([false, false, true])
      expect(boxes[2]?.getAttribute('aria-label')).toBe('Broken Skill')

      // 无效项不可勾选：点击与直接 toggle 都不改变状态。
      await click(boxes[2])
      expect(boxes[2]?.checked).toBe(false)
      await act(async () => {
        harness.session().toggleZipPath('skills/broken')
      })
      expect(harness.session().selectedZipPaths).toEqual(['skills/alpha', 'skills/beta'])

      // 取消全部有效项 → 空选择禁用提交；直接调用 submit 也被拒绝且不调用批量端点。
      await click(boxes[0])
      await click(boxes[1])
      await waitFor(
        () => findByText<HTMLButtonElement>('button', en['skills.install.submit'])?.disabled === true,
        'submit disabled on empty selection',
      )
      expect(harness.session().selectedZipPaths).toEqual([])
      expect(
        textOf(doc.querySelector('[data-skill-install-inspect="bundle"]')),
      ).toContain(format(en['skills.install.bundle.selectedSummary'], { selected: 0, total: 3 }))
      const submitButton = findByText<HTMLButtonElement>('button', en['skills.install.submit'])
      let submitted = true
      await act(async () => {
        submitted = await harness.session().submit()
      })
      expect(submitted).toBe(false)
      expect(bundleCalls).toHaveLength(0)
      expect(doc.body.textContent).toContain(en['skills.install.error.selectionRequired'])

      // 重新勾选一个有效项 → 提交可用；无效项保持未勾选。
      await click(boxes[0])
      await waitFor(
        () => findByText<HTMLButtonElement>('button', en['skills.install.submit'])?.disabled === false,
        'submit enabled after reselect',
      )
      expect(boxes[2]?.checked).toBe(false)
      expect(boxes[2]?.disabled).toBe(true)

      // 中文文案同样来自 messages，不出现裸 key。
      const { changeLocale } = await import('@/i18n')
      await act(async () => {
        await changeLocale('zh-CN')
      })
      await waitFor(
        () =>
          textOf(doc.querySelector('[data-skill-install-inspect="bundle"]')).includes(
            format(zh['skills.install.bundle.checklistTitle'], { count: 3 }),
          ) || null,
        'zh-CN checklist copy',
      )
      expect(textOf(doc.querySelector('[data-skill-install-inspect="bundle"]'))).toContain(
        format(zh['skills.install.bundle.invalidReason'], {
          reason: 'skill root exceeds the per-skill file limit',
        }),
      )
      expect(textOf(doc.querySelector('[data-skill-install-inspect="bundle"]'))).toContain(
        format(zh['skills.install.bundle.selectedSummary'], { selected: 1, total: 3 }),
      )
      await act(async () => {
        await changeLocale('en-US')
      })
    } finally {
      await harness.unmount()
      const { changeLocale } = await import('@/i18n')
      await changeLocale('en-US')
    }
  })

  test('多候选确认仅提交选中 paths 并透传子目录/分类；逐项展示混合成功失败，完成后关闭', async () => {
    const { act } = await import('react')
    const inspectCalls: Array<{ file: File; path?: string }> = []
    const singleCalls: string[] = []
    const bundleCalls: Array<{ file: File; options: Record<string, unknown> }> = []
    const installed: string[] = []
    const preview: SkillZipBundlePreview = {
      items: [
        candidate({ path: 'skills/alpha', name: 'Alpha Skill' }),
        candidate({
          path: 'skills/beta',
          name: 'Beta Skill',
          slug: 'beta-skill',
          fileCount: 1,
          totalBytes: 64,
        }),
      ],
    }
    const result: SkillZipBundleInstallResult = {
      items: [
        outcome(preview.items[0]!, { skillId: 'sk-alpha', success: true }),
        outcome(preview.items[1]!, {
          skillId: '',
          success: false,
          error: 'duplicate slug beta-skill',
        }),
      ],
      succeeded: 1,
      failed: 1,
    }
    const ports = makePorts({
      async inspectSkillZipBundle(file, options) {
        inspectCalls.push({
          file,
          ...(options?.path !== undefined ? { path: options.path } : {}),
        })
        return preview
      },
      async installSkillZip() {
        singleCalls.push('single')
        return { skillId: 'wrong-endpoint' }
      },
      async installSkillZipBundle(file, options) {
        bundleCalls.push({
          file,
          options: {
            paths: [...options.paths],
            ...(options.path !== undefined ? { path: options.path } : {}),
            ...(options.categoryId !== undefined ? { categoryId: options.categoryId } : {}),
            ...(options.tags !== undefined ? { tags: [...options.tags] } : {}),
          },
        })
        return result
      },
    })
    const harness = await mountInstall(ports, { onInstalled: (id) => installed.push(id) })
    try {
      await openInstallModal(harness)
      await act(async () => {
        harness.session().patchDraft({ zipSubdir: '  skills/sub  ', categoryId: 'cat-9' })
      })
      await chooseZipMode()
      await chooseZipFile(new File(['PK-two'], 'roles.zip', { type: 'application/zip' }))
      await waitFor(() => doc.querySelector('[data-skill-install-inspect="bundle"]'), 'bundle checklist')
      await click(doc.querySelector('[data-skill-split-zip]'))
      await waitFor(
        () => doc.querySelectorAll('[data-skill-bundle-item]').length === 2 ? true : null,
        'two candidates',
      )

      expect(inspectCalls).toEqual([{ file: expect.any(File) }])
      await act(async () => {
        harness.session().patchDraft({ zipSubdir: '  skills/sub  ' })
      })
      await waitFor(() => harness.session().zipPhase === 'bundle' && inspectCalls.length === 2, 'scoped preview')
      expect(inspectCalls[1]?.path).toBe('skills/sub')
      expect(inspectCalls[0]?.file.name).toBe('roles.zip')

      const boxes = Array.from(
        doc.querySelectorAll<HTMLInputElement>('[data-skill-bundle-item] input[type="checkbox"]'),
      )
      expect(boxes.map((box) => box.checked)).toEqual([true, true])
      await click(boxes[1])
      await waitFor(
        () =>
          textOf(doc.querySelector('[data-skill-install-inspect="bundle"]')).includes(
            format(en['skills.install.bundle.selectedSummary'], { selected: 1, total: 2 }),
          ) || null,
        'one of two selected',
      )
      expect(bundleCalls).toHaveLength(0)

      await click(findByText('button', en['skills.install.submit']))
      await waitFor(() => doc.querySelector('[data-skill-install-results]'), 'bundle results')
      expect(singleCalls).toHaveLength(0)
      expect(bundleCalls).toHaveLength(1)
      expect(bundleCalls[0]?.file.name).toBe('roles.zip')
      expect(bundleCalls[0]?.options).toEqual({
        paths: ['skills/alpha'],
        path: 'skills/sub',
        categoryId: 'cat-9',
      })

      const rows = Array.from(doc.querySelectorAll('[data-skill-bundle-result]'))
      expect(rows.map((row) => row.getAttribute('data-skill-bundle-result'))).toEqual([
        'success',
        'failure',
      ])
      expect(textOf(rows[0])).toContain('Alpha Skill')
      expect(textOf(rows[0])).toContain(en['skills.install.result.success'])
      expect(textOf(rows[1])).toContain('Beta Skill')
      expect(textOf(rows[1])).toContain(en['skills.install.result.failure'])
      expect(textOf(rows[1])).toContain(
        format(en['skills.install.result.reason'], { reason: 'duplicate slug beta-skill' }),
      )
      expect(doc.body.textContent).toContain(en['skills.install.result.title'])
      expect(doc.body.textContent).toContain(
        format(en['skills.install.result.summary'], { succeeded: 1, failed: 1 }),
      )

      // 部分成功如实保留弹窗与逐项结果；只通知成功项，不吞失败。
      await waitFor(() => harness.session().bundleResult !== null, 'session has bundle result')
      expect(harness.session().open).toBe(true)
      expect(harness.session().bundleResult?.succeeded).toBe(1)
      expect(harness.session().bundleResult?.failed).toBe(1)
      expect(installed).toEqual(['sk-alpha'])
      expect(findByText('button', en['skills.install.submit'])).toBeNull()
      // 结果展示后勾选锁定，避免与已返回结果不一致。
      expect(
        Array.from(
          doc.querySelectorAll<HTMLInputElement>('[data-skill-bundle-item] input[type="checkbox"]'),
        ).every((box) => box.disabled),
      ).toBe(true)

      await click(findByText('button', en['skills.install.done']))
      await waitFor(() => !harness.session().open, 'modal closed by done')
      expect(doc.querySelector('[data-skill-install-results]')).toBeNull()
    } finally {
      await harness.unmount()
    }
  })

  test('inspect 失败与空归档展示错误且禁用提交，不盲传单技能或批量端点', async () => {
    const { act } = await import('react')
    const inspectCalls: number[] = []
    const installCalls: string[] = []
    const ports = makePorts({
      async inspectSkillZipBundle(file) {
        inspectCalls.push(1)
        if (file.name === 'empty.zip') return { items: [] }
        throw new Error('zip entry paths must use forward slashes')
      },
      async installSkillZip() {
        installCalls.push('single')
        return null
      },
      async installSkillZipBundle() {
        installCalls.push('bundle')
        return { items: [], succeeded: 0, failed: 0 }
      },
    })
    const harness = await mountInstall(ports)
    try {
      await openInstallModal(harness)
      await chooseZipMode()
      await chooseZipFile(new File(['PK-broken'], 'broken.zip', { type: 'application/zip' }))
      await waitFor(() => doc.querySelector('[role="alert"]'), 'inspect error alert')
      expect(textOf(doc.querySelector('[role="alert"]'))).toBe(
        format(en['skills.install.error.inspectFailedReason'], {
          reason: 'zip entry paths must use forward slashes',
        }),
      )
      expect(inspectCalls).toHaveLength(1)
      const submitButton = findByText<HTMLButtonElement>('button', en['skills.install.submit'])
      expect(submitButton?.disabled).toBe(true)
      let result = true
      await act(async () => {
        result = await harness.session().submit()
      })
      expect(result).toBe(false)
      expect(installCalls).toEqual([])
      expect(harness.session().zipPhase).toBe('error')
      expect(harness.session().zipCandidates).toEqual([])

      // 换成空归档：重新 inspect 后提示未找到可安装技能，同样禁用提交。
      await chooseZipFile(new File(['PK-empty'], 'empty.zip', { type: 'application/zip' }))
      await waitFor(
        () => textOf(doc.querySelector('[role="alert"]')) === en['skills.install.error.bundleEmpty'],
        'empty archive alert',
      )
      expect(inspectCalls).toHaveLength(2)
      expect(findByText<HTMLButtonElement>('button', en['skills.install.submit'])?.disabled).toBe(true)
      await act(async () => {
        result = await harness.session().submit()
      })
      expect(result).toBe(false)
      expect(installCalls).toEqual([])
    } finally {
      await harness.unmount()
    }
  })

  test('单候选无效时展示无效原因并禁用提交，不调用单一或批量安装端点', async () => {
    const { act } = await import('react')
    const installCalls: string[] = []
    const ports = makePorts({
      async inspectSkillZipBundle() {
        return {
          items: [
            candidate({
              path: 'skills/huge',
              name: 'Huge Skill',
              valid: false,
              error: 'skill root exceeds the per-skill limit',
            }),
          ],
        }
      },
      async installSkillZip() {
        installCalls.push('single')
        return null
      },
      async installSkillZipBundle() {
        installCalls.push('bundle')
        return { items: [], succeeded: 0, failed: 0 }
      },
    })
    const harness = await mountInstall(ports)
    try {
      await openInstallModal(harness)
      await chooseZipMode()
      await chooseZipFile(new File(['PK-huge'], 'huge.zip', { type: 'application/zip' }))
      await waitFor(() => doc.querySelector('[data-skill-install-inspect="single"]'), 'single preview')
      const singleText = textOf(doc.querySelector('[data-skill-install-inspect="single"]'))
      expect(singleText).toContain('Huge Skill')
      expect(singleText).toContain(
        format(en['skills.install.bundle.invalidReason'], {
          reason: 'skill root exceeds the per-skill limit',
        }),
      )
      expect(textOf(doc.querySelector('[role="alert"]'))).toBe(
        format(en['skills.install.bundle.invalidReason'], {
          reason: 'skill root exceeds the per-skill limit',
        }),
      )
      expect(findByText<HTMLButtonElement>('button', en['skills.install.submit'])?.disabled).toBe(true)
      let result = true
      await act(async () => {
        result = await harness.session().submit()
      })
      expect(result).toBe(false)
      expect(installCalls).toEqual([])
    } finally {
      await harness.unmount()
    }
  })

  test('修改 ZIP 子目录会重新检查归档并传递 path，旧预览与勾选被替换', async () => {
    const { act } = await import('react')
    const inspectCalls: Array<{ file: string; path?: string }> = []
    let call = 0
    const ports = makePorts({
      async inspectSkillZipBundle(file, options) {
        inspectCalls.push({
          file: file.name,
          ...(options?.path !== undefined ? { path: options.path } : {}),
        })
        call += 1
        if (call === 1) {
          return {
            items: [
              candidate({ path: 'skills/alpha', name: 'Alpha Skill' }),
              candidate({ path: 'skills/beta', name: 'Beta Skill', slug: 'beta-skill' }),
            ],
          }
        }
        return {
          items: [candidate({ path: 'nested/gamma', name: 'Gamma Skill', slug: 'gamma-skill' })],
        }
      },
    })
    const harness = await mountInstall(ports)
    try {
      await openInstallModal(harness)
      await chooseZipMode()
      await chooseZipFile(new File(['PK-two'], 'multi.zip', { type: 'application/zip' }))
      await waitFor(() => doc.querySelector('[data-skill-install-inspect="bundle"]'), 'bundle checklist')
      await click(doc.querySelector('[data-skill-split-zip]'))
      expect(inspectCalls).toEqual([{ file: 'multi.zip' }])

      const subdirInput = doc.querySelector(
        'input[aria-describedby="skill-install-zip-subdir-hint"]',
      ) as HTMLInputElement | null
      expect(subdirInput).not.toBeNull()
      await typeIntoInput(subdirInput!, 'nested')
      await waitFor(
        () => doc.querySelector('[data-skill-install-inspect="single"]'),
        're-inspected single preview',
      )
      await waitFor(() => inspectCalls.length === 2, 'second inspect call')
      expect(inspectCalls[1]).toEqual({ file: 'multi.zip', path: 'nested' })
      expect(doc.querySelector('[data-skill-install-inspect="bundle"]')).toBeNull()
      expect(textOf(doc.querySelector('[data-skill-install-inspect="single"]'))).toContain(
        'Gamma Skill',
      )
      expect(harness.session().selectedZipPaths).toEqual([])
    } finally {
      await harness.unmount()
    }
  })

  test('多技能 ZIP 默认作为一个合集安装，只回调一个技能', async () => {
    const installed: string[] = []
    const { act } = await import('react')
    const calls: boolean[] = []
    const harness = await mountInstall(makePorts({
      async inspectSkillZipBundle() {
        return { items: [candidate({ path: 'a' }), candidate({ path: 'b' })] }
      },
      async installSkillZip(_file, options) {
        calls.push(options?.collection === true && options.path === undefined)
        return { skillId: 'pack' }
      },
    }), { onInstalled: (id) => installed.push(id) })
    try {
      await openInstallModal(harness)
      await chooseZipMode()
      await chooseZipFile(new File(['PK'], 'pack.zip', { type: 'application/zip' }))
      await waitFor(() => doc.querySelector('[data-skill-split-zip]'), 'collection mode')
      await click(doc.querySelector('[data-skill-split-zip]'))
      await act(async () => {
        harness.session().patchDraft({ zipSubdir: 'skills/sub' })
      })
      await waitFor(() => doc.querySelector('[data-skill-split-zip]'), 'scoped preview')
      await click(doc.querySelector('[data-skill-split-zip]'))
      await waitFor(() => doc.querySelector('[data-skill-split-zip]'), 'full preview')
      expect(harness.session().draft.zipSubdir).toBe('')
      await click(findByText('button', en['skills.install.submit']))
      expect(calls).toEqual([true])
      expect(installed).toEqual(['pack'])
    } finally {
      await harness.unmount()
    }
  })

  test('批量全部失败时仍逐项展示失败原因、不回调成功且「完成」可关闭', async () => {
    const installed: string[] = []
    const preview: SkillZipBundlePreview = {
      items: [
        candidate({ path: 'skills/alpha', name: 'Alpha Skill' }),
        candidate({ path: 'skills/beta', name: 'Beta Skill', slug: 'beta-skill' }),
      ],
    }
    const result: SkillZipBundleInstallResult = {
      items: [
        outcome(preview.items[0]!, {
          success: false,
          error: 'slug already exists: alpha-skill',
        }),
        outcome(preview.items[1]!, {
          success: false,
          error: 'slug already exists: beta-skill',
        }),
      ],
      succeeded: 0,
      failed: 2,
    }
    const bundleCalls: Array<readonly string[]> = []
    const ports = makePorts({
      async inspectSkillZipBundle() {
        return preview
      },
      async installSkillZipBundle(_file, options) {
        bundleCalls.push([...options.paths])
        return result
      },
    })
    const harness = await mountInstall(ports, { onInstalled: (id) => installed.push(id) })
    try {
      await openInstallModal(harness)
      await chooseZipMode()
      await chooseZipFile(new File(['PK-fail'], 'fail.zip', { type: 'application/zip' }))
      await waitFor(() => doc.querySelector('[data-skill-install-inspect="bundle"]'), 'bundle checklist')
      await click(doc.querySelector('[data-skill-split-zip]'))
      await click(findByText('button', en['skills.install.submit']))
      await waitFor(() => doc.querySelector('[data-skill-install-results]'), 'bundle results')

      expect(bundleCalls).toEqual([['skills/alpha', 'skills/beta']])
      expect(installed).toEqual([])
      const rows = Array.from(doc.querySelectorAll('[data-skill-bundle-result]'))
      expect(rows.map((row) => row.getAttribute('data-skill-bundle-result'))).toEqual([
        'failure',
        'failure',
      ])
      expect(textOf(rows[0])).toContain('Reason: slug already exists: alpha-skill')
      expect(textOf(rows[1])).toContain('Reason: slug already exists: beta-skill')
      expect(doc.body.textContent).toContain(
        format(en['skills.install.result.summary'], { succeeded: 0, failed: 2 }),
      )
      expect(harness.session().open).toBe(true)
      expect(harness.session().bundleResult).toEqual(result)

      await click(findByText('button', en['skills.install.done']))
      await waitFor(() => !harness.session().open, 'closed by done')
    } finally {
      await harness.unmount()
    }
  })

  test('Markdown 模式仍走既有 installSkill 路径，不触发 ZIP 检查或批量端点', async () => {
    const markdownCalls: unknown[] = []
    const inspectCalls: string[] = []
    const bundleCalls: string[] = []
    const ports = makePorts({
      async installSkill(draft) {
        markdownCalls.push({ mode: draft.mode, markdown: draft.markdown })
        return { skillId: 'md-skill' }
      },
      async inspectSkillZipBundle() {
        inspectCalls.push('inspect')
        return { items: [] }
      },
      async installSkillZipBundle() {
        bundleCalls.push('bundle')
        return { items: [], succeeded: 0, failed: 0 }
      },
    })
    const harness = await mountInstall(ports)
    try {
      await openInstallModal(harness)
      const textarea = doc.querySelector('textarea') as HTMLTextAreaElement | null
      expect(textarea).not.toBeNull()
      await click(findByText('button', en['skills.install.submit']))
      await waitFor(
        () => doc.body.textContent?.includes(en['skills.install.error.markdownRequired']) ?? false,
        'markdown required validation',
      )
      const { act } = await import('react')
      const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')?.set
      await act(async () => {
        setter?.call(textarea, '# Markdown skill')
        textarea?.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
      })
      await click(findByText('button', en['skills.install.submit']))
      await waitFor(() => !harness.session().open, 'modal closed after markdown install')
      expect(markdownCalls).toEqual([{ mode: 'markdown', markdown: '# Markdown skill' }])
      expect(inspectCalls).toEqual([])
      expect(bundleCalls).toEqual([])
    } finally {
      await harness.unmount()
    }
  })
})
