import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createAgentAdapter } from './adapter'

describe('capabilities/agent adapter', () => {
  test('审批透传 Idempotency-Key 头，并流式解析 SSE 事件帧', async () => {
    let approvalHeader = ''
    const fetchImpl = (async (input: URL | RequestInfo, init?: RequestInit) => {
      const url = String(input)
      if (url.includes('/approvals/a-1/decide')) {
        approvalHeader = new Headers(init?.headers).get('Idempotency-Key') ?? ''
        return new Response(
          JSON.stringify({
            id: 'a-1',
            run_id: 'r-1',
            tool_name: 'canvas.write',
            call_id: 'c-1',
            status: 'approved',
            requested_at: '2026-12-20T00:00:00Z',
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      const sse = [
        'event: snapshot',
        'data: {"seq":0,"run_id":"r-1","kind":"snapshot","at":"2026-12-20T00:00:00Z"}',
        '',
        'id: 1',
        'event: text_delta',
        'data: {"seq":1,"run_id":"r-1","kind":"text_delta","at":"2026-12-20T00:00:01Z","text":"hi"}',
        '',
        '',
      ].join('\n')
      return new Response(sse, { status: 200, headers: { 'Content-Type': 'text/event-stream' } })
    }) as unknown as FetchLike

    const adapter = createAgentAdapter({ fetchImpl })
    const approval = await adapter.decideApproval('a-1', 'approve', 'idem-1')
    expect(approval.status).toBe('approved')
    expect(approvalHeader).toBe('idem-1')

    const controller = new AbortController()
    const events = []
    for await (const event of adapter.streamRunEvents('r-1', 0, controller.signal)) {
      events.push(event)
    }
    expect(events.length).toBe(2)
    expect(events[1]?.text).toBe('hi')
  })
})
