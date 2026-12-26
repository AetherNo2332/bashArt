import { describe, expect, test } from 'bun:test'
import { sortSkills } from './filters'
import type { SkillItem } from './types'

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
    status: 'published',
    isPrivate: false,
    isAdded: false,
    isFavorite: false,
    likeCount: 0,
    addedCount: 0,
    isOwner: false,
    revision: 0,
    versions: [],
    createdAt: 0,
    updatedAt: 0,
    files: [],
    ...over,
  }
}

describe('技能排序', () => {
  test('latest 按创建时间降序，updated 按更新时间降序', () => {
    const items = [
      skill({ id: 'a', createdAt: 1, updatedAt: 5 }),
      skill({ id: 'b', createdAt: 8, updatedAt: 2 }),
    ]
    expect(sortSkills(items, 'latest').map((item) => item.id)).toEqual(['b', 'a'])
    expect(sortSkills(items, 'updated').map((item) => item.id)).toEqual(['a', 'b'])
  })
})
