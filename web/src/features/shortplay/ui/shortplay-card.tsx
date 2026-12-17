import { Trash2 } from 'lucide-react'
import { Tag } from '@/shared/ui/tag'
import type { ShortplayProject } from '../model/types'

/** 作品卡片：名称 / 画幅·集数 / 类型标签 / 更新时间；删除按钮 hover 显现。 */
export interface ShortplayCardProps {
  project: ShortplayProject
  tagLabel: string
  metaLine: string
  updatedAtLabel: string
  deleteLabel: string
  available: boolean
  onOpen: (projectId: string) => void
  onDelete: (projectId: string) => void
}

export function ShortplayCard({
  project,
  tagLabel,
  metaLine,
  updatedAtLabel,
  deleteLabel,
  available,
  onOpen,
  onDelete,
}: ShortplayCardProps) {
  return (
    <div className="group relative flex flex-col gap-3 rounded-lg border border-line bg-surface p-4 shadow-xs transition-colors hover:border-line-strong">
      <button
        type="button"
        onClick={() => onOpen(project.id)}
        className="flex flex-col gap-1 text-left"
      >
        <span className="text-ui font-medium text-fg">{project.name}</span>
        <span className="text-caption text-muted">{metaLine}</span>
      </button>
      <div className="flex items-center justify-between gap-2">
        <Tag>{tagLabel}</Tag>
        <span className="text-label text-muted">{updatedAtLabel}</span>
      </div>
      <button
        type="button"
        aria-label={deleteLabel}
        disabled={!available}
        onClick={() => onDelete(project.id)}
        className="absolute right-3 top-3 inline-flex h-control-sm w-control-sm items-center justify-center rounded-md text-danger opacity-100 transition-colors hover:bg-danger-soft disabled:cursor-not-allowed disabled:border-line-subtle disabled:bg-control-surface-disabled disabled:text-muted disabled:hover:bg-control-surface-disabled disabled:hover:text-muted sm:opacity-0 sm:group-hover:opacity-100"
      >
        <Trash2 className="size-4" aria-hidden />
      </button>
    </div>
  )
}
