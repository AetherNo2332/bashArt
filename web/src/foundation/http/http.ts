/**
 * 基础 HTTP 门面（无业务语义）：统一解包信封、保留机器可读分类与取消语义。
 *
 * - 响应信封 `{ data }` 或裸体统一由这里解包，调用方不得访问 `.data.data`；
 * - 失败保留 HTTP 状态与机器可读 code / reason（不解析 message）；
 * - AbortSignal 原样透传给注入的 fetch 实现（取消语义由调用方保留）。
 */

export class HttpError extends Error {
  readonly status: number
  readonly reason?: string
  readonly code?: string

  constructor(status: number, message: string, reason?: string, code?: string) {
    super(message)
    this.name = 'HttpError'
    this.status = status
    if (reason !== undefined) this.reason = reason
    if (code !== undefined) this.code = code
  }
}

export type FetchLike = typeof fetch

interface ErrorBody {
  code?: unknown
  reason?: unknown
  message?: unknown
  error?: { code?: unknown; reason?: unknown; message?: unknown }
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
    const errorBody = (body !== null && typeof body === 'object' ? body : {}) as ErrorBody
    const code =
      typeof errorBody.error?.code === 'string'
        ? errorBody.error.code
        : typeof errorBody.code === 'string'
          ? errorBody.code
          : undefined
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
    throw new HttpError(response.status, message, reason, code)
  }
  return unwrap<T>(body)
}