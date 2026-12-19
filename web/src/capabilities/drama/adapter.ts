import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import { DramaApiError, type CreateWorkInput, type DramaAdapter, type DramaEpisode, type DramaStage, type DramaWork, type DramaWorkDetail, type DramaWorkSettings, type ImportChapterInput, type DramaError, type DramaErrorCode } from './contract'

export interface DramaAdapterDeps { baseUrl?: string; fetchImpl: FetchLike }
function classify(error: unknown): DramaError {
  if (error instanceof DramaApiError) return error
  const http = error instanceof HttpError ? error : undefined
  const code = typeof http?.code === 'string' ? http.code : ''
  const known: DramaErrorCode[] = ['drama.unauthenticated', 'drama.denied', 'drama.feature_disabled', 'drama.not_found', 'drama.conflict', 'drama.insufficient_balance', 'drama.deferred', 'drama.invalid', 'drama.too_large', 'drama.unavailable', 'drama.internal']
  const resolved = known.includes(code as DramaErrorCode) ? code as DramaErrorCode : http?.status === 403 ? 'drama.denied' : http?.status === 404 ? 'drama.not_found' : http?.status === 409 ? 'drama.conflict' : http?.status === 503 ? 'drama.unavailable' : http?.status === 400 ? 'drama.invalid' : 'drama.internal'
  return new DramaApiError({ kind: resolved, status: http?.status ?? 0, code: resolved, message: http?.message ?? (error instanceof Error ? error.message : String(error)) })
}
export function isDramaFeatureDisabled(error: unknown): boolean {
  return classify(error).kind === 'drama.feature_disabled'
}
const join = (base: string, path: string) => `${base.replace(/\/$/, '')}${path}`
const init = (method: string, body?: unknown, signal?: AbortSignal): RequestInit => ({
  method,
  credentials: 'include',
  signal,
  ...(body === undefined ? {} : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
})

export function createDramaAdapter(deps: DramaAdapterDeps): DramaAdapter {
  const base = deps.baseUrl ?? ''
  const get = <T>(path: string, signal?: AbortSignal) => requestJson<T>(join(base, path), init('GET', undefined, signal), deps.fetchImpl)
  const post = <T>(path: string, body: unknown, signal?: AbortSignal) => requestJson<T>(join(base, path), init('POST', body, signal), deps.fetchImpl)
  const put = <T>(path: string, body: unknown, signal?: AbortSignal) => requestJson<T>(join(base, path), init('PUT', body, signal), deps.fetchImpl)
  const adapter: DramaAdapter = {
    listWorks: (signal) => get<DramaWork[]>('/drama/works', signal),
    getWork: (workId, signal) => get<DramaWorkDetail>(`/drama/works/${encodeURIComponent(workId)}`, signal),
    createWork: (input, signal) => post<DramaWork>('/drama/works', input, signal),
    importChapters: (workId, revision, chapters: ImportChapterInput[], signal) => post<unknown>(`/drama/works/${encodeURIComponent(workId)}/chapters/import`, { revision, chapters }, signal),
    listEpisodes: (workId, signal) => get<DramaEpisode[]>(`/drama/works/${encodeURIComponent(workId)}/episodes`, signal),
    updateSettings: (workId, revision, settings, signal) => put<DramaWork>(`/drama/works/${encodeURIComponent(workId)}/settings`, { revision, settings }, signal),
    advanceEpisode: (workId, episodeId, toStage, signal) => post<DramaEpisode>(`/drama/works/${encodeURIComponent(workId)}/episodes/${encodeURIComponent(episodeId)}/advance`, { to_stage: toStage }, signal),
    confirmEpisode: async (workId, episodeId, scope, signal) => (await post<{ confirmation: unknown; episode: DramaEpisode }>(`/drama/works/${encodeURIComponent(workId)}/episodes/${encodeURIComponent(episodeId)}/confirm`, { scope }, signal)).episode,
  }
  return Object.fromEntries(Object.entries(adapter).map(([key, method]) => [key, async (...args: unknown[]) => { try { return await (method as (...values: unknown[]) => Promise<unknown>)(...args) } catch (error) { throw classify(error) } }])) as unknown as DramaAdapter
}
