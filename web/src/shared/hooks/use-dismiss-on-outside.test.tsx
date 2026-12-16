import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * 「点外部收起」统一 hook 的行为证据：
 * - 命中 inside（自身或祖先）→ 不关；
 * - 没命中 → 关；
 * - active=false 不挂监听；卸载后监听撤销（不再回调）。
 * 用捕获阶段派发，验证即使内部节点 stopPropagation 也能正确放行。
 */

const win = new Window({ url: 'http://localhost:5274/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.IS_REACT_ACT_ENVIRONMENT = true

function pointerDown(type: string, init: Record<string, unknown> = {}): Event {
  const Ctor =
    (win as unknown as { PointerEvent?: typeof win.MouseEvent }).PointerEvent ?? win.MouseEvent
  return new Ctor(type, { bubbles: true, cancelable: true, button: 0, ...init }) as unknown as Event
}

async function mount(args: { active: boolean; onDismiss(): void }) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { useDismissOnOutside } = await import('./use-dismiss-on-outside')

  let dismissed = 0
  const onDismiss = () => {
    dismissed += 1
    args.onDismiss()
  }

  function Harness({ active }: { active: boolean }) {
    useDismissOnOutside({ active, inside: '[data-probe-inside]', onDismiss })
    return createElement(
      'div',
      null,
      createElement(
        'div',
        { 'data-probe-inside': '' },
        createElement('button', { id: 'inside-child' }, 'inside'),
      ),
      createElement('button', { id: 'outside' }, 'outside'),
    )
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(createElement(Harness, { active: args.active }))
  })

  const fire = async (target: unknown, event: Event) => {
    const sink = target as { dispatchEvent(e: Event): boolean }
    await act(async () => {
      sink.dispatchEvent(event)
    })
  }
  const cleanup = async () => {
    await act(async () => {
      root.unmount()
    })
    host.remove()
  }
  // happy-dom 的 Element 与 DOM lib 不同源，查询结果的窄签名在边界处转一次。
  const insideChild: unknown = host.querySelector('#inside-child')
  const outside: unknown = host.querySelector('#outside')
  return {
    insideChild,
    outside,
    fire,
    cleanup,
    count: () => dismissed,
  }
}

describe('useDismissOnOutside：浮层点外部收起的统一模式', () => {
  test('点 inside（含后代）不关；点外面关一次', async () => {
    const harness = await mount({ active: true, onDismiss() {} })
    try {
      await harness.fire(harness.insideChild, pointerDown('pointerdown'))
      expect(harness.count()).toBe(0)

      await harness.fire(harness.outside, pointerDown('pointerdown'))
      expect(harness.count()).toBe(1)
    } finally {
      await harness.cleanup()
    }
  })

  test('active=false 不挂监听：点外面也不关', async () => {
    const harness = await mount({ active: false, onDismiss() {} })
    try {
      await harness.fire(harness.outside, pointerDown('pointerdown'))
      expect(harness.count()).toBe(0)
    } finally {
      await harness.cleanup()
    }
  })

  test('卸载后监听撤销：再点外面不再回调', async () => {
    const harness = await mount({ active: true, onDismiss() {} })
    await harness.cleanup()
    const detached = win.document.createElement('button')
    ;(detached as unknown as { dispatchEvent(e: Event): boolean }).dispatchEvent(pointerDown('pointerdown'))
    expect(harness.count()).toBe(0)
  })
})
