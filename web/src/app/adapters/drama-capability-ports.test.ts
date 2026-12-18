import { describe, expect, test } from 'bun:test'
import type { DramaAdapter } from '@/capabilities/drama'
import { createDramaCapabilityPorts } from './drama-capability-ports'

const work = { id: 'w1', settings: { title: 'Demo', aspect_ratio: '9:16', language: 'zh-CN', mode: 'auto' as const, concurrency: 4, prompt_max_chars: 2000 }, status: 'running' as const, phase: 'production', revision: 1, created_at: '', updated_at: '' }
const episode = { id: 'e1', work_id: 'w1', index: 1, title: 'Episode', chapter_indexes: [] as number[], char_count: 0, stage: 'script' as const, status: 'pending' as const, revision: 1, created_at: '', updated_at: '' }

function adapter(over: Partial<DramaAdapter> = {}): DramaAdapter {
  return {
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
    const ports = createDramaCapabilityPorts(adapter({ getWork: async () => { throw error } }))
    await expect(ports.projectRead.getProject('w1')).rejects.toBe(error)
  })
})
