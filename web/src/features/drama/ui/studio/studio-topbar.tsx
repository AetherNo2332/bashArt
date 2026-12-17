import { ArrowLeft, Film, Frame, Package, Pause, Play } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { Segmented } from '@/shared/ui/segmented'
import { Tag } from '@/shared/ui/tag'
import { Tooltip } from '@/shared/ui/tooltip'
import { projectStatusTone } from '../../model/rules'
import type { DramaProjectStatus } from '../../model/types'
import type { StudioView } from '../../hooks/use-drama-studio'

interface StudioTopbarProps {
  title: string
  status: DramaProjectStatus
  view: StudioView
  onView: (view: StudioView) => void
  inboxCount: number
  unavailable: boolean
  onBack: () => void
  onHandoff: () => void
}

const VIEW_ORDER: readonly StudioView[] = ['production', 'settings', 'inbox', 'setup']

const VIEW_KEYS: Record<StudioView, MessageKey> = {
  production: 'drama.studio.view.production',
  settings: 'drama.studio.view.settings',
  inbox: 'drama.studio.view.inbox',
  setup: 'drama.studio.view.setup',
}

const STATUS_KEYS: Record<DramaProjectStatus, MessageKey> = {
  inProgress: 'drama.status.inProgress',
  paused: 'drama.status.paused',
  completed: 'drama.status.completed',
  notStarted: 'drama.status.notStarted',
  needsAttention: 'drama.status.needsAttention',
}

/** 制作台顶栏：返回 + 剧名状态 + 四视图导航 + 全局操作（生成 / 暂停 / 资产包 / 画布联动）。 */
export function StudioTopbar({
  title,
  status,
  view,
  onView,
  inboxCount,
  unavailable,
  onBack,
  onHandoff,
}: StudioTopbarProps) {
  const t = useT()

  const viewOptions = VIEW_ORDER.map((entry) => ({
    value: entry,
    label:
      entry === 'inbox' && inboxCount > 0
        ? `${t(VIEW_KEYS[entry])} (${inboxCount})`
        : t(VIEW_KEYS[entry]),
  }))

  return (
    <header className="flex flex-wrap items-center gap-3 border-b border-line-subtle bg-surface px-4 py-3">
      <Button variant="ghost" size="icon-sm" onClick={onBack} aria-label={t('drama.studio.back')}>
        <ArrowLeft />
      </Button>

      <div className="flex min-w-0 items-center gap-2">
        <h1 className="truncate text-heading font-semibold text-fg">{title}</h1>
        <Tag tone={projectStatusTone(status)}>{t(STATUS_KEYS[status])}</Tag>
      </div>

      <Segmented options={viewOptions} value={view} onValueChange={onView} />

      <div className="ml-auto flex items-center gap-2">
        <Button variant="outline" size="sm" disabled={unavailable}>
          <Film />
          {t('drama.studio.action.allVideos')}
        </Button>
        <Button variant="outline" size="sm" disabled={unavailable}>
          <Pause />
          {t('drama.studio.action.pause')}
        </Button>
        <Button variant="ghost" size="sm" disabled={unavailable}>
          <Play />
          {t('drama.studio.action.resume')}
        </Button>
        <Button variant="ghost" size="sm" disabled={unavailable}>
          <Package />
          {t('drama.studio.action.assetTransfer')}
        </Button>
        <Tooltip label={t('drama.studio.canvasUnavailable')}>
          <Button variant="ghost" size="sm" disabled={unavailable} onClick={onHandoff}>
            <Frame />
            {t('drama.studio.action.openCanvas')}
          </Button>
        </Tooltip>
      </div>
    </header>
  )
}
