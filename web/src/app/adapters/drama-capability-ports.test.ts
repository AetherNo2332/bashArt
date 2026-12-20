import { describe, expect, test } from 'bun:test'
import type { DramaAdapter } from '@/capabilities/drama'
import { createDramaCapabilityPorts } from './drama-capability-ports'

const work = {
  id: 'w1',
  settings: {
    title: 'Demo',
    aspect_ratio: '9:16',
    language: 'zh-CN',
    mode: 'auto' as const,
    concurrency: 4,
    prompt_max_chars: 2000,
  },
  status: 'running' as const,
  phase: 'production',
  revision: 1,
  created_at: '',
  updated_at: '',
}
const episode = {
  id: 'e1',
  work_id: 'w1',
  index: 1,
  title: 'Episode',
  chapter_indexes: [] as number[],
  char_count: 0,
  stage: 'script' as const,
  status: 'pending' as const,
  revision: 1,
  created_at: '',
  updated_at: '',
}

function adapter(over: Partial<DramaAdapter> = {}): DramaAdapter {
  return {
    startWork: async () => work,
    pauseWork: async () => work,
    resumeWork: async () => work,
    autoSplitEpisodes: async () => [episode],
    createEpisodes: async () => [episode],
    episodeContext: async () => ({ work_id: work.id, episode, shots: [] }),
    dispatchWork: async () => ({ work_id: work.id, planned: ['j'], items: [{ job_id: 'j' }] }),
    reconcileWork: async () => [],
    advanceWork: async () => ({
      work_id: work.id,
      dispatch: { work_id: work.id, planned: null, items: null },
    }),
    listWorks: async () => [work],
    getWork: async () => ({ work, chapters: [], episodes: [] }),
    createWork: async () => work,
    importChapters: async () => undefined,
    listEpisodes: async () => [episode],
    updateSettings: async () => work,
    advanceEpisode: async () => episode,
    confirmEpisode: async () => episode,
    ...over,
  }
}

describe('drama capability ports', () => {
  test('maps episodes without inventing shot counts', async () => {
    const ports = createDramaCapabilityPorts(adapter())
    const episodes = await ports.workspace.episodeRead?.listEpisodes('w1')
    expect(episodes?.[0]).toMatchObject({ finalCount: 0, totalShots: 0 })
  })

  test('preserves read errors for callers', async () => {
    const error = new Error('feature disabled')
    const ports = createDramaCapabilityPorts(
      adapter({
        getWork: async () => {
          throw error
        },
      }),
    )
    await expect(ports.projectRead.getProject('w1')).rejects.toBe(error)
  })
})

import { initialDraft } from '@/features/drama'
for (const failed of ['importChapters', 'autoSplitEpisodes'] as const) {
  test('retains work after ' + failed, async () => {
    const calls: string[] = []
    const ports = createDramaCapabilityPorts(
      adapter({
        importChapters: async (id, rev, chapters) => {
          calls.push('import')
          expect([id, rev, chapters]).toEqual([
            'w1',
            1,
            [
              { title: 'Demo', content: 'one' },
              { title: 'Demo', content: 'two' },
            ],
          ])
          if (failed === 'importChapters') throw { code: 'drama.conflict' }
        },
        autoSplitEpisodes: async (id, per) => {
          calls.push('split')
          expect([id, per]).toEqual(['w1', 2])
          throw { code: 'drama.conflict' }
        },
      }),
    )
    expect(
      await ports.projectCommand.createProject({
        ...initialDraft(),
        chaptersPerEpisode: 2,
        title: 'Demo',
        sourceText: 'one\n---\ntwo',
      }),
    ).toEqual({ ok: false, projectId: 'w1', reason: 'conflict' })
    expect(calls).toEqual(failed === 'importChapters' ? ['import'] : ['import', 'split'])
  })
}
test('work, episode and queue ports preserve signal, settings revision and errors', async () => {
  const s = new AbortController().signal
  const calls: unknown[] = []
  const failure = new Error('failed')
  const ports = createDramaCapabilityPorts(
    adapter({
      updateSettings: async (...args) => {
        calls.push(args)
        return work
      },
      confirmEpisode: async (...args) => {
        calls.push(args)
        return episode
      },
      resumeWork: async () => {
        throw failure
      },
    }),
  ).workspace
  await ports.workCommand!.update('w1', 9, work.settings, s)
  await ports.episodeFlow!.confirm('w1', 'e1', 'episode', s)
  expect(calls).toEqual([
    ['w1', 9, work.settings, s],
    ['w1', 'e1', 'episode', s],
  ])
  expect(await ports.dispatch!.dispatch('w1')).toEqual({
    planned: 1,
    items: 1,
    outcomes: 0,
    errors: 0,
  })
  await expect(ports.workCommand!.resume('w1')).rejects.toBe(failure)
})
