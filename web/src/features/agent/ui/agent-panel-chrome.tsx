import {
  Activity,
  Blocks,
  History,
  MoreHorizontal,
  Plus,
  RotateCcw,
  Download,
  Settings,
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

/**
 * 面板头部工具栏：新建 / 历史 / 技能 / 轨迹 / 更多（设置、恢复默认、导出调试 JSON）/ 关闭。
 * 浮动态标题栏承担拖拽手柄；视图切换与动作回调由面板注入。
 */

export interface AgentPanelChromeProps {
  titleKey: string
  activeView: AgentPanelView
  layoutKind: PanelLayoutKind
  skillsDisabled: boolean
  traceDisabled: boolean
  onTitlePointerDown: (event: React.PointerEvent<HTMLDivElement>) => void
  onClose: () => void
  onNavigate: (view: AgentPanelView) => void
  onOpenSkills: () => void
  onNew: () => void
  onReset: () => void
  onExport: () => void
}

export function AgentPanelChrome(props: AgentPanelChromeProps) {
  const t = useT()
  const navigate = (view: AgentPanelView) => () => props.onNavigate(view)

  return (
    <header className="flex h-control shrink-0 items-center gap-1 border-b border-line-subtle px-2">
      <div
        onPointerDown={props.onTitlePointerDown}
        className={cn(
          'flex min-w-0 flex-1 items-center gap-2',
          props.layoutKind === 'floating' ? 'cursor-grab active:cursor-grabbing' : 'cursor-default',
        )}
      >
        <span className="truncate text-ui font-medium text-fg">
          {t(props.titleKey as MessageKey)}
        </span>
      </div>

      <Tooltip label={t('agent.header.new')}>
        <Button variant="ghost" size="icon-sm" onClick={props.onNew} aria-label={t('agent.header.new')}>
          <Plus className="size-4" />
        </Button>
      </Tooltip>

      <Tooltip label={t('agent.header.history')}>
        <Button
          variant={props.activeView === 'history' ? 'subtle' : 'ghost'}
          size="icon-sm"
          onClick={navigate('history')}
          aria-label={t('agent.header.history')}
        >
          <History className="size-4" />
        </Button>
      </Tooltip>

      <Tooltip label={t('agent.header.skills')}>
        <Button
          variant="ghost"
          size="icon-sm"
          disabled={props.skillsDisabled}
          onClick={props.onOpenSkills}
          aria-label={t('agent.header.skills')}
        >
          <Blocks className="size-4" />
        </Button>
      </Tooltip>

      <Tooltip label={t('agent.header.trace')}>
        <Button
          variant={props.activeView === 'trace' ? 'subtle' : 'ghost'}
          size="icon-sm"
          disabled={props.traceDisabled}
          onClick={navigate('trace')}
          aria-label={t('agent.header.trace')}
        >
          <Activity className="size-4" />
        </Button>
      </Tooltip>

      <Dropdown
        trigger={
          <Button variant="ghost" size="icon-sm" aria-label={t('agent.header.more')}>
            <MoreHorizontal className="size-4" />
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
          {t('agent.header.resetDefaults')}
        </DropdownItem>
        <DropdownSeparator />
        <DropdownItem onSelect={props.onExport}>
          <Download className="size-4" />
          {t('agent.header.exportDebug')}
        </DropdownItem>
      </Dropdown>

      <Tooltip label={t('agent.header.close')}>
        <Button variant="ghost" size="icon-sm" onClick={props.onClose} aria-label={t('agent.header.close')}>
          <X className="size-4" />
        </Button>
      </Tooltip>
    </header>
  )
}
