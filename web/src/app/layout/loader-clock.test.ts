import { describe, expect, test } from 'bun:test'
import { createLoaderClock, LOADER_SESSION_GAP_MS } from './loader-clock'

describe('loaderClock 会话时钟', () => {
  test('400ms 会话窗口内连续挂载：elapsed 继续累计，clock 取当前时刻', () => {
    let t = 1000
    const clock = createLoaderClock(() => t)
    expect(clock.read()).toEqual({ '--loader-clock': '1000ms', '--loader-elapsed': '0ms' })
    clock.enter()
    t = 1400
    clock.leave()
    t = 1650 // 距上次卸载 250ms（<= 400ms）：同一会话
    clock.enter()
    expect(clock.read()).toEqual({ '--loader-clock': '1650ms', '--loader-elapsed': '650ms' })
    clock.leave()
  })

  test('距上次卸载超过 400ms 才开新会话：elapsed 归零', () => {
    let t = 1000
    const clock = createLoaderClock(() => t)
    clock.read()
    clock.enter()
    t = 1200
    clock.leave()
    t = 1200 + LOADER_SESSION_GAP_MS + 1
    expect(clock.read()).toEqual({ '--loader-clock': `${t}ms`, '--loader-elapsed': '0ms' })
  })

  test('仍有活跃 loader 时读取不重置会话起点', () => {
    let t = 500
    const clock = createLoaderClock(() => t)
    clock.read()
    clock.enter()
    t = 900
    clock.enter()
    expect(clock.read()['--loader-elapsed']).toBe('400ms')
    clock.leave()
    clock.leave()
    t = 1000
    expect(clock.read()['--loader-elapsed']).toBe('500ms')
  })
})