import * as PopoverPrimitive from '@radix-ui/react-popover'
import { Check, ChevronDown, ChevronLeft, ChevronRight } from 'lucide-react'
import {
  useRef,
  useState,
  type CSSProperties,
  type JSX,
  type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent,
} from 'react'
import { useT } from '@/i18n/react'
import {
  reasoningOptionsForModel,
  type ModelReasoningCapability,
  type ReasoningLevel,
  type ReasoningLevelOption,
} from '@/lib/reasoning-levels'
import { cn } from './cn'

export interface ModelReasoningPickerOption {
  id: string
  label: string
  reasoning?: ModelReasoningCapability
}

export interface ModelReasoningPickerProps {
  models: readonly ModelReasoningPickerOption[]
  modelId: string | undefined
  reasoningLevel: string
  onModelChange: (id: string) => void
  onReasoningChange: (level: ReasoningLevel) => void
  showModelPicker?: boolean
  showReasoning?: boolean
  disabled?: boolean
  modelPlaceholder: string
  modelUnavailableLabel: string
  modelAriaLabel: string
  reasoningAriaLabel: string
  side?: 'top' | 'bottom'
  align?: 'start' | 'center' | 'end'
}

type PickerView = 'models' | 'reasoning'

interface SparkleSpec {
  left: string
  top: string
  size: number
  delay: string
  duration: string
}

/** 固定星尘粒子分布（纯 CSS 闪烁，避免渲染随机抖动）。 */
const SPARKLES: readonly SparkleSpec[] = [
  { left: '8%', top: '30%', size: 2, delay: '0s', duration: '2.1s' },
  { left: '16%', top: '68%', size: 2, delay: '0.6s', duration: '2.6s' },
  { left: '25%', top: '34%', size: 2, delay: '1.1s', duration: '2.3s' },
  { left: '34%', top: '72%', size: 2.5, delay: '0.3s', duration: '2.8s' },
  { left: '44%', top: '28%', size: 2, delay: '1.4s', duration: '2.0s' },
  { left: '54%', top: '62%', size: 2, delay: '0.8s', duration: '2.5s' },
  { left: '64%', top: '30%', size: 2, delay: '0.2s', duration: '2.2s' },
  { left: '74%', top: '68%', size: 2.5, delay: '1.6s', duration: '2.7s' },
  { left: '84%', top: '36%', size: 2, delay: '0.9s', duration: '2.4s' },
]

/** 紧凑轨道高度与拇指直径基准（px）：28px 高轨道 + 24px 拇指，左右各留 2px 呼吸缝。 */
const TRACK_HEIGHT = 28
const THUMB_HALF = TRACK_HEIGHT / 2

function clamp01(value: number): number {
  if (value <= 0) return 0
  if (value >= 1) return 1
  return value
}

function highestReasoningLabel(
  options: readonly ReasoningLevelOption[],
): ReasoningLevelOption | null {
  if (options.length <= 1) return null
  return options[options.length - 1] ?? null
}

/**
 * 合并版模型与推理强度选择器（单个触发按钮 + 紧凑气泡）。
 * 风格对齐全站 `bg-raised` + `border-line` + `rounded-2xl` 浮层体系；
 * 仅渲染模型真实声明的 Pi 规范档位，支持点击、拖拽与键盘微调。
 */
