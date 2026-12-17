import { describe, expect, test } from 'bun:test'
import { createFakeDevicePorts } from './fake-device'

describe('foundation/device fake 端口', () => {
  test('clipboard.writeText 记录内存文本；注入错误时 reject', async () => {
    const device = createFakeDevicePorts()
    await device.clipboard.writeText('hello')
    expect(device.clipboardText).toBe('hello')

    const broken = createFakeDevicePorts({ clipboardError: new Error('denied') })
    await expect(broken.clipboard.writeText('x')).rejects.toThrow('denied')
    expect(broken.clipboardText).toBeNull()
  })

  test('download 对象 URL 生命周期：create 登记、trigger 记录、revoke 移出并登记', () => {
    const device = createFakeDevicePorts()
    const blob = new Blob(['{"a":1}'], { type: 'application/json' })

    const url = device.download.createObjectUrl(blob)
    expect(device.activeObjectUrls.get(url)).toBe(blob)

    device.download.triggerDownload(url, 'agent-debug.json')
    expect(device.downloads).toEqual([{ url, filename: 'agent-debug.json' }])

    device.download.revokeObjectUrl(url)
    expect(device.activeObjectUrls.has(url)).toBe(false)
    expect(device.revokedObjectUrls).toEqual([url])
  })

  test('visibility.subscribe 跟随 setVisibility 触发；取消订阅后不再通知', () => {
    const device = createFakeDevicePorts({ initialVisibility: 'hidden' })
    const states: string[] = []
    const unsubscribe = device.visibility.subscribe((state) => states.push(state))

    expect(device.visibility.current()).toBe('hidden')
    device.setVisibility('visible')
    device.setVisibility('hidden')
    expect(states).toEqual(['visible', 'hidden'])

    unsubscribe()
    device.setVisibility('visible')
    expect(states).toEqual(['visible', 'hidden'])
  })

  test('viewport.size / devicePixelRatio 只读；subscribeResize 跟随 setViewport；取消订阅后不再通知', () => {
    const device = createFakeDevicePorts({
      initialViewport: { width: 1280, height: 800 },
      initialDevicePixelRatio: 2,
    })
    expect(device.viewport.size()).toEqual({ width: 1280, height: 800 })
    expect(device.viewport.devicePixelRatio()).toBe(2)

    const sizes: Array<{ width: number; height: number }> = []
    const unsubscribe = device.viewport.subscribeResize((size) => sizes.push(size))

    device.setViewport({ width: 900, height: 600 })
    expect(sizes).toEqual([{ width: 900, height: 600 }])
    expect(device.viewport.size()).toEqual({ width: 900, height: 600 })

    unsubscribe()
    device.setViewport({ width: 400, height: 300 })
    expect(sizes).toEqual([{ width: 900, height: 600 }])
  })
})
