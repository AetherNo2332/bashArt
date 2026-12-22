import { Clapperboard } from 'lucide-react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import { projectStatusKey } from '../../model/labels'
import { projectProgress } from '../../model/projects.rules'
import type { DramaProject } from '../../model/types'
import { StatusChip } from './status-chip'

interface ProjectCardProps {
  project: DramaProject
  onOpen?: (id: string) => void
}

const PROGRESS_FILL: Record<DramaProject['status'], string> = {
  draft: 'bg-line-strong',
  running: 'bg-accent',
  paused: 'bg-warning',
  completed: 'bg-success',
}

/** 项目卡片：16:10 封面 + 状态 chip + 作品元信息 + 真实成片进度。 */
export function ProjectCard({ project, onOpen }: ProjectCardProps) {
  const t = useT()
  const coverLetter = project.title.trim().charAt(0) || '?'
  const progress = projectProgress(project)
  const progressLabel =
    progress === null
      ? null
      : t('drama.list.card.episodes', {
          done: project.doneEpisodes ?? 0,
          total: project.totalEpisodes ?? 0,
        })

  return (
    <article className="group relative flex min-w-0 flex-col rounded-2xl border border-transparent bg-surface p-2 transition-colors duration-[180ms] ease-out-soft hover:border-line hover:bg-surface-hover">
      <button
        type="button"
        className="absolute inset-0 z-10 rounded-2xl focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus"
        onClick={() => onOpen?.(project.id)}
        aria-label={project.title}
      />
      <div className="bc-drama-cover relative aspect-[16/10] w-full overflow-hidden rounded-lg" aria-hidden="true">
        <span className="relative z-10 flex h-full items-center justify-center text-display font-semibold leading-none text-fg/15">
          {coverLetter}
        </span>
        <Clapperboard aria-hidden className="absolute bottom-3.5 right-3.5 z-10 size-[18px] text-fg/30" />
      </div>
      <StatusChip status={project.status} className="pointer-events-none absolute left-4 top-4 z-20" />

      <div className="flex flex-col gap-2 px-2 pb-2 pt-2">
        <h3 title={project.title} className="truncate text-body font-semibold leading-[1.4] text-fg">
          {project.title}
        </h3>
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 text-caption text-muted">
          <span>{project.ratio}</span>
          {project.settings?.language ? (
            <>
              <span aria-hidden className="text-line">
                ·
              </span>
              <span>{project.settings.language}</span>
            </>
          ) : null}
        </div>

        <div className="grid min-h-[18px] grid-cols-[minmax(0,1fr)_auto] items-center gap-2 pt-0.5">
          <span className="h-1 overflow-hidden rounded-full bg-sunken">
            {progress !== null ? (
              <span
                className={cn('block h-full rounded-full', PROGRESS_FILL[project.status])}
                style={{ width: `${progress}%` }}
              />
            ) : null}
          </span>
          <span className="text-label font-medium tabular-nums text-muted">
            {progressLabel !== null ? (
              progressLabel
            ) : (
              <b className="font-semibold text-fg">{t(projectStatusKey(project.status))}</b>
            )}
          </span>
        </div>
      </div>
    </article>
  )
}
