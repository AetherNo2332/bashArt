import type { ReactNode } from 'react'
import { ArrowLeft } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'

/**
 * 次级视图（历史 / 设置 / 轨迹）统一头部：返回箭头 + 标题 / 副标题 + 右侧槽位。
 * 尺寸对齐老 `.agent-panel-header`：min-height 60px，padding 12/16/8/20。
 */

export interface AgentViewHeaderProps {
  titleKey: string
  subtitleKey?: string
  onBack: () => void
  trailing?: ReactNode
}

export function AgentViewHeader({ titleKey, subtitleKey, onBack, trailing }: AgentViewHeaderProps) {
  const t = useT()

  return (
    <div className="flex h-14 shrink-0 items-center gap-2 border-b border-line-subtle px-4">
      <Button variant="ghost" size="icon-sm" className="rounded-full" onClick={onBack} aria-label={t('agent.header.back')}>
        <ArrowLeft className="size-4" />
      </Button>
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="truncate text-heading font-semibold tracking-[-0.02em] text-fg">{t(titleKey as MessageKey)}</span>
        {subtitleKey ? <span className="truncate text-label text-muted">{t(subtitleKey as MessageKey)}</span> : null}
      </div>
      {trailing}
    </div>
  )
}
