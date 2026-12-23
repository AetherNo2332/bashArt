import { describe, expect, test } from 'bun:test'
import {
  episodeProgress,
  episodeReady,
  episodeStageTones,
  filterEpisodes,
  stageKeys,
} from './episodes.rules'
import type { DramaEpisode } from './types'

function episode(over: Partial<DramaEpisode> & { id: string }): DramaEpisode {
  return {
    number: 1,
    title: 'Episode',
    stages: { script: 'done', prompt: 'idle', confirm: 'idle', video: 'idle', render: 'idle', done: 'idle' },
    finalCount: 0,
    totalShots: 0,
    ...over,
  }
}

describe('filterEpisodes', () => {
  const e1 = episode({ id: 'e1', number: 1, title: 'Awakening' })
  const e2 = episode({ id: 'e2', number: 2, title: 'Reunion' })
  const episodes = [e1, e2]

  test('按标题或集号匹配', () => {
    expect(filterEpisodes(episodes, 'reunion')).toEqual([e2])
    expect(filterEpisodes(episodes, '2')).toEqual([e2])
    expect(filterEpisodes(episodes, '')).toEqual(episodes)
  })
})

describe('剧集派生', () => {
  const done: DramaEpisode = {
    id: 'done',
    number: 1,
    title: 'Done',
    stages: { script: 'done', prompt: 'done', confirm: 'done', video: 'done', render: 'done', done: 'ready' },
    finalCount: 3,
    totalShots: 5,
  }
  const partial: DramaEpisode = {
    id: 'partial',
    number: 2,
    title: 'Partial',
    stages: { script: 'done', prompt: 'active', confirm: 'idle', video: 'idle', render: 'idle', done: 'idle' },
    finalCount: 0,
    totalShots: 5,
  }

  test('episodeProgress 投影成片 / 镜头计数', () => {
    expect(episodeProgress(done)).toEqual({ done: 3, total: 5 })
  })

  test('episodeStageTones 按声明顺序返回六段色调', () => {
    expect(episodeStageTones(done)).toEqual(['done', 'done', 'done', 'done', 'done', 'ready'])
  })

  test('episodeReady 仅在六段全部完成 / 就绪时为真', () => {
    expect(episodeReady(done)).toBe(true)
    expect(episodeReady(partial)).toBe(false)
  })
})

describe('常量', () => {
  test('阶段键只读列表：六段进度点', () => {
    expect(stageKeys()).toEqual(['script', 'prompt', 'confirm', 'video', 'render', 'done'])
  })
})
