import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactNode } from 'react'

/**
 * W1 通用控件域的外观契约：断言渲染出的语义 token 类名与关键交互。
 * 不测具体色值（色值由 W3 的 styles.css token 真源负责），只测组件接线没用裸色/调色板旁路。
 */

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.DocumentFragment = win.DocumentFragment
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.MouseEvent = win.MouseEvent
scope.HTMLFormElement = win.HTMLFormElement
scope.IS_REACT_ACT_ENVIRONMENT = true

async function render(node: ReactNode) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const container = host as unknown as HTMLDivElement
  const root = createRoot(container)
  await act(async () => {
    root.render(node)
  })
  return {
    container,
    query: (selector: string) => container.querySelector(selector),
    click: async (selector: string) => {
      const el = container.querySelector(selector)
      await act(async () => {
        ;(el as HTMLElement).dispatchEvent(
          new win.MouseEvent('click', { bubbles: true }) as unknown as Event,
        )
      })
    },
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
    },
  }
}

describe('Button 外观档', () => {
  test('default/outline/ghost/danger 各自命中老项目语义色类，尺寸用 root 高度档', async () => {
    const { Button } = await import('./button')
    const { createElement } = await import('react')
    const view = await render(
      createElement('div', null, [
        createElement(Button, { key: 'd', variant: 'default' }, 'd'),
        createElement(Button, { key: 'o', variant: 'outline' }, 'o'),
        createElement(Button, { key: 'g', variant: 'ghost' }, 'g'),
        createElement(Button, { key: 'x', variant: 'danger', size: 'lg' }, 'x'),
      ]),
    )
    const buttons = view.container.querySelectorAll('button')
    expect(buttons.length).toBe(4)
    expect(buttons[0]?.className).toContain('bg-accent')
    expect(buttons[0]?.className).toContain('active:bg-accent-active')
    expect(buttons[0]?.className).toContain('shadow-button-primary')
    expect(buttons[0]?.className).toContain('aria-pressed:bg-control-selected-bg')
    expect(buttons[0]?.className).toContain('aria-pressed:text-control-selected-fg')
    expect(buttons[1]?.className).toContain('hover:bg-button-secondary-hover')
    expect(buttons[1]?.className).toContain('bc-texture')
    expect(buttons[1]?.className).toContain('border-button-secondary-border')
    expect(buttons[2]?.className).toContain('text-button-ghost-fg')
    expect(buttons[2]?.className).toContain('active:bg-button-ghost-active-bg')
    expect(buttons[3]?.className).toContain('bg-danger-solid-hover')
expect(buttons[3]?.className).toContain('h-control-lg')
    expect(buttons[0]?.className).toContain('h-control')
    // 禁用：显式禁用底 + 可读 muted 字，不用整钮 opacity 压暗（G34）。
    for (const button of buttons) {
      expect(button.className).not.toContain('disabled:opacity-')
      expect(button.className).toContain('ease-out-soft')
      expect(button.className).not.toContain('disabled:opacity-42')
    }
    expect(buttons[0]?.className).toContain('disabled:bg-control-surface-disabled')
    expect(buttons[0]?.className).toContain('disabled:text-muted')
expect(buttons[1]?.className).toContain('disabled:bg-button-secondary')
    expect(buttons[2]?.className).toContain('disabled:text-muted')
    await view.cleanup()
  })
})

describe('Input / Textarea / InputNumber 输入族', () => {
  test('单层材质：1px 细线 + 内高光类 + 状态叠底，不再出现透明边框', async () => {
    const { Input } = await import('./input')
    const { Textarea } = await import('./textarea')
    const { createElement } = await import('react')
    const view = await render(
      createElement('div', null, [
        createElement(Input, { key: 'i', placeholder: 'p' }),
        createElement(Textarea, { key: 't', placeholder: 'p' }),
      ]),
    )
    for (const el of view.container.querySelectorAll('input, textarea')) {
      expect(el.className).toContain('bg-control-surface')
      expect(el.className).toContain('border')
      expect(el.className).not.toContain('border-transparent')
      expect(el.className).not.toContain('focus:shadow-none')
      expect(el.className).toContain('bc-field')
      expect(el.className).toContain('placeholder:text-faint')
      expect(el.className).toContain('disabled:bg-control-surface-disabled')
    }
    await view.cleanup()
  })

  test('InputNumber 步进受 step/min/max 约束并回调数字', async () => {
    const { InputNumber } = await import('./input-number')
    const { createElement } = await import('react')
    const seen: Array<number | null> = []
    const view = await render(
      createElement(InputNumber, {
        defaultValue: 1,
        step: 2,
        max: 3,
        increaseLabel: 'increase',
        decreaseLabel: 'decrease',
        onChange: (next: number | null) => seen.push(next),
      }),
    )
    const input = view.container.querySelector('input')
    expect(input?.value).toBe('1')
    const shell = input?.closest('.bc-field')
    expect(shell?.className).toContain('h-control')
    expect(shell?.className).toContain('hover:bg-control-surface-hover')
    const up = view.container.querySelectorAll('button')[0]
    expect(up?.className).toContain('hover:bg-line-subtle')
    await view.click('button[aria-label="increase"]')
    expect(seen).toEqual([3])
    expect(input?.value).toBe('3')
    await view.cleanup()
  })

  test('InputNumber 禁用时外壳标记 data-disabled 且不挂 hover 叠底', async () => {
    const { InputNumber } = await import('./input-number')
    const { createElement } = await import('react')
    const view = await render(createElement(InputNumber, { disabled: true, value: 2 }))
    const shell = view.container.querySelector('.bc-field')
    expect(shell?.getAttribute('data-disabled')).toBe('true')
    expect(shell?.className).toContain('bg-control-surface-disabled')
    expect(shell?.className).not.toContain('hover:bg-control-surface-hover')
    await view.cleanup()
  })
})

