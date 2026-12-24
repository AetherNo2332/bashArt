import { MessageSquarePlus } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'

export interface AgentHomeHeaderProps {
  onExit: () => void
}

/**
 * 首页整页对话顶部细栏：只提供标题与"新建对话/返回 landing"，
 * 不携带悬浮面板的拖拽 / 停靠 / 设置 / 历史 / 轨迹等 chrome。
 */
export function AgentHomeHeader({ onExit }: AgentHomeHeaderProps) {
  const t = useT()

  return (
    <header className="flex h-14 shrink-0 items-center justify-between gap-2 border-b border-line-subtle px-4 sm:px-6">
      <span className="truncate text-heading font-semibold tracking-[-0.02em] text-fg">
        {t('agent.home.title')}
      </span>
      <Button
        variant="ghost"
        size="sm"
        className="gap-1.5 rounded-full"
        onClick={onExit}
        aria-label={t('agent.home.newConversation')}
      >
        <MessageSquarePlus className="size-4" />
        <span>{t('agent.home.newConversation')}</span>
      </Button>
    </header>
  )
}
