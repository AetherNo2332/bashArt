import { useCallback, useState } from 'react'
import {
  isSelected,
  removeFromSelection,
  selectRange,
  toggleInSelection,
} from '../model/selection'

/**
 * 素材选中集合（本地投影，不入库、不进导出）。
 * 单击替换 / 切换 / Shift 连选区间；可见列表由调用方按当前筛选传入。
 */
export interface AssetSelectionApi {
  selected: string[]
  anchorId: string | null
  isSelected(id: string): boolean
  selectSingle(id: string): void
  toggle(id: string): void
  selectWithShift(id: string, shiftKey: boolean, visibleIds: readonly string[]): void
  removeMany(ids: readonly string[]): void
  clear(): void
}

export function useAssetSelection(): AssetSelectionApi {
  const [selected, setSelected] = useState<string[]>([])
  const [anchorId, setAnchorId] = useState<string | null>(null)

  const selectSingle = useCallback((id: string) => {
    setSelected([id])
    setAnchorId(id)
  }, [])

  const toggle = useCallback((id: string) => {
    setSelected((prev) => toggleInSelection(prev, id))
    setAnchorId(id)
  }, [])

  const selectWithShift = useCallback(
    (id: string, shiftKey: boolean, visibleIds: readonly string[]) => {
      if (shiftKey && anchorId !== null) {
        setSelected((prev) => selectRange(visibleIds, anchorId, id, prev))
      } else {
        setSelected([id])
      }
      setAnchorId(id)
    },
    [anchorId],
  )

  const removeMany = useCallback((ids: readonly string[]) => {
    setSelected((prev) => removeFromSelection(prev, ids))
  }, [])

  const clear = useCallback(() => {
    setSelected([])
    setAnchorId(null)
  }, [])

  const checkSelected = useCallback((id: string) => isSelected(selected, id), [selected])

  return {
    selected,
    anchorId,
    isSelected: checkSelected,
    selectSingle,
    toggle,
    selectWithShift,
    removeMany,
    clear,
  }
}
