import { createContext, useContext, type PropsWithChildren } from 'react'
import type { DevicePorts } from '@/foundation/device'

/**
 * 设备端口注入点（shared/device）。
 *
 * - `DeviceProvider` 由 app 装配层挂入，值为 `createBrowserDevicePorts()`；
 * - feature hook 内用 `useDevice()` 取所需轴，测试包 Provider + `createFakeDevicePorts()` 即可伪造；
 * - 无 Provider 时明确 throw，不静默回退到浏览器全局；不做全局单例、不做 prop drilling。
 *
 * 端口轴定义在 `@/foundation/device`；本文件只负责 React 注入接线，不含设备原语实现。
 */

const DeviceContext = createContext<DevicePorts | null>(null)

export function DeviceProvider({ ports, children }: PropsWithChildren<{ ports: DevicePorts }>) {
  return <DeviceContext.Provider value={ports}>{children}</DeviceContext.Provider>
}

/** 取当前注入的设备端口；必须在 `DeviceProvider` 内调用。 */
export function useDevice(): DevicePorts {
  const ports = useContext(DeviceContext)
  if (ports === null) {
    throw new Error('useDevice() 必须在 DeviceProvider 内调用；app 装配层注入 createBrowserDevicePorts()')
  }
  return ports
}
