import { Clapperboard } from 'lucide-react'
import { useT } from '@/i18n/react'

import { Tag } from '@/shared/ui/tag'
import { projectStatusTone, projectStatusKey } from '../../model/rules'
import type { DramaProject } from '../../model/types'

interface ProjectCardProps {
  project: DramaProject
  onOpen?: (id: string) => void
}

/** 项目卡片：封面占位 + 状态徽标 + 画幅 / 风格 + 成片进度 + 草稿入口。 */
export function ProjectCard({ project, onOpen }: ProjectCardProps) {
  const t = useT()

  const coverLetter = project.title.trim().charAt(0) || '?'

  return (
    <article className="flex flex-col gap-2 rounded-2xl bg-surface p-2 transition-colors hover:bg-sunken">
      <button
        type="button"
        className="flex h-32 items-center justify-center overflow-hidden rounded-lg bg-sunken"
        onClick={() => onOpen?.(project.id)}
        aria-label={project.title}
      >
        <span className="flex flex-col items-center gap-1 text-faint">
          <Clapperboard />
          <span className="text-heading font-semibold text-muted">{coverLetter}</span>
        </span>
      </button>

      <div className="flex flex-col gap-2 px-2 pb-2">
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <p className="truncate text-ui font-medium text-fg">{project.title}</p>
            <p className="mt-0.5 text-caption text-muted">
              {project.ratio}
              {project.style ? ` · ${project.style}` : ''}
            </p>
          </div>
          <Tag tone={projectStatusTone(project.status)}>{t(projectStatusKey(project.status))}</Tag>
        </div>

        <div className="flex items-center justify-between gap-2">
          {project.totalEpisodes !== undefined && project.doneEpisodes !== undefined && (
            <span className="text-caption text-muted">
              {t('drama.list.card.episodes', {
                done: project.doneEpisodes,
                total: project.totalEpisodes,
              })}
            </span>
          )}
        </div>
      </div>
    </article>
  )
}
