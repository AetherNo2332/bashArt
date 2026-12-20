import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
Object.assign(scope, {
  window: win,
  document: win.document,
  navigator: win.navigator,
  HTMLElement: win.HTMLElement,
  Element: win.Element,
  Node: win.Node,
  Event: win.Event,
  MouseEvent: win.MouseEvent,
  IS_REACT_ACT_ENVIRONMENT: true,
})

describe('Aceternity 质感原语（motion/react + 语义 token）', () => {
  test('SpotlightSurface / HoverBorderGradient 可在 LazyMotion strict 下正常渲染', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { LazyMotion, MotionConfig, domAnimation } = await import('motion/react')
    const { SpotlightSurface } = await import('./spotlight-surface')
    const { HoverBorderGradient } = await import('./hover-border-gradient')

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)

    try {
      await act(async () => {
        root.render(
          createElement(
            MotionConfig,
            { reducedMotion: 'user' },
            createElement(
              LazyMotion,
              { features: domAnimation, strict: true },
              createElement(
                'div',
                null,
                createElement(SpotlightSurface, null, 'Spot'),
                createElement(HoverBorderGradient, null, 'Border'),
              ),
            ),
          ),
        )
      })

      expect(host.textContent).toContain('Spot')
      expect(host.textContent).toContain('Border')
    } finally {
      await act(async () => root.unmount())
      host.remove()
    }
  })
})
