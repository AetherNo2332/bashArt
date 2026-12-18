import { describe, expect, test } from 'bun:test'
import { createDramaAdapter } from './adapter'
import { DramaApiError } from './contract'
import { isDramaFeatureDisabled } from './adapter'
import type { FetchLike } from '@/foundation/http'

function response(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

describe('capabilities/drama adapter', () => {
  test('工作列表使用真实 drama 路径并保留 snake_case wire', async () => {
    let seenUrl = ''
    const fetchImpl = (async (input: string) => {
      seenUrl = input
      return response([])
    }) as unknown as FetchLike
    await createDramaAdapter({ baseUrl: '/api', fetchImpl }).listWorks()
    expect(seenUrl).toBe('/api/drama/works')
  })

  test('创建工作不透传前端字段，使用后端白名单字段', async () => {
    let body = ''
    const fetchImpl = (async (_input: string, init?: RequestInit) => {
      body = String(init?.body ?? '')
      return response({ id: 'w1' }, 201)
    }) as unknown as FetchLike
    await createDramaAdapter({ baseUrl: '/api', fetchImpl }).createWork({
      title: 'Demo',
      aspect_ratio: '9:16',
      language: 'zh-CN',
      mode: 'sample_confirm',
      concurrency: 1,
      prompt_max_chars: 2000,
    })
    expect(JSON.parse(body)).toEqual({
      title: 'Demo',
      aspect_ratio: '9:16',
      language: 'zh-CN',
      mode: 'sample_confirm',
      concurrency: 1,
      prompt_max_chars: 2000,
    })
  })

  test('推进和确认分别使用后端六阶段与确认 scope', async () => {
    const requests: Array<{ path: string; body: string }> = []
    const fetchImpl = (async (input: string, init?: RequestInit) => {
      requests.push({ path: input, body: String(init?.body ?? '') })
      return response({ confirmation: { id: 'c1' }, episode: { id: 'e1' } })
    }) as unknown as FetchLike
    const adapter = createDramaAdapter({ baseUrl: '/api', fetchImpl })
    await adapter.advanceEpisode('w1', 'e1', 'render')
    await adapter.confirmEpisode('w1', 'e1', 'episode')
    expect(requests).toEqual([
      { path: '/api/drama/works/w1/episodes/e1/advance', body: '{"to_stage":"render"}' },
      { path: '/api/drama/works/w1/episodes/e1/confirm', body: '{"scope":"episode"}' },
    ])
  })

  test('确认接口解包 episode，不把外层 confirmation 当作剧集', async () => {
    const fetchImpl = (async () => response({ confirmation: { id: 'c1' }, episode: { id: 'e1' } })) as unknown as FetchLike
    await expect(createDramaAdapter({ baseUrl: '/api', fetchImpl }).confirmEpisode('w1', 'e1', 'episode')).resolves.toMatchObject({ id: 'e1' })
  })

  test('错误保持 Error 语义并识别 feature_disabled', async () => {
    const fetchImpl = (async () => response({ error: { code: 'drama.feature_disabled', message: 'disabled' } }, 403)) as unknown as FetchLike
    try {
      await createDramaAdapter({ baseUrl: '/api', fetchImpl }).listWorks()
      throw new Error('expected failure')
    } catch (error) {
      expect(error).toBeInstanceOf(Error)
      expect(error).toBeInstanceOf(DramaApiError)
      expect(isDramaFeatureDisabled(error)).toBe(true)
      expect((error as Error).message).toBe('disabled')
    }
  })
})
