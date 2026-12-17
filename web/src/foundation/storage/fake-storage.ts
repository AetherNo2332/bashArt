/**
 * 存储端口内存 fake（仅供测试 / 夹具）。
 *
 * 同步与异步端口共享同一个内存 `Map`，便于测试跨轴读写；不触碰 localStorage / localforage。
 */

import type { AsyncKvPort, LocalKvPort } from './ports'

export interface FakeKvStore {
  /** 同步 KV 轴（内存 Map）。 */
  local: LocalKvPort
  /** 异步 KV 轴（共享同一内存 Map）。 */
  async: AsyncKvPort
  /** 底层内存表，测试可直接断言 / 预置。 */
  map: Map<string, string>
}

export function createFakeKvStore(): FakeKvStore {
  const map = new Map<string, string>()

  const local: LocalKvPort = {
    get(key) {
      return map.has(key) ? (map.get(key) as string) : null
    },
    set(key, raw) {
      map.set(key, raw)
    },
  }

  const asyncKv: AsyncKvPort = {
    async get(key) {
      return map.has(key) ? (map.get(key) as string) : null
    },
    async set(key, raw) {
      map.set(key, raw)
    },
  }

  return { local, async: asyncKv, map }
}