export function ModelReasoningPicker(props: ModelReasoningPickerProps): JSX.Element {
  const t = useT()
  const [open, setOpen] = useState(false)
  const [view, setView] = useState<PickerView>('reasoning')
  const [dragRatio, setDragRatio] = useState<number | null>(null)
  const trackRef = useRef<HTMLDivElement>(null)
  const pointerActiveRef = useRef(false)
  const lastDragIndexRef = useRef<number>(-1)

  const showModel = props.showModelPicker !== false
  const showReasoning = props.showReasoning !== false
  const hasModels = props.models.length > 0
  const selectedModel = props.models.find((item) => item.id === props.modelId)
  const reasoningOptions = reasoningOptionsForModel(selectedModel?.reasoning)
  const supportsSlider = reasoningOptions.length >= 2
  const maxIndex = Math.max(0, reasoningOptions.length - 1)
  const foundIndex = reasoningOptions.findIndex((item) => item.value === props.reasoningLevel)
  const activeIndex = foundIndex >= 0 ? foundIndex : 0
  const activeOption = reasoningOptions[activeIndex] ?? reasoningOptions[0]
  const isMaxActive =
    supportsSlider &&
    activeOption !== undefined &&
    (activeOption.value === 'max' ||
      (activeOption.value === 'xhigh' && activeIndex === maxIndex))
  const isOff = !activeOption || activeOption.value === 'off'
  const visualRatio =
    dragRatio !== null ? dragRatio : maxIndex > 0 ? activeIndex / maxIndex : 0
  const isDragging = dragRatio !== null

  const pickIndex = (index: number) => {
    const clamped = Math.max(0, Math.min(maxIndex, index))
    const target = reasoningOptions[clamped]
    if (!target || target.value === props.reasoningLevel) return
    props.onReasoningChange(target.value)
  }

  const ratioFromClientX = (clientX: number): number => {
    const el = trackRef.current
    if (!el) return 0
    const rect = el.getBoundingClientRect()
    const usable = Math.max(1, rect.width - TRACK_HEIGHT)
    return clamp01((clientX - rect.left - THUMB_HALF) / usable)
  }

  const onTrackPointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (!supportsSlider || event.button !== 0) return
    event.preventDefault()
    pointerActiveRef.current = true
    event.currentTarget.focus()
    if (typeof event.currentTarget.setPointerCapture === 'function') {
      try {
        event.currentTarget.setPointerCapture(event.pointerId)
      } catch {
        // 某些合成事件环境不支持 capture，忽略后仍可响应点击。
      }
    }
    const nextRatio = ratioFromClientX(event.clientX)
    const nextIdx = Math.round(nextRatio * maxIndex)
    lastDragIndexRef.current = nextIdx
    setDragRatio(nextRatio)
    pickIndex(nextIdx)
  }

  const onTrackPointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (!pointerActiveRef.current || !supportsSlider) return
    const nextRatio = ratioFromClientX(event.clientX)
    setDragRatio(nextRatio)
    const nextIdx = Math.round(nextRatio * maxIndex)
    if (nextIdx !== lastDragIndexRef.current) {
      lastDragIndexRef.current = nextIdx
      pickIndex(nextIdx)
    }
  }

  const finishDrag = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (!pointerActiveRef.current) return
    pointerActiveRef.current = false
    lastDragIndexRef.current = -1
    if (typeof event.currentTarget.releasePointerCapture === 'function') {
      try {
        event.currentTarget.releasePointerCapture(event.pointerId)
      } catch {
        // 忽略未捕获时的释放。
      }
    }
    setDragRatio(null)
  }

  const onSliderKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (!supportsSlider) return
    if (event.key === 'ArrowRight' || event.key === 'ArrowUp') {
      event.preventDefault()
      pickIndex(activeIndex + 1)
    } else if (event.key === 'ArrowLeft' || event.key === 'ArrowDown') {
      event.preventDefault()
      pickIndex(activeIndex - 1)
    } else if (event.key === 'Home') {
      event.preventDefault()
      pickIndex(0)
    } else if (event.key === 'End') {
      event.preventDefault()
      pickIndex(maxIndex)
    }
  }

  const activeLabel = activeOption ? t(activeOption.labelKey) : t('app.reasoning.off')
  const modelButtonText =
    selectedModel?.label ?? (hasModels ? props.modelPlaceholder : props.modelUnavailableLabel)
  const triggerDisabled = props.disabled || (showModel && !hasModels)
  const triggerAriaLabel =
    showModel && showReasoning
      ? `${props.modelAriaLabel} / ${props.reasoningAriaLabel}`
      : showModel
        ? props.modelAriaLabel
        : props.reasoningAriaLabel

  const handleOpenChange = (next: boolean) => {
    if (next) {
      setView(showReasoning && (supportsSlider || !showModel) ? 'reasoning' : 'models')
    } else {
      pointerActiveRef.current = false
      setDragRatio(null)
    }
    setOpen(next)
  }

  const effectiveView: PickerView =
    !showReasoning ? 'models' : !showModel ? 'reasoning' : view

  return (
    <PopoverPrimitive.Root open={open} onOpenChange={handleOpenChange}>
      <PopoverPrimitive.Trigger asChild>
        <button
          type="button"
          disabled={triggerDisabled}
          aria-label={triggerAriaLabel}
          aria-haspopup="dialog"
          aria-expanded={open}
          className="inline-flex h-7 min-w-0 max-w-72 flex-none items-center gap-1.5 rounded-full border-0 bg-transparent px-2 text-caption font-medium text-fg transition-colors duration-[var(--motion-dur-fast)] ease-out hover:bg-control-surface-hover data-[state=open]:bg-control-surface-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--bc-focus)] disabled:cursor-not-allowed disabled:text-faint disabled:hover:bg-transparent"
        >
          {showModel ? <span className="min-w-0 truncate">{modelButtonText}</span> : null}
          {showModel && showReasoning && hasModels ? (
            <span className="text-faint" aria-hidden="true">
              ·
            </span>
          ) : null}
          {showReasoning && (hasModels || !showModel) ? (
            <span
              className={cn(
                'shrink-0 whitespace-nowrap text-label font-normal',
                isMaxActive
                  ? 'bc-reasoning-label-max font-semibold'
                  : !isOff
                    ? 'bc-reasoning-label-accent font-medium'
                    : 'text-muted',
              )}
            >
              {activeLabel}
            </span>
          ) : null}
          <ChevronDown
            className={cn(
              'size-3.5 shrink-0 text-muted transition-transform duration-[var(--motion-dur-fast)] ease-out',
              open && 'rotate-180',
            )}
            aria-hidden="true"
          />
        </button>
      </PopoverPrimitive.Trigger>

      <PopoverPrimitive.Portal>
        <PopoverPrimitive.Content
          side={props.side ?? 'top'}
          align={props.align ?? 'start'}
          sideOffset={8}
          collisionPadding={12}
          aria-label={effectiveView === 'models' ? props.modelAriaLabel : props.reasoningAriaLabel}
          className="bc-reasoning-popover z-modal w-[236px] max-w-[calc(100vw-24px)] overflow-hidden p-3 text-ui text-fg outline-none"
        >
          {effectiveView === 'reasoning' ? (
            <div key="reasoning" className="bc-reasoning-view-in flex flex-col gap-2.5">
              <div className="flex flex-col items-center justify-center text-center">
                <span
                  key={activeOption?.value ?? 'off'}
                  className={cn(
                    'bc-reasoning-label-pop text-heading font-semibold leading-tight tracking-[-0.02em]',
                    isMaxActive
                      ? 'bc-reasoning-label-max'
                      : isOff
                        ? 'text-fg'
                        : 'bc-reasoning-label-accent',
                  )}
                >
                  {activeLabel}
                </span>

                <button
                  type="button"
                  disabled={!showModel || !hasModels}
                  onClick={() => setView('models')}
                  className="mt-0.5 inline-flex max-w-full items-center gap-0.5 rounded-md border-0 bg-transparent px-1.5 py-0.5 text-label text-muted transition-colors duration-[var(--motion-dur-fast)] ease-out hover:bg-control-surface-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--bc-focus)] disabled:cursor-default disabled:hover:bg-transparent disabled:hover:text-muted"
                >
                  <span className="truncate">{modelButtonText}</span>
                  {showModel && hasModels ? (
                    <ChevronRight className="size-3 shrink-0" aria-hidden="true" />
                  ) : null}
                </button>
              </div>

              {isMaxActive ? (
                <p className="bc-reasoning-hint-in -mt-1 text-center text-label text-muted">
                  {t('app.reasoning.higherUsageHint')}
                </p>
              ) : null}

              {supportsSlider ? (
                <div
                  ref={trackRef}
                  role="slider"
                  tabIndex={0}
                  aria-label={props.reasoningAriaLabel}
                  aria-valuemin={0}
                  aria-valuemax={maxIndex}
                  aria-valuenow={activeIndex}
                  aria-valuetext={activeLabel}
                  onPointerDown={onTrackPointerDown}
                  onPointerMove={onTrackPointerMove}
                  onPointerUp={finishDrag}
                  onPointerCancel={finishDrag}
                  onLostPointerCapture={finishDrag}
                  onKeyDown={onSliderKeyDown}
                  className="bc-reasoning-track relative h-7 w-full cursor-pointer touch-none select-none rounded-full outline-none focus-visible:ring-1 focus-visible:ring-[var(--bc-line-strong)]"
                >
                  <div
                    data-dragging={isDragging ? 'true' : undefined}
                    className={cn(
                      'bc-reasoning-fill absolute inset-y-0 left-0 overflow-hidden rounded-full',
                      isMaxActive && 'bc-reasoning-fill-max',
                      visualRatio <= 0.001 && 'opacity-0',
                    )}
                    style={{
                      width: `calc(${TRACK_HEIGHT}px + (100% - ${TRACK_HEIGHT}px) * ${visualRatio})`,
                    }}
                  >
                    {isMaxActive ? (
                      <div className="pointer-events-none absolute inset-0" aria-hidden="true">
                        {SPARKLES.map((sparkle, idx) => (
                          <span
                            key={idx}
                            className="bc-reasoning-sparkle absolute rounded-full"
                            style={
                              {
                                left: sparkle.left,
                                top: sparkle.top,
                                width: sparkle.size,
                                height: sparkle.size,
                                '--sparkle-delay': sparkle.delay,
                                '--sparkle-dur': sparkle.duration,
                              } as CSSProperties
                            }
                          />
                        ))}
                      </div>
                    ) : null}
                  </div>

                  <div className="pointer-events-none absolute inset-0" aria-hidden="true">
                    {reasoningOptions.map((option, idx) => {
                      const pos = maxIndex > 0 ? idx / maxIndex : 0
                      const active = idx < activeIndex
                      return (
                        <span
                          key={option.value}
                          data-active={active ? 'true' : undefined}
                          className="bc-reasoning-dot absolute top-1/2 size-1 -translate-x-1/2 -translate-y-1/2 rounded-full"
                          style={{
                            left: `calc(${THUMB_HALF}px + (100% - ${TRACK_HEIGHT}px) * ${pos})`,
                            opacity: idx === activeIndex ? 0 : undefined,
                          }}
                        />
                      )
                    })}
                  </div>

                  <span
                    aria-hidden="true"
                    data-dragging={isDragging ? 'true' : undefined}
                    className="bc-reasoning-thumb pointer-events-none absolute top-1/2 size-6 -translate-x-1/2 -translate-y-1/2 rounded-full"
                    style={{
                      left: `calc(${THUMB_HALF}px + (100% - ${TRACK_HEIGHT}px) * ${visualRatio})`,
                    }}
                  />
                </div>
              ) : (
                <p className="rounded-lg bg-control-surface px-2.5 py-1.5 text-center text-label text-muted">
                  {t('app.reasoning.unsupported')}
                </p>
              )}
            </div>
          ) : (
            <div key="models" className="bc-reasoning-view-in flex flex-col gap-1.5">
              <div className="relative flex h-6 items-center justify-center px-6">
                {showReasoning && supportsSlider ? (
                  <button
                    type="button"
                    aria-label={t('app.reasoning.backToReasoning')}
                    title={t('app.reasoning.backToReasoning')}
                    onClick={() => setView('reasoning')}
                    className="absolute left-0 grid size-6 place-items-center rounded-md border-0 bg-transparent p-0 text-muted transition-colors duration-[var(--motion-dur-fast)] ease-out hover:bg-control-surface-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--bc-focus)]"
                  >
                    <ChevronLeft className="size-3.5" aria-hidden="true" />
                  </button>
                ) : null}
                <span className="text-caption font-medium text-fg">
                  {t('app.reasoning.selectModel')}
                </span>
              </div>

              <div
                role="listbox"
                aria-label={props.modelAriaLabel}
                className="thin-scrollbar flex max-h-56 flex-col gap-0.5 overflow-y-auto"
              >
                {props.models.map((model) => {
                  const selected = model.id === props.modelId
                  const modelTop = highestReasoningLabel(reasoningOptionsForModel(model.reasoning))
                  return (
                    <button
                      key={model.id}
                      type="button"
                      role="option"
                      aria-selected={selected}
                      onClick={() => {
                        props.onModelChange(model.id)
                        const nextSupports = reasoningOptionsForModel(model.reasoning).length >= 2
                        if (showReasoning && nextSupports) setView('reasoning')
                        else setOpen(false)
                      }}
                      className={cn(
                        'flex w-full min-w-0 items-center gap-1.5 rounded-lg border-0 px-2 py-1.5 text-left text-caption transition-colors duration-[var(--motion-dur-fast)] ease-out focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-[var(--bc-focus)]',
                        selected
                          ? 'bg-control-selected-bg font-medium text-fg'
                          : 'bg-transparent text-muted hover:bg-control-surface-hover hover:text-fg',
                      )}
                    >
                      <span className="min-w-0 flex-1 truncate">{model.label}</span>
                      {modelTop ? (
                        <span className="shrink-0 text-label text-faint">
                          {t(modelTop.labelKey)}
                        </span>
                      ) : null}
                      {selected ? (
                        <Check className="size-3.5 shrink-0 text-fg" aria-hidden="true" />
                      ) : (
                        <span className="size-3.5 shrink-0" aria-hidden="true" />
                      )}
                    </button>
                  )
                })}
              </div>
            </div>
          )}
        </PopoverPrimitive.Content>
      </PopoverPrimitive.Portal>
    </PopoverPrimitive.Root>
  )
}
