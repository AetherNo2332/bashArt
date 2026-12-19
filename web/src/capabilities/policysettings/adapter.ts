import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import type {
  PolicySettingRecord,
  PolicySettingsError,
  PolicySettingsErrorCode,
  PolicySettingStored,
} from './contracts'
import type { PolicySettingsPort } from './ports'

export interface PolicySettingsAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

export interface PolicySettingsAdapter extends PolicySettingsPort {}

function joinUrl(baseUrl: string, path: string): string {
  return `${baseUrl.replace(/\/$/, '')}${path}`
}

function classify(code: string, status: number, message: string): PolicySettingsError {
  let kind: PolicySettingsErrorCode = 'unknown'
  if (code === 'policysettings.forbidden' || status === 403) kind = 'forbidden'
  else if (code === 'policysettings.method' || status === 405) kind = 'method'
  else if (code === 'policysettings.revision' || status === 409) kind = 'conflict'
  else if (status === 404) kind = 'not_found'
  else if (
    code === 'policysettings.key' ||
    code === 'policysettings.body' ||
    status === 400
  ) {
    kind = 'invalid'
  }
  return { kind, status, code, message }
}

function normalize(err: unknown): PolicySettingsError {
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

export function createPolicySettingsAdapter(
  deps: PolicySettingsAdapterDeps,
): PolicySettingsAdapter {
  const baseUrl = deps.baseUrl ?? ''
  const fetchImpl = deps.fetchImpl

  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })

  return {
    get: (key, signal) =>
      run(() =>
        requestJson<PolicySettingRecord>(
          joinUrl(baseUrl, `/admin/settings/${encodeURIComponent(key)}`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        ),
      ),
    put(key, value, expectedRevision, signal) {
      const qs =
        expectedRevision !== undefined ? `?expected_revision=${encodeURIComponent(String(expectedRevision))}` : ''
      return run(() =>
        requestJson<PolicySettingStored>(
          joinUrl(baseUrl, `/admin/settings/${encodeURIComponent(key)}${qs}`),
          {
            method: 'PUT',
            credentials: 'include',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(value),
            signal,
          },
          fetchImpl,
        ),
      )
    },
  }
}
