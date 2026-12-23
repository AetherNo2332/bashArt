import { describe, expect, test, mock } from 'bun:test'
import { Window } from 'happy-dom'
import { act, createElement, type ReactElement } from 'react'
import type { CanvasModelCapability, CanvasModelChoice } from '../model/model-capability'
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
function decl(
  key: string,
  control: FieldDeclaration['control'],
  values?: readonly string[],
  optionsFrom?: FieldDeclaration['optionsFrom'],
): FieldDeclaration {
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
            ? optionsFrom
              ? 'string'
              : 'enum'
            : 'string',
    control,
    optionsFrom,
    values,
    readers: ['user'],
    writers: ['user'],
  }
}

type Commit = (nodeId: string, path: string, value: string | number | boolean | null) => void

async function mount(
  fields: FieldDeclaration[],
  onCommitField: Commit = () => {},
  nodeType: NodeType = 'text',
  node: CanvasNode = NODE,
  models: { choices?: readonly CanvasModelChoice[]; capabilities?: CanvasModelCapability[] } = {},
) {
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { useCanvasStore } = await import('../model/store')
  const { NodeFieldForm } = await import('./node-field-form')

  await initI18n()
  useCanvasStore.setState({
    document: { canvasId: 'c1', revision: 1, nodes: { n1: node } },
    drafts: {},
    modelCatalogChoices: [...(models.choices ?? [])],
    modelCatalogStatus: 'ready',
    modelCapabilities: Object.fromEntries(
      (models.capabilities ?? []).map((capability) => [
        capability.modelRef,
        { status: 'ready' as const, capability },
      ]),
    ),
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
      // 枚举候选项文案由约定 key `canvas.field.<key>.<value>` 派生，缺译文时回落原值。
      expect(options.map((node) => node.textContent)).toEqual(['默认', '手动指定', '跟随参考图'])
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

  test('capability 候选：ratio / quality 候选来自当前模型能力（不读声明 values），默认值展示但不写回', async () => {
    const commits: [string, string, unknown][] = []
    const capability: CanvasModelCapability = {
      modelRef: 'canvas-image',
      capability: 'image',
      options: {
        zz_ratio: { values: ['1:1', '21:9'], default: '21:9' },
        zz_quality: { values: ['low', 'high'], default: 'high' },
      },
    }
    const node: CanvasNode = {
      ...NODE,
      type: 'image',
      rawType: 'image',
      fields: { zz_num: 2, zz_sel: 'a', zz_flag: false, zz_more: '# hi', zz_count: 2 },
      settings: { model: 'canvas-image' },
    }
    const fields = [decl('model', 'select', undefined, 'modelCatalog'), decl('zz_ratio', 'ratio', undefined, 'capability'), decl('zz_quality', 'select', undefined, 'capability')]
    const { host, click, cleanup } = await mount(
      fields,
      (nodeId, path, value) => {
        commits.push([nodeId, path, value])
      },
      'image',
      node,
      {
        choices: [
          { ref: 'canvas-image', id: 'lm-image', code: 'canvas-image', name: '画布图像', capability: 'image', enabled: true },
          { ref: 'canvas-video', id: 'lm-video', code: 'canvas-video', name: '画布视频', capability: 'video', enabled: true },
        ],
        capabilities: [capability],
      },
    )
    try {
      const ratios = [...host.querySelectorAll('[data-ratio-option]')] as unknown as HTMLElement[]
      expect(ratios.map((item) => item.dataset.ratioOption)).toEqual(['1:1', '21:9'])
      // 未设值时展示模型能力默认（21:9），但不提交写回。
      expect(ratios[1]?.getAttribute('aria-pressed')).toBe('true')
      const selects = [...host.querySelectorAll('[data-w1="select"]')] as unknown as HTMLElement[]
      expect(selects.map((item) => item.dataset.value)).toEqual(['canvas-image', 'high'])
      const modelOptions = [...(selects[0]?.querySelectorAll('[data-option]') ?? [])] as unknown as HTMLElement[]
      expect(modelOptions.map((item) => item.dataset.option)).toEqual(['canvas-image'])
      expect(modelOptions.map((item) => item.textContent)).toEqual(['画布图像'])
      const quality = [...(selects[1]?.querySelectorAll('[data-option]') ?? [])] as unknown as HTMLElement[]
      expect(quality.map((item) => item.dataset.option)).toEqual(['low', 'high'])
      // modelCatalog 字段只列同能力轴模型（当前节点 image），不出现 video 模型。
      expect(host.textContent).not.toContain('画布视频')
      click('[data-ratio-option="1:1"]')
      expect(commits).toEqual([['n1', 'zz_ratio', '1:1']])
    } finally {
      await cleanup()
    }
  })

  test('切模型预检：目标模型支持当前 ratio 则提交切换；不支持则报错且不提交', async () => {
    const commits: [string, string, unknown][] = []
    const node: CanvasNode = {
      ...NODE,
      type: 'image',
      rawType: 'image',
      fields: {},
      settings: { model: 'model-a', ratio: '16:9' },
    }
    const choices: CanvasModelChoice[] = [
      { ref: 'model-a', id: 'lm-a', code: 'model-a', name: '模型A', capability: 'image', enabled: true },
      { ref: 'model-b', id: 'lm-b', code: 'model-b', name: '模型B', capability: 'image', enabled: true },
      { ref: 'model-c', id: 'lm-c', code: 'model-c', name: '模型C', capability: 'image', enabled: true },
    ]
    const capabilities: CanvasModelCapability[] = [
      { modelRef: 'model-a', capability: 'image', options: { ratio: { values: ['1:1', '16:9'] } } },
      { modelRef: 'model-b', capability: 'image', options: { ratio: { values: ['1:1', '16:9'] } } },
      { modelRef: 'model-c', capability: 'image', options: { ratio: { values: ['1:1'] } } },
    ]
    const { host, click, cleanup } = await mount(
      [decl('model', 'select', undefined, 'modelCatalog')],
      (nodeId, path, value) => {
        commits.push([nodeId, path, value])
      },
      'image',
      node,
      { choices, capabilities },
    )
    try {
      // b 也支持 16:9：提交切换，ratio 保持原样（这里只提交 model 字段，不重写 ratio）。
      click('[data-option="model-b"]')
      expect(commits).toEqual([['n1', 'model', 'model-b']])
      expect(host.querySelector('[data-model-switch-error]')).toBeNull()

      // c 不支持 16:9：报错、不提交切换；错误里点明模型与字段值。
      click('[data-option="model-c"]')
      expect(commits).toEqual([['n1', 'model', 'model-b']])
      const alert = host.querySelector('[data-model-switch-error]')
      expect(alert?.textContent).toContain('模型C')
      expect(alert?.textContent).toContain('比例=16:9')
      expect(host.querySelector('[data-w1="select"]')?.getAttribute('data-value')).toBe('model-a')
    } finally {
      await cleanup()
    }
  })

  test('切模型预检：模型能力未加载时提示加载中且不提交', async () => {
    const commits: [string, string, unknown][] = []
    const node: CanvasNode = {
      ...NODE,
      type: 'image',
      rawType: 'image',
      fields: {},
      settings: { model: 'model-a' },
    }
    const choices: CanvasModelChoice[] = [
      { ref: 'model-a', id: 'lm-a', code: 'model-a', name: '模型A', capability: 'image', enabled: true },
      { ref: 'model-d', id: 'lm-d', code: 'model-d', name: '模型D', capability: 'image', enabled: true },
    ]
    const { host, click, cleanup } = await mount(
      [decl('model', 'select', undefined, 'modelCatalog')],
      (nodeId, path, value) => {
        commits.push([nodeId, path, value])
      },
      'image',
      node,
      { choices, capabilities: [{ modelRef: 'model-a', capability: 'image', options: { ratio: { values: ['1:1'] } } }] },
    )
    try {
      click('[data-option="model-d"]')
      expect(commits).toEqual([])
      expect(host.querySelector('[data-model-switch-error]')?.textContent).toContain('模型能力加载中')
    } finally {
      await cleanup()
    }
  })

  test('capability 候选字段：模型能力未加载 / 不支持该维度时不渲染控件', async () => {
    const node: CanvasNode = { ...NODE, type: 'image', rawType: 'image', settings: { model: 'canvas-image' } }
    const { host, cleanup } = await mount(
      [decl('zz_quality', 'select', undefined, 'capability')],
      () => {},
      'image',
      node,
      { capabilities: [{ modelRef: 'canvas-image', capability: 'image', options: {} }] },
    )
    try {
      expect(host.querySelector('[data-w1="select"]')).toBeNull()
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
