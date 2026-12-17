import { describe, expect, test } from 'bun:test'
import { createFakeKvStore } from './fake-storage'

describe('foundation/storage fake 端口', () => {
  test('local 轴 get/set 读写内存表；缺失返回 null', () => {
    const store = createFakeKvStore()
    expect(store.local.get('missing')).toBeNull()

    store.local.set('pref.viewport', '{"zoom":1}')
    expect(store.local.get('pref.viewport')).toBe('{"zoom":1}')
    expect(store.map.get('pref.viewport')).toBe('{"zoom":1}')
  })

  test('async 轴与 local 轴共享同一内存表', async () => {
    const store = createFakeKvStore()

    await store.async.set('projection:a::b', '[{"id":"e1"}]')
    expect(await store.async.get('projection:a::b')).toBe('[{"id":"e1"}]')
    expect(store.local.get('projection:a::b')).toBe('[{"id":"e1"}]')

    store.local.set('projection:a::c', '[]')
    expect(await store.async.get('projection:a::c')).toBe('[]')
    expect(await store.async.get('missing')).toBeNull()
  })
})
