import { useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { Segmented } from '@/shared/ui/segmented'
import type {
  DramaProjectCommandPort,
  DramaProjectReadPort,
} from '../model/ports'
import { useDramaList } from '../hooks/use-drama-list'
import type { DramaProjectStatus } from '../model/types'
import { CollectionEmpty } from './collection/collection-empty'
import { ProjectCard } from './collection/project-card'

export interface ProjectsPageProps {
  /** 项目读轴；缺省即不可用，列表渲染空态与 disabled 占位。 */
  projectRead?: DramaProjectReadPort
  /** 项目命令轴；缺省时删除动作不可用。 */
  projectCommand?: DramaProjectCommandPort
  /** 装配层路由跳转；缺省时入口按钮仅作占位。 */
  onNavigate?: (to: string) => void
}

const STATUS_FILTERS: readonly { value: DramaProjectStatus | 'all'; key: MessageKey }[] = [
  { value: 'all', key: 'drama.list.filter.all' },
  { value: 'inProgress', key: 'drama.status.inProgress' },
  { value: 'paused', key: 'drama.status.paused' },
  { value: 'completed', key: 'drama.status.completed' },
  { value: 'notStarted', key: 'drama.status.notStarted' },
  { value: 'needsAttention', key: 'drama.status.needsAttention' },
]

/** 短剧列表（`/projects`）：搜索 / 状态筛选 / 分页 / 卡片 / 删除确认 / 空态流水线。 */
export function ProjectsPage({ projectRead, projectCommand, onNavigate }: ProjectsPageProps) {
  const t = useT()
  const list = useDramaList(projectRead, projectCommand)
  const [pendingDelete, setPendingDelete] = useState<string | null>(null)

  const showLoading = list.loading && list.projects.length === 0
  const showError = list.error !== null && list.projects.length === 0
  const showStale = list.error !== null && list.stale

  const statusOptions = STATUS_FILTERS.map((entry) => ({
    value: entry.value,
    label: t(entry.key),
  }))

  return (
    <div className="flex h-full flex-col gap-4 p-4">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h1 className="text-title font-semibold text-fg">{t('drama.list.title')}</h1>
          <p className="mt-1 text-ui text-muted">{t('drama.list.subtitle')}</p>
          {!list.readAvailable ? (
            <p className="mt-1 text-caption text-muted">{t('drama.list.unavailable')}</p>
          ) : null}
        </div>
        <div className="flex items-center gap-2">
          <Button
            variant="outline"
            disabled={!list.readAvailable}
            onClick={() => onNavigate?.('/projects/new')}
          >
            {t('drama.list.action.upload')}
          </Button>
          <Button
            variant="default"
            disabled={!list.readAvailable}
            onClick={() => onNavigate?.('/projects/new')}
          >
            {t('drama.list.action.new')}
          </Button>
        </div>
      </header>

      <div className="flex flex-wrap items-center gap-2">
        <Input
          className="max-w-64"
          placeholder={t('drama.list.searchPlaceholder')}
          aria-label={t('drama.list.searchPlaceholder')}
          value={list.filter.keyword}
          onChange={(event) => list.setFilter({ keyword: event.target.value })}
        />
        <Segmented
          options={statusOptions}
          value={list.filter.status}
          onValueChange={(value) => list.setFilter({ status: value })}
        />
        <Select
          className="max-w-36"
          disabled={!list.readAvailable}
          placeholder={t('drama.list.pagination.size', { size: 24 })}
          options={[
            { value: '24', label: t('drama.list.pagination.size', { size: 24 }) },
            { value: '48', label: t('drama.list.pagination.size', { size: 48 }) },
            { value: '96', label: t('drama.list.pagination.size', { size: 96 }) },
          ]}
        />
      </div>

      {showLoading ? (
        <div
          role="status"
          aria-busy="true"
          className="flex h-full items-center justify-center text-body text-muted"
        >
          {t('drama.list.loading')}
        </div>
      ) : showError ? (
        <div
          role="alert"
          className="flex flex-col items-center gap-3 rounded-md border border-line bg-surface p-8 text-center"
        >
          <p className="text-body text-danger">{t('drama.list.loadFailed')}</p>
          <Button variant="outline" onClick={() => list.reload()}>
            {t('drama.list.retry')}
          </Button>
        </div>
      ) : list.projects.length === 0 ? (
        <CollectionEmpty
          disabled={!list.readAvailable}
          onPaste={() => onNavigate?.('/projects/new')}
          onUpload={() => onNavigate?.('/projects/new')}
        />
      ) : (
        <div className="flex flex-col gap-3">
          {showStale ? (
            <div className="flex flex-wrap items-center gap-3 rounded-md border border-line bg-danger-soft px-3 py-2">
              <p className="text-ui text-muted">{t('drama.list.stale')}</p>
              <Button variant="ghost" size="sm" onClick={() => list.reload()}>
                {t('drama.list.retry')}
              </Button>
            </div>
          ) : null}
          <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {list.projects.map((project) => (
              <ProjectCard
                key={project.id}
                project={project}
                onOpen={(id) => onNavigate?.(`/projects/${id}`)}
                onDelete={list.commandAvailable ? setPendingDelete : undefined}
              />
            ))}
          </div>
        </div>
      )}

      <ConfirmDialog
        open={pendingDelete !== null}
        title={t('drama.list.delete.title')}
        description={t('drama.list.delete.description')}
        confirmLabel={t('drama.list.delete.confirm')}
        cancelLabel={t('drama.list.delete.cancel')}
        danger
        onConfirm={() => {
          if (pendingDelete) void list.deleteProject(pendingDelete)
          setPendingDelete(null)
        }}
        onCancel={() => setPendingDelete(null)}
      />
    </div>
  )
}
