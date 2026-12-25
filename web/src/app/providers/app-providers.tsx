import { QueryClientProvider } from '@tanstack/react-query'
import { LazyMotion, MotionConfig, domAnimation } from 'motion/react'
import type { ReactNode } from 'react'
import { createBrowserDevicePorts } from '@/foundation/device/browser-device'
import { DeviceProvider } from '@/shared/device/device-context'
import { TooltipProvider } from '@/shared/ui/tooltip'
import { ToastProvider } from '@/shared/ui/toast'
import { CanvasSessionProvider } from './canvas-session'
import { IdentitySessionProvider } from './identity-session'
import { PublicSettingsProvider } from './public-settings-provider'
import { createAppQueryClient } from './query-client'
import { ThemeProvider } from './theme-provider'

/**
 * 全局 provider：主题 → 动效配置 → 设备端口 → 提示上下文 → 服务端态 → 画布会话。
 * 主题在最外层：切主题只改 `<html>` class，不动任何 provider 状态（画布草稿、视口、选中全保留）。
 * Motion 只在这里统一提供 `LazyMotion(domAnimation, strict)` + `MotionConfig reducedMotion="user"`，
 * 业务与 shared 组件一律使用 `m.*` 并自动响应系统减弱动效偏好（2026-12-19 裁定扩面）。
 * 设备端口由 app 装配层注入唯一浏览器适配器；feature hook 只经 `useDevice()` 取轴，
 * 测试换 `DeviceProvider` 为 fake 即可伪造，不做 prop drilling / 全局 mock。
 * Tooltip 只在这里挂一次：业务组件与 shared 组件都不自建 Provider（守卫 G14 的同类纪律）。
 * 服务端态归 Query（key 必须带 user scope；默认值见 `./query-client`），画布会话镜像由 canvas 域自持。
 */
const queryClient = createAppQueryClient()

/** 浏览器设备端口实例：只装配一次，引用稳定（feature hook 的 effect 依赖它）。 */
const browserDevicePorts = createBrowserDevicePorts()

export function AppProviders({ children }: { children: ReactNode }) {
  return (
    <ThemeProvider>
      <MotionConfig reducedMotion="user">
        <LazyMotion features={domAnimation} strict>
          <DeviceProvider ports={browserDevicePorts}>
            <TooltipProvider>
              <ToastProvider>
                <QueryClientProvider client={queryClient}>
                  <IdentitySessionProvider>
                    <PublicSettingsProvider>
                      <CanvasSessionProvider>{children}</CanvasSessionProvider>
                    </PublicSettingsProvider>
                  </IdentitySessionProvider>
                </QueryClientProvider>
              </ToastProvider>
            </TooltipProvider>
          </DeviceProvider>
        </LazyMotion>
      </MotionConfig>
    </ThemeProvider>
  )
}