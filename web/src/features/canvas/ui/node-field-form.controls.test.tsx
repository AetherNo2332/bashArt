import { describe, expect, test, mock } from 'bun:test'
import { Window } from 'happy-dom'
import { act, createElement, type ReactElement } from 'react'
import type { FieldDeclaration } from '../model/field-declarations'
import type { CanvasNode, NodeType } from '../model/types'

/**
 * W2 控件接线证据：字段控件只按 `field.control` 分派，外观实现换成 shared/ui 通用件，
 * 但草稿 → `onCommitField` 的写路径不变。这里 mock 掉 shared/ui 通用件，只验证本层分派与事件接线（不依赖 Radix 浮层 DOM 细节）；mock 签名与 W1 实际 API 一致，
 * 即 value / onChange / onCheckedChange / onValueChange；API 变更时同步 mock 即可。
 */
type MockProps = Record<string, any>

mock.module('@/shared/ui/input-number', () => ({
  InputNumber: (props: MockProps): ReactElement =>
    createElement(
      'div',
      { 'data-w1': 'input-number', 'data-value': props.value === undefined ? '' : String(props.value) },
      createElement('button', { 'data-w1-change': '', onClick: () => props.onChange?.(7.4) }, 'change'),
      createElement('button', { 'data-w1-blur': '', onClick: () => props.onBlur?.() }, 'blur'),
    ),
}))

mock.module('@/shared/ui/select', () => ({
  Select: (props: MockProps): ReactElement =>
    createElement(
      'div',
      { 'data-w1': 'select', 'data-value': props.value ?? '' },
      ...(props.options ?? []).map((option: { value: string; label: string }) =>
        createElement(
          'button',
          { 'data-option': option.value, onClick: () => props.onValueChange?.(option.value) },
          option.label,
        ),
      ),
    ),
}))

mock.module('@/shared/ui/switch', () => ({
  Switch: (props: MockProps): ReactElement =>
    createElement('button', {
      'data-w1': 'switch',
      'aria-checked': String(props.checked),
      'aria-label': props['aria-label'],
      onClick: () => props.onCheckedChange?.(!props.checked),
    }),
}))

mock.module('@/shared/ui/segmented', () => ({
  Segmented: (props: MockProps): ReactElement =>
    createElement(
      'div',
      { 'data-w1': 'segmented', 'data-value': props.value },
      ...(props.options ?? []).map((option: { value: string; label: unknown }) =>
        createElement(
          'button',
          { 'data-segment': option.value, onClick: () => props.onValueChange?.(option.value) },
          option.label as ReactElement,
        ),
      ),
    ),
}))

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

const NODE: CanvasNode = {
  id: 'n1',
  type: 'text',
  rawType: 'text',
  scopeId: null,
  version: 1,
  fields: { zz_num: 2, zz_sel: 'a', zz_flag: false, zz_more: '# hi', zz_ratio: '1:1', zz_count: 2 },
  settings: {},
  runtime: {},
  slots: {},
}

/** 用声明里不存在的 key：若实现按字段名分派，下面断言必然失败。 */
function decl(key: string, control: FieldDeclaration['control'], values?: readonly string[]): FieldDeclaration {
  return {
    key,
    path: key,
    domain: 'setting',
    kind:
      control === 'number' || control === 'stepper'
        ? 'number'
        : control === 'switch'
          ? 'bool'
          : control === 'select' || control === 'ratio'
            ? 'enum'
            : 'string',
    control,
    values,
    readers: ['user'],
    writers: ['user'],
  }
}

type Commit = (nodeId: string, path: string, value: string | number | boolean | null) => void

async function mount(fields: FieldDeclaration[], onCommitField: Commit = () => {}, nodeType: NodeType = 'text') {
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { useCanvasStore } = await import('../model/store')
  const { NodeFieldForm } = await import('./node-field-form')

  await initI18n()
  useCanvasStore.setState({
    document: { canvasId: 'c1', revision: 1, nodes: { n1: NODE } },
    drafts: {},
  })

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(NodeFieldForm, {
        nodeId: 'n1',
        nodeType,
        fields,
        onCommitField,
      }),
    )
  })
  const click = (selector: string) => {
    const target = host.querySelector(selector) as HTMLElement | null
    if (!target) throw new Error(`missing ${selector}`)
    act(() => {
      target.click()
    })
  }
  return {
    host,
    click,
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
    },
  }
}

