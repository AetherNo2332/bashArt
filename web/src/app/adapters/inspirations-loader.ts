import {
  INSPIRATION_FAVORITES_KEY,
  parseFavoriteIds,
  serializeFavoriteIds,
} from '@/features/creation'

export { loadInspirationCatalog } from './inspiration-sources'

export function readStoredInspirationFavorites(): string[] {
  try {
    return parseFavoriteIds(window.localStorage.getItem(INSPIRATION_FAVORITES_KEY))
  } catch {
    return []
  }
}

export function writeStoredInspirationFavorites(ids: readonly string[]): void {
  try {
    window.localStorage.setItem(INSPIRATION_FAVORITES_KEY, serializeFavoriteIds(ids))
  } catch {
    // 隐私模式 / 配额满时静默忽略，仅影响跨刷新记忆。
  }
}
