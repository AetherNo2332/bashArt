import { describe, expect, test } from 'bun:test'
import { filterPlugins, filterSkills, paginateSkills, sortSkills } from './filters'
import type { PluginItem, SkillItem } from './types'

function skill(over: Partial<SkillItem>): SkillItem {
  return {
    id: 's',
    name: '',
    author: '',
    category: '',
    libraryCategoryId: '',
    summary: '',
    description: '',
    kind: 'text',
    isPrivate: false,
    isAdded: false,
    isFavorite: false,
    likeCount: 0,
    addedCount: 0,
    isOwner: false,
    createdAt: 0,
    updatedAt: 0,
    files: [],
    ...over,
  }
}

function plugin(over: Partial<PluginItem>): PluginItem {
  return {
    id: 'p',
    name: '',
    version: '1.0.0',
    description: '',
    source: 'official',
    trusted: true,
    status: 'enabled',
    categories: [],
    contributionType: '',
    entryPosition: '',
    capabilityTags: [],
    publishedAt: null,
    updatedAt: null,
    blockedReason: null,
    manifestFields: [],
    ...over,
  }
}

describe('技能目录过滤', () => {
  test('关键词命中名称 / 作者 / 简介且忽略大小写', () => {
    const items = [
      skill({ id: 'a', name: 'Photo Studio', author: 'Ada', summary: '' }),
      skill({ id: 'b', name: 'Writer', author: 'Bob', summary: 'daily copy' }),
    ]
    expect(filterSkills(items, { categoryId: null, keyword: 'photo' })).toHaveLength(1)
    expect(filterSkills(items, { categoryId: null, keyword: 'ADA' })).toHaveLength(1)
    expect(filterSkills(items, { categoryId: null, keyword: 'COPY' })).toHaveLength(1)
    expect(filterSkills(items, { categoryId: null, keyword: '' })).toHaveLength(2)
  })

  test('按分类过滤', () => {
    const items = [skill({ id: 'a', category: 'text' }), skill({ id: 'b', category: 'image' })]
    expect(filterSkills(items, { categoryId: 'image', keyword: '' })).toHaveLength(1)
  })

  test('个人库分类归属也参与分类过滤', () => {
    const items = [
      skill({ id: 'a', category: 'text', libraryCategoryId: 'lib-1' }),
      skill({ id: 'b', category: 'image', libraryCategoryId: '' }),
    ]
    expect(filterSkills(items, { categoryId: 'lib-1', keyword: '' }).map((item) => item.id)).toEqual(['a'])
  })
})

describe('技能排序', () => {
  test('mostAdded 按加入数降序', () => {
    const items = [skill({ id: 'a', addedCount: 3 }), skill({ id: 'b', addedCount: 9 })]
    expect(sortSkills(items, 'mostAdded').map((item) => item.id)).toEqual(['b', 'a'])
  })

  test('latest 按创建时间降序，updated 按更新时间降序', () => {
    const items = [skill({ id: 'a', createdAt: 1, updatedAt: 5 }), skill({ id: 'b', createdAt: 8, updatedAt: 2 })]
    expect(sortSkills(items, 'latest').map((item) => item.id)).toEqual(['b', 'a'])
    expect(sortSkills(items, 'updated').map((item) => item.id)).toEqual(['a', 'b'])
  })
})

describe('技能分页', () => {
  test('按页长切片并回算总数 / 页数', () => {
    const items = Array.from({ length: 25 }, (_, index) => skill({ id: String(index) }))
    const first = paginateSkills(items, 1, 10)
    expect(first.items).toHaveLength(10)
    expect(first.total).toBe(25)
    expect(first.pageCount).toBe(3)
    const last = paginateSkills(items, 3, 10)
    expect(last.items).toHaveLength(5)
  })

  test('越界页码回落到末页', () => {
    const items = Array.from({ length: 12 }, (_, index) => skill({ id: String(index) }))
    const page = paginateSkills(items, 99, 10)
    expect(page.page).toBe(2)
    expect(page.items).toHaveLength(2)
  })
})

describe('插件目录过滤', () => {
  test('按状态 / 来源 / 分类 / 关键词过滤', () => {
    const items = [
      plugin({ id: 'a', status: 'enabled', source: 'official', categories: ['text'], capabilityTags: ['ocr'] }),
      plugin({ id: 'b', status: 'disabled', source: 'custom', categories: ['image'], capabilityTags: ['crop'] }),
    ]
    expect(filterPlugins(items, { category: null, status: 'enabled', source: 'all', keyword: '' })).toHaveLength(1)
    expect(filterPlugins(items, { category: 'image', status: 'all', source: 'all', keyword: '' })).toHaveLength(1)
    expect(filterPlugins(items, { category: null, status: 'all', source: 'custom', keyword: '' })).toHaveLength(1)
    expect(filterPlugins(items, { category: null, status: 'all', source: 'all', keyword: 'ocr' })).toHaveLength(1)
    expect(filterPlugins(items, { category: null, status: 'all', source: 'all', keyword: 'zoom' })).toHaveLength(0)
  })
})
