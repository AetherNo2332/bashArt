import { useCallback } from 'react'
import { useCanvasStore } from '../model/store'

/**
 * 选中集合：纯本地投影（store-ui 切片），不入库、不进导出。
 * 替换 / 追加 / 移除 / 单选 / 切换 / 减选 / 清空 / 全选七条入口，页面与框选共用。
 */
export interface CanvasSelectionApi {
  selection: string[]
  selectSingle(id: string): void
  toggle(id: string): void
  subtract(id: string): void
  selectMany(ids: string[]): void
  addMany(ids: string[]): void
  removeMany(ids: string[]): void
  clear(): void
  selectAll(ids: readonly string[]): void
  isSelected(id: string): boolean
}

export function useCanvasSelection(): CanvasSelectionApi {
  const selection = useCanvasStore((state) => state.selection)
  const setSelection = useCanvasStore((state) => state.setSelection)

  const selectSingle = useCallback((id: string) => setSelection([id]), [setSelection])

  const toggle = useCallback(
    (id: string) => {
      setSelection(
        selection.includes(id) ? selection.filter((item) => item !== id) : [...selection, id],
      )
    },
    [selection, setSelection],
  )

  const subtract = useCallback(
    (id: string) => setSelection(selection.filter((item) => item !== id)),
    [selection, setSelection],
  )

  const selectMany = useCallback((ids: string[]) => setSelection(ids), [setSelection])

  const addMany = useCallback(
    (ids: string[]) => {
      const next = [...selection]
      for (const id of ids) {
        if (!next.includes(id)) next.push(id)
      }
      setSelection(next)
    },
    [selection, setSelection],
  )

  const removeMany = useCallback(
    (ids: string[]) => {
      const removed = new Set(ids)
      setSelection(selection.filter((item) => !removed.has(item)))
    },
    [selection, setSelection],
  )

  const clear = useCallback(() => setSelection([]), [setSelection])

  const selectAll = useCallback((ids: readonly string[]) => setSelection([...ids]), [setSelection])

  const isSelected = useCallback((id: string) => selection.includes(id), [selection])

  return {
    selection,
    selectSingle,
    toggle,
    subtract,
    selectMany,
    addMany,
    removeMany,
    clear,
    selectAll,
    isSelected,
  }
}
