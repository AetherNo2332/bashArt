import {
  Activity,
  MessageSquarePlus,
  PanelLeft,
  Settings,
  Sparkles,
} from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { Tooltip } from '@/shared/ui/tooltip'
import { cn } from '@/shared/ui/cn'
import type { AgentStatusTone } from '../hooks/use-agent-panel-status'
import type { AgentPanelView } from '../model/store-conversation'

/**
 * 整页头部：侧栏折叠/抽屉开关、标题与运行状态副标题、技能库弹窗入口、新建对话、轨迹、设置。
 * 不含浮窗拖拽手柄、停靠切换与关闭 X。
 */

const TONE_TEXT: Record<AgentStatusTone, string> = {
  success: 'text-success',
  warning: 'text-warning',
  danger: 'text-danger',
  muted: 'text-muted',
}

export interface AgentPageHeaderProps {
  titleKey: string
  activeView: AgentPanelView
  sidebarOpen: boolean
  statusLabelKey: string
  statusTone: AgentStatusTone
  traceDisabled: boolean
  skillsDisabled?: boolean
  skillsOpen?: boolean
  selectedSkillCount?: number
  onOpenSkills?: () => void
  onToggleSidebar: () => void
  onNavigate: (view: AgentPanelView) => void
  onNew: () => void
}

export function AgentPageHeader(props: AgentPageHeaderProps) {
  const t = useT()
  const selectedSkillCount = props.selectedSkillCount ?? 0
  const skillsAccent = selectedSkillCount > 0 || props.skillsOpen === true

  return (
    <header className="flex h-14 shrink-0 items-center gap-2 px-4">
      <Tooltip label={t('agent.page.sidebarToggle')}>
        <Button
          variant="ghost"
          size="icon-sm"
          className="rounded-full"
          aria-pressed={props.sidebarOpen}
          aria-label={t('agent.page.sidebarToggle')}
          onClick={props.onToggleSidebar}
        >
          <PanelLeft className="size-4" />
        </Button>
      </Tooltip>

      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="truncate text-heading font-semibold tracking-[-0.02em] text-fg">
          {t(props.titleKey as MessageKey)}
        </span>
        <span className={cn('truncate text-label', TONE_TEXT[props.statusTone])}>
          {t(props.statusLabelKey as MessageKey)}
        </span>
      </div>

      <div className="ml-auto flex shrink-0 items-center gap-0.5 text-muted">
        {props.onOpenSkills ? (
          <Tooltip
            label={
              props.skillsDisabled
                ? t('agent.header.skillsUnavailable')
                : t('agent.header.skills')
            }
          >
            <Button
              variant="ghost"
              size={selectedSkillCount > 0 ? 'sm' : 'icon-sm'}
              className={cn(
                'rounded-full',
                selectedSkillCount > 0 && 'h-7 gap-1 px-2 text-caption tabular-nums',
                skillsAccent && 'text-accent',
              )}
              disabled={props.skillsDisabled}
              aria-label={t('agent.header.skills')}
              data-skill-count={selectedSkillCount}
              aria-expanded={props.skillsOpen === true}
              aria-haspopup="dialog"
              onClick={props.onOpenSkills}
            >
              <Sparkles className="size-4" />
              {selectedSkillCount > 0 ? <span>{selectedSkillCount}</span> : null}
            </Button>
          </Tooltip>
        ) : null}
        <Tooltip label={t('agent.header.new')}>
          <Button
            variant="ghost"
            size="icon-sm"
            className="rounded-full"
            aria-label={t('agent.header.new')}
            onClick={props.onNew}
          >
            <MessageSquarePlus className="size-4" />
          </Button>
        </Tooltip>
        <Tooltip label={t('agent.header.trace')}>
          <Button
            variant={props.activeView === 'trace' ? 'subtle' : 'ghost'}
            size="icon-sm"
            className="rounded-full"
            disabled={props.traceDisabled}
            aria-label={t('agent.header.trace')}
            onClick={() => props.onNavigate('trace')}
          >
            <Activity className="size-4" />
          </Button>
        </Tooltip>
        <Tooltip label={t('agent.header.settings')}>
          <Button
            variant={props.activeView === 'settings' ? 'subtle' : 'ghost'}
            size="icon-sm"
            className="rounded-full"
            aria-label={t('agent.header.settings')}
            onClick={() => props.onNavigate('settings')}
          >
            <Settings className="size-4" />
          </Button>
        </Tooltip>
      </div>
    </header>
  )
}
