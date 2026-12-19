import { X } from 'lucide-react'
import type { ReactNode, Ref } from 'react'
import { cn } from './cn'

/**
 * 标签：对齐老项目 Tag 覆盖层——预设色 border 前景 18% / bg 前景 7% / fg 前景 76%；
 * 筛选 Tag radius 8（--r-md）、padding 4px 8px、字号 14（--fs-body）。
 * 预设语义色直接复用现有 success/warning/danger/info soft token。
 */
export type TagTone = 'default' | 'success' | 'warning' | 'danger' | 'info'
export type TagVariant = 'default' | 'filter'

export interface TagProps {
  children?: ReactNode
  tone?: TagTone
  variant?: TagVariant
  closable?: boolean
  onClose?: () => void
  closeLabel?: string
  className?: string
  /** React 19 ref 作为普通 prop。 */
  ref?: Ref<HTMLSpanElement>
}

const TONES: Record<TagTone, string> = {
  default: 'border-tag-border bg-tag-bg text-tag-fg',
  success: 'border-success-soft bg-success-soft text-success',
  warning: 'border-warning-soft bg-warning-soft text-warning',
  danger: 'border-danger-soft bg-danger-soft text-danger',
  info: 'border-info-soft bg-info-soft text-info',
}

export function Tag({
  children,
  tone = 'default',
  variant = 'default',
  closable = false,
  onClose,
  closeLabel,
  className,
  ref,
}: TagProps) {
  return (
    <span
      ref={ref}
      className={cn(
        'inline-flex select-none items-center gap-1 whitespace-nowrap rounded-md border',
        variant === 'filter' ? 'px-2 py-1 text-body hover:bg-line-subtle' : 'px-2 py-0.5 text-caption',
        TONES[tone],
        className,
      )}
    >
      {children}
      {closable ? (
        <button
          type="button"
          aria-label={closeLabel}
          onClick={onClose}
          className="inline-flex items-center justify-center rounded-xs text-tag-fg transition-colors duration-[var(--motion-dur-fast)] hover:bg-line-subtle [&_svg]:size-3"
        >
          <X />
        </button>
      ) : null}
    </span>
  )
}
