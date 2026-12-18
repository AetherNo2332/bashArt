/**
 * assets 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/assets'`，不得深层 import。
 */

export { AssetsPage } from './ui/assets-page'
export { EagleSourcePage } from './ui/eagle-source-page'

export { createUnavailableAssetsPorts, UnavailablePortError } from './api/unavailable-ports'

export type { AssetsPorts } from './model/ports'

export type {
  ArkGroup,
  AssetCategory,
  AssetDensity,
  AssetFacts,
  AssetFilter,
  AssetFolder,
  AssetFormDraft,
  AssetItem,
  AssetKind,
  AssetRef,
  AssetStatus,
  DeleteResult,
  ExternalAssetItem,
  ExternalAssetSource,
  QuotaStatus,
  UploadItem,
  UploadStatus,
} from './model/types'

export {
  categoriesOf,
  filterAssets,
  foldersWithCount,
} from './model/filters'
export {
  factsSummary,
  formatBytes,
  quotaPercent,
  validateArkAssetId,
} from './model/format'
export { densityMinWidth, densityTier } from './model/density'
export {
  addToSelection,
  isSelected,
  removeFromSelection,
  selectRange,
  toggleInSelection,
} from './model/selection'
