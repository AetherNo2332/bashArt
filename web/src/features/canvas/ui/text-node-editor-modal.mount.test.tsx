import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * 文本节点居中编辑弹窗（DOM 级，独立于 data-node-panel）：
 * - 独立组件 `TextNodeEditorModal` 挂 `data-text-node-editor`，不带 `data-node-panel`；
 * - 屏幕居中弹窗（fixed 遮罩 + 居中卡片）；
 * - 头部「文本 | Markdown」分段标签切换纯文本编辑区 / Markdown 渲染预览；
 * - 输入写本地草稿，关闭时经 onCommitField 提交一次；
 * - 同时验证单击用的 `NodePanelOverlay` 对文本节点依然产出 `data-node-panel` 浮动面板（不产出编辑弹窗）。
 */
const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.IS_REACT_ACT_ENVIRONMENT = true
scope.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
}

const NODE = {
  id: 'n1',
  type: 'text' as const,
  rawType: 'text',
  scopeId: null,
  version: 1,
  fields: { content: 'Hello', x: 40, y: 60, width: 340, height: 240 },
  settings: {},
  runtime: {},
  slots: {},
}

async function mountModal(overrides: { onClose?: () => void; onCommitField?: (nodeId: string, path: string, value: unknown) => void } = {}) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { useCanvasStore } = await import('../model/store')
  const { TextNodeEditorModal } = await import('./text-node-editor-modal')

  await initI18n()
  useCanvasStore.setState({
    document: { canvasId: 'c1', revision: 1, nodes: { n1: NODE } },
    drafts: {},
    selection: ['n1'],
  })

  const closes: number[] = []
  const commits: [string, string, unknown][] = []
  const onClose = () => {
    closes.push(1)
    overrides.onClose?.()
  }
  const onCommitField = (nodeId: string, path: string, value: unknown) => {
    commits.push([nodeId, path, value])
    // 对齐真实命令通道：提交会写回带 committedOpId 的草稿（卸载清理据此不重复发命令）。
    const draft = useCanvasStore.getState().drafts[`${nodeId}:${path}`]
    if (draft) useCanvasStore.getState().setDraft({ ...draft, committedOpId: 'op-test' })
    overrides.onCommitField?.(nodeId, path, value)
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const container = host as unknown as HTMLDivElement
  const root = createRoot(container)

  await act(async () => {
    root.render(
      createElement(TextNodeEditorModal, {
        nodeId: 'n1',
        onClose,
        onCommitField,
      }),
    )
  })

  const panel = container.querySelector('[data-text-node-editor]') as HTMLElement | null
  const backdrop = container.querySelector('[data-text-node-editor-backdrop]') as HTMLElement | null

  const cleanup = async () => {
    await act(async () => root.unmount())
    container.remove()
    host.remove()
  }

  return { act, container, panel, backdrop, closes, commits, cleanup }
}

function setTextareaValue(textarea: HTMLTextAreaElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
  setter.call(textarea, value)
  textarea.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
}