describe('字段控件按 control 分派到 shared/ui 通用件', () => {
  test('number / select / switch / text 各自落到对应控件，与字段名无关', async () => {
    const { host, cleanup } = await mount([
      decl('zz_num', 'number'),
      decl('zz_sel', 'select', ['a', 'b']),
      decl('zz_flag', 'switch'),
      decl('zz_text', 'text'),
    ])
    try {
      expect(host.querySelector('[data-w1="input-number"]')).not.toBeNull()
      expect(host.querySelector('[data-w1="select"]')).not.toBeNull()
      expect(host.querySelector('[data-w1="switch"]')).not.toBeNull()
      expect(host.querySelector('[data-w1="input-number"]')?.getAttribute('data-value')).toBe('2')
    } finally {
      await cleanup()
    }
  })

  test('number：草稿值经失焦提交，保留取整语义（7.4 → 7）', async () => {
    const commits: [string, string, unknown][] = []
    const { click, cleanup } = await mount([decl('zz_num', 'number')], (nodeId, path, value) => {
      commits.push([nodeId, path, value])
    })
    try {
      click('[data-w1-change]')
      click('[data-w1-blur]')
      expect(commits).toEqual([['n1', 'zz_num', 7]])
    } finally {
      await cleanup()
    }
  })

  test('select：候选来自声明 values，选中经 onCommitField 提交', async () => {
    const commits: [string, string, unknown][] = []
    const { host, click, cleanup } = await mount([decl('zz_sel', 'select', ['a', 'b'])], (nodeId, path, value) => {
      commits.push([nodeId, path, value])
    })
    try {
      expect([...host.querySelectorAll('[data-option]')].map((node) => (node as unknown as HTMLElement).dataset.option)).toEqual(['a', 'b'])
      click('[data-option="b"]')
      expect(commits).toEqual([['n1', 'zz_sel', 'b']])
    } finally {
      await cleanup()
    }
  })

  test('sizeSource：新增声明字段按 select 渲染，候选取自生成物 values', async () => {
    const { findDeclaration } = await import('../model/field-declarations')
    const field = findDeclaration('image', 'sizeSource')
    if (!field) throw new Error('sizeSource declaration missing from generated artifact')
    expect(field.control).toBe('select')
    expect(field.values).toEqual(['default', 'manual', 'reference'])

    const commits: [string, string, unknown][] = []
    const { host, click, cleanup } = await mount([field], (nodeId, path, value) => {
      commits.push([nodeId, path, value])
    }, 'image')
    try {
      const options = [...host.querySelectorAll('[data-option]')] as unknown as HTMLElement[]
      expect(options.map((node) => node.dataset.option)).toEqual(['default', 'manual', 'reference'])
      click('[data-option="reference"]')
      expect(commits).toEqual([['n1', 'sizeSource', 'reference']])
    } finally {
      await cleanup()
    }
  })

  test('ratio：候选来自声明 values，当前值 aria-pressed，点击经 onCommitField 提交', async () => {
    const commits: [string, string, unknown][] = []
    const { host, click, cleanup } = await mount([decl('zz_ratio', 'ratio', ['1:1', '16:9'])], (nodeId, path, value) => {
      commits.push([nodeId, path, value])
    })
    try {
      const options = [...host.querySelectorAll('[data-ratio-option]')] as unknown as HTMLElement[]
      expect(options.map((node) => node.dataset.ratioOption)).toEqual(['1:1', '16:9'])
      expect(options[0]?.getAttribute('aria-pressed')).toBe('true')
      expect(options[1]?.getAttribute('aria-pressed')).toBe('false')
      click('[data-ratio-option="16:9"]')
      expect(commits).toEqual([['n1', 'zz_ratio', '16:9']])
    } finally {
      await cleanup()
    }
  })

  test('stepper：快捷胶囊 1..3 + 自定义步进输入，点击胶囊提交数字', async () => {
    const commits: [string, string, unknown][] = []
    const { host, click, cleanup } = await mount([decl('zz_count', 'stepper')], (nodeId, path, value) => {
      commits.push([nodeId, path, value])
    })
    try {
      const quick = [...host.querySelectorAll('[data-count-quick]')] as unknown as HTMLElement[]
      expect(quick.map((node) => node.dataset.countQuick)).toEqual(['1', '2', '3'])
      expect(quick[1]?.getAttribute('aria-pressed')).toBe('true')
      expect(host.querySelector('input[inputmode="numeric"]')).not.toBeNull()
      click('[data-count-quick="3"]')
      expect(commits).toEqual([['n1', 'zz_count', 3]])
    } finally {
      await cleanup()
    }
  })

  test('switch：切换经 onCommitField 提交布尔值', async () => {
    const commits: [string, string, unknown][] = []
    const { host, click, cleanup } = await mount([decl('zz_flag', 'switch')], (nodeId, path, value) => {
      commits.push([nodeId, path, value])
    })
    try {
      expect(host.querySelector('[data-w1="switch"]')?.getAttribute('aria-checked')).toBe('false')
      click('[data-w1="switch"]')
      expect(commits).toEqual([['n1', 'zz_flag', true]])
    } finally {
      await cleanup()
    }
  })
})

describe('窄栏 Markdown 编辑器的 Segmented 接线', () => {
  test('切换只改本地视图，不写草稿、不提交', async () => {
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { useCanvasStore } = await import('../model/store')
    const { NodePanelMarkdownEditor } = await import('./node-panel-markdown-editor')

    await initI18n()
    useCanvasStore.setState({
      document: { canvasId: 'c1', revision: 1, nodes: { n1: NODE } },
      drafts: {},
    })
    let committed = 0
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    await act(async () => {
      root.render(
        createElement(NodePanelMarkdownEditor, {
          nodeId: 'n1',
          field: decl('zz_more', 'longtext'),
          panelWidth: 320,
          onCommitField: () => {
            committed += 1
          },
        }),
      )
    })
    try {
      expect(host.querySelector('[data-w1="segmented"]')?.getAttribute('data-value')).toBe('source')
      const previewButton = host.querySelector('[data-segment="preview"]') as unknown as HTMLElement
      await act(async () => {
        previewButton.click()
      })
      expect(host.querySelector('[data-w1="segmented"]')?.getAttribute('data-value')).toBe('preview')
      expect(host.querySelector('textarea')).toBeNull()
      expect(committed).toBe(0)
      expect(Object.keys(useCanvasStore.getState().drafts)).toHaveLength(0)
    } finally {
      await act(async () => root.unmount())
      host.remove()
    }
  })
})
