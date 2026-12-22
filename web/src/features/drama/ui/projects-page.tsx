import { AlertTriangle, ClipboardPaste, LockKeyhole, LoaderCircle, Plus, RefreshCw, Search } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import { Input } from '@/shared/ui/input'
import { Segmented, type SegmentedOption } from '@/shared/ui/segmented'
import type { DramaProjectReadPort } from '../model/ports'
import { useDramaList } from '../hooks/use-drama-list'
import { projectStatusKey } from '../model/labels'
import type { ProjectFilter } from '../model/projects.rules'
import { PROJECT_STATUSES } from '../model/types'
import { CollectionEmpty } from './collection/collection-empty'
import { ProjectCard } from './collection/project-card'
import { statusDotClass } from './collection/status-chip'

export interface ProjectsPageProps {
  /** 项目读轴；缺省即不可用，列表渲染空态与 disabled 占位。 */
  userScope?: string
  projectRead?: DramaProjectReadPort
  /** 装配层路由跳转；缺省时入口按钮仅作占位。 */
  onNavigate?: (to: string) => void
}

export function ProjectsPage({ userScope, projectRead, onNavigate }: ProjectsPageProps) {
  const t = useT()
  const list = useDramaList(projectRead, userScope)

  const showLoading = list.loading && list.projects.length === 0
  const showFeatureDisabled = list.featureDisabled && list.projects.length === 0
  const showError = list.error !== null && !showFeatureDisabled && list.projects.length === 0
  const showStale = list.error !== null && list.stale
  const noResults =
    !showLoading && !showFeatureDisabled && !showError && list.counts.all > 0 && list.projects.length === 0

  const statusOptions: SegmentedOption<ProjectFilter['status']>[] = [
    {
      value: 'all',
      label: (
        <span className="inline-flex items-center gap-1.5">
          <span>{t('drama.list.filter.all')}</span>
          <span className="text-label tabular-nums text-muted">{list.counts.all}</span>
        </span>
      ),
    },
    ...PROJECT_STATUSES.map((value) => ({
      value,
      label: (
        <span className="inline-flex items-center gap-1.5">
          <span
            aria-hidden
            className={cn(
              'size-1.5 shrink-0 rounded-full',
              statusDotClass(value),
              value === 'running' && 'animate-drama-dot',
            )}
          />
          <span>{t(projectStatusKey(value))}</span>
          <span className="text-label tabular-nums text-muted">{list.counts[value]}</span>
        </span>
      ),
    })),
  ]

  return (
    <div className="mx-auto flex min-h-full w-full max-w-[1280px] flex-col gap-5 px-6 pb-16 pt-12">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="min-w-0">
          <div className="flex items-center gap-2.5">
            <h1 className="text-page-title font-semibold leading-[1.25] tracking-[-0.025em] text-fg">
              {t('drama.list.title')}
            </h1>
            {!list.loading && list.readAvailable ? (
              <span className="inline-flex h-[22px] min-w-7 items-center justify-center rounded-full bg-accent-soft px-2.5 text-label font-medium tabular-nums text-muted">
                {list.counts.all}
              </span>
            ) : null}
          </div>
          <p className="mt-1 text-caption leading-5 text-muted">{t('drama.list.subtitle')}</p>
          {!list.readAvailable ? <p className="mt-1 text-caption text-muted">{t('drama.list.unavailable')}</p> : null}
        </div>
        <div className="flex items-center gap-2">
          <Button
            variant="outline"
            disabled={!list.readAvailable || list.featureDisabled}
            onClick={() => onNavigate?.('/projects/new')}
          >
            <ClipboardPaste />
            {t('drama.list.action.paste')}
          </Button>
          <Button
            variant="default"
            disabled={!list.readAvailable || list.featureDisabled}
            onClick={() => onNavigate?.('/projects/new')}
          >
            <Plus />
            {t('drama.list.action.new')}
          </Button>
        </div>
      </header>

      <div className="flex flex-wrap items-center gap-2">
        <div className="relative w-full sm:w-[280px]">
          <Search
            aria-hidden
            className="pointer-events-none absolute left-3 top-1/2 z-10 size-4 -translate-y-1/2 text-faint"
          />
          <Input
            className="pl-9!"
            surface="bare"
            placeholder={t('drama.list.searchPlaceholder')}
            aria-label={t('drama.list.searchPlaceholder')}
            value={list.filter.keyword}
            onChange={(event) => list.setFilter({ keyword: event.target.value })}
          />
        </div>
        <div className="max-w-full overflow-x-auto pb-0.5">
          <Segmented
            appearance="pill"
            options={statusOptions}
            value={list.filter.status}
            onValueChange={(value) => list.setFilter({ status: value })}
          />
        </div>
      </div>

      {showLoading ? (
        <div
          role="status"
          aria-busy="true"
          className="flex min-h-72 flex-1 flex-col items-center justify-center gap-2 rounded-2xl border border-line-subtle bg-surface text-ui text-muted"
        >
          <LoaderCircle aria-hidden className="size-5 animate-spin text-faint" />
          {t('drama.list.loading')}
        </div>
      ) : showFeatureDisabled ? (
        <div
          role="status"
          className="flex min-h-72 flex-1 flex-col items-center justify-center gap-3 rounded-2xl border border-line bg-surface p-8 text-center"
        >
          <span className="grid size-11 place-items-center rounded-xl bg-raised text-muted shadow-sm">
            <LockKeyhole aria-hidden className="size-5" />
          </span>
          <p className="text-body text-muted">{t('drama.list.featureDisabled')}</p>
        </div>
      ) : showError ? (
        <div
          role="alert"
          className="flex min-h-72 flex-1 flex-col items-center justify-center gap-3 rounded-2xl border border-line bg-surface p-8 text-center"
        >
          <span className="grid size-11 place-items-center rounded-xl bg-danger-soft text-danger">
            <AlertTriangle aria-hidden className="size-5" />
          </span>
          <p className="text-body text-danger">{t('drama.list.loadFailed')}</p>
          <Button variant="outline" onClick={() => list.reload()}>
            <RefreshCw />
            {t('drama.list.retry')}
          </Button>
        </div>
      ) : noResults ? (
        <div className="flex min-h-72 flex-1 flex-col items-center justify-center gap-3 rounded-2xl border border-line bg-surface p-8 text-center">
          <span className="grid size-11 place-items-center rounded-xl bg-raised text-muted shadow-sm">
            <Search aria-hidden className="size-5" />
          </span>
          <p className="text-heading font-medium text-fg">{t('drama.list.noResults.title')}</p>
          <p className="text-ui text-muted">{t('drama.list.noResults.hint')}</p>
          <Button variant="outline" onClick={() => list.setFilter({ status: 'all', keyword: '' })}>
            {t('drama.list.noResults.clear')}
          </Button>
        </div>
      ) : list.counts.all === 0 ? (
        <CollectionEmpty
          disabled={!list.readAvailable || list.featureDisabled}
          onPaste={() => onNavigate?.('/projects/new')}
        />
      ) : (
        <div className="flex flex-col gap-3">
          {showStale ? (
            <div className="flex flex-wrap items-center gap-3 rounded-xl border border-warning-soft bg-warning-soft px-3 py-2">
              <p className="text-ui text-warning">{t('drama.list.stale')}</p>
              <Button variant="ghost" size="sm" onClick={() => list.reload()}>
                {t('drama.list.retry')}
              </Button>
            </div>
          ) : null}
          <div className="bc-drama-grid">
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
