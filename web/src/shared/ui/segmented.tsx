import { useState } from 'react'
import type { ReactNode, Ref } from 'react'
import { cn } from './cn'

/**
 * 分段控制器：无对应 Radix 原语，用一组 `aria-pressed` 按钮自建；不引入额外运行时。
 *
 * 外观对齐老项目 antd Segmented 覆盖层：
 * 容器 trackBg 前景 3.5%（dark 5.5%）、padding 2、radius 8（rounded-md）；
 * 选中块 bg 前景 9%（selectedBg）、前景主色；item 高 32（容器 36 − 上下 2）且圆角与轨道同心：8 − 2 = 6。
 * （老 canvas-node-toolbar / canvas-image-settings 处另有 rounded-full 覆盖，由调用方 className 处理。）
 */
export interface SegmentedOption<T extends string = string> {
  value: T
  label: ReactNode
  disabled?: boolean
}

export interface SegmentedProps<T extends string = string> {
  options: readonly SegmentedOption<T>[]
  /** 受控值；传了就以它为准。 */
  value?: T
  /** 非受控初始值。 */
  defaultValue?: T
  onValueChange?: (value: T) => void
  className?: string
  /** `pill` matches legacy drama status filters (round track, surface selected pill). */
  appearance?: 'default' | 'pill'
  'aria-label'?: string
  /** React 19 ref 作为普通 prop。 */
  ref?: Ref<HTMLDivElement>
}

export function Segmented<T extends string = string>({
  options,
  value,
  defaultValue,
  onValueChange,
  className,
  appearance = 'default',
  ref,
  ...rest
}: SegmentedProps<T>) {
  const [inner, setInner] = useState<T | undefined>(defaultValue)
  const active = value !== undefined ? value : inner

  return (
    <div
      ref={ref}
      role="group"
      className={cn(
        'inline-flex items-center',
        appearance === 'pill'
          ? 'h-auto gap-0.5 rounded-full bg-sunken p-1'
          : 'h-9 gap-0 rounded-md bg-control-track p-0.5',
        className,
      )}
      {...rest}
    >
      {options.map((option) => {
        const selected = option.value === active
        return (
          <button
            key={option.value}
            type="button"
            aria-pressed={selected}
            data-selected={selected ? 'true' : undefined}
            disabled={option.disabled}
            onClick={() => {
              if (option.disabled || selected) return
              if (value === undefined) setInner(option.value)
              onValueChange?.(option.value)
            }}
            className={cn(
              'inline-flex select-none items-center justify-center whitespace-nowrap text-ui text-muted',
              'transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
              appearance === 'pill'
                ? 'h-8 rounded-full px-3 font-medium hover:text-fg data-[selected=true]:bg-surface data-[selected=true]:text-fg data-[selected=true]:shadow-xs data-[selected=true]:ring-1 data-[selected=true]:ring-line'
                : 'h-full rounded-[6px] px-3 hover:bg-control-selected-bg hover:text-control-selected-fg active:bg-control-selected-active data-[selected=true]:bg-control-selected-bg data-[selected=true]:text-control-selected-fg data-[selected=true]:hover:bg-control-selected-hover',
              'disabled:cursor-not-allowed disabled:bg-transparent disabled:text-muted disabled:hover:bg-transparent disabled:hover:text-muted',
            )}
          >
            {option.label}
          </button>
        )
      })}
    </div>
  )
}
