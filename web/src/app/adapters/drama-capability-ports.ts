import type { DramaAdapter, DramaWork, DramaEpisode as ApiEpisode, DramaError } from '@/capabilities/drama'
import type { DramaDraft, DramaEpisode, DramaFailureReason, DramaProject, DramaProjectCommandPort, DramaProjectReadPort, DramaWorkspacePorts } from '@/features/drama'
import { STAGE_KEYS } from '@/features/drama'
import { DRAMA_LIMITS } from '@/capabilities/drama'

const dateValue = (value: string) => Date.parse(value) || 0
const status = (value: DramaWork['status']): DramaProject['status'] => value
function project(work: DramaWork, episodes: ApiEpisode[] = []): DramaProject {
  const done = episodes.filter((item) => item.status === 'done').length
  return { id: work.id, title: work.settings.title, status: status(work.status), ratio: work.settings.aspect_ratio, style: '', updatedAt: dateValue(work.updated_at), doneEpisodes: done, totalEpisodes: episodes.length, thumbnails: [], draft: work.status === 'draft' }
}
function episode(item: ApiEpisode): DramaEpisode {
  const stages = { script: 'idle', prompt: 'idle', confirm: 'idle', video: 'idle', render: 'idle', done: 'idle' } as DramaEpisode['stages']
  const index = STAGE_KEYS.indexOf(item.stage)
  const keys = STAGE_KEYS
  keys.forEach((key, position) => { stages[key] = position < index ? 'done' : position === index ? (item.status === 'failed' ? 'error' : item.status === 'waiting_confirm' ? 'review' : item.status === 'done' ? 'done' : 'active') : 'idle' })
  return { id: item.id, number: item.index, title: item.title, stages, finalCount: 0, totalShots: 0 }
}
export function createDramaCapabilityPorts(api: DramaAdapter): { projectRead: DramaProjectReadPort; projectCommand: DramaProjectCommandPort; workspace: DramaWorkspacePorts } {
  const failure = (error: unknown) => {
    const code = typeof error === 'object' && error !== null && 'kind' in error ? (error as DramaError).kind : 'drama.internal'
    const reason: DramaFailureReason = code === 'drama.feature_disabled' ? 'unavailable' : code === 'drama.unauthenticated' ? 'unauthenticated' : code === 'drama.denied' ? 'denied' : code === 'drama.not_found' ? 'notFound' : code === 'drama.conflict' ? 'conflict' : code === 'drama.invalid' ? 'validation' : 'unknown'
    return { ok: false as const, reason }
  }
  const projectRead: DramaProjectReadPort = {
    async listProjects() { return (await api.listWorks()).map((work) => project(work)) },
    async getProject(id) { const detail = await api.getWork(id); return project(detail.work, detail.episodes) },
  }
  const projectCommand: DramaProjectCommandPort = {
    async createProject(draft: DramaDraft) {
      try {
        const work = await api.createWork({ title: draft.title, aspect_ratio: draft.ratio, language: draft.dialogueLanguage, mode: draft.reviewMode === 'sample' ? 'sample_confirm' : draft.reviewMode === 'promptPerEpisode' ? 'episode_confirm' : 'auto', concurrency: draft.rhythm === 'parallel' ? DRAMA_LIMITS.defaultConcurrency : DRAMA_LIMITS.minConcurrency, prompt_max_chars: DRAMA_LIMITS.defaultPromptMax })
        if (draft.sourceText.trim() !== '') await api.importChapters(work.id, work.revision, [{ title: draft.title, content: draft.sourceText }])
        return { ok: true, projectId: work.id }
      } catch (error) { return failure(error) }
    },
  }
  const workspace: DramaWorkspacePorts = {
    projectRead,
    episodeRead: { async listEpisodes(id) { return (await api.listEpisodes(id)).map(episode) } },
  }
  return { projectRead, projectCommand, workspace }
}
