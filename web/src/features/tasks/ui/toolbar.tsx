import type { MessageKey } from '@/i18n/index'
import { useT } from '@/i18n/react'
import { Input } from '@/shared/ui/input'
import { Segmented, type SegmentedOption } from '@/shared/ui/segmented'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import type {
  CanvasOption,
  ModelOption,
  TaskKind,
  TaskStatusFilter,
  TaskViewMode,
} from '../model/types'
import { TASK_KINDS } from '../model/types'
import { TASK_LABEL_KEYS } from './task-labels'

export interface ToolbarProps {
  counts: Record<TaskStatusFilter, number>
  status: TaskStatusFilter
  onStatusChange: (value: TaskStatusFilter) => void
  groupByCanvas: boolean
  onToggleGroup: (value: boolean) => void
  viewMode: TaskViewMode
  onViewModeChange: (value: TaskViewMode) => void
  keyword: string
  onKeywordChange: (value: string) => void
  canvases: CanvasOption[]
  canvasId: string | null
  onCanvasChange: (value: string | null) => void
  models: ModelOption[]
  modelId: string | null
  onModelChange: (value: string | null) => void
  kind: TaskKind | null
  onKindChange: (value: TaskKind | null) => void
  available: boolean
}

/** 工具条：状态筛选（计数）+ 分组开关 + 列表/网格切换 + 搜索与画布/类型/模型筛选。 */
export function Toolbar(props: ToolbarProps) {
  const t = useT()
  const {
    counts,
    status,
    onStatusChange,
    groupByCanvas,
    onToggleGroup,
    viewMode,
    onViewModeChange,
    keyword,
    onKeywordChange,
    canvases,
    canvasId,
    onCanvasChange,
    models,
    modelId,
    onModelChange,
    kind,
    onKindChange,
    available,
  } = props

  const statusLabelKey: Record<TaskStatusFilter, MessageKey> = {
    all: 'tasks.status.all',
    active: 'tasks.status.active',
    succeeded: 'tasks.status.succeeded',
    failed: 'tasks.status.failed',
  }
  const statusOptions: SegmentedOption<TaskStatusFilter>[] = (
    [
      ['all', counts.all],
      ['active', counts.active],
      ['succeeded', counts.succeeded],
      ['failed', counts.failed],
    ] as const
  ).map(([value, count]) => ({
    value,
    label: (
      <span className="inline-flex items-center gap-1">
        <span>{t(statusLabelKey[value])}</span>
        <span
          className={
            value === 'failed' && count > 0
              ? 'text-danger'
              : value === 'active' && count > 0
                ? 'text-info'
                : undefined
          }
        >
          {count}
        </span>
      </span>
    ),
  }))

  const viewOptions: SegmentedOption<TaskViewMode>[] = [
    { value: 'list', label: t('tasks.view.list') },
    { value: 'grid', label: t('tasks.view.grid') },
  ]

  const canvasOptions = [
    { value: '', label: t('tasks.filter.canvas.all') },
    ...canvases.map((canvas) => ({ value: canvas.id, label: canvas.name })),
  ]
  const modelOptions = [
    { value: '', label: t('tasks.filter.model.all') },
    ...models.map((model) => ({ value: model.id, label: model.name })),
  ]
  const kindOptions = [
    { value: '', label: t('tasks.filter.kind.all') },
    ...TASK_KINDS.map((option) => ({
      value: option,
      label: t(TASK_LABEL_KEYS.kind[option]),
    })),
  ]

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-3">
        <Segmented value={status} onValueChange={onStatusChange} options={statusOptions} />
        <div className="ml-auto flex items-center gap-3">
          <label className="flex items-center gap-2 text-caption text-muted">
            <Switch checked={groupByCanvas} onCheckedChange={onToggleGroup} disabled={!available} />
            {t('tasks.view.groupByCanvas')}
          </label>
          <Segmented value={viewMode} onValueChange={onViewModeChange} options={viewOptions} />
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Input
          value={keyword}
          onChange={(event) => onKeywordChange(event.target.value)}
          placeholder={t('tasks.search.placeholder')}
          aria-label={t('tasks.search.placeholder')}
          disabled={!available}
          className="max-w-xs"
        />
        <Select
          value={canvasId ?? ''}
          onValueChange={(value) => onCanvasChange(value === '' ? null : value)}
          options={canvasOptions}
          placeholder={t('tasks.filter.canvas.all')}
          disabled={!available}
          className="w-44"
        />
        <Select
          value={kind ?? ''}
          onValueChange={(value) => onKindChange(value === '' ? null : (value as TaskKind))}
          options={kindOptions}
          placeholder={t('tasks.filter.kind.all')}
          disabled={!available}
          className="w-36"
        />
        <Select
          value={modelId ?? ''}
          onValueChange={(value) => onModelChange(value === '' ? null : value)}
          options={modelOptions}
          placeholder={t('tasks.filter.model.all')}
          disabled={!available}
          className="w-44"
        />
      </div>
    </div>
  )
}
