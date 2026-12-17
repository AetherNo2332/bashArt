/**
 * drama 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/drama'`，不得深层 import。
 */

export { ProjectsPage } from './ui/projects-page'
export { NewProjectPage } from './ui/new-project-page'
export { ProjectWorkspacePage } from './ui/project-workspace-page'
export { EpisodeWorkspacePage } from './ui/episode-workspace-page'

export type {
  AddEpisodeResult,
  CreateProjectResult,
  DeleteEpisodeResult,
  DeleteProjectResult,
  DramaCanvasHandoff,
  DramaCastReadPort,
  DramaEpisodeCommandPort,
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
  RenameEpisodeResult,
  SaveDraftResult,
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

export type { EpisodeTab, StudioView } from './hooks/use-drama-studio'
