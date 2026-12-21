import type { AssetFilter, AssetFolder, AssetItem } from './types'

/** 本地筛选关心的字段子集（分页 / 排序 / scope 由后端处理，不参与本地收窄）。 */
export type LocalAssetFilter = Pick<
  AssetFilter,
  'kind' | 'category' | 'folderId' | 'keyword' | 'trashed'
>

/** 关键词匹配：标题 / 分类 / 标签 / 备注，小写包含。 */
export function matchesKeyword(asset: AssetItem, keyword: string): boolean {
  const query = keyword.trim().toLowerCase()
  if (query === '') return true
  const haystack = [asset.name, asset.category, asset.note, ...asset.tags]
    .join(' ')
    .toLowerCase()
  return haystack.includes(query)
}

export function matchesFilter(asset: AssetItem, filter: LocalAssetFilter): boolean {
  if (filter.trashed !== (asset.status === 'trash')) return false
  if (filter.kind !== null && asset.kind !== filter.kind) return false
  if (filter.category !== null && asset.category !== filter.category) return false
  if (filter.folderId !== null && asset.folderId !== filter.folderId) return false
  if (!matchesKeyword(asset, filter.keyword)) return false
  return true
}

export function filterAssets(assets: readonly AssetItem[], filter: LocalAssetFilter): AssetItem[] {
  return assets.filter((asset) => matchesFilter(asset, filter))
}

/** 去重排序的业务分类清单（空分类不计）。 */
export function categoriesOf(assets: readonly AssetItem[]): string[] {
  const set = new Set<string>()
  for (const asset of assets) {
    if (asset.category.trim() !== '') set.add(asset.category)
  }
  return [...set].sort((a, b) => a.localeCompare(b))
}

/**
 * 文件夹清单附上当前素材计数：能从真实素材归属推导时填数值，
 * 目录读模型本身未提供计数（null）且无素材归属证据时保持 null，不伪造 0。
 */
export function foldersWithCount(
  assets: readonly AssetItem[],
  folders: readonly AssetFolder[],
): AssetFolder[] {
  const counts = new Map<string, number>()
  for (const asset of assets) {
    if (asset.folderId === null) continue
    counts.set(asset.folderId, (counts.get(asset.folderId) ?? 0) + 1)
  }
  return folders.map((folder) => ({ ...folder, count: counts.get(folder.id) ?? folder.count }))
}
