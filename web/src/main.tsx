import './styles.css'
import { initI18n } from '@/i18n'

/**
 * 启动时序（docs/gen2 §4.3）：
 * T0 HTML（黑底 + 发丝进度）→ T1 入口脚本求值，提前发起 app chunk 字节下载
 * → T2 i18nReady → T3 createRoot 渲染壳 → T4 路由可交互。
 *
 * app chunk 在 i18n 门之前**下载**，但模块内不允许模块级 `t()`（守卫拦截），
 * 所以求值不产生被语言固化的文案；首帧仍由 i18nReady 门控制。
 */
const appChunk = import('@/app/mount')

async function boot(): Promise<void> {
  await initI18n()
  const { mountApp } = await appChunk
  const container = document.getElementById('root')
  if (!container) throw new Error('#root is missing')
  container.replaceChildren()
  mountApp(container)
  document.documentElement.dataset.boot = 'ready'
}

void boot().catch((error: unknown) => {
  document.documentElement.dataset.boot = 'failed'
  console.error('[boot]', error)
})