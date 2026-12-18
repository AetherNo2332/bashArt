import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type {
  DramaCastReadPort,
  DramaEpisodeCommandPort,
  DramaEpisodeReadPort,
  DramaInboxReadPort,
  DramaModelCatalogPort,
  DramaProjectReadPort,
  DramaQueueReadPort,
  DramaWorkspacePorts,
} from '../model/ports'
import type { useDramaStudio } from './use-drama-studio'

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLDivElement = win.HTMLDivElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

type ReactModule = typeof import('react')
let act: ReactModule['act']
let createElement: ReactModule['createElement']
let createRoot: typeof import('react-dom/client')['createRoot']
let useStudio: typeof useDramaStudio

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ useDramaStudio: useStudio } = await import('./use-drama-studio'))
  await import('@/i18n').then((module) => module.initI18n())
})

function fakeProjectRead(): DramaProjectReadPort {
  return {
    listProjects: async () => [],
    getProject: async () => ({
      id: 'p1',
      title: 'Demo',
      status: 'inProgress',
      ratio: '9:16',
      style: '',
      updatedAt: 0,
      doneEpisodes: 1,
      totalEpisodes: 2,
      thumbnails: [],
      draft: false,
    }),
  }
}

function fakeEpisodeRead(): DramaEpisodeReadPort {
  return {
    listEpisodes: async () => [
      {
        id: 'e1',
        number: 1,
        title: 'Ep 1',
        stages: { script: 'done', prompt: 'idle', video: 'idle', final: 'idle' },
        finalCount: 0,
        totalShots: 0,
      },
    ],
  }
}

function fakeCastRead(): DramaCastReadPort {
  return { listCast: async () => [] }
}

function fakeInboxRead(): DramaInboxReadPort {
  return { listInbox: async () => [] }
}

function fakeQueueRead(): DramaQueueReadPort {
  return { listQueue: async () => [] }
}

function fakeModelCatalog(): DramaModelCatalogPort {
  return { listModels: async () => [] }
}

function fakeEpisodeCommand(over?: Partial<DramaEpisodeCommandPort>): DramaEpisodeCommandPort {
  return {
    renameEpisode: async () => ({ ok: true }),
    addEpisode: async () => ({ ok: true }),
    deleteEpisode: async () => ({ ok: true }),
    ...over,
  }
}

function fullPorts(command?: DramaEpisodeCommandPort): DramaWorkspacePorts {
  return {
    projectRead: fakeProjectRead(),
    episodeRead: fakeEpisodeRead(),
    castRead: fakeCastRead(),
    inboxRead: fakeInboxRead(),
    queueRead: fakeQueueRead(),
    modelCatalog: fakeModelCatalog(),
    episodeCommand: command,
  }
}

interface Harness {
  api: ReturnType<typeof useStudio>
  dispose: () => void
}

function mount(ports: DramaWorkspacePorts): Harness {
  let api: ReturnType<typeof useStudio> | null = null
  function Probe() {
    api = useStudio(ports, 'p1', 'e1')
    return createElement('div')
  }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  act(() => {
    root.render(createElement(Probe))
  })
  return {
    get api() {
      return api as ReturnType<typeof useStudio>
    },
    dispose() {
      act(() => root.unmount())
      host.remove()
    },
  }
}

describe('useDramaStudio 端口轴契约', () => {
  test('缺省命令轴：剧集增删改返回 unavailable，读列表为空', async () => {
    const h = mount({})
    try {
      expect(h.api.unavailable).toBe(true)
      expect(h.api.episodes).toEqual([])

      const renamed = await h.api.renameEpisode('e1', 'New Title')
      expect(renamed.ok).toBe(false)
      if (!renamed.ok) expect(renamed.reason).toBe('unavailable')

      const added = await h.api.addEpisode(null)
      expect(added.ok).toBe(false)
      if (!added.ok) expect(added.reason).toBe('unavailable')

      const removed = await h.api.deleteEpisode('e1')
      expect(removed.ok).toBe(false)
      if (!removed.ok) expect(removed.reason).toBe('unavailable')
    } finally {
      h.dispose()
    }
  })

  test('命令轴成功：读轴数据载入，剧集增删改返回 ok', async () => {
    const h = mount(fullPorts(fakeEpisodeCommand()))
    try {
      await act(async () => {
        // flush 读轴 effect
      })
      expect(h.api.unavailable).toBe(false)
      expect(h.api.episodes.map((episode) => episode.id)).toEqual(['e1'])
      expect(h.api.project?.id).toBe('p1')

      const renamed = await h.api.renameEpisode('e1', 'New Title')
      expect(renamed.ok).toBe(true)

      const added = await h.api.addEpisode('e1')
      expect(added.ok).toBe(true)

      const removed = await h.api.deleteEpisode('e1')
      expect(removed.ok).toBe(true)
    } finally {
      h.dispose()
    }
  })

  test('命令轴抛错：失败 reason 归为 unknown，不吞成 boolean / null', async () => {
    const failing = fakeEpisodeCommand({
      renameEpisode: async () => {
        throw new Error('boom')
      },
      addEpisode: async () => {
        throw new Error('boom')
      },
      deleteEpisode: async () => {
        throw new Error('boom')
      },
    })
    const h = mount(fullPorts(failing))
    try {
      await act(async () => {})

      const renamed = await h.api.renameEpisode('e1', 'New Title')
      expect(renamed.ok).toBe(false)
      if (!renamed.ok) expect(renamed.reason).toBe('unknown')

      const added = await h.api.addEpisode(null)
      expect(added.ok).toBe(false)
      if (!added.ok) expect(added.reason).toBe('unknown')

      const removed = await h.api.deleteEpisode('e1')
      expect(removed.ok).toBe(false)
      if (!removed.ok) expect(removed.reason).toBe('unknown')
    } finally {
      h.dispose()
    }
  })
})
