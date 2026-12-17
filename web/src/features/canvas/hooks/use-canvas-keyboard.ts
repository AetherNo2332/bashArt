import { useEffect, useRef } from 'react'
import { boundsOfNodes, boundsOfNodesById, type WorldRect } from '../model/geometry'
import { useCanvasStore } from '../model/store'

/**
 * 画布快捷键（唯一一处键盘监听）：缩放 / 适配 / 删除 / 全选 / 清空选中。
 * 输入框、textarea、select、contenteditable 目标跳过（`Escape` 除外）；不接管空格（视口 hook 自管）。
 * 节点 / 选区在按键瞬间从 store 同步读取，不把文档列表接进页面渲染。
 */
export function useCanvasKeyboard(args: {
  viewport: {
    zoomIn(): void
    zoomOut(): void
    reset(): void
    fit(bounds: WorldRect | null): void
    fitSelection(bounds: WorldRect | null): void
  }
  onDelete(ids: string[]): void
  /** `Escape` 的唯一出口：先关浮层（面板 / 菜单），没有浮层才清选中。 */
  onEscape(): void
  onSelectAll(): void
}): void {
  const argsRef = useRef(args)
  argsRef.current = args

  useEffect(() => {
    const isEditingTarget = (target: EventTarget | null): boolean => {
      if (!(target instanceof HTMLElement)) return false
      const tag = target.tagName.toLowerCase()
      if (tag === 'input' || tag === 'textarea' || tag === 'select') return true
      return target.isContentEditable
    }

    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' && isEditingTarget(event.target)) return

      const mod = event.metaKey || event.ctrlKey
      const key = event.key.toLowerCase()

      if (mod && !event.altKey && (key === '=' || key === '+' || event.code === 'NumpadAdd')) {
        event.preventDefault()
        argsRef.current.viewport.zoomIn()
        return
      }
      if (mod && !event.altKey && (key === '-' || key === '_' || event.code === 'NumpadSubtract')) {
        event.preventDefault()
        argsRef.current.viewport.zoomOut()
        return
      }
      if (mod && (key === '0' || event.code === 'Numpad0' || key === '1')) {
        event.preventDefault()
        argsRef.current.viewport.reset()
        return
      }
      if (mod && key === '2') {
        event.preventDefault()
        argsRef.current.viewport.fit(boundsOfNodes(Object.values(useCanvasStore.getState().document.nodes)))
        return
      }
      if (mod && key === '3') {
        event.preventDefault()
        const { document, selection } = useCanvasStore.getState()
        const bounds = boundsOfNodesById(Object.values(document.nodes), selection)
        if (bounds) argsRef.current.viewport.fitSelection(bounds)
        return
      }
      if (mod && key === 'a') {
        event.preventDefault()
        argsRef.current.onSelectAll()
        return
      }
      if (event.key === 'Delete' || event.key === 'Backspace') {
        event.preventDefault()
        const selection = useCanvasStore.getState().selection
        if (selection.length === 0) return
        argsRef.current.onDelete([...selection])
        return
      }
      if (event.key === 'Escape') {
        event.preventDefault()
        argsRef.current.onEscape()
      }
    }

    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])
}
