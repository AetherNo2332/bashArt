/**
 * 浏览器设备端口适配器（foundation/device 唯一允许直连浏览器 API 的文件）。
 *
 * 仅由 app 装配层 import 并挂入 `DeviceProvider`；feature hook 与测试不直接引用本文件。
 * 这里只做原语委托，不做 toast / 文案 / 重试 / 权限提示等业务编排。
 */

import type { DevicePorts, ViewportSize, VisibilityState } from './ports'

function readViewportSize(): ViewportSize {
  return { width: window.innerWidth, height: window.innerHeight }
}

function readVisibilityState(): VisibilityState {
  return document.visibilityState === 'visible' ? 'visible' : 'hidden'
}

/** 构造浏览器实现的四轴设备端口；每次调用独立，不共享全局状态。 */
export function createBrowserDevicePorts(): DevicePorts {
  return {
    clipboard: {
      async writeText(text: string) {
        await navigator.clipboard.writeText(text)
      },
    },
    download: {
      createObjectUrl(blob: Blob) {
        return URL.createObjectURL(blob)
      },
      revokeObjectUrl(url: string) {
        URL.revokeObjectURL(url)
      },
      triggerDownload(url: string, filename: string) {
        const anchor = document.createElement('a')
        anchor.href = url
        anchor.download = filename
        anchor.rel = 'noopener'
        document.body.append(anchor)
        anchor.click()
        anchor.remove()
      },
    },
    visibility: {
      current() {
        return readVisibilityState()
      },
      subscribe(listener: (state: VisibilityState) => void) {
        const onChange = () => listener(readVisibilityState())
        document.addEventListener('visibilitychange', onChange)
        return () => document.removeEventListener('visibilitychange', onChange)
      },
    },
    viewport: {
      size() {
        return readViewportSize()
      },
      devicePixelRatio() {
        return window.devicePixelRatio || 1
      },
      subscribeResize(listener: (size: ViewportSize) => void) {
        const onResize = () => listener(readViewportSize())
        window.addEventListener('resize', onResize)
        return () => window.removeEventListener('resize', onResize)
      },
    },
  }
}
