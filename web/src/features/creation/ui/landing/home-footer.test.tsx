import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * 着陆页页脚外观消费：brandName / footerCopyright / purchaseLink / ICP 备案号
 * 均来自公开外观投影；空值回退 i18n 默认，ICP 仅在显式开启且编号非空时渲染。
 */

const win = new Window({ url: 'http://localhost/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.SVGElement = win.SVGElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.IS_REACT_ACT_ENVIRONMENT = true

async function renderFooter(props: {
  brandName?: string
  copyright?: string
  purchaseLink?: string
  icpEnabled?: boolean
  icpNumber?: string
}) {
  const { act, createElement } = await import('react')
  const { MemoryRouter } = await import('react-router-dom')
  const { createRoot } = await import('react-dom/client')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { HomeFooter } = await import('./home-footer')
  await initI18n()
  await changeLocale('zh-CN')

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(createElement(MemoryRouter, null, createElement(HomeFooter, props)))
  })
  return {
    host,
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
    },
  }
}

describe('HomeFooter 站点外观消费', () => {
  test('brandName trim 后展示，版权与购买链接来自外观；空白回退 i18n 默认', async () => {
    const view = await renderFooter({
      brandName: '  Acme Studio  ',
      copyright: '© 2026 Acme',
      purchaseLink: 'https://example.com/buy',
    })
    try {
      expect(view.host.querySelector('[data-home-footer-brand]')?.textContent).toBe('Acme Studio')
      expect(view.host.textContent).toContain('© 2026 Acme')
      const purchase = view.host.querySelector('a[href="https://example.com/buy"]')
      expect(purchase).not.toBeNull()
    } finally {
      await view.cleanup()
    }

    const zh = (await import('../../messages/zh-CN')).default
    const fallback = await renderFooter({ brandName: '   ', copyright: '  ' })
    try {
      expect(fallback.host.querySelector('[data-home-footer-brand]')?.textContent).toBe('bashArt')
      expect(fallback.host.textContent).toContain(zh['creation.footer.tagline'])
      expect(fallback.host.textContent).not.toContain('Acme Studio')
    } finally {
      await fallback.cleanup()
    }
  })

  test('ICP 备案号仅在 icpEnabled=true 且编号非空时渲染外链', async () => {
    const enabled = await renderFooter({
      brandName: 'Acme',
      icpEnabled: true,
      icpNumber: '  沪ICP备123456号  ',
    })
    try {
      const link = enabled.host.querySelector('[data-home-footer-icp]') as HTMLAnchorElement | null
      expect(link).not.toBeNull()
      expect(link?.textContent).toBe('沪ICP备123456号')
      expect(link?.getAttribute('href')).toBe('https://beian.miit.gov.cn/')
      expect(link?.getAttribute('target')).toBe('_blank')
      expect(link?.getAttribute('rel')).toBe('noopener noreferrer')
    } finally {
      await enabled.cleanup()
    }

    const disabled = await renderFooter({ icpEnabled: false, icpNumber: '沪ICP备123456号' })
    try {
      expect(disabled.host.querySelector('[data-home-footer-icp]')).toBeNull()
    } finally {
      await disabled.cleanup()
    }

    const blankNumber = await renderFooter({ icpEnabled: true, icpNumber: '   ' })
    try {
      expect(blankNumber.host.querySelector('[data-home-footer-icp]')).toBeNull()
    } finally {
      await blankNumber.cleanup()
    }
  })
})
