import { describe, expect, test } from 'bun:test'
import type { AssetFilter, AssetItem, AssetKind } from './types'
import { emptyFilter } from './types'
import { categoriesOf, filterAssets, foldersWithCount, matchesFilter } from './filters'

function filter(patch: Partial<AssetFilter> = {}): AssetFilter {
  return { ...emptyFilter(), ...patch }
}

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
    trashedAt: overrides.trashedAt ?? null,
    deletionPending: overrides.deletionPending ?? false,
    deletionError: overrides.deletionError ?? '',
  }
}

const a = asset({ id: 'a', kind: 'image', category: 'portrait', folderId: 'f1', name: 'Sunset', tags: ['warm'] })
const b = asset({ id: 'b', kind: 'video', category: 'scene', folderId: 'f1', name: 'Clip', tags: ['night'] })
const c = asset({ id: 'c', kind: 'audio', category: 'voice', folderId: 'f2', name: 'Voice', status: 'trash' })
const assets = [a, b, c]

describe('筛选匹配', () => {
  test('按类型 / 分类 / 文件夹过滤', () => {
    expect(filterAssets(assets, filter({ kind: 'image' }))).toEqual([a])
    expect(filterAssets(assets, filter({ category: 'scene' }))).toEqual([b])
    expect(filterAssets(assets, filter({ folderId: 'f2', trashed: true }))).toEqual([c])
  })

  test('关键词命中标题 / 标签 / 备注，大小写不敏感', () => {
    expect(matchesFilter(a, filter({ keyword: 'sun' }))).toBe(true)
    expect(matchesFilter(a, filter({ keyword: 'warm' }))).toBe(true)
    expect(matchesFilter(b, filter({ keyword: 'warm' }))).toBe(false)
  })

  test('回收站口径：trashed 开关只命中对应状态', () => {
    expect(filterAssets(assets, filter({ trashed: true }))).toEqual([c])
    expect(filterAssets(assets, filter({ trashed: false }))).toEqual([a, b])
  })
})

describe('派生清单', () => {
  test('分类去重排序，空分类不计', () => {
    expect(categoriesOf(assets)).toEqual(['portrait', 'scene', 'voice'])
  })

  test('文件夹计数按素材汇总；目录读模型无计数且无素材归属时保持 null，不伪造 0', () => {
    const folders = foldersWithCount(assets, [
      { id: 'f1', name: 'Folder 1', parentId: null, count: null },
      { id: 'f2', name: 'Folder 2', parentId: null, count: null },
      { id: 'f3', name: 'Empty', parentId: null, count: null },
      { id: 'f4', name: 'Model says 3', parentId: null, count: 3 },
    ])
    expect(folders.find((folder) => folder.id === 'f1')?.count).toBe(2)
    expect(folders.find((folder) => folder.id === 'f2')?.count).toBe(1)
    expect(folders.find((folder) => folder.id === 'f3')?.count).toBeNull()
    // 没有素材证据时保留目录读模型给出的真实计数。
    expect(folders.find((folder) => folder.id === 'f4')?.count).toBe(3)
  })
})
