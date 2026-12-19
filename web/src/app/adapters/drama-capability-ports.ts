import type { DramaAdapter, DramaWork, DramaEpisode as ApiEpisode } from '@/capabilities/drama'
import type {
  DramaDraft,
  DramaEpisode,
  DramaProject,
  DramaProjectCommandPort,
  DramaProjectReadPort,
  DramaWorkspacePorts,
} from '@/features/drama'
import { STAGE_KEYS, failureReason, splitSource } from '@/features/drama'
import { DRAMA_LIMITS } from '@/capabilities/drama'

const dateValue = (value: string) => Date.parse(value) || 0
const status = (value: DramaWork['status']): DramaProject['status'] => value
function project(work: DramaWork, episodes?: ApiEpisode[]): DramaProject {
  const done = episodes?.filter((item) => item.status === 'done').length
  return {
    id: work.id,
    title: work.settings.title,
    status: status(work.status),
    ratio: work.settings.aspect_ratio,
    style: '',
    updatedAt: dateValue(work.updated_at),
    doneEpisodes: done,
    totalEpisodes: episodes?.length,
    revision: work.revision,
    settings: work.settings,
    episodes: episodes?.map(episode),
    thumbnails: [],
    draft: work.status === 'draft',
  }
}
function episode(item: ApiEpisode): DramaEpisode {
  const stages = {
    script: 'idle',
    prompt: 'idle',
    confirm: 'idle',
    video: 'idle',
    render: 'idle',
    done: 'idle',
  } as DramaEpisode['stages']
  const index = STAGE_KEYS.indexOf(item.stage)
  const keys = STAGE_KEYS
  keys.forEach((key, position) => {
    stages[key] =
      position < index
        ? 'done'
        : position === index
          ? item.status === 'failed'
            ? 'error'
            : item.status === 'waiting_confirm'
              ? 'review'
              : item.status === 'done'
                ? 'done'
                : 'active'
          : 'idle'
  })
  return {
    id: item.id,
    number: item.index,
    title: item.title,
    stages,
    finalCount: 0,
    totalShots: 0,
  }
}
export function createDramaCapabilityPorts(api: DramaAdapter): {
  projectRead: DramaProjectReadPort
  projectCommand: DramaProjectCommandPort
  workspace: DramaWorkspacePorts
} {
  const projectRead: DramaProjectReadPort = {
    async listProjects(signal) {
      return (await api.listWorks(signal)).map((row) => project(row))
    },
    async getProject(id, s) {
      const detail = await api.getWork(id, s)
      return { ...project(detail.work, detail.episodes ?? []), chapters: detail.chapters ?? [] }
    },
  }
  const projectCommand: DramaProjectCommandPort = {
    async createProject(draft: DramaDraft, s) {
      let projectId: string | undefined
      try {
        const work = await api.createWork(
          {
            title: draft.title.trim(),
            aspect_ratio: draft.ratio,
            language: draft.dialogueLanguage,
            mode:
              draft.reviewMode === 'sample'
                ? 'sample_confirm'
                : draft.reviewMode === 'promptPerEpisode'
                  ? 'episode_confirm'
                  : 'auto',
            concurrency:
              draft.rhythm === 'parallel'
                ? DRAMA_LIMITS.defaultConcurrency
                : DRAMA_LIMITS.minConcurrency,
            prompt_max_chars: DRAMA_LIMITS.defaultPromptMax,
          },
          s,
        )
        projectId = work.id
        await api.importChapters(work.id, work.revision, chapters(draft.sourceText, draft.title), s)
        await api.autoSplitEpisodes(work.id, draft.chaptersPerEpisode, s)
        return { ok: true, projectId }
      } catch (error) {
        return { ok: false, reason: failureReason(error), projectId }
      }
    },
  }
  const workspace: DramaWorkspacePorts = {
    projectRead,
    episodeRead: {
      async listEpisodes(id, s) {
        return (await api.listEpisodes(id, s)).map(episode)
      },
    },
    workCommand: {
      async start(id, s) {
        await api.startWork(id, s)
      },
      async pause(id, s) {
        await api.pauseWork(id, s)
      },
      async resume(id, s) {
        await api.resumeWork(id, s)
      },
      async update(id, rev, settings, s) {
        await api.updateSettings(id, rev, settings, s)
      },
    },
    episodeFlow: {
      context: api.episodeContext,
      async advance(...args) {
        await api.advanceEpisode(...args)
      },
      async confirm(...args) {
        await api.confirmEpisode(...args)
      },
      async split(...args) {
        await api.autoSplitEpisodes(...args)
      },
      async create(...args) {
        await api.createEpisodes(...args)
      },
      async import(id, rev, content, title, s) {
        await api.importChapters(id, rev, chapters(content, title), s)
      },
    },
    dispatch: {
      async dispatch(id, s) {
        return summary(await api.dispatchWork(id, s))
      },
      async reconcile(id, s) {
        return summary(undefined, await api.reconcileWork(id, s))
      },
      async advance(id, s) {
        const result = await api.advanceWork(id, s)
        return summary(result.dispatch, result.outcomes)
      },
    },
  }
  return { projectRead, projectCommand, workspace }
}
function chapters(text: string, title: string) {
  return splitSource(text).map((content) => ({ title: title.trim(), content: content.trim() }))
}
function summary(
  dispatch?: import('@/capabilities/drama').DramaDispatchResult,
  outcomes?: import('@/capabilities/drama').DramaJobResultOutcome[],
) {
  return {
    planned: dispatch?.planned?.length ?? 0,
    items: dispatch?.items?.length ?? 0,
    outcomes: outcomes?.length ?? 0,
    errors: dispatch?.items?.filter((item) => item.error).length ?? 0,
  }
}
