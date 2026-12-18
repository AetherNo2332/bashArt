import './styles.css'
import { initI18n, type LocaleArea } from '@/i18n'
import { featureMessageArea, preloadFeatureModule } from '@/app/routes/route-loaders'
import { resolveRouteFeature } from '@/app/routes/route-paths'
import { reportBootFailure } from '@/app/boot-recovery'

/**
 * 启动时序（docs/gen2 §4.3 + 渐进式加载）：
 * T0 HTML（黑底 + 发丝进度）→ T1 入口脚本求值，并行发起：
 *   ① 当前路由域的模块 + 文案 chunk 字节下载（只拉当前页，不为别的页面付首屏）
 *   ② app chunk 下载
 *   ③ i18n 启动门（只等 app + 当前路由域文案，不等其他 12 个域）
 * → T2 i18nReady → T3 等当前路由组件就绪并 createRoot 渲染壳（首帧就是当前页内容，不闪 fallback）
 * → T4 路由内容提交后（first-screen 信号）：延后挂载 agent/auth 全局 chunk + 空闲后台预取其他域。
 *
 * 入口静态闭包只允许零 React 依赖的小模块（route-paths / route-loaders）；
 * 模块内不允许模块级 `t()`（守卫拦截），所以提前求值不产生被语言固化的文案。
 */
const currentFeature = resolveRouteFeature(window.location.pathname)
const bootAreas: LocaleArea[] = ['app', ...(currentFeature ? [featureMessageArea(currentFeature)] : [])]
const i18nReady = initI18n({ areas: bootAreas })
if (currentFeature) preloadFeatureModule(currentFeature)
const appChunk = import('@/app/mount')

async function boot(): Promise<void> {
  await i18nReady
  const { mountApp } = await appChunk
  const container = document.getElementById('root')
  if (!container) throw new Error('#root is missing')
  container.replaceChildren()
  await mountApp(container, currentFeature)
  document.documentElement.dataset.boot = 'ready'
}

void boot().catch((error: unknown) => {
  reportBootFailure()
  console.error('[boot]', error)
})