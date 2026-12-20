import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import zh from '../messages/zh-CN'
import type { DramaWorkspacePorts } from '../model/ports'
import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { ComponentType } from 'react'
const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
Object.assign(scope, {
  window: win,
  document: win.document,
  navigator: win.navigator,
  HTMLElement: win.HTMLElement,
  HTMLDivElement: win.HTMLDivElement,
  HTMLFormElement: win.HTMLFormElement,
  DocumentFragment: win.DocumentFragment,
  SVGElement: win.SVGElement,
  HTMLInputElement: win.HTMLInputElement,
  HTMLButtonElement: win.HTMLButtonElement,
  Element: win.Element,
  Node: win.Node,
  Event: win.Event,
  MouseEvent: win.MouseEvent,
  KeyboardEvent: win.KeyboardEvent,
  getComputedStyle: win.getComputedStyle.bind(win),
  NodeFilter: win.NodeFilter,
  CustomEvent: win.CustomEvent,
  MutationObserver: win.MutationObserver,
  ResizeObserver: class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
  IS_REACT_ACT_ENVIRONMENT: true,
})
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
async function renderPage(
  moduleName:
    'projects-page' | 'new-project-page' | 'project-workspace-page' | 'episode-workspace-page',
  props: Record<string, unknown>,
) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { TooltipProvider } = await import('@/shared/ui/tooltip')
  await initI18n({ areas: ['drama'] })
  const client = new QueryClient()
  const module = await import(`./${moduleName}`)
  const Page = Object.values(module)[0] as ComponentType<Record<string, unknown>>
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () =>
    root.render(
      createElement(
        QueryClientProvider,
        { client },
        createElement(TooltipProvider, null, createElement(Page, props)),
      ),
    ),
  )
  const settle = () =>
    act(async () => {
      await Bun.sleep(25)
    })
  await settle()
  await settle()
  async function click(label: string) {
    const button = [...host.querySelectorAll('button')].find((b) => b.textContent === label)
    expect(button?.disabled).toBe(false)
    await act(async () => {
      button!.click()
      await Bun.sleep(25)
    })
    await settle()
  }
  return {
    host,
    click,
    settle,
    act,
    cleanup: () => {
      act(() => root.unmount())
      client.clear()
      host.remove()
    },
  }
}

for (const partial of [true, false])
  test(partial ? 'partial success retains work' : 'creation navigates after success', async () => {
    const paths: string[] = []
    let calls = 0
    const v = await renderPage('new-project-page', {
      onNavigate: (path: string) => paths.push(path),
      projectCommand: {
        createProject: async () => {
          calls++
          return !partial
            ? { ok: true, projectId: 'saved' }
            : { ok: false, reason: 'conflict', projectId: 'saved' }
        },
      },
    })
    try {
      expect(v.host.querySelector('button[type=submit]')?.hasAttribute('disabled')).toBe(true)
      await v.act(async () => {
        for (const el of [v.host.querySelector('textarea')!, v.host.querySelector('input')!]) {
          Object.getOwnPropertyDescriptor(Object.getPrototypeOf(el), 'value')!.set!.call(el, 'Demo')
          el.dispatchEvent(new win.Event('input', { bubbles: true }))
        }
      })
      await v.click(zh['drama.createWork'])
      if (partial) {
        expect(v.host.textContent).toContain(zh['drama.error.conflict'])
        await v.click(zh['drama.recover'])
      }
      expect(paths).toEqual(['/projects/saved'])
      expect(calls).toBe(1)
    } finally {
      v.cleanup()
    }
  })

test('empty list navigates to creation', async () => {
  const paths: string[] = []
  const v = await renderPage('projects-page', {
    projectRead: { listProjects: async () => [] },
    onNavigate: (path: string) => paths.push(path),
  })
  try {
    await v.click(zh['drama.list.action.new'])
    expect(paths).toEqual(['/projects/new'])
  } finally {
    v.cleanup()
  }
})

