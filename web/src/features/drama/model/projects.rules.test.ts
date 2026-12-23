import { describe, expect, test } from 'bun:test'
import {
  countByStatus,
  filterProjects,
  projectStatusTone,
  sortProjects,
} from './projects.rules'
import type { DramaProject } from './types'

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

describe('tones', () => {
  test('项目状态映射到中性语义色', () => {
    expect(projectStatusTone('completed')).toBe('success')
    expect(projectStatusTone('running')).toBe('info')
    expect(projectStatusTone('draft')).toBe('default')
  })
})
