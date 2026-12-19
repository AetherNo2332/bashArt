import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Segmented } from '@/shared/ui/segmented'
import type { DramaProjectReadPort } from '../model/ports'
import { useDramaList } from '../hooks/use-drama-list'
import { CollectionEmpty } from './collection/collection-empty'
import { ProjectCard } from './collection/project-card'

export interface ProjectsPageProps {
  /** 项目读轴；缺省即不可用，列表渲染空态与 disabled 占位。 */
  userScope?: string
  projectRead?: DramaProjectReadPort
  /** 装配层路由跳转；缺省时入口按钮仅作占位。 */
  onNavigate?: (to: string) => void
}

import { PROJECT_STATUSES, projectStatusKey } from '../model/rules'
export function ProjectsPage({ userScope, projectRead, onNavigate }: ProjectsPageProps) {
  const t = useT()
  const list = useDramaList(projectRead, userScope)

  const showLoading = list.loading && list.projects.length === 0
  const showFeatureDisabled = list.featureDisabled && list.projects.length === 0
  const showError = list.error !== null && !showFeatureDisabled && list.projects.length === 0
  const showStale = list.error !== null && list.stale

  const statusOptions = [
    { value: 'all' as const, label: t('drama.list.filter.all') },
    ...PROJECT_STATUSES.map((value) => ({ value, label: t(projectStatusKey(value)) })),
  ]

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
            variant="default"
            disabled={!list.readAvailable || list.featureDisabled}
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
      </div>

      {showLoading ? (
        <div
          role="status"
          aria-busy="true"
          className="flex h-full items-center justify-center text-body text-muted"
        >
          {t('drama.list.loading')}
        </div>
      ) : showFeatureDisabled ? (
        <div
          role="status"
          className="flex flex-col items-center gap-3 rounded-md border border-line bg-surface p-8 text-center"
        >
          <p className="text-body text-muted">{t('drama.list.featureDisabled')}</p>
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
          disabled={!list.readAvailable || list.featureDisabled}
          onPaste={() => onNavigate?.('/projects/new')}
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
                onOpen={(id) => onNavigate?.(`/projects/${encodeURIComponent(id)}`)}
              />
            ))}
          </div>
        </div>
      )}
    </div>
  )
}
