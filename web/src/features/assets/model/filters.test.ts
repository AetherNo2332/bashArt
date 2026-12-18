import { describe, expect, test } from 'bun:test'
import type { AssetItem, AssetKind } from './types'
import { categoriesOf, filterAssets, foldersWithCount, matchesFilter } from './filters'

function asset(overrides: Partial<AssetItem>): AssetItem {
  return {
    id: overrides.id ?? 'a',
    ref: { resourceId: overrides.id ?? 'a', version: null },
    kind: (overrides.kind ?? 'image') as AssetKind,
    name: overrides.name ?? 'Asset',
    category: overrides.category ?? 'portrait',
    tags: overrides.tags ?? [],
    folderId: overrides.folderId ?? null,
    source: overrides.source ?? '',
    note: overrides.note ?? '',
    arkAssetId: overrides.arkAssetId ?? null,
    status: overrides.status ?? 'active',
    facts: overrides.facts ?? {
      width: null,
      height: null,
      durationMillis: null,
      sizeBytes: null,
      container: null,
      codec: null,
    },
    createdAt: overrides.createdAt ?? 0,
    updatedAt: overrides.updatedAt ?? 0,
  }
}

const a = asset({ id: 'a', kind: 'image', category: 'portrait', folderId: 'f1', name: 'Sunset', tags: ['warm'] })
const b = asset({ id: 'b', kind: 'video', category: 'scene', folderId: 'f1', name: 'Clip', tags: ['night'] })
const c = asset({ id: 'c', kind: 'audio', category: 'voice', folderId: 'f2', name: 'Voice', status: 'trash' })
const assets = [a, b, c]

describe('筛选匹配', () => {
  test('按类型 / 分类 / 文件夹过滤', () => {
    expect(filterAssets(assets, { kind: 'image', category: null, folderId: null, keyword: '', trashed: false })).toEqual([a])
    expect(filterAssets(assets, { kind: null, category: 'scene', folderId: null, keyword: '', trashed: false })).toEqual([b])
    expect(filterAssets(assets, { kind: null, category: null, folderId: 'f2', keyword: '', trashed: true })).toEqual([c])
  })

  test('关键词命中标题 / 标签 / 备注，大小写不敏感', () => {
    expect(matchesFilter(a, { kind: null, category: null, folderId: null, keyword: 'sun', trashed: false })).toBe(true)
    expect(matchesFilter(a, { kind: null, category: null, folderId: null, keyword: 'warm', trashed: false })).toBe(true)
    expect(matchesFilter(b, { kind: null, category: null, folderId: null, keyword: 'warm', trashed: false })).toBe(false)
  })

  test('回收站口径：trashed 开关只命中对应状态', () => {
    expect(filterAssets(assets, { kind: null, category: null, folderId: null, keyword: '', trashed: true })).toEqual([c])
    expect(filterAssets(assets, { kind: null, category: null, folderId: null, keyword: '', trashed: false })).toEqual([a, b])
  })
})

describe('派生清单', () => {
  test('分类去重排序，空分类不计', () => {
    expect(categoriesOf(assets)).toEqual(['portrait', 'scene', 'voice'])
  })

  test('文件夹计数按素材汇总，缺失记 0', () => {
    const folders = foldersWithCount(assets, [
      { id: 'f1', name: 'Folder 1', parentId: null, count: 0 },
      { id: 'f2', name: 'Folder 2', parentId: null, count: 0 },
      { id: 'f3', name: 'Empty', parentId: null, count: 0 },
    ])
    expect(folders.find((folder) => folder.id === 'f1')?.count).toBe(2)
    expect(folders.find((folder) => folder.id === 'f2')?.count).toBe(1)
    expect(folders.find((folder) => folder.id === 'f3')?.count).toBe(0)
  })
})
