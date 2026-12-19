import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import type {
  DramaEpisodeContextDTO,
  DramaEpisodeDTO,
  DramaError,
  DramaImportResultDTO,
  DramaWorkDetailDTO,
  DramaWorkDTO,
} from './contracts'
import type { DramaApiPort } from './ports'

export interface DramaAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

export interface DramaAdapter extends DramaApiPort {}

function joinUrl(baseUrl: string, path: string): string {
  return `${baseUrl.replace(/\/$/, '')}${path}`
}

function classify(code: string, status: number, message: string): DramaError {
  let kind: DramaError['kind'] = 'unknown'
  if (code === 'drama.unauthenticated' || status === 401) kind = 'unauthenticated'
  else if (code === 'drama.too_large' || status === 413) kind = 'too_large'
  else if (code === 'drama.insufficient_balance' || status === 402) kind = 'insufficient_balance'
  else if (code === 'drama.denied' || code === 'drama.feature_disabled' || status === 403) {
    kind = 'denied'
  } else if (code === 'drama.not_found' || status === 404) kind = 'not_found'
  else if (code === 'drama.conflict' || status === 409) kind = 'conflict'
  else if (code === 'drama.unavailable' || status === 503) kind = 'unavailable'
  else if (code === 'drama.invalid' || status === 400) kind = 'invalid'
  return { kind, status, code, message }
}

function normalize(err: unknown): DramaError {
  if (err instanceof HttpError) return classify(err.code ?? '', err.status, err.message)
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  return {
    kind: 'network',
    status: 0,
    code: '',
    message: err instanceof Error ? err.message : String(err),
  }
}

export function createDramaAdapter(deps: DramaAdapterDeps): DramaAdapter {
  const baseUrl = deps.baseUrl ?? ''
  const fetchImpl = deps.fetchImpl

  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })

  const send = <T>(
    method: 'GET' | 'POST' | 'PUT',
    path: string,
    body?: unknown,
    signal?: AbortSignal,
  ): Promise<T> =>
    run(() =>
      requestJson<T>(
        joinUrl(baseUrl, path),
        {
          method,
          credentials: 'include',
          ...(body === undefined
            ? {}
            : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
          signal,
        },
        fetchImpl,
      ),
    )

  const workPath = (workId: string, suffix = ''): string =>
    `/api/drama/works/${encodeURIComponent(workId)}${suffix}`

  return {
    listWorks: (signal) => send<DramaWorkDTO[]>('GET', '/api/drama/works', undefined, signal),
    createWork: (req, signal) => send<DramaWorkDTO>('POST', '/api/drama/works', req, signal),
    getWork: (workId, signal) => send<DramaWorkDetailDTO>('GET', workPath(workId), undefined, signal),
    updateSettings: (workId, req, signal) =>
      send<DramaWorkDTO>('PUT', workPath(workId, '/settings'), req, signal),
    bindProject: (workId, projectId, signal) =>
      send<DramaWorkDTO>('POST', workPath(workId, '/bind-project'), { project_id: projectId }, signal),
    importChapters: (workId, req, signal) =>
      send<DramaImportResultDTO>('POST', workPath(workId, '/chapters/import'), req, signal),
    autoSplitEpisodes: (workId, req, signal) =>
      send<DramaEpisodeDTO[]>('POST', workPath(workId, '/episodes/auto-split'), req, signal),
    createEpisodes: (workId, req, signal) =>
      send<DramaEpisodeDTO[]>('POST', workPath(workId, '/episodes'), req, signal),
    listEpisodes: (workId, signal) =>
      send<DramaEpisodeDTO[]>('GET', workPath(workId, '/episodes'), undefined, signal),
    getEpisodeContext: (workId, episodeId, signal) =>
      send<DramaEpisodeContextDTO>(
        'GET',
        workPath(workId, `/episodes/${encodeURIComponent(episodeId)}/context`),
        undefined,
        signal,
      ),
    start: (workId, signal) => send<DramaWorkDTO>('POST', workPath(workId, '/start'), undefined, signal),
    pause: (workId, signal) => send<DramaWorkDTO>('POST', workPath(workId, '/pause'), undefined, signal),
    resume: (workId, signal) =>
      send<DramaWorkDTO>('POST', workPath(workId, '/resume'), undefined, signal),
  }
}
