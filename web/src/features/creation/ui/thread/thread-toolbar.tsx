import { History, Plus, PenLine } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import type { ShotRailItem } from '../../model/session'

/**
 * 会话顶部工具条：镜头时间线轨道 + 继续到画布 / 新建 / 历史入口。
 * 动作回调由页面编排层注入；本组件不持有会话状态。
 */
export function ThreadToolbar({
  shots,
  onNew,
  onOpenHistory,
  onContinue,
}: {
  shots: ShotRailItem[]
  onNew: () => void
  onOpenHistory: () => void
  onContinue: () => void
}) {
  const t = useT()
  return (
    <div className="flex h-toolbar items-center gap-2 border-b border-line-subtle px-4">
      <div className="flex items-center gap-1.5" aria-label={t('creation.history.group.week')}>
        {shots.map((shot) => (
          <span
            key={shot.id}
            className="size-2 rounded-full bg-control-selected-bg"
            data-kind={shot.kind}
          />
        ))}
      </div>
      <div className="flex-1" />
      <Button variant="ghost" size="sm" disabled title={t('creation.thread.continueOnCanvas')} onClick={onContinue}>
        <PenLine />
        {t('creation.thread.continueOnCanvas')}
      </Button>
      {/* 转画布交接（B-01/B-08）未接入：按钮禁用，点击不产生跳转。 */}
      <Button variant="ghost" size="sm" onClick={onNew}>
        <Plus />
        {t('creation.thread.new')}
      </Button>
      <Button variant="ghost" size="sm" onClick={onOpenHistory}>
        <History />
        {t('creation.thread.history')}
      </Button>
    </div>
  )
}
