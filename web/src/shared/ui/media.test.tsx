import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ReactNode } from 'react'

/**
 * 媒体原语属性契约（设计 §9.1）：断言 loading / decoding / fetchPriority 与
 * 视频 preload / muted / playsInline / loop 的默认值与覆盖口径，不测尺寸与业务语义。
 */

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.IS_REACT_ACT_ENVIRONMENT = true

async function render(node: ReactNode) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const container = host as unknown as HTMLDivElement
  const root = createRoot(container)
  await act(async () => {
    root.render(node)
  })
  return {
    container,
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
    },
  }
}

describe('MediaImage 加载属性', () => {
  test('默认 lazy + decoding=async，不设 fetchpriority', async () => {
    const { MediaImage } = await import('./media-image')
    const { createElement } = await import('react')
    const view = await render(createElement(MediaImage, { src: '/poster.png', alt: 'p' }))
    const img = view.container.querySelector('img')
    expect(img?.getAttribute('loading')).toBe('lazy')
    expect(img?.getAttribute('decoding')).toBe('async')
    expect(img?.hasAttribute('fetchpriority')).toBe(false)
    await view.cleanup()
  })

  test('eager：loading=eager，不设 fetchpriority', async () => {
    const { MediaImage } = await import('./media-image')
    const { createElement } = await import('react')
    const view = await render(
      createElement(MediaImage, { src: '/preview.png', alt: 'p', priority: 'eager' }),
    )
    const img = view.container.querySelector('img')
    expect(img?.getAttribute('loading')).toBe('eager')
    expect(img?.getAttribute('decoding')).toBe('async')
    expect(img?.hasAttribute('fetchpriority')).toBe(false)
    await view.cleanup()
  })

  test('hero：loading=eager + fetchpriority=high，其余位置不设 high', async () => {
    const { MediaImage } = await import('./media-image')
    const { createElement } = await import('react')
    const view = await render(
      createElement(MediaImage, { src: '/hero.png', alt: 'p', priority: 'hero' }),
    )
    const img = view.container.querySelector('img')
    expect(img?.getAttribute('loading')).toBe('eager')
    expect(img?.getAttribute('fetchpriority')).toBe('high')
    expect(img?.getAttribute('decoding')).toBe('async')
    await view.cleanup()
  })
})

describe('MediaVideo 加载属性', () => {
  test('默认 preload=none + muted + playsinline + loop，且无 autoplay', async () => {
    const { MediaVideo } = await import('./media-video')
    const { createElement } = await import('react')
    const view = await render(createElement(MediaVideo, { src: '/clip.mp4' }))
    const video = view.container.querySelector('video')
    expect(video?.getAttribute('preload')).toBe('none')
    expect(video?.hasAttribute('muted')).toBe(true)
    expect(video?.getAttribute('playsinline')).not.toBeNull()
    expect(video?.hasAttribute('loop')).toBe(true)
    expect(video?.hasAttribute('autoplay')).toBe(false)
    await view.cleanup()
  })

  test('可显式 preload=metadata 并关闭 loop；类型层面禁止 preload=auto', async () => {
    const { MediaVideo } = await import('./media-video')
    const { createElement } = await import('react')
    const view = await render(
      createElement(MediaVideo, { src: '/clip.mp4', preload: 'metadata', loop: false }),
    )
    const video = view.container.querySelector('video')
    expect(video?.getAttribute('preload')).toBe('metadata')
    expect(video?.hasAttribute('loop')).toBe(false)
    expect(video?.getAttribute('preload')).not.toBe('auto')
    await view.cleanup()
  })

  test('显式 autoPlay=true 才透传 autoplay 属性（默认仍关闭）', async () => {
    const { MediaVideo } = await import('./media-video')
    const { createElement } = await import('react')
    const off = await render(createElement(MediaVideo, { src: '/clip.mp4' }))
    expect(off.container.querySelector('video')?.hasAttribute('autoplay')).toBe(false)
    await off.cleanup()

    const on = await render(createElement(MediaVideo, { src: '/clip.mp4', autoPlay: true }))
    const video = on.container.querySelector('video')
    expect(video?.hasAttribute('autoplay')).toBe(true)
    expect(video?.getAttribute('preload')).toBe('none')
    await on.cleanup()
  })
})
