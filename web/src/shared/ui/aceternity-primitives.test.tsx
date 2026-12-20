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
  test('SpotlightSurface / HoverBorderGradient / CometCard / FloatingDock 可在 LazyMotion strict 下正常渲染', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { LazyMotion, MotionConfig, domAnimation } = await import('motion/react')
    const { SpotlightSurface } = await import('./spotlight-surface')
    const { HoverBorderGradient } = await import('./hover-border-gradient')
    const { CometCard } = await import('./comet-card')
    const { FloatingDock } = await import('./floating-dock')

    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    let clicked = 0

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
                createElement(CometCard, null, 'Comet'),
                createElement(FloatingDock, {
                  ariaLabel: 'Tools',
                  items: [
                    {
                      id: 'select',
                      label: 'Select',
                      icon: createElement('span', null, 'S'),
                      active: true,
                      onClick: () => {
                        clicked += 1
                      },
                    },
                    { kind: 'separator', id: 'sep' },
                  ],
                }),
              ),
            ),
          ),
        )
      })

      expect(host.textContent).toContain('Spot')
      expect(host.textContent).toContain('Border')
      expect(host.textContent).toContain('Comet')
      expect(host.querySelector('[role="toolbar"]')?.getAttribute('aria-label')).toBe('Tools')

      const toolBtn = host.querySelector('button[aria-label="Select"]') as HTMLButtonElement | null
      expect(toolBtn?.getAttribute('aria-pressed')).toBe('true')
      await act(async () => {
        toolBtn?.click()
      })
      expect(clicked).toBe(1)
    } finally {
      await act(async () => root.unmount())
      host.remove()
    }
  })
})
