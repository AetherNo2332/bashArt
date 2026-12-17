/**
 * 浏览器存储适配器（foundation/storage 唯一允许直连浏览器存储的文件）。
 *
 * 仅由 app 装配层 import；feature hook 与测试不直接引用本文件。
 * - `createBrowserLocalKvPort`：localStorage 同步 KV；
 * - `createBrowserAsyncKvPort`：localforage 异步 KV。
 * 两类读写失败都静默降级，不上抛、不做重试。
 */

import localforage from 'localforage'
import type { AsyncKvPort, LocalKvPort } from './ports'

function browserLocalStorage(): Storage | null {
  if (typeof window === 'undefined') return null
  try {
    return window.localStorage
  } catch {
    return null
  }
}

/** 同步 localStorage KV 适配器；存储不可用 / 读写异常时静默降级。 */
export function createBrowserLocalKvPort(): LocalKvPort {
  return {
    get(key) {
      const storage = browserLocalStorage()
      if (!storage) return null
      try {
        return storage.getItem(key)
      } catch {
        return null
      }
    },
    set(key, raw) {
      const storage = browserLocalStorage()
      if (!storage) return
      try {
        storage.setItem(key, raw)
      } catch {
        // 配额满 / 隐私模式：丢弃本次写入，不阻塞调用方。
      }
    },
  }
}

const asyncStorage = localforage.createInstance({
  name: 'bashcanvas',
  storeName: 'foundation_kv',
  description: 'foundation generic async KV; keys assembled by app',
})

/** 异步 localforage KV 适配器；读取非字符串值按缺失处理，写失败静默降级。 */
export function createBrowserAsyncKvPort(): AsyncKvPort {
  return {
    async get(key) {
      try {
        const value = await asyncStorage.getItem<string>(key)
        return typeof value === 'string' ? value : null
      } catch {
        return null
      }
    },
    async set(key, raw) {
      try {
        await asyncStorage.setItem(key, raw)
      } catch {
        // 配额满 / 存储不可用：丢弃本次写入，不阻塞调用方。
      }
    },
  }
}
