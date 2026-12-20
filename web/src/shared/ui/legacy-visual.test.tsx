import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

const win = new Window({ url: 'http://localhost/?lang=zh-CN' })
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

describe('legacy 视觉原语移植', () => {
  test('Texture Button/Card、Badge、Avatar 均以语义 token 渲染', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { TextureButton } = await import('./texture-button')
    const { TextureCard, TextureCardTitle, TextureCardContent } = await import('./texture-card')
    const { Badge } = await import('./badge')
    const { Avatar, AvatarFallback } = await import('./avatar')
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(
          createElement(
            'div',
            null,
            createElement(TextureButton, { variant: 'secondary' }, 'Texture'),
            createElement(
              TextureCard,
              null,
              createElement(TextureCardTitle, null, 'Card title'),
              createElement(TextureCardContent, null, 'Card content'),
            ),
            createElement(Badge, { variant: 'outline' }, 'Badge'),
            createElement(Avatar, { size: 'lg' }, createElement(AvatarFallback, null, 'A')),
          ),
        )
      })
      expect(host.textContent).toContain('Texture')
      expect(host.textContent).toContain('Card title')
      expect(host.textContent).toContain('Badge')
      expect(host.querySelector('button')?.textContent).toContain('Texture')
      expect(host.querySelector('.bc-texture-button-inner')).not.toBeNull()
    } finally {
      await act(async () => root.unmount())
      host.remove()
    }
  })

  test('PromptInput 回车提交', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { TooltipProvider } = await import('./tooltip')
    const { PromptInput, PromptInputTextarea } = await import('./prompt-input')
    let submitted = 0
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(
          createElement(
            TooltipProvider,
            null,
            createElement(
              PromptInput,
              {
                value: 'hello',
                onValueChange: () => undefined,
                onSubmit: () => {
                  submitted += 1
                },
              },
              createElement(PromptInputTextarea, { 'aria-label': 'Prompt' }),
            ),
          ),
        )
      })
      const textarea = host.querySelector('textarea')
      expect(textarea?.value).toBe('hello')
      await act(async () => {
        textarea?.dispatchEvent(new win.KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))
      })
      expect(submitted).toBe(1)
    } finally {
      await act(async () => root.unmount())
      host.remove()
    }
  })
})
