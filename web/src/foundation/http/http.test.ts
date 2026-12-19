import { describe, expect, test } from 'bun:test'
import { HttpError, joinUrl, requestJson, type FetchLike } from './http'

function fetchReturning(
  status: number,
  body: string | null,
  headers: Record<string, string> = { 'Content-Type': 'application/json' },
): FetchLike {
  return (async () => new Response(body, { status, headers })) as unknown as FetchLike
}

describe('foundation/http', () => {
  test('统一解包 data 信封与裸体响应', async () => {
    const wrapped = await requestJson<{ id: string }>(
      '/x',
      {},
      fetchReturning(200, JSON.stringify({ data: { id: 'a' } })),
    )
    expect(wrapped).toEqual({ id: 'a' })

    const bare = await requestJson<{ id: string }>(
      '/x',
      {},
      fetchReturning(200, JSON.stringify({ id: 'b' })),
    )
    expect(bare).toEqual({ id: 'b' })
  })

  test('非 2xx 抛出 HttpError，保留 status / code / reason / message', async () => {
    const fetchImpl = fetchReturning(
      409,
      JSON.stringify({ code: 'identity.conflict', reason: 'conflict', message: 'already exists' }),
    )
    try {
      await requestJson('/x', {}, fetchImpl)
      throw new Error('expected HttpError')
    } catch (error) {
      expect(error).toBeInstanceOf(HttpError)
      const httpError = error as HttpError
      expect(httpError.status).toBe(409)
      expect(httpError.code).toBe('identity.conflict')
      expect(httpError.reason).toBe('conflict')
      expect(httpError.message).toBe('already exists')
    }
  })

  test('兼容嵌套 error 对象并透传 AbortSignal', async () => {
    let seenInit: RequestInit | undefined
    const fetchImpl = (async (_input: string, init: RequestInit) => {
      seenInit = init
      return new Response(JSON.stringify({ error: { code: 'assets.not_found', reason: 'not_found' } }), {
        status: 404,
      })
    }) as unknown as FetchLike
    const controller = new AbortController()
    await expect(requestJson('/x', { signal: controller.signal }, fetchImpl)).rejects.toMatchObject({
      status: 404,
      code: 'assets.not_found',
      reason: 'not_found',
    })
    expect(seenInit?.signal).toBe(controller.signal)
  })

  test('成功响应体为 HTML（SPA fallback）时 fail-closed 抛出 HttpError', async () => {
    const fetchImpl = fetchReturning(200, '<!doctype html><html><body>bashArt</body></html>', {
      'Content-Type': 'text/html; charset=utf-8',
    })
    try {
      await requestJson('/api/identity/profile', {}, fetchImpl)
      throw new Error('expected HttpError')
    } catch (error) {
      expect(error).toBeInstanceOf(HttpError)
      const httpError = error as HttpError
      expect(httpError.status).toBe(200)
      expect(httpError.code).toBe('invalid_response')
    }
  })

  test('成功响应体为非法 JSON 纯文本时 fail-closed 抛出 HttpError', async () => {
    const fetchImpl = fetchReturning(200, 'not-json-plain-text')
    await expect(requestJson('/x', {}, fetchImpl)).rejects.toMatchObject({
      name: 'HttpError',
      status: 200,
      code: 'invalid_response',
    })
  })

  test('204 / 空 body 仍解包为 null', async () => {
    const noContent = await requestJson<null>('/x', {}, fetchReturning(204, null))
    expect(noContent).toBeNull()

    const emptyBody = await requestJson<null>('/x', {}, fetchReturning(200, ''))
    expect(emptyBody).toBeNull()
  })
})

describe('joinUrl', () => {
  test('去掉 base 末尾斜杠后直接拼接相对路径', () => {
    expect(joinUrl('https://api.example.com', '/x')).toBe('https://api.example.com/x')
    expect(joinUrl('https://api.example.com/', '/x')).toBe('https://api.example.com/x')
    expect(joinUrl('', '/x')).toBe('/x')
  })
})