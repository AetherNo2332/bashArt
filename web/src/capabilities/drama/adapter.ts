import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import {
  DramaApiError,
  type DramaAdapter,
  type DramaWork,
  type DramaWorkSettings,
  type DramaEpisode,
  type DramaErrorCode,
} from './contract'
export interface DramaAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}
function classify(error: unknown): DramaApiError {
  if (error instanceof DramaApiError) return error
  const http = error instanceof HttpError ? error : undefined
  const code = typeof http?.code === 'string' ? http.code : ''
  const known: DramaErrorCode[] = [
    'drama.unauthenticated',
    'drama.denied',
    'drama.feature_disabled',
    'drama.not_found',
    'drama.conflict',
    'drama.insufficient_balance',
    'drama.deferred',
    'drama.invalid',
    'drama.too_large',
    'drama.unavailable',
    'drama.internal',
  ]
  const resolved = known.includes(code as DramaErrorCode)
    ? (code as DramaErrorCode)
    : http?.status === 401
      ? 'drama.unauthenticated'
      : http?.status === 402
        ? 'drama.insufficient_balance'
        : http?.status === 403
          ? 'drama.denied'
          : http?.status === 404
            ? 'drama.not_found'
            : http?.status === 409
              ? 'drama.conflict'
              : http?.status === 503
                ? 'drama.unavailable'
                : http?.status === 400
                  ? 'drama.invalid'
                  : 'drama.internal'
  return new DramaApiError({
    kind: resolved,
    status: http?.status ?? 0,
    code: resolved,
    message: http?.message ?? (error instanceof Error ? error.message : String(error)),
  })
}
export function isDramaFeatureDisabled(error: unknown): boolean {
  return classify(error).kind === 'drama.feature_disabled'
}
const join = (base: string, path: string) => `${base.replace(/\/$/, '')}${path}`
const init = (method: string, body?: unknown, signal?: AbortSignal): RequestInit => ({
  method,
  credentials: 'include',
  signal,
  ...(body === undefined
    ? {}
    : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
})

export function createDramaAdapter(deps: DramaAdapterDeps): DramaAdapter {
  const base = deps.baseUrl ?? ''
  async function request<T>(
    path: string,
    signal?: AbortSignal,
    method = 'POST',
    body?: unknown,
  ): Promise<T> {
    try {
      const result = await requestJson<T>(
        join(base, path),
        init(method, body, signal),
        deps.fetchImpl,
      )
      // Deferred operations return HTTP 202 with the error envelope.
      if (result && typeof result === 'object' && 'error' in result) {
        const detail = result.error as { code: string; message: string }
        throw new HttpError(202, detail.message, undefined, detail.code)
      }
      return result
    } catch (error) {
      if (signal?.aborted || (error instanceof Error && error.name === 'AbortError')) throw error
      throw classify(error)
    }
  }
  const root = '/drama/works'
  const work = (id: string) => root + '/' + encodeURIComponent(id)
  const episodes = (id: string) => work(id) + '/episodes'
  const episode = (id: string, e: string) => episodes(id) + '/' + encodeURIComponent(e)
  function settings({
    title,
    aspect_ratio,
    language,
    mode,
    concurrency,
    prompt_max_chars,
  }: DramaWorkSettings) {
    return { title, aspect_ratio, language, mode, concurrency, prompt_max_chars }
  }
  return {
    listWorks: async (signal) => (await request<DramaWork[]>(root, signal, 'GET')) ?? [],
    getWork: (id, s) => request(work(id), s, 'GET'),
    listEpisodes: async (id, s) => (await request<DramaEpisode[]>(episodes(id), s, 'GET')) ?? [],
    createWork: (input, s) =>
      request(root, s, 'POST', { ...settings(input), project_id: input.project_id }),
    updateSettings: (id, revision, input, s) =>
      request(work(id) + '/settings', s, 'PUT', { revision, settings: settings(input) }),
    importChapters: (id, revision, chapters, s) =>
      request(work(id) + '/chapters/import', s, 'POST', {
        revision,
        chapters: chapters.map(({ title, content }) => ({ title, content })),
      }),
    startWork: (id, s) => request(work(id) + '/start', s),
    pauseWork: (id, s) => request(work(id) + '/pause', s),
    resumeWork: (id, s) => request(work(id) + '/resume', s),
    dispatchWork: (id, s) => request(work(id) + '/dispatch', s),
    reconcileWork: (id, s) => request(work(id) + '/reconcile', s),
    advanceWork: (id, s) => request(work(id) + '/advance', s),
    autoSplitEpisodes: (id, per_episode, s) =>
      request(episodes(id) + '/auto-split', s, 'POST', { per_episode }),
    createEpisodes: (id, rows, s) =>
      request(episodes(id), s, 'POST', {
        episodes: rows.map(({ index, title, chapter_indexes }) => ({
          index,
          title,
          chapter_indexes,
        })),
      }),
    episodeContext: (id, e, s) => request(episode(id, e) + '/context', s, 'GET'),
    advanceEpisode: (id, e, to_stage, s) =>
      request(episode(id, e) + '/advance', s, 'POST', { to_stage }),
    confirmEpisode: async (id, e, scope, s) =>
      (await request<{ episode: DramaEpisode }>(episode(id, e) + '/confirm', s, 'POST', { scope }))
        .episode,
  }
}
