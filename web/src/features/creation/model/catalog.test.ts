import { describe, expect, test } from 'bun:test'
import { filterTemplates } from './catalog'
import type { TemplateItem } from './types'

function template(overrides: Partial<TemplateItem>): TemplateItem {
  return {
    id: overrides.id ?? 't',
    title: overrides.title ?? 'Template',
    category: overrides.category ?? 'image',
    summary: overrides.summary ?? 'Summary',
    prompt: overrides.prompt ?? 'Prompt',
    author: overrides.author ?? 'Author',
    tags: overrides.tags ?? [],
    liked: overrides.liked ?? false,
  }
}

const a = template({ id: 'a', category: 'video', title: 'Neon city night', tags: ['night'] })
const b = template({ id: 'b', category: 'image', title: 'Portrait study', author: 'Mara' })
const c = template({ id: 'c', category: 'film', title: 'Cinematic dusk', tags: ['warm'] })
const d = template({ id: 'd', category: 'text', title: 'Product launch copy', tags: ['copy'] })
const items = [a, b, c, d]

describe('filterTemplates', () => {
  test('分类精确匹配', () => {
    expect(filterTemplates(items, 'video', '')).toEqual([a])
    expect(filterTemplates(items, 'film', '')).toEqual([c])
  })

  test('关键词命中标题 / 作者 / 标签，大小写不敏感', () => {
    expect(filterTemplates(items, 'all', 'neon')).toEqual([a])
    expect(filterTemplates(items, 'all', 'mara')).toEqual([b])
    expect(filterTemplates(items, 'all', 'warm')).toEqual([c])
    expect(filterTemplates(items, 'all', 'missing')).toEqual([])
  })

  test('分类与关键词叠加过滤', () => {
    expect(filterTemplates(items, 'image', 'portrait')).toEqual([b])
    expect(filterTemplates(items, 'video', 'portrait')).toEqual([])
  })
})
