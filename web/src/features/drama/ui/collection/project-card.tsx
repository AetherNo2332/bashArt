import { Clapperboard } from 'lucide-react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import { workModeKeys } from '../../model/labels'
import { projectProgress } from '../../model/rules'
import type { DramaProject } from '../../model/types'
import { StatusChip } from './status-chip'

interface ProjectCardProps {
  project: DramaProject
  onOpen?: (id: string) => void
}

const PROGRESS_FILL: Record<DramaProject['status'], string> = {
  draft: 'bg-line-strong',
  running: 'bg-info',
  paused: 'bg-warning',
  completed: 'bg-success',
}

/** 项目卡片：16:10 封面 + 状态 chip + 作品元信息 + 真实成片进度。 */
export function ProjectCard({ project, onOpen }: ProjectCardProps) {
  const t = useT()
  const coverLetter = project.title.trim().charAt(0) || '?'
  const progress = projectProgress(project)
  const modeKey = project.settings ? workModeKeys[project.settings.mode] : undefined

  return (
    <article className="group relative flex min-w-0 flex-col rounded-2xl bg-surface p-2 transition-colors duration-[var(--motion-dur-base)] ease-out-soft hover:bg-surface-hover">
      <button
        type="button"
        className="bc-drama-cover relative aspect-[16/10] w-full overflow-hidden rounded-lg"
        onClick={() => onOpen?.(project.id)}
        aria-label={project.title}
      >
        <span
          aria-hidden
          className="relative z-10 flex h-full items-center justify-center text-display font-semibold leading-none text-fg/15"
        >
          {coverLetter}
        </span>
        <Clapperboard
          aria-hidden
          className="absolute bottom-3.5 right-3.5 z-10 size-[18px] text-fg/30"
        />
      </button>
      <StatusChip status={project.status} className="absolute left-4 top-4 z-20 shadow-xs" />

      <div className="flex flex-col gap-2 px-2 pb-2 pt-2">
        <h3
          title={project.title}
          className="truncate text-body font-semibold leading-[1.4] text-fg"
        >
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
          {modeKey ? (
            <>
              <span aria-hidden className="text-line">
                ·
              </span>
              <span className="truncate">{t(modeKey)}</span>
            </>
          ) : null}
        </div>

        {progress !== null ? (
          <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2 pt-0.5">
            <span className="h-1 overflow-hidden rounded-full bg-sunken">
              <span
                className={cn('block h-full rounded-full', PROGRESS_FILL[project.status])}
                style={{ width: `${progress}%` }}
              />
            </span>
            <span className="text-label font-medium tabular-nums text-muted">
              {t('drama.list.card.episodes', {
                done: project.doneEpisodes ?? 0,
                total: project.totalEpisodes ?? 0,
              })}
            </span>
          </div>
        ) : null}
      </div>
    </article>
  )
}
