import { RotateCcw, Trash2, X } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'

export interface SelectionBarProps {
  count: number
  /** 当前列表是否为回收站（决定可用的批量生命周期动作）。 */
  trashed: boolean
  /** 生命周期轴是否接通；false 时动作禁用（不伪造响应）。 */
  available: boolean
  onTrash: () => void
  onRestore: () => void
  onPurge: () => void
  onClear: () => void
}

/** 批量选择操作条：选中项来自真实列表行；动作走真实回收站 / 还原 / 彻底删除端口。 */
export function SelectionBar(props: SelectionBarProps) {
  const t = useT()
  const { count, trashed, available, onTrash, onRestore, onPurge, onClear } = props
  if (count === 0) return null

  return (
    <div
      role="region"
      aria-label={t('assets.selection.count', { count })}
      className="flex flex-wrap items-center gap-2 rounded-md border border-line bg-surface px-3 py-2"
    >
      <span className="text-label font-medium text-fg">{t('assets.selection.count', { count })}</span>
      {trashed ? (
        <>
          <Button variant="outline" size="sm" disabled={!available} onClick={onRestore}>
            <RotateCcw />
            {t('assets.selection.restore')}
          </Button>
          <Button variant="outline" size="sm" disabled={!available} onClick={onPurge}>
            <Trash2 />
            {t('assets.selection.purge')}
          </Button>
        </>
      ) : (
        <Button variant="outline" size="sm" disabled={!available} onClick={onTrash}>
          <Trash2 />
          {t('assets.selection.trash')}
        </Button>
      )}
      <Button variant="ghost" size="sm" onClick={onClear} className="ml-auto">
        <X />
        {t('assets.selection.clear')}
      </Button>
    </div>
  )
}
