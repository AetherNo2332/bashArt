import {
  Activity,
  ArrowLeft,
  Download,
  Ellipsis,
  History,
  MessageSquarePlus,
  PanelRight,
  PictureInPicture2,
  RotateCcw,
  Settings,
  Sparkles,
  X,
} from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { Dropdown, DropdownItem, DropdownLabel, DropdownSeparator } from '@/shared/ui/dropdown'
import { Tooltip } from '@/shared/ui/tooltip'
import { cn } from '@/shared/ui/cn'
import type { AgentPanelView } from '../model/store-conversation'
import type { PanelLayoutKind } from '../model/layout'
import type { PanelDocking } from '../model/types'
import type { AgentStatusTone } from '../hooks/use-agent-panel-status'

/**
 * 面板头部工具栏：停靠切换 / 技能 / 新建 / 历史 / 轨迹 / 更多（设置、恢复默认窗口、导出调试 JSON）/ 关闭。
 * 浮动态标题栏承担拖拽手柄；视图切换与动作回调由面板注入。
 * 尺寸 / 间距 / 按钮形态对齐老 `agent-panel-header` / `agent-header-actions`。
 */

const TONE_TEXT: Record<AgentStatusTone, string> = {
  success: 'text-success',
  warning: 'text-warning',
  danger: 'text-danger',
  muted: 'text-muted',
}

export interface AgentPanelChromeProps {
  titleKey: string
  activeView: AgentPanelView
  layoutKind: PanelLayoutKind
  dockMode: 'docked' | 'floating'
  docking: PanelDocking
  skillsDisabled: boolean
  skillsOpen: boolean
  selectedSkillCount: number
  traceDisabled: boolean
  statusLabelKey: string
  statusTone: AgentStatusTone
  onTitlePointerDown: (event: React.PointerEvent<HTMLDivElement>) => void
  onClose: () => void
  onNavigate: (view: AgentPanelView) => void
  onOpenSkills: () => void
  onNew: () => void
  onReset: () => void
  onExport: () => void
  onToggleDock: () => void
}

export function AgentPanelChrome(props: AgentPanelChromeProps) {
  const t = useT()
  const navigate = (view: AgentPanelView) => () => props.onNavigate(view)
  const showDockToggle = props.docking === 'floating-and-docked' && props.layoutKind !== 'compact'
  const backToChat = props.activeView !== 'chat'
  const skillsAccent = props.selectedSkillCount > 0 || props.skillsOpen

  return (
    <header className="flex h-16 shrink-0 items-center gap-2 px-4 py-3">
      {backToChat ? (
        <Tooltip label={t('agent.header.back')}>
          <Button variant="ghost" size="icon-sm" className="rounded-full" onClick={navigate('chat')} aria-label={t('agent.header.back')}>
            <ArrowLeft className="size-4" />
          </Button>
        </Tooltip>
      ) : null}

      <div
        onPointerDown={props.onTitlePointerDown}
        className={cn(
          'flex min-w-0 flex-1 flex-col gap-0.5',
          props.layoutKind === 'floating' ? 'cursor-grab active:cursor-grabbing' : 'cursor-default',
        )}
      >
        <span className="truncate text-heading font-semibold tracking-[-0.02em] text-fg">
          {t(props.titleKey as MessageKey)}
        </span>
        <span className={cn('truncate text-label', TONE_TEXT[props.statusTone])}>
          {t(props.statusLabelKey as MessageKey)}
        </span>
      </div>

      <div className="ml-auto flex shrink-0 items-center gap-0.5 text-muted">
        {showDockToggle ? (
          <Tooltip label={props.dockMode === 'docked' ? t('agent.header.docked') : t('agent.header.float')}>
            <Button
              variant="ghost"
              size="icon-sm"
              className="rounded-full"
              aria-pressed={props.dockMode === 'docked'}
              onClick={props.onToggleDock}
              aria-label={t('agent.header.dock')}
            >
              {props.dockMode === 'docked' ? <PictureInPicture2 className="size-4" /> : <PanelRight className="size-4" />}
            </Button>
          </Tooltip>
        ) : null}
        <Tooltip label={props.skillsDisabled ? t('agent.header.skillsUnavailable') : t('agent.header.skills')}>
          <Button
            variant="ghost"
            size="icon-sm"
            className={cn('rounded-full', skillsAccent && 'text-accent')}
            disabled={props.skillsDisabled}
            onClick={props.onOpenSkills}
            aria-label={t('agent.header.skills')}
            data-skill-count={props.selectedSkillCount}
            aria-expanded={props.skillsOpen}
            aria-haspopup="dialog"
          >
            <Sparkles className="size-4" />
          </Button>
        </Tooltip>
        <Tooltip label={t('agent.header.new')}>
          <Button variant="ghost" size="icon-sm" className="rounded-full" onClick={props.onNew} aria-label={t('agent.header.new')}>
            <MessageSquarePlus className="size-4" />
          </Button>
        </Tooltip>
        <Tooltip label={t('agent.header.history')}>
          <Button
            variant={props.activeView === 'history' ? 'subtle' : 'ghost'}
            size="icon-sm"
            className="rounded-full"
            onClick={navigate('history')}
            aria-label={t('agent.header.history')}
          >
            <History className="size-4" />
          </Button>
        </Tooltip>
        <Tooltip label={t('agent.header.trace')}>
          <Button
            variant={props.activeView === 'trace' ? 'subtle' : 'ghost'}
            size="icon-sm"
            className="rounded-full"
            disabled={props.traceDisabled}
            onClick={navigate('trace')}
            aria-label={t('agent.header.trace')}
          >
            <Activity className="size-4" />
          </Button>
        </Tooltip>
        <Dropdown
          trigger={
            <Button variant="ghost" size="icon-sm" className="rounded-full" aria-label={t('agent.header.more')}>
              <Ellipsis className="size-4" />
            </Button>
          }
        >
          <DropdownLabel>{t('agent.header.more')}</DropdownLabel>
          <DropdownItem onSelect={navigate('settings')}>
            <Settings className="size-4" />
            {t('agent.header.settings')}
          </DropdownItem>
          <DropdownItem onSelect={props.onReset}>
            <RotateCcw className="size-4" />
            {t('agent.header.resetLayout')}
          </DropdownItem>
          <DropdownSeparator />
          <DropdownItem onSelect={props.onExport} title={t('agent.header.exportPrivacy')}>
            <Download className="size-4" />
            {t('agent.header.exportDebug')}
          </DropdownItem>
        </Dropdown>
        <Tooltip label={t('agent.header.close')}>
          <Button variant="ghost" size="icon-sm" className="rounded-full" onClick={props.onClose} aria-label={t('agent.header.close')}>
            <X className="size-4" />
          </Button>
        </Tooltip>
      </div>
    </header>
  )
}
