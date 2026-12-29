import { describe, expect, test } from 'bun:test'
import { parseAgentMediaTaskResult } from './run-stream'

describe('generation task result parsing', () => {
  test('accepts only a complete image/video task reference', () => {
    expect(
      parseAgentMediaTaskResult('{"task_id":"task-7","kind":"video","status":"running"}', 'workbench.video.generate'),
    ).toEqual({ taskId: 'task-7', kind: 'video', status: 'running' })
  })

  test('leaves malformed, incomplete and non-media tool output alone', () => {
    expect(parseAgentMediaTaskResult('{broken', 'workbench.video.generate')).toBeUndefined()
    expect(parseAgentMediaTaskResult('{"task_id":"task-7","kind":"text","status":"succeeded"}', 'workbench.video.generate')).toBeUndefined()
    expect(parseAgentMediaTaskResult('{"task_id":"task-7","kind":"image"}', 'workbench.image.generate')).toBeUndefined()
    expect(parseAgentMediaTaskResult('{"task_id":"task-7","kind":"video","status":"running"}', 'assistant.text')).toBeUndefined()
  })
})
