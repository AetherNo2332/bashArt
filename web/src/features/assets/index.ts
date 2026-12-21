/**
 * assets 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/assets'`，不得深层 import。
 */

export { AssetsPage } from './ui/assets-page'

export {
  createUnavailableAssetsPorts,
  UNAVAILABLE_ASSET_CAPABILITIES,
  UnavailablePortError,
} from './api/unavailable-ports'

export type {
  AssetCapabilityFlags,
  AssetCatalogPort,
  AssetDeletionPort,
  AssetQuotaPort,
  AssetScopePort,
  AssetsPorts,
} from './model/ports'

export { ASSET_KINDS, ASSET_SORTS, EMPTY_FACTS, emptyFilter, unknownQuota } from './model/types'

export type {
  ArkGroup,
  AssetCategory,
  AssetDensity,
  AssetFacts,
  AssetFilter,
  AssetFolder,
  AssetFolderPage,
  AssetFolderQuery,
  AssetFolderSort,
  AssetFormDraft,
  AssetItem,
  AssetKind,
  AssetPage,
  AssetRef,
  AssetScope,
  AssetSort,
  AssetStatus,
  DeleteResult,
  ExternalAssetItem,
  ExternalAssetSource,
  QuotaStatus,
  ResourceOutcome,
  RestoreResult,
  TrashResult,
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
