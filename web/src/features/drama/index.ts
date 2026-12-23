/**
 * drama 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/drama'`，不得深层 import。
 */

export { ProjectsPage } from './ui/projects-page'
export { NewProjectPage } from './ui/new-project-page'
export { ProjectWorkspacePage } from './ui/project-workspace-page'
export { EpisodeWorkspacePage } from './ui/episode-workspace-page'

export type {
  CreateProjectResult,
  DramaCanvasHandoff,
  DramaCastReadPort,
  DramaEpisodeReadPort,
  DramaFailureReason,
  DramaInboxReadPort,
  DramaModelCatalogPort,
  DramaProjectCommandPort,
  DramaProjectReadPort,
  DramaQueueReadPort,
  DramaQuotePort,
  DramaWorkspacePorts,
  DramaWriteFailure,
} from './model/ports'

export type {
  CastItem,
  CastKind,
  Continuity,
  DramaCanvasFocus,
  DramaDraft,
  DramaEpisode,
  DramaProject,
  DramaProjectStatus,
  DramaQuote,
  InboxItem,
  InboxKind,
  ModelOption,
  QueueItem,
  QueueStatus,
  Ratio,
  ReviewMode,
  Rhythm,
  SourceFormat,
  SplitMode,
  StageKey,
  StageTone,
} from './model/types'

export type { DraftIssue, DramaTone, ProjectFilter } from './model/rules'
export {
  canCreate,
  countByStatus,
  DRAMA_LIMITS,
  draftIssues,
  episodeProgress,
  episodeStageTones,
  filterEpisodes,
  filterProjects,
  groupCast,
  inboxCount,
  inboxTone,
  initialDraft,
  projectStatusTone,
  queueStatusTone,
  sortProjects,
  sortQueue,
  unavailableQuote,
} from './model/rules'
export { CAST_KINDS, RATIO_OPTIONS, STAGE_KEYS } from './model/types'


export {failureReason,splitSource} from './model/rules'
