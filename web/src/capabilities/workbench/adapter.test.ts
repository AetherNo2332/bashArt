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

    const adapter = createWorkbenchAdapter({ fetchImpl })
    const tools = await adapter.listTools()
    expect(tools[0]?.id).toBe('t-1')
    const presets = await adapter.listPresets('t-1')
    expect(presets[0]?.id).toBe('p-1')
    const receipt = await adapter.submitTask({ kind: 'image', prompt: 'cup', model: 'qwen-image' })
    expect(receipt.task_id).toBe('task-1')
  })
})
