import { describe, expect, test } from 'bun:test'
import { err, ok } from './result'

describe('foundation/result', () => {
  test('ok 携带成功值', () => {
    expect(ok(42)).toEqual({ ok: true, value: 42 })
  })

  test('err 携带分类化错误', () => {
    expect(err('invalid')).toEqual({ ok: false, error: 'invalid' })
  })
})