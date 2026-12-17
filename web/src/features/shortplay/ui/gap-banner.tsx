import { Info } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n/index'

/** 后端缺口提示条：展示接入状态与缺口编号（文案归 messages）。 */
export interface GapBannerProps {
  noticeKey: MessageKey
}

export function GapBanner({ noticeKey }: GapBannerProps) {
  const t = useT()
  return (
    <div className="flex items-start gap-2 rounded-lg border border-line-subtle bg-surface p-3">
      <Info className="mt-0.5 size-4 shrink-0 text-muted" aria-hidden />
      <p className="text-caption leading-[var(--lh-body)] text-muted">{t(noticeKey)}</p>
    </div>
  )
}
