import * as PopoverPrimitive from '@radix-ui/react-popover'
import type { JSX, ReactNode } from 'react'
import { cn } from './cn'

/**
 * 通用浮层外壳（Radix Popover 薄封装），供 canvas 节点面板的「生成设置」等场景复用。
 * 本文件只负责浮层的位置 / 外观 / 开合外壳，不塞业务动作；内容一律由调用方声明。
 *
 * 外观对齐老项目设置面板的 popover：不透明实底 bg-elevated（老 `--popover`，light #fff / dark #222226）、1px line 描边、
 * radius --r-md、shadow-lg、无 backdrop-filter；内边距 12px（p-3）。
 * 颜色全部走语义 token，不写裸色值 / Tailwind 调色板类。
 *
 * 关于「无箭头」：Radix Popover 的 Content 没有 `arrow` prop（对应老项目 `arrow={false}`），
 * 只要不渲染 `<Popover.Arrow />` 即为无箭头，所以这里刻意不挂 Arrow。
 *
 * 关于关闭：这是非模态浮层（Root 的 modal 默认为 false）。点外面 / Escape 自动关闭
 * 由 Radix 自带的 DismissableLayer 负责——这里**不**加 window 监听，也**不**接
 * useDismissOnOutside（见 AGENTS.md §7.11：带 DismissableLayer 的 Radix 浮层禁止二次
 * 挂监听，否则双重监听互相打架）。
 *
 * Portal 契约：Radix 把内容 portal 到 body，宿主节点面板的 `inside` 选择器已包含
 * `data-radix-popper-content-wrapper`（见 RADIX_PORTAL_SELECTOR），所以点浮层内容
 * 不会被宿主当成「点外面」而误关。
 */
export function Popover(props: {
  trigger: ReactNode
  children: ReactNode
  side?: 'top' | 'bottom' | 'left' | 'right'
  align?: 'start' | 'center' | 'end'
  sideOffset?: number
  width?: number
  maxHeight?: number
  className?: string
  ariaLabel?: string
}): JSX.Element {
  const maxHeight = props.maxHeight ?? 560
  return (
    <PopoverPrimitive.Root>
      <PopoverPrimitive.Trigger asChild>{props.trigger}</PopoverPrimitive.Trigger>
      <PopoverPrimitive.Portal>
        <PopoverPrimitive.Content
          side={props.side ?? 'top'}
          align={props.align ?? 'start'}
          sideOffset={props.sideOffset ?? 6}
          aria-label={props.ariaLabel}
          className={cn(
            'z-modal rounded-[var(--r-md)] border border-line bg-elevated p-3 text-ui text-fg shadow-lg',
            props.className,
          )}
          style={{
            width: props.width,
            maxHeight,
            overflowY: 'auto',
          }}
        >
          {props.children}
        </PopoverPrimitive.Content>
      </PopoverPrimitive.Portal>
    </PopoverPrimitive.Root>
  )
}
