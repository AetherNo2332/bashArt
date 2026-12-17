import type { DramaPorts } from '../model/ports'
import { DramaStudio } from './studio/drama-studio'

export interface ProjectWorkspacePageProps {
  projectId: string
  ports?: DramaPorts
  onNavigate?: (to: string) => void
}

/** 项目制作台（`/projects/:projectId`）：整剧制作 / 设定 / 收件箱 / 设置。 */
export function ProjectWorkspacePage({ projectId, ports, onNavigate }: ProjectWorkspacePageProps) {
  return <DramaStudio projectId={projectId} ports={ports} onNavigate={onNavigate} />
}
