import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactNode } from 'react'
import type { DevicePorts } from '@/foundation/device'

/**
 * DeviceProvider 接线契约：无 Provider 明确 throw（不静默回退浏览器全局）；
 * Provider 把注入的设备端口原样交给消费方，测试用 fake 即可伪造。
 */

const win = new Window({ url: 'http://localhost/' })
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

async function renderNode(node: ReactNode) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(node)
  })
  return { host, root }
}

describe('shared/device DeviceProvider', () => {
  test('无 Provider 时 useDevice 明确 throw，不静默回退', async () => {
    const { createElement } = await import('react')
    const { useDevice } = await import('./device-context')

    let thrown: unknown = null
    function Consumer() {
      try {
        useDevice()
      } catch (error) {
        thrown = error
      }
      return createElement('div', null, 'x')
    }

    const { root } = await renderNode(createElement(Consumer))
    expect(thrown).toBeInstanceOf(Error)
    expect((thrown as Error).message).toContain('DeviceProvider')
    const { act } = await import('react')
    await act(async () => root.unmount())
  })

  test('Provider 把注入的设备端口原样交给消费方', async () => {
    const { act, createElement } = await import('react')
    const { DeviceProvider, useDevice } = await import('./device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')

    const device = createFakeDevicePorts()
    const state: { ports: DevicePorts | null } = { ports: null }
    function Consumer() {
      state.ports = useDevice()
      return createElement('div', null, 'ok')
    }

    const { root } = await renderNode(
      createElement(DeviceProvider, { ports: device, children: createElement(Consumer) }),
    )
    expect(state.ports).toBe(device)
    await act(async () => root.unmount())
  })
})
