import { describe, expect, test } from 'bun:test'
import {
  canCreate,
  castKinds,
  countByStatus,
  draftIssues,
  episodeProgress,
  episodeReady,
  episodeStageTones,
  filterEpisodes,
  filterProjects,
  groupCast,
  inboxCount,
  initialDraft,
  projectStatusTone,
  sortProjects,
  sortQueue,
  stageKeys,
  unavailableQuote,
} from './rules'
import type { CastItem, DramaEpisode, DramaProject, InboxItem, QueueItem } from './types'

function project(over: Partial<DramaProject> & { id: string }): DramaProject {
  return {
    title: over.id,
    status: 'draft',
    ratio: '9:16',
    style: '',
    updatedAt: 0,
    doneEpisodes: 0,
    totalEpisodes: 0,
    thumbnails: [],
    draft: false,
    ...over,
  }
}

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

const a = project({ id: 'a', title: 'Neon City', status: 'running', updatedAt: 30 })
const b = project({ id: 'b', title: 'Portrait Study', status: 'paused', updatedAt: 10 })
const c = project({ id: 'c', title: 'Neon Sunset', status: 'completed', updatedAt: 20 })
const projects = [a, b, c]

describe('filterProjects', () => {
  test('状态精确过滤', () => {
    expect(filterProjects(projects, { status: 'running', keyword: '' })).toEqual([a])
    expect(filterProjects(projects, { status: 'completed', keyword: '' })).toEqual([c])
  })

  test('关键词命中标题，大小写不敏感', () => {
    expect(filterProjects(projects, { status: 'all', keyword: 'neon' })).toEqual([a, c])
    expect(filterProjects(projects, { status: 'all', keyword: 'missing' })).toEqual([])
  })

  test('状态与关键词叠加', () => {
    expect(filterProjects(projects, { status: 'completed', keyword: 'neon' })).toEqual([c])
  })
})

describe('sortProjects', () => {
  test('按更新时间倒序，不改原数组', () => {
    const sorted = sortProjects(projects)
    expect(sorted.map((entry) => entry.id)).toEqual(['a', 'c', 'b'])
    expect(projects.map((entry) => entry.id)).toEqual(['a', 'b', 'c'])
  })
})

describe('countByStatus', () => {
  test('各状态计数含 all 总数', () => {
    const counts = countByStatus(projects)
    expect(counts.all).toBe(3)
    expect(counts.running).toBe(1)
    expect(counts.paused).toBe(1)
    expect(counts.completed).toBe(1)
    expect(counts.draft).toBe(0)
  })
})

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

describe('groupCast', () => {
  const hero: CastItem = { id: 'c1', kind: 'character', label: 'Hero', locked: false, referenceId: null }
  const key: CastItem = { id: 'p1', kind: 'prop', label: 'Key', locked: false, referenceId: null }
  const cast = [hero, key]

  test('按分组归一，空分组保留', () => {
    const groups = groupCast(cast)
    expect(groups.character).toEqual([hero])
    expect(groups.prop).toEqual([key])
    expect(groups.scene).toEqual([])
  })
})

describe('draftIssues / canCreate', () => {
  test('空草稿报出标题 / 原文缺失', () => {
    const issues = draftIssues(initialDraft())
    expect(issues).toContain('titleEmpty')
    expect(issues).toContain('sourceEmpty')
  })

  test('表单齐备即可创建，报价属于独立的后置能力', () => {
    const draft = { ...initialDraft(), title: 'Demo', sourceText: 'Body', modelId: 'm1' }
    expect(draftIssues(draft)).toEqual([])
    expect(canCreate(draft, { known: true, episodeCount: 1, creditsMin: 1, creditsMax: 2 })).toBe(true)
    expect(canCreate(draft, unavailableQuote())).toBe(true)
  })
})

describe('sortQueue', () => {
  const q1: QueueItem = { id: 'q1', episodeId: 'e1', label: 'Done', status: 'succeeded' }
  const q2: QueueItem = { id: 'q2', episodeId: 'e1', label: 'Run', status: 'running' }
  const q3: QueueItem = { id: 'q3', episodeId: 'e2', label: 'Fail', status: 'failed' }
  const q4: QueueItem = { id: 'q4', episodeId: 'e2', label: 'Wait', status: 'queued' }
  const queue = [q1, q2, q3, q4]

  test('进行中 → 排队 → 失败 → 取消 → 已完成', () => {
    expect(sortQueue(queue).map((item) => item.id)).toEqual(['q2', 'q4', 'q3', 'q1'])
  })
})

describe('tones', () => {
  test('项目状态映射到中性语义色', () => {
    expect(projectStatusTone('completed')).toBe('success')
    expect(projectStatusTone('running')).toBe('info')
    expect(projectStatusTone('draft')).toBe('default')
  })
})

describe('initialDraft', () => {
  test('默认按章分集、9:16、样片审阅，模型与预算留空', () => {
    const draft = initialDraft()
    expect(draft.ratio).toBe('9:16')
    expect(draft.splitMode).toBe('byChapter')
    expect(draft.reviewMode).toBe('sample')
    expect(draft.modelId).toBeNull()
    expect(draft.budgetCap).toBeNull()
  })
})

describe('剧集派生与常量', () => {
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

  test('inboxCount 返回未处理条目数', () => {
    const inbox: InboxItem[] = [
      { id: 'i1', kind: 'review', episodeId: 'e1', message: 'one' },
      { id: 'i2', kind: 'error', episodeId: 'e1', message: 'two' },
    ]
    expect(inboxCount(inbox)).toBe(2)
    expect(inboxCount([])).toBe(0)
  })

  test('常量只读列表：六段进度点 + 四个设定分组', () => {
    expect(stageKeys()).toEqual(['script', 'prompt', 'confirm', 'video', 'render', 'done'])
    expect(castKinds()).toEqual(['character', 'prop', 'scene', 'look'])
  })
})
