import { describe, expect, test } from 'bun:test'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'

const source = readFileSync(join(import.meta.dir, 'canvas-session.tsx'), 'utf8')

describe('CanvasSessionProvider 加载态沿用启动壳动画', () => {
  test('端口准备期间复用共享 LoadingSignal + loaderClock，不自建第二套加载条', () => {
    expect(source).toContain("from '../layout/loading-signal'")
    expect(source).toContain("from '../layout/loader-clock'")
    expect(source).toContain('<LoadingSignal />')
    expect(source).toContain('loaderClock.read()')
    expect(source).toContain("t('app.loading.boot')")
    expect(source).not.toContain('animate-pulse')
  })
})