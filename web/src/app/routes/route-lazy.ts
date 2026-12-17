import { createElement, lazy, useEffect, type ComponentType } from 'react'
import { markFirstScreenReady } from '../first-screen'

export type PreloadableComponent<P extends object> = ComponentType<P> & {
  /** 预取组件（含其依赖 chunk）；失败静默，真正打开时按需重试。 */
  preload: () => Promise<void>
}

/**
 * 可预取的路由级懒组件（app 装配层唯一懒加载原语）。
 *
 * 为什么不用裸 `React.lazy`：即使 chunk 已经预取到浏览器缓存，`lazy` 首次渲染仍会
 * 拿到一个新 Promise 挂起一次，Suspense fallback 随即闪一下再换成页面。
 * 这里记住本组件已解析的 `default`：预取/打开过的页面首次渲染直接同步出内容。
 * 失败时清掉 pending，让下一次渲染/打开可重试。
 */
export function preloadableLazy<P extends object>(
  factory: () => Promise<{ default: ComponentType<P> }>,
): PreloadableComponent<P> {
  let loaded: ComponentType<P> | undefined
  let pending: Promise<{ default: ComponentType<P> }> | undefined
  const load = (): Promise<{ default: ComponentType<P> }> => {
    if (pending) return pending
    pending = factory().then(
      (module) => {
        loaded = module.default
        return module
      },
      (error: unknown) => {
        pending = undefined
        throw error
      },
    )
    return pending
  }
  const Lazy = lazy(load)

  function Entry(props: P) {
    // 只有真正的页面内容提交后才算首屏就绪（Entry 本身在 Lazy 挂起时不会提交）。
    useEffect(() => {
      markFirstScreenReady()
    }, [])
    return createElement(loaded ?? Lazy, props)
  }

  return Object.assign(Entry, {
    preload: (): Promise<void> => load().then(() => undefined, () => undefined),
  })
}