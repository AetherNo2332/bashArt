import { AlertTriangle, CheckCircle2, Info, ShieldAlert } from 'lucide-react'
import type { AuthNoticeTone } from '../model/types'
import { cn } from '@/shared/ui/cn'

const TONE_CLASSES: Record<AuthNoticeTone, string> = {
  info: 'border-info-soft bg-info-soft text-info',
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
 * 场景通知：四种语气（首用户 / 补注册 / 配置失败 / 无验证码方式 / 找回邮箱禁用…）。
 * 统一 `data-tone` + `role` 语义；动作按钮可选（如「重新读取」）。
 */
export function AuthNotice({ tone, title, description, actionLabel, onAction }: AuthNoticeProps) {
  const Icon = TONE_ICONS[tone]
  return (
    <div data-tone={tone} role={tone === 'danger' ? 'alert' : 'status'} className={cn('flex gap-2 rounded-md border px-3 py-2', TONE_CLASSES[tone])}>
      <Icon className="mt-0.5 size-4 shrink-0" />
      <div className="min-w-0 flex-1">
        <p className="text-ui font-medium leading-[var(--lh-heading)]">{title}</p>
        {description ? <p className="mt-0.5 text-caption leading-[var(--lh-body)]">{description}</p> : null}
        {actionLabel ? (
          <button
            type="button"
            onClick={onAction}
            className="mt-1 inline-flex items-center text-caption font-medium underline-offset-2 hover:underline"
          >
            {actionLabel}
          </button>
        ) : null}
      </div>
    </div>
  )
}
