import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { TooltipProvider } from '@/shared/ui/tooltip'
import { CanvasSessionProvider } from './canvas-session'
import { ThemeProvider } from './theme-provider'

/**
 * 全局 provider：主题 → 提示上下文 → 服务端态 → 画布会话。
 * 主题在最外层：切主题只改 `<html>` class，不动任何 provider 状态（画布草稿、视口、选中全保留）。
 * Tooltip 只在这里挂一次：业务组件与 shared 组件都不自建 Provider（守卫 G14 的同类纪律）。
 * 服务端态归 Query（key 带 user scope），画布会话镜像由 canvas 域自持。
 */
const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      staleTime: 30_000,
      refetchOnWindowFocus: false,
    },
  },
})

export function AppProviders({ children }: { children: ReactNode }) {
  return (
    <ThemeProvider>
      <TooltipProvider>
        <QueryClientProvider client={queryClient}>
          <CanvasSessionProvider>{children}</CanvasSessionProvider>
        </QueryClientProvider>
      </TooltipProvider>
    </ThemeProvider>
  )
}