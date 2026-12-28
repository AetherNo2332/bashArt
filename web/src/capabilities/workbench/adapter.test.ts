import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createWorkbenchAdapter } from './adapter'

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('capabilities/workbench adapter', () => {
  test('解包 tools/presets 并提交任务', async () => {
    const fetchImpl = (async (input: URL | RequestInfo, init?: RequestInit) => {
      const url = String(input)
      if (url.endsWith('/api/workbench/tools')) {
        return jsonResponse({ tools: [{ id: 't-1', kind: 'image', name: 'White BG', sort_order: 1, capability_json: '{}', enabled: true, version: 1, created_at: '', updated_at: '' }] })
      }
      if (url.endsWith('/api/workbench/tools/t-1/presets')) {
        return jsonResponse({ presets: [{ id: 'p-1', tool_id: 't-1', name: 'Clean', sort_order: 1, enabled: true, version: 1, created_at: '', updated_at: '' }] })
      }
      if (url.endsWith('/api/workbench/tasks') && init?.method === 'POST') {
        return jsonResponse({ task_id: 'task-1', submission_id: 'sub-1', replayed: false }, 201)
      }
      return jsonResponse({ items: [], total: 0 })
    }) as unknown as FetchLike

    const adapter = createWorkbenchAdapter({ baseUrl: '/api', fetchImpl })
    const tools = await adapter.listTools()
    expect(tools[0]?.id).toBe('t-1')
    const presets = await adapter.listPresets('t-1')
    expect(presets[0]?.id).toBe('p-1')
    const receipt = await adapter.submitTask({ kind: 'image', prompt: 'cup', model: 'qwen-image' })
    expect(receipt.task_id).toBe('task-1')
  })

  test('listAdminTools 读取管理员全量目录（含 disabled）并解包 tools', async () => {
    const calls: Array<{ url: string; method?: string }> = []
    const fetchImpl = (async (input: URL | RequestInfo, init?: RequestInit) => {
      const url = String(input)
      calls.push({ url, method: init?.method })
      if (url.endsWith('/api/workbench/admin/tools')) {
        return jsonResponse({
          tools: [
            {
              id: 't-1', kind: 'image', name: 'Enabled tool', sort_order: 1,
              capability_json: '{}', enabled: true, version: 1, created_at: '', updated_at: '',
            },
            {
              id: 't-2', kind: 'video', name: 'Disabled tool', sort_order: 2,
              capability_json: '{}', enabled: false, version: 2, created_at: '', updated_at: '',
            },
          ],
        })
      }
      return jsonResponse({ tools: [] })
    }) as unknown as FetchLike

    const adapter = createWorkbenchAdapter({ baseUrl: '/api', fetchImpl })
    const tools = await adapter.listAdminTools()
    expect(calls).toEqual([{ url: '/api/workbench/admin/tools', method: 'GET' }])
    expect(tools.map((tool) => [tool.id, tool.enabled])).toEqual([
      ['t-1', true],
      ['t-2', false],
    ])
  })

  test('listAdminTools 遇 403 保留分类化 denied 错误，不伪造成空目录', async () => {
    const fetchImpl = (async () =>
      jsonResponse({ code: 'workbench.denied', message: 'administrator authorization is required' }, 403)) as unknown as FetchLike
    const adapter = createWorkbenchAdapter({ baseUrl: '/api', fetchImpl })
    await expect(adapter.listAdminTools()).rejects.toMatchObject({
      kind: 'denied',
      status: 403,
      code: 'workbench.denied',
    })
  })
})
