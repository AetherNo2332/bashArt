import type { AssetDensity } from './types'

/**
 * 网格密度档位：最小列宽对齐老项目 6→272 / 8→208 / 10→160（侦察 §4.B）。
 * 列宽只作布局口径，不写字面色值；实际栅格由 AssetGrid 用 minmax(minWidth, 1fr) 派生。
 */
export interface DensityTier {
  id: AssetDensity
  minColumnWidth: number
  columns: number
}

export const DENSITY_TIERS: readonly DensityTier[] = [
  { id: 'cozy', minColumnWidth: 272, columns: 6 },
  { id: 'standard', minColumnWidth: 208, columns: 8 },
  { id: 'compact', minColumnWidth: 160, columns: 10 },
]

export function densityTier(density: AssetDensity): DensityTier {
  return DENSITY_TIERS.find((tier) => tier.id === density) ?? DENSITY_TIERS[1]!
}

export function densityMinWidth(density: AssetDensity): number {
  return densityTier(density).minColumnWidth
}
