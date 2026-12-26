import { AlertTriangle, CheckCircle2, Info, ShieldAlert, X } from 'lucide-react'
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { cn } from './cn'

/**
 * 全局 Toast 语义等级与提示栈（单一真源）：
 * - 颜色只走 `--bc-*` 语义 token（左侧 2px 色条 + 图标语义色 + 柔和细边），不写色值字面量；
 * - Provider 在 `app/providers/app-providers.tsx` 全局挂载一次，任何域经 `useToast()` 触发；
 * - 文案与 `closeLabel` 由调用方传入（从各自 i18n 读取），本层不内嵌任何硬编码文案。
 */
export type ToastTone = 'info' | 'warning' | 'danger' | 'success'

export interface ToastOptions {
  /** 指定 id 时同 id 会原地更新而不重复堆积。 */
  id?: string
  tone?: ToastTone
  title: string
  description?: string
  actionLabel?: string
  onAction?: () => void
  /** 关闭按钮无障碍标签；不传或为空时不渲染关闭按钮。 */
  closeLabel?: string
  /** 自动消失毫秒数；缺省或 `null` 为常驻直至手动关闭 / 主动 dismiss。 */
  durationMs?: number | null
  /** 用户点击关闭按钮或自动消失时触发。 */
  onDismiss?: () => void
}

export interface ToastItem extends Omit<ToastOptions, 'id' | 'tone'> {
  id: string
  tone: ToastTone
}

const TONE_BORDER: Record<ToastTone, string> = {
  info: 'border-info-soft border-l-info',
  warning: 'border-warning-soft border-l-warning',
  danger: 'border-danger-soft border-l-danger',
  success: 'border-success-soft border-l-success',
}

const TONE_ICON_COLOR: Record<ToastTone, string> = {
  info: 'text-info',
  warning: 'text-warning',
  danger: 'text-danger',
  success: 'text-success',
}

const TONE_ICONS: Record<ToastTone, typeof Info> = {
  info: Info,
  warning: AlertTriangle,
  danger: ShieldAlert,
  success: CheckCircle2,
}

export interface ToastCardProps {
  item: ToastItem
  defaultCloseLabel?: string
  onDismiss?: (id: string) => void
}

/** 单条 Toast 卡片：深色浮层底 + 左侧语义色条，清晰区分提示等级。 */
export function ToastCard({ item, defaultCloseLabel, onDismiss }: ToastCardProps) {
  const Icon = TONE_ICONS[item.tone]
  const closeLabel = item.closeLabel ?? defaultCloseLabel

  return (
    <div
      data-toast-id={item.id}
      data-tone={item.tone}
      role={item.tone === 'danger' ? 'alert' : 'status'}
      className={cn(
        'pointer-events-auto flex items-start gap-2.5 rounded-xl border border-l-2 bg-raised px-3.5 py-3 shadow-lg animate-in fade-in slide-in-from-bottom-2 duration-200',
        TONE_BORDER[item.tone],
      )}
    >
      <Icon className={cn('mt-0.5 size-4 shrink-0', TONE_ICON_COLOR[item.tone])} />
      <div className="min-w-0 flex-1 text-left">
        <p className="text-caption font-medium leading-[var(--lh-heading)] text-fg">
          {item.title}
        </p>
        {item.description ? (
          <p className="mt-0.5 text-caption leading-[var(--lh-body)] text-muted">
            {item.description}
          </p>
        ) : null}
        {item.actionLabel ? (
          <button
            type="button"
            onClick={item.onAction}
            className={cn(
              'mt-1.5 inline-flex items-center text-caption font-medium underline underline-offset-2 hover:opacity-80',
              TONE_ICON_COLOR[item.tone],
            )}
          >
            {item.actionLabel}
          </button>
        ) : null}
      </div>
      {closeLabel && onDismiss ? (
        <button
          type="button"
          aria-label={closeLabel}
          onClick={() => onDismiss(item.id)}
          className="-mr-1 -mt-0.5 inline-flex size-6 shrink-0 items-center justify-center rounded-md text-faint transition-colors hover:bg-line-subtle hover:text-fg"
        >
          <X className="size-3.5" />
        </button>
      ) : null}
    </div>
  )
}

