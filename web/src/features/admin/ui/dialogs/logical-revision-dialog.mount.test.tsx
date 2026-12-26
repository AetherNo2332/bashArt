import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactElement } from 'react'
import type { ProtocolCapabilitySpecDTO } from '@/capabilities/protocol'

/**
 * 逻辑模型发布弹窗挂载回归：声明驱动的能力编辑器 + per-model 整数声明校验。
 * - 有 capabilitySpec（渠道 capabilities 声明）时渲染由声明派生的控件，不出现降级 Textarea；
 * - 根级 context_window / max_output_tokens 声明自动增加数字输入，填值进入提交 JSON；
 * - 清空数字输入从 JSON 删除该 key（不写 null），空值回落平台默认；
 * - control=number 且 integer=true 的小数 / 0 / 负数被拒并显示错误；
 * - 未声明 integer / 未声明新字段时保持旧行为；无声明时保留 Textarea 只做 JSON 语法校验。
 */

const win = new Window({ url: 'http://localhost:5274/admin/logical-models' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLTextAreaElement = win.HTMLTextAreaElement
scope.SVGElement = win.SVGElement
scope.DocumentFragment = win.DocumentFragment
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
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
  unobserve() {}
  disconnect() {}
}
scope.MutationObserver = (win.MutationObserver ?? StubMutationObserver) as unknown as typeof MutationObserver

beforeAll(async () => {
  const { initI18n, changeLocale } = await import('@/i18n')
  await initI18n()
  await changeLocale('zh-CN')
})

let _act: typeof import('react')['act']
let _createElement: typeof import('react')['createElement']
let _createRoot: typeof import('react-dom/client')['createRoot']
let LogicalRevisionDialog: typeof import('./logical-revision-dialog')['LogicalRevisionDialog']
let validateDeclaredIntegers: typeof import('./logical-revision-dialog')['validateDeclaredIntegers']

beforeAll(async () => {
  const react = await import('react')
  _act = react.act
  _createElement = react.createElement
  ;({ createRoot: _createRoot } = await import('react-dom/client'))
  ;({ LogicalRevisionDialog, validateDeclaredIntegers } = await import('./logical-revision-dialog'))
})

const SPEC: ProtocolCapabilitySpecDTO = {
  quality: { control: 'select', kind: 'quality', values: ['high', 'low'] },
  maxOutputs: { control: 'number', kind: 'count', min: 1, max: 4 },
}

const TOKEN_LIMIT_SPEC: ProtocolCapabilitySpecDTO = {
  ...SPEC,
  context_window: { control: 'number', kind: 'context_window', min: 1, step: 1, integer: true },
  max_output_tokens: { control: 'number', kind: 'max_output_tokens', min: 1, step: 1, integer: true },
}

const INTEGER_ONLY_SPEC: ProtocolCapabilitySpecDTO = {
  context_window: { control: 'number', kind: 'context_window', integer: true },
  max_output_tokens: { control: 'number', kind: 'max_output_tokens', integer: true },
}

async function mount(capabilitySpec?: ProtocolCapabilitySpecDTO) {
  const submits: Array<{ capabilitySpecJson: string; defaultOptionsJson: string }> = []
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = _createRoot(host as unknown as HTMLDivElement)
  const render = async () => {
    const element: ReactElement = _createElement(LogicalRevisionDialog, {
      open: true,
      modelId: 'lm-1',
      code: 'GPT X',
      capabilitySpec,
      submitting: false,
      onSubmit: (input) => submits.push(input),
      onCancel: () => undefined,
    })
    await _act(async () => {
      root.render(element)
    })
    await _act(async () => undefined)
  }
  await render()

  const setInputValue = async (
    input: HTMLInputElement | HTMLTextAreaElement,
    value: string,
  ) => {
    const proto =
      input instanceof win.HTMLTextAreaElement
        ? win.HTMLTextAreaElement.prototype
        : win.HTMLInputElement.prototype
    const setter = Object.getOwnPropertyDescriptor(proto, 'value')!.set!
    await _act(async () => {
      setter.call(input, value)
      input.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
    })
  }

  const save = async () => {
    const button = Array.from(win.document.querySelectorAll('[role="dialog"] button')).find(
      (item) => item.textContent?.trim() === '保存',
    ) as unknown as HTMLButtonElement | undefined
    expect(button).toBeDefined()
    await _act(async () => {
      button!.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
    await _act(async () => undefined)
  }

  const numberInputs = () =>
    Array.from(
      win.document.querySelectorAll('[role="dialog"] input[inputmode="decimal"]'),
    ) as unknown as HTMLInputElement[]

  const numberInputByLabel = (label: string) =>
    win.document.querySelector(
      `[role="dialog"] input[inputmode="decimal"][aria-label="${label}"]`,
    ) as unknown as HTMLInputElement | null

  return {
    submits,
    fallbackTextarea: () =>
      win.document.querySelector('#logical-revision-spec') as unknown as HTMLTextAreaElement | null,
    dialogText: () => win.document.querySelector('[role="dialog"]')?.textContent ?? '',
    comboboxCount: () =>
      Array.from(win.document.querySelectorAll('[role="dialog"] [role="combobox"]')).length,
    numberInputs,
    numberInputCount: () => numberInputs().length,
    numberInputByLabel,
    errorText: () =>
      win.document.querySelector('[role="dialog"] .text-danger')?.textContent?.trim() ?? '',
    setInputValue,
    save,
    cleanup: async () => {
      await _act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

describe('LogicalRevisionDialog：能力编辑器接线', () => {
  test('有 capabilitySpec 时渲染声明派生的控件，不出现降级 Textarea', async () => {
    const view = await mount(SPEC)
    try {
      expect(view.fallbackTextarea()).toBeNull()
      expect(view.dialogText()).toContain('画质')
      expect(view.comboboxCount()).toBe(1)
      expect(view.numberInputCount()).toBe(1)
      expect(view.numberInputByLabel('maxOutputs')).not.toBeNull()
    } finally {
      await view.cleanup()
    }
  })

  test('无 capabilitySpec 时保留 Textarea，用户仍能编辑未声明协议的 spec', async () => {
    const view = await mount(undefined)
    try {
      expect(view.fallbackTextarea()).not.toBeNull()
      expect(view.comboboxCount()).toBe(0)
    } finally {
      await view.cleanup()
    }
  })
})

describe('LogicalRevisionDialog：per-model 整数上限声明', () => {
  test('根级 context_window / max_output_tokens 自动增加数字输入并可填值提交', async () => {
    const view = await mount(TOKEN_LIMIT_SPEC)
    try {
      expect(view.fallbackTextarea()).toBeNull()
      expect(view.numberInputCount()).toBe(3)
      const contextWindow = view.numberInputByLabel('context_window')
      const maxOutputTokens = view.numberInputByLabel('max_output_tokens')
      expect(contextWindow).not.toBeNull()
      expect(maxOutputTokens).not.toBeNull()
      expect(contextWindow!.getAttribute('min')).toBe('1')
      expect(contextWindow!.getAttribute('step')).toBe('1')
      expect(maxOutputTokens!.getAttribute('min')).toBe('1')
      expect(maxOutputTokens!.getAttribute('step')).toBe('1')

      await view.setInputValue(contextWindow!, '128000')
      await view.setInputValue(maxOutputTokens!, '8192')
      expect(contextWindow!.value).toBe('128000')
      expect(maxOutputTokens!.value).toBe('8192')

      await view.save()
      expect(view.errorText()).toBe('')
      expect(view.submits).toHaveLength(1)
      expect(JSON.parse(view.submits[0]!.capabilitySpecJson)).toEqual({
        context_window: 128000,
        max_output_tokens: 8192,
      })
    } finally {
      await view.cleanup()
    }
  })

  test('清空数字输入后提交 JSON 删除对应 key（不是 null）', async () => {
    const view = await mount(TOKEN_LIMIT_SPEC)
    try {
      const contextWindow = view.numberInputByLabel('context_window')!
      const maxOutputTokens = view.numberInputByLabel('max_output_tokens')!
      await view.setInputValue(contextWindow, '128000')
      await view.setInputValue(maxOutputTokens, '8192')

      await view.setInputValue(contextWindow, '')
      expect(contextWindow.value).toBe('')
      await view.save()
      expect(view.submits).toHaveLength(1)
      const parsed = JSON.parse(view.submits[0]!.capabilitySpecJson) as Record<string, unknown>
      expect(Object.prototype.hasOwnProperty.call(parsed, 'context_window')).toBe(false)
      expect(parsed).toEqual({ max_output_tokens: 8192 })

      await view.setInputValue(maxOutputTokens, '')
      await view.save()
      expect(view.submits).toHaveLength(2)
      const cleared = JSON.parse(view.submits[1]!.capabilitySpecJson) as Record<string, unknown>
      expect(Object.prototype.hasOwnProperty.call(cleared, 'max_output_tokens')).toBe(false)
      expect(cleared).toEqual({})
    } finally {
      await view.cleanup()
    }
  })

  test('integer 声明拒绝小数 / 0 / 负数：显示错误且不调用 onSubmit', async () => {
    for (const value of ['1.5', '0', '-5']) {
      const view = await mount(TOKEN_LIMIT_SPEC)
      try {
        const input = view.numberInputByLabel('context_window')!
        await view.setInputValue(input, value)
        expect(input.value).toBe(value)
        expect(view.errorText()).toBe('')
        await view.save()
        expect(view.submits).toHaveLength(0)
        expect(view.errorText().length).toBeGreaterThan(0)
      } finally {
        await view.cleanup()
      }
    }
  })

  test('超出声明 min/max 的整数被拒；input 的 min/max 属性仍保留', async () => {
    const bounded: ProtocolCapabilitySpecDTO = {
      context_window: {
        control: 'number',
        kind: 'context_window',
        min: 10,
        max: 100,
        step: 1,
        integer: true,
      },
    }
    const view = await mount(bounded)
    try {
      const input = view.numberInputByLabel('context_window')!
      expect(input.getAttribute('min')).toBe('10')
      expect(input.getAttribute('max')).toBe('100')
      await view.setInputValue(input, '101')
      expect(input.value).toBe('101')
      await view.save()
      expect(view.submits).toHaveLength(0)
      expect(view.errorText()).toBe('数值超出允许范围')

      await view.setInputValue(input, '100')
      await view.save()
      expect(view.submits).toHaveLength(1)
      expect(JSON.parse(view.submits[0]!.capabilitySpecJson)).toEqual({ context_window: 100 })
    } finally {
      await view.cleanup()
    }
  })

  test('未声明 integer 的既有数字字段保持旧行为（小数可提交、清空删除 key）', async () => {
    const legacy: ProtocolCapabilitySpecDTO = {
      references: {
        promptMaxChars: {
          control: 'number',
          kind: 'reference',
          min: 0,
          max: 32000,
          step: 1,
          default: 32000,
        },
      },
      parameters: {
        temperature: { control: 'number', kind: 'parameter' },
      },
    }
    const view = await mount(legacy)
    try {
      expect(view.numberInputCount()).toBe(2)
      const temperature = view.numberInputByLabel('parameters.temperature')!
      const promptMaxChars = view.numberInputByLabel('references.promptMaxChars')!
      expect(promptMaxChars.value).toBe('32000')

      await view.setInputValue(temperature, '0.7')
      await view.setInputValue(promptMaxChars, '1000')
      await view.save()
      expect(view.submits).toHaveLength(1)
      expect(JSON.parse(view.submits[0]!.capabilitySpecJson)).toEqual({
        references: { promptMaxChars: 1000 },
        parameters: { temperature: 0.7 },
      })

      await view.setInputValue(temperature, '')
      await view.setInputValue(promptMaxChars, '')
      await view.save()
      expect(view.submits).toHaveLength(2)
      const parsed = JSON.parse(view.submits[1]!.capabilitySpecJson) as {
        references?: Record<string, unknown>
        parameters?: Record<string, unknown>
      }
      expect(parsed.parameters ?? {}).not.toHaveProperty('temperature')
      expect(parsed.references ?? {}).not.toHaveProperty('promptMaxChars')
      expect(parsed.parameters?.temperature).not.toBeNull()
    } finally {
      await view.cleanup()
    }
  })

  test('无 capabilitySpec 时 Textarea 只做 JSON 语法校验，值语义交后端', async () => {
    const view = await mount(undefined)
    try {
      const textarea = view.fallbackTextarea()!
      const raw = '{"context_window":"not-a-number","max_output_tokens":1.5}'
      await view.setInputValue(textarea, raw)
      await view.save()
      expect(view.submits).toHaveLength(1)
      expect(view.submits[0]!.capabilitySpecJson).toBe(raw)
      expect(view.errorText()).toBe('')

      await view.setInputValue(textarea, '{broken')
      await view.save()
      expect(view.submits).toHaveLength(1)
      expect(view.errorText()).toContain('JSON')
    } finally {
      await view.cleanup()
    }
  })
})

describe('LogicalRevisionDialog：声明驱动的整数校验纯函数', () => {
  test('字符串 / 小数 / 0 / 负数 / NaN / Infinity / 非安全整数均被拒', () => {
    const invalid: unknown[] = [
      '4096',
      1.5,
      0,
      -1,
      Number.NaN,
      Number.POSITIVE_INFINITY,
      Number.NEGATIVE_INFINITY,
      Number.MAX_SAFE_INTEGER + 1,
    ]
    for (const raw of invalid) {
      const checked = validateDeclaredIntegers(INTEGER_ONLY_SPEC, { context_window: raw })
      expect(String(checked.error)).toBe('admin.error.positiveInteger')
    }
  })

  test('声明的 min/max 范围外返回 range 错误', () => {
    const bounded: ProtocolCapabilitySpecDTO = {
      context_window: {
        control: 'number',
        kind: 'context_window',
        min: 10,
        max: 100,
        integer: true,
      },
      max_output_tokens: { control: 'number', kind: 'max_output_tokens', min: 1, integer: true },
    }
    expect(validateDeclaredIntegers(bounded, { context_window: 9 }).error).toBe('admin.error.range')
    expect(validateDeclaredIntegers(bounded, { context_window: 101 }).error).toBe('admin.error.range')
    expect(validateDeclaredIntegers(bounded, { context_window: 100 }).error).toBeNull()
    expect(String(validateDeclaredIntegers(bounded, { max_output_tokens: 0 }).error)).toBe(
      'admin.error.positiveInteger',
    )
  })

  test('空值（缺省 / null / 空串）合法且从提交值中剔除，合法整数保留', () => {
    const empty: unknown[] = [undefined, null, '', '   ']
    for (const raw of empty) {
      const checked = validateDeclaredIntegers(TOKEN_LIMIT_SPEC, {
        context_window: raw,
        max_output_tokens: 4096,
        maxOutputs: 2,
        quality: 'high',
      })
      expect(checked.error).toBeNull()
      expect(checked.value).toEqual({
        max_output_tokens: 4096,
        maxOutputs: 2,
        quality: 'high',
      })
      expect(Object.prototype.hasOwnProperty.call(checked.value, 'context_window')).toBe(false)
    }
  })

  test('嵌套在 parameters 里的 integer 声明同样校验，未声明 integer 的字段不拦截', () => {
    const nested: ProtocolCapabilitySpecDTO = {
      parameters: {
        steps: { control: 'number', kind: 'parameter', integer: true, min: 1, max: 10 },
        temperature: { control: 'number', kind: 'parameter' },
      },
    }
    expect(
      String(
        validateDeclaredIntegers(nested, { parameters: { steps: 2.5, temperature: 0.7 } }).error,
      ),
    ).toBe('admin.error.positiveInteger')
    expect(validateDeclaredIntegers(nested, { parameters: { steps: 11 } }).error).toBe(
      'admin.error.range',
    )
    expect(validateDeclaredIntegers(nested, { parameters: { steps: 3, temperature: 0.7 } })).toEqual({
      value: { parameters: { steps: 3, temperature: 0.7 } },
      error: null,
    })
  })
})
