/**
 * drama 能力包对外合同（对齐 `backend/modules/drama/surface/http`）。
 *
 * - 挂载在 `/api/drama/*`；
 * - 错误信封为嵌套 `{ error: { code, message } }`（`foundation/http` 已自动解包）；
 * - 后端暂未挂载 cast / inbox / queue / deleteWork 路由，不前端自造端点。
 */

export interface DramaWorkSettings {
  title: string
  aspect_ratio: string
  language: string
  mode: 'sample_confirm' | 'episode_confirm' | 'auto'
  concurrency: number
  prompt_max_chars: number
}

export interface DramaWorkDTO {
  id: string
  project_id?: string
  settings: DramaWorkSettings
  status: 'draft' | 'running' | 'paused' | 'completed'
  phase: string
  revision: number
  created_at: string
  updated_at: string
}

export interface DramaChapterSummaryDTO {
  id: string
  index: number
  title: string
  char_count: number
}

export interface DramaEpisodeDTO {
  id: string
  work_id: string
  index: number
  title: string
  chapter_indexes: number[]
  char_count: number
  stage: 'script' | 'prompt' | 'confirm' | 'video' | 'render' | 'done'
  status: 'pending' | 'in_progress' | 'waiting_confirm' | 'done' | 'failed'
  confirmed_fingerprint?: string
  confirmed_at?: string
  prompt_fingerprint?: string
  revision: number
  created_at: string
  updated_at: string
}

export interface DramaWorkDetailDTO {
  work: DramaWorkDTO
  chapters: DramaChapterSummaryDTO[]
  episodes: DramaEpisodeDTO[]
}

export interface DramaCreateWorkRequest {
  title: string
  aspect_ratio: string
  language: string
  mode: string
  concurrency: number
  prompt_max_chars: number
  project_id?: string
}

export interface DramaUpdateSettingsRequest {
  work_id: string
  revision: number
  settings: DramaWorkSettings
}

export interface DramaChapterInput {
  title: string
  content: string
}

export interface DramaImportChaptersRequest {
  work_id: string
  revision: number
  chapters: DramaChapterInput[]
}

export interface DramaImportResultDTO {
  work: DramaWorkDTO
  chapters: DramaChapterSummaryDTO[]
  total_chars: number
}

export interface DramaAutoSplitRequest {
  work_id: string
  per_episode: number
}

export interface DramaCreateEpisodesRequest {
  work_id: string
  episodes: Array<{ index: number; title: string; chapter_indexes: number[] }>
}

export interface DramaEpisodeContextDTO {
  work_id: string
  episode: DramaEpisodeDTO
  shots: Array<{
    id: string
    work_id: string
    episode_id: string
    paragraph_id?: string
    index: number
    duration_seconds: number
    status: string
    created_at: string
    updated_at: string
  }>
  prompts?: unknown[]
  cuts?: unknown[]
  script_hash?: string
}

export interface DramaError {
  kind:
    | 'unauthenticated'
    | 'too_large'
    | 'invalid'
    | 'denied'
    | 'not_found'
    | 'conflict'
    | 'insufficient_balance'
    | 'unavailable'
    | 'aborted'
    | 'network'
    | 'unknown'
  status: number
  code: string
  message: string
}
