import { describe, expect, test } from 'bun:test'
import { TaskPortError, toTaskFailure } from './errors'

describe('域分类失败归一', () => {
  test('TaskPortError 保留 kind / status / 原始 code / message', () => {
    const failure = toTaskFailure(
      new TaskPortError({
        kind: 'conflict',
        status: 409,
        code: 'task.retry_cap_unavailable',
        message: 'retry is not available',
      }),
    )
    expect(failure).toEqual({
      kind: 'conflict',
      status: 409,
      code: 'task.retry_cap_unavailable',
      message: 'retry is not available',
    })
  })

  test('能力包分类对象（非 Error）按 kind 归一', () => {
    expect(
      toTaskFailure({ kind: 'unavailable', status: 503, code: 'task.billing_unavailable', message: 'no billing' }),
    ).toEqual({ kind: 'unavailable', status: 503, code: 'task.billing_unavailable', message: 'no billing' })
  })

  test('AbortError → aborted；普通 Error → unknown；未知值 fail-closed 为 unknown', () => {
    const abort = new Error('aborted')
    abort.name = 'AbortError'
    expect(toTaskFailure(abort)).toMatchObject({ kind: 'aborted', status: 0, message: 'aborted' })
    expect(toTaskFailure(new Error('boom'))).toMatchObject({
      kind: 'unknown',
      status: 0,
      message: 'boom',
    })
    expect(toTaskFailure('raw')).toMatchObject({ kind: 'unknown', status: 0, message: 'raw' })
    expect(toTaskFailure(null)).toEqual({ kind: 'unknown', status: 0, code: '', message: '' })
  })
})
