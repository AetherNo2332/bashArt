import type { DramaCanvasHandoff, DramaWorkspacePorts } from '../model/ports'
import { DramaStudio } from './studio/drama-studio'

export interface EpisodeWorkspacePageProps extends DramaWorkspacePorts {
  projectId: string
  episodeId: string
  onNavigate?: (to: string) => void
  onHandoff?: DramaCanvasHandoff
}

/** 剧集制作台（`/projects/:projectId/e/:episodeId`）：URL 定位到指定剧集。 */
export function EpisodeWorkspacePage({
  projectId,
  episodeId,
  onNavigate,
  onHandoff,
  ...ports
}: EpisodeWorkspacePageProps) {
  return (
    <DramaStudio
      projectId={projectId}
      episodeId={episodeId}
      onNavigate={onNavigate}
      onHandoff={onHandoff}
      {...ports}
    />
  )
}
