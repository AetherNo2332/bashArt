import type { DramaPorts } from '../model/ports'
import { DramaStudio } from './studio/drama-studio'

export interface EpisodeWorkspacePageProps {
  projectId: string
  episodeId: string
  ports?: DramaPorts
  onNavigate?: (to: string) => void
}

/** 剧集制作台（`/projects/:projectId/e/:episodeId`）：URL 定位到指定剧集。 */
export function EpisodeWorkspacePage({
  projectId,
  episodeId,
  ports,
  onNavigate,
}: EpisodeWorkspacePageProps) {
  return (
    <DramaStudio projectId={projectId} episodeId={episodeId} ports={ports} onNavigate={onNavigate} />
  )
}
