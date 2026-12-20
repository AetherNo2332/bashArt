import type { ReactElement } from 'react'
import { cn } from '@/shared/ui/cn'
import { ratioIconBox } from '../model/ratio-display'

/**
 * 比例选择器：把声明里的 `a:b` 枚举值画成「等比矩形图标 + 比例文案」的按钮网格
 * （对齐老 `ImageSizePicker` 的 `.image-size-ratios`：auto-fit 最小 62px、选中描边）。
 *
 * 纯呈现件：候选来自 `field.values`，当前值 / 变更由调用方接线；不判断字段名。
 */
export function RatioPicker(props: {
  value: string | undefined
  options: readonly string[]
  ariaLabel: string
  onValueChange: (value: string) => void
}): ReactElement {
  return (
    <div
      role="group"
      aria-label={props.ariaLabel}
      className="grid grid-cols-[repeat(auto-fit,minmax(62px,1fr))] gap-2"
    >
      {props.options.map((option) => {
        const selected = option === props.value
        const box = ratioIconBox(option)
        return (
          <button
            key={option}
            type="button"
            data-ratio-option={option}
            aria-pressed={selected}
            title={option}
            onClick={() => {
              if (!selected) props.onValueChange(option)
            }}
            className={cn(
              'flex min-h-[62px] min-w-0 cursor-pointer flex-col items-center justify-center gap-2 rounded-md bg-control-surface px-2 py-2 text-label text-fg transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
              'hover:bg-control-surface-hover active:bg-control-surface-active',
              'aria-pressed:bg-control-selected-bg aria-pressed:text-control-selected-fg aria-pressed:shadow-[inset_0_0_0_1px_var(--bc-control-selected-border)]',
              'disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted',
            )}
          >
            {box ? (
              <span
                aria-hidden
                className="block rounded-[4px] border border-current opacity-60"
                style={{ width: box.width, height: box.height }}
              />
            ) : null}
            <span className="break-words">{option}</span>
          </button>
        )
      })}
    </div>
  )
}