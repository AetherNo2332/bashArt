import { beforeAll, describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type {
  WorkbenchGenerationPort,
  WorkbenchNavigationPort,
  WorkbenchOutputPort,
  WorkbenchReferencePort,
} from '../model/ports'
import { emptySlots } from '../model/rules'
import type { WorkbenchBatchItem, WorkbenchDraft, WorkbenchOutput } from '../model/types'
import type { useWorkbenchBatches } from './use-workbench-batches'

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
let useBatches: typeof useWorkbenchBatches

beforeAll(async () => {
  const react = await import('react')
  act = react.act
  createElement = react.createElement
  ;({ createRoot } = await import('react-dom/client'))
  ;({ useWorkbenchBatches: useBatches } = await import('./use-workbench-batches'))
})

const output: WorkbenchOutput = {
  id: 'out-1',
  resourceId: 'asset-1',
  version: null,
  thumbnailUrl: null,
  status: 'succeeded',
}

const batch: WorkbenchBatchItem = {
  id: 'b1',
  status: 'succeeded',
  createdAt: 0,
  prompt: 'a calm studio scene',
  modelId: 'model-1',
  specId: 'spec-1',
  count: 1,
  outputs: [output],
}

function makeDraft(): WorkbenchDraft {
  return {
    kind: 'image',
    sceneId: null,
    prompt: 'a calm studio scene',
    slots: emptySlots('image'),
    modelId: 'model-1',
    specId: 'spec-1',
    count: 1,
    audio: false,
    watermark: false,
  }
}

interface Harness {
  api: ReturnType<typeof useBatches>
  dispose: () => void
}

function mount(ports: {
  generation?: WorkbenchGenerationPort
  output?: WorkbenchOutputPort
  reference?: WorkbenchReferencePort
  navigation?: WorkbenchNavigationPort
}): Harness {
  let api: ReturnType<typeof useBatches> | null = null
  function Probe() {
    api = useBatches(ports)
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
      return api as ReturnType<typeof useBatches>
    },
    dispose() {
      act(() => root.unmount())
      host.remove()
    },
  }
}

describe('useWorkbenchBatches 端口轴未接入', () => {
  test('各轴不可用，写动作返回 unavailable 分类失败', async () => {
    const h = mount({})
    try {
      expect(h.api.generationAvailable).toBe(false)
      expect(h.api.outputAvailable).toBe(false)
      expect(h.api.referenceAvailable).toBe(false)
      expect(h.api.navigationAvailable).toBe(false)
      expect(h.api.batches).toEqual([])

      const submitOutcome = await h.api.submit(makeDraft())
      expect(submitOutcome.ok).toBe(false)
      if (!submitOutcome.ok) expect(submitOutcome.failure.reason).toBe('unavailable')

      const retryOutcome = await h.api.retry('b1')
      expect(retryOutcome.ok).toBe(false)
      if (!retryOutcome.ok) expect(retryOutcome.failure.reason).toBe('unavailable')

      const cancelOutcome = await h.api.cancel('b1')
      expect(cancelOutcome.ok).toBe(false)
      if (!cancelOutcome.ok) expect(cancelOutcome.failure.reason).toBe('unavailable')

      const downloadOutcome = await h.api.download(output)
      expect(downloadOutcome.ok).toBe(false)
      if (!downloadOutcome.ok) expect(downloadOutcome.failure.reason).toBe('unavailable')

      const referenceOutcome = await h.api.useAsReference(output)
      expect(referenceOutcome.ok).toBe(false)
      if (!referenceOutcome.ok) expect(referenceOutcome.failure.reason).toBe('unavailable')

      const navigationOutcome = await h.api.makeVideo(output)
      expect(navigationOutcome.ok).toBe(false)
      if (!navigationOutcome.ok) expect(navigationOutcome.failure.reason).toBe('unavailable')
    } finally {
      h.dispose()
    }
  })
})

describe('useWorkbenchBatches 已接入链路', () => {
  test('提交 / 重试 / 取消 / 下载 / 转参考图 / 跨域动作成功返回 ok', async () => {
    const reference = { resourceId: 'asset-1', version: null, label: 'Reference' }
    const h = mount({
      generation: {
        submit: async () => ({ ok: true, batch }),
        listBatches: async () => [batch],
        retry: async () => ({ ok: true }),
        cancel: async () => ({ ok: true }),
      },
      output: { downloadOutput: async () => ({ ok: true }) },
      reference: { useAsReference: async () => ({ ok: true, ref: reference }) },
      navigation: { makeVideo: async () => ({ ok: true }) },
    })
    try {
      expect(h.api.generationAvailable).toBe(true)
      expect(h.api.outputAvailable).toBe(true)
      expect(h.api.referenceAvailable).toBe(true)
      expect(h.api.navigationAvailable).toBe(true)

      await act(async () => {
        // flush 列表 effect
      })
      expect(h.api.batches).toEqual([batch])

      const submitOutcome = await h.api.submit(makeDraft())
      expect(submitOutcome.ok).toBe(true)
      if (submitOutcome.ok) expect(submitOutcome.batch.id).toBe('b1')

      const retryOutcome = await h.api.retry('b1')
      expect(retryOutcome.ok).toBe(true)
      const cancelOutcome = await h.api.cancel('b1')
      expect(cancelOutcome.ok).toBe(true)

      const downloadOutcome = await h.api.download(output)
      expect(downloadOutcome.ok).toBe(true)

      const referenceOutcome = await h.api.useAsReference(output)
      expect(referenceOutcome.ok).toBe(true)
      if (referenceOutcome.ok) expect(referenceOutcome.ref).toEqual(reference)

      const navigationOutcome = await h.api.makeVideo(output)
      expect(navigationOutcome.ok).toBe(true)
    } finally {
      h.dispose()
    }
  })

  test('端口抛错归类为 unknown 失败，不吞成 null', async () => {
    const h = mount({
      generation: {
        submit: async () => {
          throw new Error('boom')
        },
        listBatches: async () => [],
        retry: async () => {
          throw new Error('boom')
        },
        cancel: async () => ({ ok: true }),
      },
      output: {
        downloadOutput: async () => {
          throw new Error('boom')
        },
      },
      reference: {
        useAsReference: async () => {
          throw new Error('boom')
        },
      },
      navigation: {
        makeVideo: async () => {
          throw new Error('boom')
        },
      },
    })
    try {
      const submitOutcome = await h.api.submit(makeDraft())
      expect(submitOutcome.ok).toBe(false)
      if (!submitOutcome.ok) {
        expect(submitOutcome.failure.reason).toBe('unknown')
        expect(submitOutcome.failure.message).toBe('boom')
      }

      const retryOutcome = await h.api.retry('b1')
      expect(retryOutcome.ok).toBe(false)
      if (!retryOutcome.ok) expect(retryOutcome.failure.reason).toBe('unknown')

      const downloadOutcome = await h.api.download(output)
      expect(downloadOutcome.ok).toBe(false)
      if (!downloadOutcome.ok) expect(downloadOutcome.failure.reason).toBe('unknown')

      const referenceOutcome = await h.api.useAsReference(output)
      expect(referenceOutcome.ok).toBe(false)
      if (!referenceOutcome.ok) expect(referenceOutcome.failure.reason).toBe('unknown')

      const navigationOutcome = await h.api.makeVideo(output)
      expect(navigationOutcome.ok).toBe(false)
      if (!navigationOutcome.ok) expect(navigationOutcome.failure.reason).toBe('unknown')
    } finally {
      h.dispose()
    }
  })
})
