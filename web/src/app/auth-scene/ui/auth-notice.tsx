import { AlertTriangle, CheckCircle2, Info, ShieldAlert } from 'lucide-react'
import type { AuthNoticeTone } from '../model/types'
import { cn } from '@/shared/ui/cn'

const TONE_CLASSES: Record<AuthNoticeTone, string> = {
  info: 'border-line text-muted',
  warning: 'border-warning-soft bg-warning-soft text-warning',
  danger: 'border-danger-soft bg-danger-soft text-danger',
  success: 'border-success-soft bg-success-soft text-success',
}

const TONE_ICONS: Record<AuthNoticeTone, typeof Info> = {
  info: Info,
  warning: AlertTriangle,
  danger: ShieldAlert,
  success: CheckCircle2,
}

export interface AuthNoticeProps {
  tone: AuthNoticeTone
  title: string
  description?: string
  actionLabel?: string
  onAction?: () => void
}

/**
 * 场景通知：克制的细线提示条，四种语气统一 `data-tone` + `role` 语义。
 */
export function AuthNotice({ tone, title, description, actionLabel, onAction }: AuthNoticeProps) {
  const Icon = TONE_ICONS[tone]
  return (
    <div
      data-tone={tone}
      role={tone === 'danger' ? 'alert' : 'status'}
      className={cn(
        'flex items-start gap-2.5 rounded-lg border px-3 py-2.5 text-left',
        TONE_CLASSES[tone],
      )}
    >
      <Icon className="mt-0.5 size-3.5 shrink-0" />
      <div className="min-w-0 flex-1">
        <p className="text-caption font-medium leading-[var(--lh-heading)]">{title}</p>
        {description ? (
          <p className="mt-0.5 text-caption leading-[var(--lh-body)] opacity-85">{description}</p>
        ) : null}
        {actionLabel ? (
          <button
            type="button"
            onClick={onAction}
            className="mt-1.5 inline-flex items-center text-caption font-medium underline underline-offset-2 hover:opacity-80"
          >
            {actionLabel}
          </button>
        ) : null}
      </div>
    </div>
  )
}
