import { describe, expect, test } from 'bun:test'
import type { LocalKvPort } from '@/foundation/storage/ports'
import {
  DEFAULT_USER_COLUMNS,
  USER_COLUMN_KEYS,
  USER_COLUMN_STORAGE_KEY,
  readUserColumnSettings,
  writeUserColumnSettings,
} from './user-column-settings'

function fakeKv(initial: string | null = null): LocalKvPort & { value: string | null } {
  return {
    value: initial,
    get() {
      return this.value
    },
    set(_key, raw) {
      this.value = raw
    },
  }
}

describe('user-column-settings：白名单与异常兜底', () => {
  test('默认包含全部白名单列（含推广人标记列）', () => {
    expect([...DEFAULT_USER_COLUMNS]).toEqual([...USER_COLUMN_KEYS])
    expect(readUserColumnSettings(fakeKv())).toEqual(new Set(USER_COLUMN_KEYS))
  })

  test('读取损坏 JSON / 非数组 / 未知 key 时安全回退或过滤', () => {
    expect(readUserColumnSettings(fakeKv('{bad'))).toEqual(new Set(DEFAULT_USER_COLUMNS))
    expect(readUserColumnSettings(fakeKv('{"name":true}'))).toEqual(new Set(DEFAULT_USER_COLUMNS))
    expect([...readUserColumnSettings(fakeKv('["name","unknown","role"]'))]).toEqual(['name', 'role'])
  })

  test('写入只保留白名单 key 并持久化到约定 key；读写抛错不中断', () => {
    const kv = fakeKv()
    writeUserColumnSettings(new Set(['name', 'injected' as never, 'reservedMicrocredits']), kv)
    expect(kv.value).toBe(JSON.stringify(['name', 'reservedMicrocredits']))
    expect(kv.get(USER_COLUMN_STORAGE_KEY)).toBe(kv.value)

    const broken: LocalKvPort = {
      get() {
        throw new Error('storage disabled')
      },
      set() {
        throw new Error('quota exceeded')
      },
    }
    expect(readUserColumnSettings(broken)).toEqual(new Set(DEFAULT_USER_COLUMNS))
    expect(() => writeUserColumnSettings(new Set(['name']), broken)).not.toThrow()
  })
})
