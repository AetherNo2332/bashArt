import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './app'
import { subscribeFirstScreenReady } from './first-screen'
import { preloadFeature } from './routes/route-modules'
import type { FeatureKey } from './routes/route-paths'
import { startBackgroundPrefetch } from './routes/route-prefetch'

export async function mountApp(container: HTMLElement, currentFeature: FeatureKey | null): Promise<void> {
  // 当前域模块字节早在 T1 发起；这里只等组件选择器/端口适配就绪，首帧同步出页面内容。
  if (currentFeature) await preloadFeature(currentFeature)

  let prefetchScheduled = false
  subscribeFirstScreenReady(() => {
    if (prefetchScheduled) return
    prefetchScheduled = true
    // 当前页面内容已提交：其他域（canvas / drama / …）在浏览器空闲时逐个后台预取。
    startBackgroundPrefetch(currentFeature)
  })

  createRoot(container).render(
    <StrictMode>
      <App />
    </StrictMode>,
  )
}