import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import type {
  WorkbenchError,
  WorkbenchErrorCode,
  WorkbenchPresetDTO,
  WorkbenchTaskListResponse,
  WorkbenchTaskReceipt,
  WorkbenchToolDTO,
} from './contracts'
import type {
  WorkbenchAdminApiPort,
  WorkbenchCatalogApiPort,
  WorkbenchTaskApiPort,
} from './ports'

export interface WorkbenchAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

export interface WorkbenchAdapter
  extends WorkbenchCatalogApiPort,
    WorkbenchTaskApiPort,
    WorkbenchAdminApiPort {}

function joinUrl(baseUrl: string, path: string): string {
  return `${baseUrl.replace(/\/$/, '')}${path}`
}

function classify(code: string, status: number, message: string): WorkbenchError {
  let kind: WorkbenchErrorCode = 'unknown'
  if (code === 'workbench.unauthenticated' || status === 401) kind = 'unauthenticated'
  else if (code === 'workbench.denied' || status === 403) kind = 'denied'
  else if (code === 'workbench.not_found' || code === 'workbench.route' || status === 404) {
    kind = 'not_found'
  } else if (
    code === 'workbench.conflict' ||
    code === 'workbench.batch_conflict' ||
    code === 'workbench.fingerprint_mismatch' ||
    status === 409
  ) {
    kind = 'conflict'
  } else if (code === 'workbench.disabled') kind = 'disabled'
  else if (code === 'workbench.unavailable' || status === 503) kind = 'unavailable'
  else if (
    code === 'workbench.invalid' ||
    code === 'workbench.json' ||
    code === 'workbench.limit' ||
    code === 'workbench.offset' ||
    code === 'workbench.charge_limit_exceeded' ||
    status === 400
  ) {
    kind = 'invalid'
  }
  return { kind, status, code, message }
}

function normalize(err: unknown): WorkbenchError {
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

export function createWorkbenchAdapter(deps: WorkbenchAdapterDeps): WorkbenchAdapter {
  const baseUrl = deps.baseUrl ?? ''
  const fetchImpl = deps.fetchImpl

  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })

  const send = <T>(
    method: 'GET' | 'POST' | 'PUT' | 'DELETE',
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

  return {
    async listTools(signal) {
      const res = await send<{ tools: WorkbenchToolDTO[] }>('GET', '/api/workbench/tools', undefined, signal)
      return res.tools ?? []
    },
    async listPresets(toolId, signal) {
      const res = await send<{ presets: WorkbenchPresetDTO[] }>(
        'GET',
        `/api/workbench/tools/${encodeURIComponent(toolId)}/presets`,
        undefined,
        signal,
      )
      return res.presets ?? []
    },
    submitTask: (req, signal) =>
      send<WorkbenchTaskReceipt>('POST', '/api/workbench/tasks', req, signal),
    listTasks(params = {}, signal) {
      const qs = new URLSearchParams()
      if (params.limit !== undefined) qs.set('limit', String(params.limit))
      if (params.offset !== undefined) qs.set('offset', String(params.offset))
      const suffix = qs.toString()
      return send<WorkbenchTaskListResponse>(
        'GET',
        `/api/workbench/tasks${suffix ? `?${suffix}` : ''}`,
        undefined,
        signal,
      )
    },
    async listAdminTools(signal) {
      const res = await send<{ tools: WorkbenchToolDTO[] }>(
        'GET',
        '/api/workbench/admin/tools',
        undefined,
        signal,
      )
      return res.tools ?? []
    },
    createTool: (tool, signal) =>
      send<WorkbenchToolDTO>('POST', '/api/workbench/admin/tools', tool, signal),
    updateTool: (id, tool, signal) =>
      send<WorkbenchToolDTO>(
        'PUT',
        `/api/workbench/admin/tools/${encodeURIComponent(id)}`,
        tool,
        signal,
      ),
    deleteTool: (id, signal) =>
      send<{ status: string }>(
        'DELETE',
        `/api/workbench/admin/tools/${encodeURIComponent(id)}`,
        undefined,
        signal,
      ),
    createPreset: (preset, signal) =>
      send<WorkbenchPresetDTO>('POST', '/api/workbench/admin/presets', preset, signal),
    updatePreset: (id, preset, signal) =>
      send<WorkbenchPresetDTO>(
        'PUT',
        `/api/workbench/admin/presets/${encodeURIComponent(id)}`,
        preset,
        signal,
      ),
    deletePreset: (id, signal) =>
      send<{ status: string }>(
        'DELETE',
        `/api/workbench/admin/presets/${encodeURIComponent(id)}`,
        undefined,
        signal,
      ),
  }
}
