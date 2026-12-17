import { describe, expect, test } from 'bun:test'
import {
  APP_QUERY_DEFAULTS,
  APP_QUERY_STALE_TIME_MS,
  createAppQueryClient,
} from './query-client'

/**
 * QueryClient 默认值窄测：固定 staleTime / retry / 不随窗口聚焦重取，
 * 并证明两次构造不共享可变状态、client 默认值与声明常量同源。
 */
describe('应用 QueryClient 默认值', () => {
  test('staleTime 常量为 30_000', () => {
    expect(APP_QUERY_STALE_TIME_MS).toBe(30_000)
  })

  test('client 默认查询选项：30s 复用、retry 1、不随窗口聚焦重取', () => {
    const client = createAppQueryClient()
    const queries = client.getDefaultOptions().queries
    expect(queries?.staleTime).toBe(APP_QUERY_STALE_TIME_MS)
    expect(queries?.retry).toBe(1)
    expect(queries?.refetchOnWindowFocus).toBe(false)
  })

  test('两次调用返回不同实例，职责不共享可变状态', () => {
    expect(createAppQueryClient()).not.toBe(createAppQueryClient())
  })

  test('client 默认值与 APP_QUERY_DEFAULTS 同源（同一真源）', () => {
    const client = createAppQueryClient()
    expect(client.getDefaultOptions()).toBe(APP_QUERY_DEFAULTS)
    expect(client.getDefaultOptions().queries).toBe(APP_QUERY_DEFAULTS.queries)
  })
})
