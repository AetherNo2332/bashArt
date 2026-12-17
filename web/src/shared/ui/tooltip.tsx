import * as TooltipPrimitive from '@radix-ui/react-tooltip'
import type { ReactNode } from 'react'

/**
 * 全局 Tooltip 上下文：延时聚合、同一时间只显示一个提示。
 * 挂在 app 根 providers 上（唯一的装配点），业务与 shared 组件不各自造 Provider。
 */
export function TooltipProvider({ children }: { children: ReactNode }) {
  return <TooltipPrimitive.Provider delayDuration={400}>{children}</TooltipPrimitive.Provider>
}

/**
 * 轻量提示。
 *
 * 触发器统一包一层 `inline-flex` span，而不是对子元素 `asChild`：
 * Radix 的 `asChild` 链要求每一环都能转发 props/ref，而我们的 `Dropdown` 是组合组件，
 * 直接嵌套两层 Trigger 会导致下拉点不开。用 span 作触发器后，children 可以是
 * `Button`，也可以是整个 `Dropdown`——两种用法都只命中同一个 hover/focus 目标。
 */
export function Tooltip(props: {
  label: string
  children: ReactNode
  side?: 'top' | 'right' | 'bottom' | 'left'
  delay?: number
}) {
  if (props.label.length === 0) return <>{props.children}</>
  return (
    <TooltipPrimitive.Root delayDuration={props.delay ?? 400}>
      <TooltipPrimitive.Trigger asChild>
        <span className="inline-flex shrink-0">{props.children}</span>
      </TooltipPrimitive.Trigger>
      <TooltipPrimitive.Portal>
        <TooltipPrimitive.Content
          side={props.side ?? 'bottom'}
          sideOffset={6}
          className="z-modal max-w-64 rounded-md border border-line bg-elevated px-3 py-2 text-caption text-fg shadow-lg"
        >
          {props.label}
        </TooltipPrimitive.Content>
      </TooltipPrimitive.Portal>
    </TooltipPrimitive.Root>
  )
}