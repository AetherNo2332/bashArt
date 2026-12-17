import { describe, expect, test } from 'bun:test'
import { BACKGROUND_PREFETCH_ORDER, connectionAllowsPrefetch, runIdlePrefetch } from './route-prefetch-core'

describe('后台预取顺序', () => {
  test('先 canvas / drama，且不重复、不包含随延后挂载加载的 agent / auth', () => {
    expect(BACKGROUND_PREFETCH_ORDER.slice(0, 2)).toEqual(['canvas', 'drama'])
    expect(new Set(BACKGROUND_PREFETCH_ORDER).size).toBe(BACKGROUND_PREFETCH_ORDER.length)
    expect(BACKGROUND_PREFETCH_ORDER).not.toContain('agent')
    expect(BACKGROUND_PREFETCH_ORDER).not.toContain('auth')
  })
})

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) await Promise.resolve()
}

describe('后台预取网络准入', () => {
  test('在线且非省流、非慢网才允许', () => {
    expect(connectionAllowsPrefetch(undefined, true)).toBe(true)
    expect(connectionAllowsPrefetch({ saveData: false, effectiveType: '4g' }, true)).toBe(true)
    expect(connectionAllowsPrefetch({ saveData: true, effectiveType: '4g' }, true)).toBe(false)
    expect(connectionAllowsPrefetch({ effectiveType: '2g' }, true)).toBe(false)
    expect(connectionAllowsPrefetch({ effectiveType: '3g' }, true)).toBe(false)
    expect(connectionAllowsPrefetch({ effectiveType: '4g' }, false)).toBe(false)
  })
})

describe('空闲预取队列', () => {
  test('一次空闲只发起一个任务；前一个 settle 后才等下一次空闲', async () => {
    const log: string[] = []
    const pendingIdle: Array<() => void> = []
    const idle = (callback: () => void): void => {
      pendingIdle.push(callback)
    }
    runIdlePrefetch(
      [
        async () => {
          log.push('start:a')
          await Promise.resolve()
          log.push('end:a')
        },
        async () => {
          log.push('start:b')
        },
      ],
      idle,
    )
    // 初始只排队一个空闲回调，没有任何任务抢跑。
    expect(pendingIdle).toHaveLength(1)
    expect(log).toEqual([])

    pendingIdle.shift()?.()
    await flushMicrotasks()
    expect(log).toEqual(['start:a', 'end:a'])
    expect(pendingIdle).toHaveLength(1)

    pendingIdle.shift()?.()
    await flushMicrotasks()
    expect(log).toEqual(['start:a', 'end:a', 'start:b'])
    expect(pendingIdle).toHaveLength(0)
  })

  test('单个任务失败不阻断后续任务，也不会重入发起两个', async () => {
    const log: string[] = []
    const pendingIdle: Array<() => void> = []
    const idle = (callback: () => void): void => {
      pendingIdle.push(callback)
    }
    runIdlePrefetch(
      [
        async () => {
          log.push('failing')
          throw new Error('chunk failed')
        },
        async () => {
          log.push('next')
        },
      ],
      idle,
    )
    pendingIdle.shift()?.()
    await flushMicrotasks()
    expect(log).toEqual(['failing'])
    expect(pendingIdle).toHaveLength(1)
    pendingIdle.shift()?.()
    await flushMicrotasks()
    expect(log).toEqual(['failing', 'next'])
  })
})