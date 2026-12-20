import { useEffect, useState } from 'react'
import type { ChangeEvent, FocusEvent, KeyboardEvent, MouseEvent, ReactElement } from 'react'
import { ChevronDown, ChevronUp } from 'lucide-react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import {
  clampGenerationCount,
  GENERATION_COUNT_MAX,
  GENERATION_COUNT_QUICK,
} from '../model/generation-count'

/**
 * 生成张数选择器（对齐老 `ImageSettingsPanel` 的生成张数：快捷胶囊 1..3 + 自定义步进输入）。
 *
 * 4 列胶囊网格；前 3 格是 1 / 2 / 3 快捷档，第 4 格是 4..max 的自定义步进输入（输入 + 上下箭头）。
 * 纯呈现件：当前值与上限由调用方给，变更走 `onValueChange`；上限收敛统一走 `clampGenerationCount`。
 */
export function CountStepper(props: {
  value: number
  max?: number
  onValueChange: (value: number) => void
}): ReactElement {
  const max = props.max ?? GENERATION_COUNT_MAX
  const value = clampGenerationCount(props.value, max)
  const quickValues = Array.from(
    { length: Math.min(GENERATION_COUNT_QUICK, max) },
    (_, index) => index + 1,
  )

  return (
    <div role="group" className="grid grid-cols-4 gap-2">
      {quickValues.map((quick) => {
        const selected = value === quick
        return (
          <button
            key={quick}
            type="button"
            data-count-quick={quick}
            aria-pressed={selected}
            onClick={() => {
              if (!selected) props.onValueChange(quick)
            }}
            className={cn(
              'h-8 min-w-0 cursor-pointer select-none rounded-full border px-2 text-caption transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
              'border-control-border bg-control-surface font-medium text-muted hover:bg-control-surface-hover hover:text-fg',
              'aria-pressed:border-control-selected-border aria-pressed:bg-control-selected-bg aria-pressed:font-semibold aria-pressed:text-control-selected-fg',
            )}
          >
            {quick}
          </button>
        )
      })}
      {max > quickValues.length ? (
        <CountStepperInput value={value} max={max} onValueChange={props.onValueChange} />
      ) : null}
    </div>
  )
}

function CountStepperInput(props: {
  value: number
  max: number
  onValueChange: (value: number) => void
}): ReactElement {
  const t = useT()
  const { value, max, onValueChange } = props
  const selected = value >= GENERATION_COUNT_QUICK + 1
  const [draft, setDraft] = useState(() => (selected ? String(value) : String(GENERATION_COUNT_QUICK + 1)))

  useEffect(() => {
    if (value >= GENERATION_COUNT_QUICK + 1) setDraft(String(value))
  }, [value])

  const parseDraft = () => parseInt(draft, 10) || GENERATION_COUNT_QUICK + 1
  const baseValue = () => (value >= GENERATION_COUNT_QUICK + 1 ? value : parseDraft())

  const selectThis = () => {
    const next = clampGenerationCount(parseInt(draft, 10) || GENERATION_COUNT_QUICK + 1, max)
    onValueChange(next)
  }

  const step = (delta: number) => {
    const next = clampGenerationCount(baseValue() + delta, max)
    setDraft(String(next))
    onValueChange(next)
  }

  const handleStep = (event: MouseEvent<HTMLButtonElement>, delta: number) => {
    event.stopPropagation()
    step(delta)
  }

  const handleBlur = (event: FocusEvent<HTMLInputElement>) => {
    const next = clampGenerationCount(parseInt(event.target.value, 10) || GENERATION_COUNT_QUICK + 1, max)
    setDraft(String(next))
    onValueChange(next)
  }

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Enter') {
      event.currentTarget.blur()
    } else if (event.key === 'ArrowUp') {
      event.preventDefault()
      step(1)
    } else if (event.key === 'ArrowDown') {
      event.preventDefault()
      step(-1)
    }
  }

  return (
    <div
      className={cn(
        'group relative flex h-8 cursor-pointer select-none items-center overflow-hidden rounded-full border text-caption transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
        selected
          ? 'border-control-selected-border bg-control-selected-bg font-semibold text-control-selected-fg'
          : 'border-control-border bg-control-surface font-medium text-muted hover:bg-control-surface-hover hover:text-fg',
      )}
      onClick={selectThis}
    >
      <input
        type="text"
        inputMode="numeric"
        aria-label={t('canvas.field.count.custom')}
        value={draft}
        onChange={(event: ChangeEvent<HTMLInputElement>) => setDraft(event.target.value)}
        onBlur={handleBlur}
        onKeyDown={handleKeyDown}
        onFocus={(event) => {
          event.currentTarget.select()
          if (value < GENERATION_COUNT_QUICK + 1) selectThis()
        }}
        className="h-full w-full min-w-0 flex-1 border-0 bg-transparent py-0 pl-2 pr-0.5 text-center text-caption font-medium text-fg outline-none!"
      />
      <div className="flex h-full w-4.5 shrink-0 flex-col items-stretch justify-center divide-y divide-control-border border-l border-control-border">
        <button
          type="button"
          tabIndex={-1}
          onClick={(event) => handleStep(event, 1)}
          disabled={selected && value >= max}
          title={t('canvas.field.count.increment')}
          aria-label={t('canvas.field.count.increment')}
          className="flex h-1/2 w-full items-center justify-center text-muted transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:bg-control-surface-hover hover:text-fg disabled:cursor-not-allowed disabled:text-faint disabled:hover:bg-transparent"
        >
          <ChevronUp className="size-2.5" aria-hidden />
        </button>
        <button
          type="button"
          tabIndex={-1}
          onClick={(event) => handleStep(event, -1)}
          disabled={selected && value <= 1}
          title={t('canvas.field.count.decrement')}
          aria-label={t('canvas.field.count.decrement')}
          className="flex h-1/2 w-full items-center justify-center text-muted transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:bg-control-surface-hover hover:text-fg disabled:cursor-not-allowed disabled:text-faint disabled:hover:bg-transparent"
        >
          <ChevronDown className="size-2.5" aria-hidden />
        </button>
      </div>
    </div>
  )
}