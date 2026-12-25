import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { keys } from './queries'
import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type {
  DramaEpisodeReadPort,
  DramaProjectReadPort,
  DramaWorkspacePorts,
} from '../model/ports'
import type { useDramaStudio } from './use-drama-studio'
const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
Object.assign(scope, {
  window: win,
  document: win.document,
  navigator: win.navigator,
  HTMLElement: win.HTMLElement,
  HTMLDivElement: win.HTMLDivElement,
  Element: win.Element,
  Node: win.Node,
  Event: win.Event,
  IS_REACT_ACT_ENVIRONMENT: true,
})
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
type ReactModule = typeof import('react')
let act: ReactModule['act']
let createElement: ReactModule['createElement']
let createRoot: (typeof import('react-dom/client'))['createRoot']
let useStudio: typeof useDramaStudio
beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ useDramaStudio: useStudio } = await import('./use-drama-studio'))
  await import('@/i18n').then((module) => module.initI18n())
})

test('writes invalidate only the current work, selected episode and user list', async () => {
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } })
  const other = [keys.list('other'), keys.detail('me', 'other'), keys.context('me', 'w', 'other')]
  for (const key of [...other, keys.list('me')]) client.setQueryData(key, [])
  let reads = 0,
    contexts = 0
  const calls: unknown[] = []
  const input: DramaWorkspacePorts = {
    userScope: 'me',
    projectRead: {
      listProjects: async () => [],
      getProject: async () => {
        reads++
        return {
          id: 'w',
          title: 'Demo',
          status: 'running',
          ratio: '9:16',
          style: '',
          updatedAt: 0,
          thumbnails: [],
          draft: false,
          settings: {
            title: 'Demo',
            aspect_ratio: '9:16',
            language: 'zh-CN',
            mode: 'sample_confirm',
            concurrency: 1,
            prompt_max_chars: 2000,
          },
        }
      },
    },
    episodeFlow: {
      context: async (id, e, signal) => {
        contexts++
        expect(signal).toBeDefined()
        return {
          work_id: id,
          shots: [],
          episode: {
            id: e,
            index: 1,
            work_id: id,
            title: 'A',
            stage: 'confirm',
            status: 'waiting_confirm',
            chapter_indexes: [1],
            char_count: 5,
            revision: 1,
            created_at: '',
            updated_at: '',
          },
        }
      },
      confirm: async (...args) => {
        calls.push(args)
      },
      advance: async (...args) => {
        calls.push(args)
      },
      split: async () => {},
      create: async () => {},
      import: async () => {},
    },
  }
  let studio!: ReturnType<typeof useStudio>
  function Probe() {
    studio = useStudio(input, 'w', 'e')
    return null
  }
  const settle = async (done: () => boolean) => {
    for (let i = 0; i < 200 && !done(); i++) {
      await act(async () => {
        await Bun.sleep(10)
      })
    }
  }
  const root = createRoot(win.document.createElement('div') as unknown as HTMLDivElement)
  try {
    await act(async () =>
      root.render(createElement(QueryClientProvider, { client }, createElement(Probe))),
    )
    // The suite runs test files concurrently: a fixed sleep can elapse before
    // the workspace context resolves, which leaves confirm/advance undefined.
    // Wait for the derived gates instead of racing the clock.
    await settle(() => Boolean(studio.confirm && studio.advance))
    for (const command of ['confirm', 'advance'] as const) {
      await act(async () => {
        await Bun.sleep(20)
      })
      await act(async () => {
        studio[command]!()
        await Bun.sleep(20)
      })
    }
    expect(calls).toEqual([
      ['w', 'e', 'sample'],
      ['w', 'e', 'video'],
    ])
    expect([reads, contexts]).toEqual([3, 3])
    expect(client.getQueryState(keys.list('me'))?.isInvalidated).toBe(true)
    for (const key of other) expect(client.getQueryState(key)?.isInvalidated).toBe(false)
  } finally {
    act(() => root.unmount())
    client.clear()
  }
})
