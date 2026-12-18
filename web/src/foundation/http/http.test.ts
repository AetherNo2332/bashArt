import { describe, expect, test } from 'bun:test'
import { HttpError, requestJson, type FetchLike } from './http'

function fetchReturning(status: number, body: string): FetchLike {
  return (async () =>
    new Response(body, { status, headers: { 'Content-Type': 'application/json' } })) as unknown as FetchLike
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
})