describe('文本节点编辑弹窗（独立组件 / 居中 / 标签切换 / 草稿提交）', () => {
  test('独立于 data-node-panel：挂 data-text-node-editor，fixed 居中卡片', async () => {
    const { container, panel, backdrop, cleanup } = await mountModal()
    try {
      expect(panel).not.toBeNull()
      expect(panel!.getAttribute('role')).toBe('dialog')
      expect(panel!.getAttribute('aria-modal')).toBe('true')
      expect(panel!.className).toContain('relative')
      expect(panel!.style.left).toBe('')
      expect(panel!.style.width).toBe('')
      // 不能再带 data-node-panel / 其遮罩属性。
      expect(container.querySelector('[data-node-panel]')).toBeNull()
      expect(container.querySelector('[data-node-panel-backdrop]')).toBeNull()
      const shell = panel!.parentElement as HTMLElement
      expect(shell.className).toContain('fixed')
      expect(shell.className).toContain('items-center')
      expect(shell.className).toContain('justify-center')
      expect(backdrop).not.toBeNull()
      expect(backdrop!.className).toContain('bg-overlay')
    } finally {
      await cleanup()
    }
  })

  test('标签「文本」→ 纯文本 textarea；点「Markdown」切到渲染预览', async () => {
    const { act, panel, cleanup } = await mountModal()
    try {
      const textarea = panel!.querySelector('textarea') as HTMLTextAreaElement | null
      expect(textarea).not.toBeNull()
      expect(textarea!.value).toBe('Hello')

      await act(async () => {
        setTextareaValue(textarea!, '# Heading\n\n**bold** text')
      })
      expect(panel!.querySelector('textarea')!.value).toBe('# Heading\n\n**bold** text')

      const markdownButton = [...panel!.querySelectorAll('button')].find(
        (button) => button.textContent === 'Markdown',
      ) as HTMLButtonElement | undefined
      expect(markdownButton).toBeDefined()
      await act(async () => {
        markdownButton!.click()
      })

      expect(panel!.querySelector('textarea')).toBeNull()
      expect(panel!.textContent).toContain('Heading')
      expect(panel!.textContent).toContain('bold')
      expect(panel!.querySelector('strong')?.textContent).toBe('bold')
    } finally {
      await cleanup()
    }
  })

  test('关闭按钮：先提交草稿再 onClose，且只提交一次', async () => {
    const { act, panel, closes, commits, cleanup } = await mountModal()
    try {
      const textarea = panel!.querySelector('textarea') as HTMLTextAreaElement
      await act(async () => {
        setTextareaValue(textarea, 'changed content')
      })
      const closeButton = panel!.querySelector('button[aria-label="关闭面板"]') as HTMLButtonElement
      await act(async () => {
        closeButton.click()
      })
      expect(commits).toEqual([['n1', 'content', 'changed content']])
      expect(closes.length).toBe(1)
    } finally {
      await cleanup()
    }
  })

  test('单击面板（NodePanelOverlay）对文本节点仍是 data-node-panel 浮动面板，内容对齐老文本生成 composer', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { useCanvasStore } = await import('../model/store')
    const { NodePanelOverlay } = await import('./node-panel-overlay')

    await initI18n()
    useCanvasStore.setState({
      document: { canvasId: 'c1', revision: 1, nodes: { n1: NODE } },
      drafts: {},
      selection: ['n1'],
    })

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const root = createRoot(container)
    try {
      await act(async () => {
        root.render(
          createElement(NodePanelOverlay, {
            node: NODE,
            anchor: { x: 600, y: 80, width: 340, height: 240 },
            viewportSize: { width: 1440, height: 900 },
            onClose: () => {},
            onCommitField: () => {},
            onClearField: () => {},
          }),
        )
      })
      const floating = container.querySelector('[data-node-panel]') as HTMLElement | null
      expect(floating).not.toBeNull()
      expect(floating!.style.width).toBe('680px')
      expect(floating!.className).toContain('absolute')
      expect(container.querySelector('[data-text-node-editor]')).toBeNull()

      // 头部：文本生成 + 提示词模板 + 字号，无润色/放大/0 参考计数。
      expect(floating!.textContent).toContain('文本生成')
      expect(floating!.textContent).toContain('提示词模板')
      expect(floating!.querySelector('[data-header-action="preset"]')).not.toBeNull()
      expect(floating!.querySelector('[data-header-action="font-size"]')).not.toBeNull()
      expect(floating!.querySelector('[data-header-action="polish"]')).toBeNull()
      expect(floating!.querySelector('[data-reference-count]')).toBeNull()

      // 正文：方形 + 参考占位、无标签透明提示词 textarea（占位文案走 i18n），不再出现源码/预览双栏。
      const addReference = floating!.querySelector('[data-composer-add-reference]') as HTMLButtonElement
      expect(addReference).not.toBeNull()
      expect(addReference.disabled).toBe(true)
      const textarea = floating!.querySelector('textarea') as HTMLTextAreaElement
      expect(textarea).not.toBeNull()
      expect(textarea.value).toBe('Hello')
      expect(textarea.getAttribute('placeholder')).toBe('请输入你想要生成的文本内容')
      expect(floating!.querySelector('[data-w1="segmented"]')).toBeNull()
      expect(floating!.querySelector('[data-w1="markdown-editor"]')).toBeNull()

      // 底栏：模型 / 仅文本标签 / 份数 1 / 智能引用 / 发送占位（不要列表切换）。
      const model = floating!.querySelector('[data-footer-model]') as HTMLButtonElement
      const mode = floating!.querySelector('[data-footer-text-mode]') as HTMLElement
      const count = floating!.querySelector('[data-footer-count]') as HTMLButtonElement
      const tools = floating!.querySelector('[data-footer-reference-tools]') as HTMLButtonElement
      const submit = floating!.querySelector('[data-footer-submit]') as HTMLButtonElement
      expect(model).not.toBeNull()
      expect(mode).not.toBeNull()
      expect(mode.textContent).toContain('文本')
      expect(mode.textContent).not.toContain('列表')
      expect(mode.querySelectorAll('button')).toHaveLength(1)
      expect(count.textContent?.trim()).toBe('1')
      expect(tools).not.toBeNull()
      expect(submit).not.toBeNull()
      expect(model.disabled && count.disabled && tools.disabled && submit.disabled).toBe(true)
      expect(floating!.querySelector('[data-footer-camera]')).toBeNull()
    } finally {
      await act(async () => root.unmount())
      container.remove()
      host.remove()
    }
  })
})