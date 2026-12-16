/**
 * 全应用唯一 HTTP 门面。
 *
 * - 统一解包信封（`{ data }` 或裸体），页面/业务模块不得访问 `.data.data`；
 * - 失败按机器可读 `reason` 暴露（不解析 message）；
 * - 保留取消语义（AbortSignal 透传）。
 */

export class HttpError extends Error {
  readonly status: number
  readonly reason?: string

  constructor(status: number, message: string, reason?: string) {
    super(message)
    this.name = 'HttpError'
    this.status = status
    if (reason !== undefined) this.reason = reason
  }
}

export type FetchLike = typeof fetch

interface ErrorBody {
  reason?: unknown
  message?: unknown
  error?: { reason?: unknown; message?: unknown }
}

function unwrap<T>(body: unknown): T {
  if (body !== null && typeof body === 'object' && 'data' in body) {
    return (body as { data: T }).data
  }
  return body as T
}

export async function requestJson<T>(
  input: string,
  init: RequestInit,
  fetchImpl: FetchLike,
): Promise<T> {
  const response = await fetchImpl(input, init)
  const text = await response.text()
  let body: unknown = null
  if (text.length > 0) {
    try {
      body = JSON.parse(text)
    } catch {
      body = text
    }
  }
  if (!response.ok) {
    const errorBody = (body ?? {}) as ErrorBody
    const reason =
      typeof errorBody.error?.reason === 'string'
        ? errorBody.error.reason
        : typeof errorBody.reason === 'string'
          ? errorBody.reason
          : undefined
    const message =
      typeof errorBody.error?.message === 'string'
        ? errorBody.error.message
        : typeof errorBody.message === 'string'
          ? errorBody.message
          : `HTTP ${response.status}`
    throw new HttpError(response.status, message, reason)
  }
  return unwrap<T>(body)
}