describe('Switch / Segmented / Tag', () => {
  test('Switch 开关态各自命中轨色 token，受控回调沿用 Radix 语义', async () => {
    const { Switch } = await import('./switch')
    const { createElement } = await import('react')
    const seen: boolean[] = []
    const view = await render(
      createElement(Switch, {
        checked: false,
        onCheckedChange: (next: boolean) => seen.push(next),
      }),
    )
    const root = view.container.querySelector('[role="switch"]')
    expect(root?.getAttribute('data-state')).toBe('unchecked')
    expect(root?.className).toContain('data-[state=unchecked]:bg-switch-off')
    expect(root?.className).toContain('data-[state=checked]:bg-switch-on')
    await view.click('[role="switch"]')
    expect(seen).toEqual([true])
    await view.cleanup()
  })

  test('Segmented 用 aria-pressed 表达选中，点击只回调一次', async () => {
    const { Segmented } = await import('./segmented')
    const { createElement } = await import('react')
    const seen: string[] = []
    const view = await render(
      createElement(Segmented, {
        options: [
          { value: 'a', label: 'A' },
          { value: 'b', label: 'B' },
        ],
        defaultValue: 'a',
        onValueChange: (next: string) => seen.push(next),
      }),
    )
    const items = view.container.querySelectorAll('[role="group"] button')
    expect(items.length).toBe(2)
    expect(items[0]?.getAttribute('aria-pressed')).toBe('true')
    expect(items[0]?.className).toContain('data-[selected=true]:bg-control-selected-bg')
    expect(items[0]?.className).toContain('data-[selected=true]:text-control-selected-fg')
    await view.click('[role="group"] button:nth-child(2)')
    expect(seen).toEqual(['b'])
    await view.cleanup()
  })

  test('Tag 预设/筛选两套外观，tone 走现有 soft token', async () => {
    const { Tag } = await import('./tag')
    const { createElement } = await import('react')
    const view = await render(
      createElement('div', null, [
        createElement(Tag, { key: 'd' }, 'default'),
        createElement(Tag, { key: 'f', variant: 'filter', tone: 'success' }, 'filter'),
      ]),
    )
    const tags = view.container.querySelectorAll('span.rounded-md')
    expect(tags.length).toBeGreaterThanOrEqual(2)
    expect(tags[0]?.className).toContain('border-tag')
    expect(tags[0]?.className).toContain('bg-tag')
    expect(tags[1]?.className).toContain('bg-success-soft')
    expect(tags[1]?.className).toContain('text-body')
    await view.cleanup()
  })
})

describe('Notice / EmptyState / FieldRow 收敛件', () => {
  test('Notice 按 tone 命中 soft token，radius 档显式可配', async () => {
    const { Notice } = await import('./notice')
    const { createElement } = await import('react')
    const view = await render(
      createElement('div', null, [
        createElement(Notice, { key: 'w', tone: 'warning', children: 'w' }),
        createElement(Notice, { key: 'd', tone: 'danger', radius: 'lg', children: 'd' }),
      ]),
    )
    const notes = view.container.querySelectorAll('[role="status"]')
    expect(notes.length).toBe(2)
    expect(notes[0]?.className).toContain('border-warning-soft')
    expect(notes[0]?.className).toContain('rounded-md')
    expect(notes[1]?.className).toContain('border-danger-soft')
    expect(notes[1]?.className).toContain('rounded-lg')
    await view.cleanup()
  })

  test('EmptyState 两档：muted 虚线弱提示，prominent 实线标题档', async () => {
    const { EmptyState } = await import('./empty-state')
    const { createElement } = await import('react')
    const view = await render(
      createElement('div', null, [
        createElement(EmptyState, { key: 'm', title: 't', description: 'd' }),
        createElement(EmptyState, { key: 'p', title: 't', variant: 'prominent' }),
      ]),
    )
    const boxes = view.container.querySelectorAll('div.flex-col')
    expect(boxes.length).toBe(2)
    expect(boxes[0]?.className).toContain('border-dashed')
    expect(boxes[0]?.querySelector('p.max-w-md')?.className).toContain('text-caption')
    expect(boxes[1]?.className).toContain('border-line')
    expect(boxes[1]?.querySelector('p')?.className).toContain('text-heading')
    await view.cleanup()
  })

  test('FieldRow 渲染标签、控件与提示文案', async () => {
    const { FieldRow } = await import('./field-row')
    const { createElement } = await import('react')
    const view = await render(createElement(FieldRow, { label: 'L', hint: 'H', children: 'child' }))
    expect(view.container.querySelector('label')?.textContent).toBe('L')
    expect(view.container.querySelector('p')?.textContent).toBe('H')
    await view.cleanup()
  })
})

test('select uses a single field surface and disabled controls retain accessible names', async () => {
  const { createElement } = await import('react')
  const { Select } = await import('./select')
  const { Tag } = await import('./tag')
  const view = await render(
    createElement(
      'div',
      null,
      createElement(Select, { options: [], disabled: true, 'aria-label': 'Format' }),
      createElement(Tag, { closable: true, closeLabel: 'Remove filter' }, 'Active'),
    ),
  )
  try {
    const trigger = view.query('button[aria-label="Format"]')
    expect(trigger?.hasAttribute('disabled')).toBe(true)
    expect(trigger?.className).toContain('bc-field')
    expect(trigger?.className).toContain('border')
    expect(trigger?.className).not.toContain('border-transparent')
    expect(trigger?.className).toContain('disabled:text-muted')
    expect(view.query('button[aria-label="Remove filter"]')).not.toBeNull()
  } finally {
    await view.cleanup()
  }
})
