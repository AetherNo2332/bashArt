/**
 * 设备端口内存 fake（仅供测试 / 夹具）。
 *
 * - 剪贴板写入留在内存；可注入 `clipboardError` 模拟剪贴板不可用；
 * - 对象 URL 与下载触发全部记录在内存，不触碰浏览器；
 * - 可见性 / 视口尺寸可控，`setVisibility` / `setViewport` 会通知已订阅者。
 *
 * 不导出浏览器适配器；生产装配只认 `browser-device.ts`。
 */

import type {
  DevicePorts,
  ViewportSize,
  VisibilityState,
} from './ports'

export interface FakeDeviceOverrides {
  initialVisibility?: VisibilityState
  initialViewport?: ViewportSize
  initialDevicePixelRatio?: number
  /** 提供后 `clipboard.writeText` 直接 reject 该错误。 */
  clipboardError?: Error
}

export interface FakeDevicePorts extends DevicePorts {
  /** 最近一次成功写入的剪贴板文本。 */
  clipboardText: string | null
  /** 已创建但尚未撤销的对象 URL 与其 Blob。 */
  activeObjectUrls: ReadonlyMap<string, Blob>
  /** 已撤销的对象 URL（按撤销顺序）。 */
  revokedObjectUrls: readonly string[]
  /** 触发过的下载记录（url, filename）。 */
  downloads: readonly { url: string; filename: string }[]
  /** 置可见性并通知订阅者。 */
  setVisibility(state: VisibilityState): void
  /** 置视口尺寸并通知 resize 订阅者。 */
  setViewport(size: ViewportSize): void
}

export function createFakeDevicePorts(overrides: FakeDeviceOverrides = {}): FakeDevicePorts {
  let visibility: VisibilityState = overrides.initialVisibility ?? 'visible'
  let viewport: ViewportSize = { ...(overrides.initialViewport ?? { width: 1280, height: 800 }) }
  const devicePixelRatio = overrides.initialDevicePixelRatio ?? 1

  const visibilityListeners = new Set<(state: VisibilityState) => void>()
  const resizeListeners = new Set<(size: ViewportSize) => void>()
  const activeObjectUrls = new Map<string, Blob>()
  const revokedObjectUrls: string[] = []
  const downloads: { url: string; filename: string }[] = []

  let urlCounter = 0

  const ports: FakeDevicePorts = {
    clipboardText: null,
    activeObjectUrls,
    revokedObjectUrls,
    downloads,
    clipboard: {
      async writeText(text: string) {
        if (overrides.clipboardError) throw overrides.clipboardError
        ports.clipboardText = text
      },
    },
    download: {
      createObjectUrl(blob: Blob) {
        const url = `blob:fake-device/${++urlCounter}`
        activeObjectUrls.set(url, blob)
        return url
      },
      revokeObjectUrl(url: string) {
        activeObjectUrls.delete(url)
        revokedObjectUrls.push(url)
      },
      triggerDownload(url: string, filename: string) {
        downloads.push({ url, filename })
      },
    },
    visibility: {
      current() {
        return visibility
      },
      subscribe(listener: (state: VisibilityState) => void) {
        visibilityListeners.add(listener)
        return () => visibilityListeners.delete(listener)
      },
    },
    viewport: {
      size() {
        return { ...viewport }
      },
      devicePixelRatio() {
        return devicePixelRatio
      },
      subscribeResize(listener: (size: ViewportSize) => void) {
        resizeListeners.add(listener)
        return () => resizeListeners.delete(listener)
      },
    },
    setVisibility(state: VisibilityState) {
      visibility = state
      for (const listener of visibilityListeners) listener(state)
    },
    setViewport(size: ViewportSize) {
      viewport = { ...size }
      for (const listener of resizeListeners) listener({ ...size })
    },
  }

  return ports
}
