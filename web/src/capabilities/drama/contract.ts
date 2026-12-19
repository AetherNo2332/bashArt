export type DramaWorkStatus = 'draft' | 'running' | 'paused' | 'completed'
export type DramaWorkMode = 'sample_confirm' | 'episode_confirm' | 'auto'
export type DramaStage = 'script' | 'prompt' | 'confirm' | 'video' | 'render' | 'done'
export type DramaConfirmScope = 'sample' | 'episode'
export type DramaEpisodeStatus = 'pending' | 'in_progress' | 'waiting_confirm' | 'done' | 'failed'

export const DRAMA_LIMITS = {
  minChapters: 1,
  maxChapters: 3000,
  maxNameChars: 80,
  minPromptChars: 300,
  defaultConcurrency: 4,
  minConcurrency: 1,
  maxConcurrency: 16,
  defaultPromptMax: 2000,
  maxPromptMax: 8000,
} as const

export interface DramaWorkSettings {
  title: string
  aspect_ratio: string
  language: string
  mode: DramaWorkMode
  concurrency: number
  prompt_max_chars: number
}
export interface DramaWork {
  id: string
  project_id?: string
  settings: DramaWorkSettings
  status: DramaWorkStatus
  phase: string
  revision: number
  created_at: string
  updated_at: string
}
export interface DramaChapterSummary { id: string; index: number; title: string; char_count: number }
export interface DramaEpisode {
  id: string
  work_id: string
  index: number
  title: string
  chapter_indexes: number[]
  char_count: number
  stage: DramaStage
  status: DramaEpisodeStatus
  revision: number
  created_at: string
  updated_at: string
}
export interface DramaWorkDetail { work: DramaWork; chapters: DramaChapterSummary[]; episodes: DramaEpisode[] }
export interface CreateWorkInput {
  title: string
  aspect_ratio: string
  language: string
  mode: DramaWorkMode
  concurrency: number
  prompt_max_chars: number
  project_id?: string
}
export interface ImportChapterInput { title: string; content: string }
export interface DramaAdapter {
  listWorks(signal?: AbortSignal): Promise<DramaWork[]>
  getWork(workId: string, signal?: AbortSignal): Promise<DramaWorkDetail>
  createWork(input: CreateWorkInput, signal?: AbortSignal): Promise<DramaWork>
  importChapters(workId: string, revision: number, chapters: ImportChapterInput[], signal?: AbortSignal): Promise<unknown>
  listEpisodes(workId: string, signal?: AbortSignal): Promise<DramaEpisode[]>
  updateSettings(workId: string, revision: number, settings: DramaWorkSettings, signal?: AbortSignal): Promise<DramaWork>
  advanceEpisode(workId: string, episodeId: string, toStage: DramaStage, signal?: AbortSignal): Promise<DramaEpisode>
  confirmEpisode(workId: string, episodeId: string, scope: DramaConfirmScope, signal?: AbortSignal): Promise<DramaEpisode>
}

export type DramaErrorCode =
  | 'drama.unauthenticated' | 'drama.denied' | 'drama.feature_disabled' | 'drama.not_found'
  | 'drama.conflict' | 'drama.insufficient_balance' | 'drama.deferred' | 'drama.invalid'
  | 'drama.too_large' | 'drama.unavailable' | 'drama.internal'
export interface DramaError { kind: DramaErrorCode; status: number; code: DramaErrorCode; message: string }

export class DramaApiError extends Error implements DramaError {
  readonly kind: DramaErrorCode
  readonly status: number
  readonly code: DramaErrorCode

  constructor(error: Pick<DramaError, 'kind' | 'status' | 'code' | 'message'>) {
    super(error.message)
    this.name = 'DramaApiError'
    this.kind = error.kind
    this.status = error.status
    this.code = error.code
  }
}
