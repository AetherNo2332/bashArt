import { useMemo } from 'react'
import { useCanvasStore } from '../model/store'

/**
 * 选中集合写入动作（稳定引用，不订阅 selection）。
 *
 * 选中集合是纯本地投影（store-ui 切片），不入库、不进导出。
 * 所有动作在调用瞬间从 `getState()` 同步读当前选区，因此不随 React 重渲染换引用，
 * 也不会让页面因选区变化重渲染；需要渲染选中的组件各自按需订阅。
 */
export interface CanvasSelectionApi {
  selectSingle(id: string): void
  toggle(id: string): void
  subtract(id: string): void
  selectMany(ids: string[]): void
  addMany(ids: string[]): void
  removeMany(ids: string[]): void
  clear(): void
  selectAll(ids: readonly string[]): void
}

export function useCanvasSelection(): CanvasSelectionApi {
  return useMemo<CanvasSelectionApi>(() => {
    const setSelection = (next: string[]) => useCanvasStore.getState().setSelection(next)
    const current = () => useCanvasStore.getState().selection
    return {
      selectSingle(id) {
        setSelection([id])
      },
      toggle(id) {
        const selection = current()
        setSelection(selection.includes(id) ? selection.filter((item) => item !== id) : [...selection, id])
      },
      subtract(id) {
        setSelection(current().filter((item) => item !== id))
      },
      selectMany(ids) {
        setSelection(ids)
      },
      addMany(ids) {
        const next = [...current()]
        for (const id of ids) {
          if (!next.includes(id)) next.push(id)
        }
        setSelection(next)
      },
      removeMany(ids) {
        const removed = new Set(ids)
        setSelection(current().filter((item) => !removed.has(item)))
      },
      clear() {
        setSelection([])
      },
      selectAll(ids) {
        setSelection([...ids])
      },
    }
  }, [])
}