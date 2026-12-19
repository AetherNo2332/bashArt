import type {
  DramaAdapter,
  DramaEpisodeDTO,
  DramaError,
  DramaWorkDTO,
} from '@/capabilities/drama'
import type { LogicalModelAdapter } from '@/capabilities/logicalmodel'
import type {
  DramaDraft,
  DramaEpisode,
  DramaEpisodeCommandPort,
  DramaEpisodeReadPort,
  DramaFailureReason,
  DramaModelCatalogPort,
  DramaProject,
  DramaProjectCommandPort,
  DramaProjectReadPort,
  DramaProjectStatus,
  StageKey,
  StageTone,
} from '@/features/drama'

/**
 * drama / logicalmodel 能力包 → drama 域端口翻译（装配层）。
 *
 * 已接通真实后端轴：
 * - `projectRead.listProjects` / `getProject` ← `GET /api/drama/works[/{id}]`；
 * - `projectCommand.createProject` ← `POST /api/drama/works`（可选 `chapters/import`）；
 * - `episodeRead.listEpisodes` ← `GET /api/drama/works/{id}/episodes`；
 * - `episodeCommand.addEpisode` ← `POST /api/drama/works/{id}/episodes`；
 * - `modelCatalog.listModels` ← `GET /api/models`。
 *
 * 后端缺口（返回 honest unavailable，不伪造成功）：
 * - `deleteProject` / `saveDraft` / `renameEpisode` / `deleteEpisode`；
 * - `castRead` / `inboxRead` / `queueRead` / `quote`。
 */

function isDramaError(value: unknown): value is DramaError {
  return (
    typeof value === 'object' &&
    value !== null &&
    typeof (value as DramaError).kind === 'string' &&
    typeof (value as DramaError).status === 'number'
  )
}

function mapFailureReason(error: unknown): DramaFailureReason {
  if (isDramaError(error)) {
    if (error.kind === 'invalid' || error.kind === 'too_large') return 'validation'
    if (error.kind === 'conflict') return 'conflict'
    if (error.kind === 'not_found') return 'notFound'
    if (error.kind === 'unavailable') return 'unavailable'
  }
  return 'unknown'
}

function mapWorkStatus(status: DramaWorkDTO['status']): DramaProjectStatus {
  switch (status) {
    case 'running':
      return 'inProgress'
    case 'paused':
      return 'paused'
    case 'completed':
      return 'completed'
    case 'draft':
    default:
      return 'notStarted'
  }
}

function toDramaProject(work: DramaWorkDTO, episodes: readonly DramaEpisodeDTO[] = []): DramaProject {
  const doneEpisodes = episodes.filter((ep) => ep.status === 'done').length
  return {
    id: work.id,
    title: work.settings.title,
    status: mapWorkStatus(work.status),
    ratio: work.settings.aspect_ratio,
    style: '',
    updatedAt: Date.parse(work.updated_at) || 0,
    doneEpisodes,
    totalEpisodes: episodes.length,
    thumbnails: [],
    draft: work.status === 'draft',
  }
}

function stageToneFor(
  current: DramaEpisodeDTO['stage'],
  status: DramaEpisodeDTO['status'],
  key: StageKey,
): StageTone {
  const order: Record<StageKey, number> = { script: 0, prompt: 1, video: 2, final: 3 }
  const currentRank =
    current === 'script'
      ? 0
      : current === 'prompt' || current === 'confirm'
        ? 1
        : current === 'video'
          ? 2
          : 3
  const targetRank = order[key]
  if (current === 'done' || status === 'done' || targetRank < currentRank) return 'done'
  if (targetRank > currentRank) return 'idle'
  if (status === 'failed') return 'error'
  if (status === 'waiting_confirm') return 'review'
  if (status === 'in_progress') return 'active'
  return 'ready'
}

function toDramaEpisode(episode: DramaEpisodeDTO): DramaEpisode {
  return {
    id: episode.id,
    number: episode.index,
    title: episode.title,
    stages: {
      script: stageToneFor(episode.stage, episode.status, 'script'),
      prompt: stageToneFor(episode.stage, episode.status, 'prompt'),
      video: stageToneFor(episode.stage, episode.status, 'video'),
      final: stageToneFor(episode.stage, episode.status, 'final'),
    },
    finalCount: episode.status === 'done' ? 1 : 0,
    totalShots: 0,
  }
}

