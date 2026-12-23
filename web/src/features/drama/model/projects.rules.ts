import type { DramaProject, DramaProjectStatus, DramaTone } from './types'

/**
 * 项目不变量：项目列表的筛选 / 排序 / 计数口径与项目摘要派生。
 *
 * 拥有的不变量：一份项目列表在「状态 + 关键词」口径下呈现什么，以及单个项目的状态语义色与进度。
 */

/** 列表筛选口径：状态 + 关键词（匹配标题）。 */
export interface ProjectFilter {
  status: DramaProjectStatus | 'all'
  keyword: string
}

export function emptyProjectFilter(): ProjectFilter {
  return { status: 'all', keyword: '' }
}

/** 按状态 + 关键词过滤项目；空关键词不参与匹配。 */
export function filterProjects(projects: DramaProject[], filter: ProjectFilter): DramaProject[] {
  const keyword = filter.keyword.trim().toLowerCase()
  return projects.filter((project) => {
    if (filter.status !== 'all' && project.status !== filter.status) return false
    if (keyword === '') return true
    return project.title.toLowerCase().includes(keyword)
  })
}

/** 按更新时间倒序（本地排序，不改变服务端真源顺序）。 */
export function sortProjects(projects: DramaProject[]): DramaProject[] {
  return [...projects].sort((a, b) => b.updatedAt - a.updatedAt)
}

/** 各状态计数（筛选徽标用；含 `all` 总数）。 */
export function countByStatus(
  projects: DramaProject[],
): Record<DramaProjectStatus | 'all', number> {
  const counts: Record<DramaProjectStatus | 'all', number> = {
    all: projects.length,
    draft: 0,
    running: 0,
    paused: 0,
    completed: 0,
  }
  for (const project of projects) counts[project.status] += 1
  return counts
}

/** 项目状态 → 中性语义色。 */
export function projectStatusTone(status: DramaProjectStatus): DramaTone {
  switch (status) {
    case 'running':
      return 'info'
    case 'paused':
      return 'warning'
    case 'completed':
      return 'success'
    case 'draft':
      return 'default'
  }
}

/** 卡片进度只在作品摘要带有真实集计数时计算，不用 0 伪造未知进度。 */
export function projectProgress(project: DramaProject): number | null {
  if (
    project.doneEpisodes === undefined ||
    project.totalEpisodes === undefined ||
    project.totalEpisodes <= 0
  ) {
    return null
  }
  return Math.max(
    0,
    Math.min(100, Math.round((project.doneEpisodes / project.totalEpisodes) * 100)),
  )
}
