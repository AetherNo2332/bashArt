import type { DramaCanvasHandoff, DramaWorkspacePorts } from '../model/ports'
import { DramaStudio } from './studio/drama-studio'

export interface ProjectWorkspacePageProps extends DramaWorkspacePorts {
  projectId: string
  onNavigate?: (to: string) => void
  onHandoff?: DramaCanvasHandoff
}

/** 项目制作台（`/projects/:projectId`）：整剧制作 / 设定 / 收件箱 / 设置。 */
export function ProjectWorkspacePage({
  projectId,
  onNavigate,
  onHandoff,
  ...ports
}: ProjectWorkspacePageProps) {
  return (
    <DramaStudio
      projectId={projectId}
      onNavigate={onNavigate}
      onHandoff={onHandoff}
      {...ports}
    />
  )
}
