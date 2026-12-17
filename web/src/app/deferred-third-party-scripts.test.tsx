import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * 第三方脚本装配层门控契约（设计 §9.3）：
 * 纯函数覆盖同意门控 / 幂等 / 属性透传；宿主覆盖首屏信号前不注入、信号后注入。
 * first-screen 模块单例与 after-first-screen 测试分属不同测试文件（独立模块实例），互不串扰。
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

function cleanDom() {
  win.document.head.replaceChildren()
  win.document.body.replaceChildren()
}

describe('injectThirdPartyScripts 纯逻辑', () => {
  test('需同意脚本：无同意跳过，同意后注入为 async script 且只追加到 head', async () => {
    const { injectThirdPartyScripts } = await import('./deferred-third-party-scripts')
    const spec = { id: 'analytics', src: 'https://example.com/analytics.js' }

    cleanDom()
    const skipped = injectThirdPartyScripts([spec], {
      hasConsent: () => false,
      doc: win.document as unknown as Document,
    })
    expect(skipped).toEqual([])
    expect(win.document.head.querySelector('script')).toBeNull()

    const injected = injectThirdPartyScripts([spec], {
      hasConsent: () => true,
      doc: win.document as unknown as Document,
    })
    expect(injected).toEqual(['analytics'])
    const script = win.document.head.querySelector('script#analytics') as unknown as HTMLScriptElement
    expect(script?.getAttribute('src')).toBe('https://example.com/analytics.js')
    expect(script?.async).toBe(true)
    expect(win.document.body.querySelector('script')).toBeNull()
  })

  test('重复调用幂等：同 id 已存在不重复插入', async () => {
    const { injectThirdPartyScripts } = await import('./deferred-third-party-scripts')
    const spec = { id: 'chat', src: 'https://example.com/chat.js' }
    cleanDom()
    const first = injectThirdPartyScripts([spec], {
      hasConsent: () => true,
      doc: win.document as unknown as Document,
    })
    const second = injectThirdPartyScripts([spec], {
      hasConsent: () => true,
      doc: win.document as unknown as Document,
    })
    expect(first).toEqual(['chat'])
    expect(second).toEqual([])
    expect(win.document.head.querySelectorAll('script#chat').length).toBe(1)
  })

  test('requiresConsent: false 无同意也注入；crossOrigin / integrity 透传', async () => {
    const { injectThirdPartyScripts } = await import('./deferred-third-party-scripts')
    const spec = {
      id: 'monitor',
      src: 'https://example.com/monitor.js',
      requiresConsent: false,
      crossOrigin: 'anonymous' as const,
      integrity: 'sha256-abc',
    }
    cleanDom()
    const injected = injectThirdPartyScripts([spec], {
      hasConsent: () => false,
      doc: win.document as unknown as Document,
    })
    expect(injected).toEqual(['monitor'])
    const script = win.document.head.querySelector('script#monitor') as unknown as HTMLScriptElement
    expect(script?.crossOrigin).toBe('anonymous')
    expect(script?.integrity).toBe('sha256-abc')
  })
})

describe('DeferredThirdPartyScriptsHost 宿主门控', () => {
  test('首屏未就绪不注入；markFirstScreenReady 后注入', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { DeferredThirdPartyScriptsHost } = await import('./deferred-third-party-scripts-host')
    const { markFirstScreenReady } = await import('./first-screen')

    const spec = { id: 'late-script', src: 'https://example.com/late.js' }
    cleanDom()

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    try {
      await act(async () => {
        root.render(
          createElement(DeferredThirdPartyScriptsHost, {
            scripts: [spec],
            hasConsent: () => true,
          }),
        )
      })
      expect(win.document.head.querySelector('script#late-script')).toBeNull()

      await act(async () => {
        markFirstScreenReady()
      })
      const script = win.document.head.querySelector('script#late-script') as unknown as HTMLScriptElement
      expect(script?.getAttribute('src')).toBe('https://example.com/late.js')
      expect(script?.async).toBe(true)
    } finally {
      await act(async () => root.unmount())
      host.remove()
      cleanDom()
    }
  })
})
