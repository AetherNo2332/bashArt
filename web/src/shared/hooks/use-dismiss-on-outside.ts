import { useEffect } from 'react'

/**
 * 「点击浮层外部即收起」的统一模式（前端所有自定义浮层都走这里，Radix 浮层自带该功能不在此列）。
 *
 * 为什么收口成一个 hook：老写法把 `window.addEventListener('pointerdown', …)`、`closest(...)` 判定、
 * 清理逻辑散落在每个弹出组件的 hook 里，新增一个浮层就 copy 一遍，漏挂捕获阶段 / 漏清监听都会出 bug。
 * 这里把「什么时候算点外面」压缩成一组声明式选择器，调用方只回答两个问题：
 *   1. 浮层现在开着吗（`active`）；
 *   2. 哪些 DOM 算「里面」（`inside`，CSS 选择器，逗号分隔；命中任一或其祖先即不关闭）。
 *
 * 实现口径：
 * - **捕获阶段**（`capture: true`）：先于画布 / 节点的 `stopPropagation` 拿到事件，浮层内点击靠
 *   `inside` 自己放行，不依赖别人冒泡到 window；
 * - **`inside` 用 `Element.closest`**：命中元素自身或任一祖先都算内部，所以浮层里嵌的输入框 / 按钮 /
 *   portal 出去的 Radix 内容都能通过给容器打 `data-*` 标记一并纳入（见下方 `RADIX_PORTAL_SELECTOR`）；
 * - **只在 active 时挂监听**：关闭即卸载，不做常驻空转；`active` / `inside` / `onDismiss` 变化时才重挂。
 *
 * 调用方约定：
 * - `inside` 传**稳定字符串**（常量或 useMemo 结果），避免每次渲染重挂监听；
 * - `onDismiss` 用 useCallback 包一层稳定引用；
 * - `active=false` 时不挂监听，此时 `inside` 可传空串。
 */
export function useDismissOnOutside(args: {
  active: boolean
  /** 算作「浮层内部」的 CSS 选择器（逗号分隔）；命中自身或祖先即不关闭。 */
  inside: string
  onDismiss(): void
}): void {
  const { active, inside, onDismiss } = args

  useEffect(() => {
    if (!active) return

    const onPointerDown = (event: PointerEvent) => {
      const target = event.target
      if (!(target instanceof Element)) return
      // 命中浮层容器（含其内所有后代）即内部点击，不关闭。
      if (target.closest(inside) !== null) return
      onDismiss()
    }

    window.addEventListener('pointerdown', onPointerDown, true)
    return () => window.removeEventListener('pointerdown', onPointerDown, true)
  }, [active, inside, onDismiss])
}

/**
 * Radix 把所有浮层内容 portal 到 body，DOM 上不再是被包裹浮层的后代。
 * 这些「借位」容器统一带 `data-radix-popper-content-wrapper`，作为所有浮层的默认内部区域导出，
 * 调用方把它并进自己的 `inside` 即可（节点面板的 Select/Dropdown 选项就不会误关面板）。
 */
export const RADIX_PORTAL_SELECTOR = '[data-radix-popper-content-wrapper]'