test('studio drives lifecycle and explicit queue operations, then renders conflict', async () => {
  let status: 'draft' | 'running' | 'paused' = 'draft'
  const calls: string[] = []
  const result = { planned: 3, items: 2, outcomes: 1, errors: 0 }
  const ports: DramaWorkspacePorts = {
    projectRead: {
      listProjects: async () => [],
      getProject: async () => ({
        id: 'w',
        title: 'Demo',
        status,
        ratio: '9:16',
        style: '',
        updatedAt: 0,
        thumbnails: [],
        draft: status === 'draft',
      }),
    },
    workCommand: {
      start: async () => {
        status = 'running'
      },
      pause: async () => {
        status = 'paused'
      },
      resume: async () => {
        status = 'running'
      },
      update: async () => {},
    },
    dispatch: {
      dispatch: async () => {
        calls.push('dispatch')
        return result
      },
      reconcile: async () => {
        calls.push('reconcile')
        return result
      },
      advance: async () => {
        calls.push('advance')
        throw Object.assign(new Error(), { code: 'drama.conflict' })
      },
    },
  }
  const v = await renderPage('project-workspace-page', { projectId: 'w', ...ports })
  try {
    expect(calls).toEqual([])
    await v.click(zh['drama.start'])
    await v.click(zh['drama.pause'])
    await v.click(zh['drama.resume'])
    await v.click(zh['drama.dispatch'])
    expect(v.host.querySelector('[role=status]')?.textContent).toContain('3')
    await v.click(zh['drama.reconcile'])
    await v.click(zh['drama.advance'])
    expect(calls).toEqual(['dispatch', 'reconcile', 'advance'])
    expect(v.host.querySelector('[role=alert]')?.textContent).toContain(zh['drama.error.conflict'])
  } finally {
    v.cleanup()
  }
})

test('deep linked episode displays real context, current and stale cuts and confirmation', async () => {
  const calls: unknown[] = []
  const v = await renderPage('episode-workspace-page', {
    projectId: 'w',
    episodeId: 'e',
    projectRead: {
      getProject: async () => ({
        id: 'w',
        title: 'Demo',
        status: 'running',
        settings: { mode: 'episode_confirm' },
      }),
    },
    episodeFlow: {
      context: async (id: string, e: string) => ({
        episode: { title: e, stage: 'confirm', index: 2 },
        shots: [{ id: 's', index: 1, duration_seconds: 9, status: 'running' }],
        prompts: [{ id: 'p', payload_json: '{"prompt":"Sunrise"}' }],
        cuts: [
          { id: 'c', kind: 'clip', state: 'current' },
          { id: 'f', kind: 'final', state: 'stale' },
        ],
      }),
      confirm: async (...args: unknown[]) => {
        calls.push(args)
      },
      advance: async (...args: unknown[]) => {
        calls.push(args)
      },
    },
  })
  try {
    for (const label of ['Sunrise', zh['drama.current'], zh['drama.stale'], '9'])
      expect(v.host.textContent).toContain(label)
    await v.click(zh['drama.confirm.episode'])
    await v.click(zh['drama.next'].replace('{stage}', zh['drama.stage.video']))
    expect(calls).toEqual([
      ['w', 'e', 'episode'],
      ['w', 'e', 'video'],
    ])
  } finally {
    v.cleanup()
  }
})

test('disabled workspace shows localized error without leaking the transport message', async () => {
  const v = await renderPage('project-workspace-page', {
    projectId: 'w',
    projectRead: {
      getProject: async () => {
        throw Object.assign(new Error('private'), { code: 'drama.feature_disabled' })
      },
    },
  })
  try {
    expect(v.host.querySelector('[role=alert]')?.textContent).toContain(
      zh['drama.error.featureDisabled'],
    )
    expect(v.host.textContent).not.toContain('private')
  } finally {
    v.cleanup()
  }
})

test('edit submits a revision-bound settings snapshot and shows insufficient balance', async () => {
  const settings = {
    title: 'Demo',
    aspect_ratio: '9:16',
    language: 'zh-CN',
    mode: 'sample_confirm',
    concurrency: 4,
    prompt_max_chars: 2000,
  }
  const submitted: unknown[] = []
  const v = await renderPage('project-workspace-page', {
    projectId: 'w',
    projectRead: {
      getProject: async () => ({ id: 'w', status: 'draft', title: 'Demo', revision: 7, settings }),
    },
    workCommand: {
      update: async (...args: unknown[]) => {
        submitted.push(args)
        throw Object.assign(new Error(), { code: 'drama.insufficient_balance' })
      },
    },
  })
  try {
    await v.click(zh['drama.edit'])
    const dialog = win.document.querySelector('[role=dialog]')!
    const title = dialog.querySelector('input')!
    await v.act(async () => {
      Object.getOwnPropertyDescriptor(win.HTMLInputElement.prototype, 'value')!.set!.call(
        title,
        'Edited',
      )
      title.dispatchEvent(new win.Event('input', { bubbles: true }))
    })
    await v.act(async () => {
      dialog.querySelector('button[type=submit]')!.dispatchEvent(new win.MouseEvent('click', { bubbles: true }))
      await Bun.sleep(25)
    })
    expect(submitted).toEqual([['w', 7, { ...settings, title: 'Edited' }]])
    expect(dialog.textContent).toContain(zh['drama.error.insufficientBalance'])
  } finally {
    v.cleanup()
  }
})
