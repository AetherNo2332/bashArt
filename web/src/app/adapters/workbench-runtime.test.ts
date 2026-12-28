import { afterEach, describe, expect, test } from 'bun:test'

const realFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = realFetch
})

describe('workbench-runtime 工作台接线', () => {
  test('工作台经 /api 基址请求 /api/workbench/tools，不重复拼 /api/api', async () => {
    const calls: string[] = []
    globalThis.fetch = (async (input: RequestInfo | URL) => {
      calls.push(String(input))
      return new Response('{"tools":[]}', {
        status: 200,
        headers: { 'content-type': 'application/json' },
      })
    }) as typeof fetch

    const { appWorkbenchAdapter } = await import('./workbench-runtime')
    await appWorkbenchAdapter.listTools()

    expect(calls).toEqual(['/api/workbench/tools'])
  })
})
