import type { CastItem, CastKind } from './types'
import { CAST_KINDS } from './types'

/**
 * 设定不变量：角色 / 道具 / 场景 / 造型条目按分组的归一口径。
 *
 * 拥有的不变量：任意设定条目集合恒定归一成四组（空组保留），分组顺序由 CAST_KINDS 声明。
 */

/** 设定条目按分组归一（顺序由 CAST_KINDS 声明）。 */
export function groupCast(cast: CastItem[]): Record<CastKind, CastItem[]> {
  const groups: Record<CastKind, CastItem[]> = {
    character: [],
    prop: [],
    scene: [],
    look: [],
  }
  for (const item of cast) groups[item.kind].push(item)
  return groups
}

/** 设定分组只读列表。 */
export function castKinds(): readonly CastKind[] {
  return CAST_KINDS
}