export interface ToastStackProps {
  items: ToastItem[]
  defaultCloseLabel?: string
  onDismiss: (id: string) => void
  className?: string
}

/** 右下角悬浮 Toast 栈（`z-toast` 高于弹窗层，卡片自身恢复 `pointer-events-auto`）。 */
export function ToastStack({ items, defaultCloseLabel, onDismiss, className }: ToastStackProps) {
  if (items.length === 0) return null

  return (
    <div
      aria-live="polite"
      className={cn(
        'pointer-events-none fixed bottom-5 right-5 z-toast flex w-[min(360px,calc(100vw-2.5rem))] flex-col gap-2.5',
        className,
      )}
    >
      {items.map((item) => (
        <ToastCard
          key={item.id}
          item={item}
          defaultCloseLabel={defaultCloseLabel}
          onDismiss={onDismiss}
        />
      ))}
    </div>
  )
}

export interface ToastController {
  show: (options: ToastOptions) => string
  dismiss: (id: string) => void
  clear: () => void
}

const ToastContext = createContext<ToastController | null>(null)

export interface ToastProviderProps {
  children: ReactNode
  /** 默认关闭按钮无障碍标签，避免在 shared/ui 内硬编码文案。 */
  defaultCloseLabel?: string
}

export function ToastProvider({ children, defaultCloseLabel }: ToastProviderProps) {
  const [items, setItems] = useState<ToastItem[]>([])
  const itemsRef = useRef<ToastItem[]>([])
  const timersRef = useRef<Map<string, ReturnType<typeof setTimeout>>>(new Map())
  const seqRef = useRef(0)

  itemsRef.current = items

  const clearTimer = useCallback((id: string) => {
    const timer = timersRef.current.get(id)
    if (timer !== undefined) {
      clearTimeout(timer)
      timersRef.current.delete(id)
    }
  }, [])

  const remove = useCallback(
    (id: string, notify: boolean) => {
      clearTimer(id)
      const target = itemsRef.current.find((item) => item.id === id)
      setItems((prev) => prev.filter((item) => item.id !== id))
      if (notify) target?.onDismiss?.()
    },
    [clearTimer],
  )

  const dismiss = useCallback((id: string) => remove(id, false), [remove])
  const userDismiss = useCallback((id: string) => remove(id, true), [remove])

  const clear = useCallback(() => {
    for (const timer of timersRef.current.values()) clearTimeout(timer)
    timersRef.current.clear()
    setItems([])
  }, [])

  const show = useCallback(
    (options: ToastOptions): string => {
      const id = options.id ?? `toast-${++seqRef.current}`
      const next: ToastItem = { ...options, id, tone: options.tone ?? 'info' }
      setItems((prev) => {
        const index = prev.findIndex((item) => item.id === id)
        if (index === -1) return [...prev, next]
        const copy = prev.slice()
        copy[index] = next
        return copy
      })
      clearTimer(id)
      if (options.durationMs && options.durationMs > 0) {
        const timer = setTimeout(() => remove(id, true), options.durationMs)
        timersRef.current.set(id, timer)
      }
      return id
    },
    [clearTimer, remove],
  )

  useEffect(() => {
    const timers = timersRef.current
    return () => {
      for (const timer of timers.values()) clearTimeout(timer)
      timers.clear()
    }
  }, [])

  const controller = useMemo<ToastController>(
    () => ({ show, dismiss, clear }),
    [show, dismiss, clear],
  )

  return (
    <ToastContext.Provider value={controller}>
      {children}
      <ToastStack items={items} defaultCloseLabel={defaultCloseLabel} onDismiss={userDismiss} />
    </ToastContext.Provider>
  )
}

export function useToast(): ToastController {
  const ctx = useContext(ToastContext)
  if (!ctx) throw new Error('useToast must be used inside ToastProvider')
  return ctx
}
