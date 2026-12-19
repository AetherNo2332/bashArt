/**
 * 基础 HTTP 门面（无业务语义）：统一解包信封、保留机器可读分类与取消语义。
 *
 * - 响应信封 `{ data }` 或裸体统一由这里解包，调用方不得访问 `.data.data`；
 * - 失败保留 HTTP 状态与机器可读 code / reason（不解析 message）；
 * - 成功响应体必须是 JSON，解析失败抛 `invalid_response` 的 HttpError（防 HTML 误当成功值）；
 * - 空 body（204 等）解包为 null，语义不变；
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

/**
 * 拼接 baseUrl 与相对路径：去掉 base 末尾斜杠后直接拼接。
 * 不做 URL 规范化 / 编码（路径参数由调用方负责 encodeURIComponent）。
 */
export function joinUrl(baseUrl: string, path: string): string {
  return baseUrl.replace(/\/$/, '') + path
}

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
      // 成功响应必须是 JSON：SPA fallback / 反代错配会回 HTML，
      // 若当成功值解包会让身份守卫误判登录态（fail-open），故此处 fail-closed。
      if (response.ok) {
        throw new HttpError(
          response.status,
          'Non-JSON response body (expected JSON)',
          undefined,
          'invalid_response',
        )
      }
      // 非 2xx 仍按原行为：错误体解析失败回退为裸文本，下面取不到字段就用空对象与 HTTP status。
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