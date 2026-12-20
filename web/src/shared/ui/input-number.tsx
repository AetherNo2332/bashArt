import { ChevronDown, ChevronUp } from 'lucide-react'
import { useState } from 'react'
import type { InputHTMLAttributes, Ref } from 'react'
import { cn } from './cn'

/**
 * 数字输入：老项目 InputNumber 的外观与 Input 同族（单层 1px 细线 + 内高光、
 * radius 8、字号 13），右侧补一对原生步进按钮；外壳承担全部边界，内部输入透明无边。
 * 只做输入与步进，不接任何业务状态/服务。
 */
export interface InputNumberProps
  extends Omit<InputHTMLAttributes<HTMLInputElement>, 'value' | 'defaultValue' | 'onChange' | 'type'> {
  value?: number | null
  defaultValue?: number | null
  onChange?: (value: number | null) => void
  min?: number
  max?: number
  step?: number
  precision?: number
  increaseLabel?: string
  decreaseLabel?: string
  /** React 19 ref 作为普通 prop。 */
  ref?: Ref<HTMLInputElement>
}

export function InputNumber({
  value,
  defaultValue,
  onChange,
  min,
  max,
  step = 1,
  precision,
  disabled,
  className,
  ref,
  increaseLabel,
  decreaseLabel,
  ...rest
}: InputNumberProps) {
  const [inner, setInner] = useState<number | null>(defaultValue ?? null)
  const current = value !== undefined ? value : inner

  const clamp = (next: number) => {
    let result = next
    if (min !== undefined) result = Math.max(min, result)
    if (max !== undefined) result = Math.min(max, result)
    return precision === undefined ? result : Number(result.toFixed(precision))
  }
  const commit = (next: number | null) => {
    if (value === undefined) setInner(next)
    onChange?.(next)
  }
  const stepBy = (direction: 1 | -1) => {
    if (disabled) return
    commit(clamp((typeof current === 'number' ? current : 0) + direction * step))
  }

  return (
    <div
      data-disabled={disabled ? 'true' : undefined}
      className={cn(
        'relative inline-flex h-control w-full items-center rounded-md bc-field border bg-control-surface',
        !disabled && 'hover:bg-control-surface-hover focus-within:bg-control-surface-active',
        disabled && 'bg-control-surface-disabled text-muted',
        className,
      )}
    >
      <input
        {...rest}
        ref={ref}
        type="text"
        inputMode="decimal"
        disabled={disabled}
        value={current ?? ''}
        min={min}
        max={max}
        step={step}
        onChange={(event) => {
          const raw = event.target.value
          if (raw.trim() === '') {
            commit(null)
            return
          }
          const parsed = Number(raw)
          if (!Number.isNaN(parsed)) commit(clamp(parsed))
        }}
        className={cn(
          'h-full w-full min-w-0 border-0 bg-transparent pl-3 pr-9 text-ui text-fg outline-none!',
          'placeholder:text-faint disabled:cursor-not-allowed disabled:text-muted',
        )}
      />
      <div className="absolute right-0 top-0 flex h-full w-7 flex-col items-stretch justify-center [&_svg]:size-3.5">
        <button
          type="button"
          tabIndex={-1}
          disabled={disabled}
          aria-label={increaseLabel}
          onClick={() => stepBy(1)}
          className="flex h-1/2 items-center justify-center text-faint hover:bg-line-subtle hover:text-fg disabled:cursor-not-allowed disabled:hover:bg-transparent disabled:hover:text-faint"
        >
          <ChevronUp />
        </button>
        <button
          type="button"
          tabIndex={-1}
          disabled={disabled}
          aria-label={decreaseLabel}
          onClick={() => stepBy(-1)}
          className="flex h-1/2 items-center justify-center text-faint hover:bg-line-subtle hover:text-fg disabled:cursor-not-allowed disabled:hover:bg-transparent disabled:hover:text-faint"
        >
          <ChevronDown />
        </button>
      </div>
    </div>
  )
}