function mapReviewMode(mode: DramaDraft['reviewMode']): 'sample_confirm' | 'episode_confirm' | 'auto' {
  if (mode === 'sample') return 'sample_confirm'
  if (mode === 'promptPerEpisode') return 'episode_confirm'
  return 'auto'
}

export interface DramaCapabilityPorts {
  projectRead: DramaProjectReadPort
  projectCommand: DramaProjectCommandPort
  episodeRead: DramaEpisodeReadPort
  episodeCommand: DramaEpisodeCommandPort
  modelCatalog: DramaModelCatalogPort
}

export function createDramaCapabilityPorts(
  drama: Pick<
    DramaAdapter,
    'listWorks' | 'getWork' | 'createWork' | 'importChapters' | 'listEpisodes' | 'createEpisodes'
  >,
  models: Pick<LogicalModelAdapter, 'listModels'>,
): DramaCapabilityPorts {
  const projectRead: DramaProjectReadPort = {
    async listProjects() {
      const works = await drama.listWorks()
      return works.map((work) => toDramaProject(work))
    },
    async getProject(projectId) {
      try {
        const detail = await drama.getWork(projectId)
        return toDramaProject(detail.work, detail.episodes)
      } catch (error) {
        if (isDramaError(error) && error.kind === 'not_found') return null
        throw error
      }
    },
  }

  const projectCommand: DramaProjectCommandPort = {
    async createProject(draft) {
      const title = draft.title.trim()
      if (!title) return { ok: false, reason: 'validation' }
      try {
        const work = await drama.createWork({
          title,
          aspect_ratio: draft.ratio,
          language: draft.dialogueLanguage,
          mode: mapReviewMode(draft.reviewMode),
          concurrency: 4,
          prompt_max_chars: 2000,
        })
        if (draft.sourceText.trim().length > 0) {
          await drama.importChapters(work.id, {
            work_id: work.id,
            revision: work.revision,
            chapters: [{ title, content: draft.sourceText }],
          })
        }
        return { ok: true, projectId: work.id }
      } catch (error) {
        return {
          ok: false,
          reason: mapFailureReason(error),
          ...(error instanceof Error ? { detail: error.message } : {}),
        }
      }
    },
    saveDraft: async () => ({ ok: false, reason: 'unavailable' }),
    deleteProject: async () => ({ ok: false, reason: 'unavailable' }),
  }

  const episodeRead: DramaEpisodeReadPort = {
    async listEpisodes(projectId) {
      const episodes = await drama.listEpisodes(projectId)
      return episodes.map(toDramaEpisode)
    },
  }

  const episodeCommand: DramaEpisodeCommandPort = {
    renameEpisode: async () => ({ ok: false, reason: 'unavailable' }),
    async addEpisode(projectId, afterEpisodeId) {
      try {
        const existing = await drama.listEpisodes(projectId)
        const anchor = afterEpisodeId
          ? existing.find((ep) => ep.id === afterEpisodeId)
          : existing[existing.length - 1]
        const nextIndex = (anchor?.index ?? existing.length) + 1
        await drama.createEpisodes(projectId, {
          work_id: projectId,
          episodes: [{ index: nextIndex, title: `Episode ${nextIndex}`, chapter_indexes: [] }],
        })
        return { ok: true }
      } catch (error) {
        return {
          ok: false,
          reason: mapFailureReason(error),
          ...(error instanceof Error ? { detail: error.message } : {}),
        }
      }
    },
    deleteEpisode: async () => ({ ok: false, reason: 'unavailable' }),
  }

  const modelCatalog: DramaModelCatalogPort = {
    async listModels() {
      const list = await models.listModels()
      return list.filter((item) => item.enabled).map((item) => ({ id: item.code, label: item.name || item.code }))
    },
  }

  return { projectRead, projectCommand, episodeRead, episodeCommand, modelCatalog }
}
