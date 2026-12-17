import { afterEach, describe, expect, test } from 'bun:test'
import { useCanvasStore } from './store'
import {
  createDowngradeTracker,
  nextLowerMode,
  PERFORMANCE_DOWNGRADE_RULE,
  PERFORMANCE_REASON_KEY,
  trackDowngradeFrame,
} from './store-ui'
import zhCN from '../messages/zh-CN'
import enUS from '../messages/en-US'

afterEach(() => {
  useCanvasStore.setState({
    performanceMode: 'auto',
    performanceReason: 'default',
    performanceManualLocked: false,
  })
})

describe('nextLowerMode 自动降档顺序（只降不自动升）', () => {
  test('auto → balanced → performance；performance 已是最低档保持不变', () => {
    expect(nextLowerMode('auto')).toBe('balanced')
    expect(nextLowerMode('balanced')).toBe('performance')
    expect(nextLowerMode('performance')).toBe('performance')
  })
})

describe('trackDowngradeFrame 连续超阈判定', () => {
  const { p95Ms, consecutiveFrames } = PERFORMANCE_DOWNGRADE_RULE

  test('P95 低于阈值：计数清零，不触发降级', () => {
    const tracker = createDowngradeTracker()
    for (let i = 0; i < consecutiveFrames; i += 1) {
      expect(trackDowngradeFrame(tracker, p95Ms - 1)).toBe('none')
    }
    expect(tracker.consecutive).toBe(0)
  })

  test('连续超阈达到帧数：触发一次降级并清零计数；不会自动回升', () => {
    const tracker = createDowngradeTracker()
    for (let i = 1; i < consecutiveFrames; i += 1) {
      expect(trackDowngradeFrame(tracker, p95Ms + 1)).toBe('none')
    }
    expect(tracker.consecutive).toBe(consecutiveFrames - 1)
    expect(trackDowngradeFrame(tracker, p95Ms + 1)).toBe('downgrade')
    expect(tracker.consecutive).toBe(0)
    // 降级后继续超阈只再降一档，绝不自动升回。
    expect(trackDowngradeFrame(tracker, p95Ms + 1)).toBe('none')
  })

  test('中间回落打断连续计数：不触发降级', () => {
    const tracker = createDowngradeTracker()
    trackDowngradeFrame(tracker, p95Ms + 1)
    trackDowngradeFrame(tracker, p95Ms + 1)
    trackDowngradeFrame(tracker, p95Ms - 1)
    expect(tracker.consecutive).toBe(0)
    for (let i = 0; i < consecutiveFrames - 1; i += 1) {
      expect(trackDowngradeFrame(tracker, p95Ms + 1)).toBe('none')
    }
    expect(trackDowngradeFrame(tracker, p95Ms + 1)).toBe('downgrade')
  })

  test('非有限 P95 按未超阈处理', () => {
    const tracker = createDowngradeTracker()
    expect(trackDowngradeFrame(tracker, Number.NaN)).toBe('none')
    expect(tracker.consecutive).toBe(0)
  })
})

describe('store-ui 档位写入口与手动锁定', () => {
  test('自动降级写入 reason=degraded_p95，不锁定后续判定', () => {
    useCanvasStore.getState().setPerformanceMode('balanced', 'degraded_p95')
    const state = useCanvasStore.getState()
    expect(state.performanceMode).toBe('balanced')
    expect(state.performanceReason).toBe('degraded_p95')
    expect(state.performanceManualLocked).toBe(false)
  })

  test('手动切换写入 reason=manual 并锁定：本会话不再自动改回', () => {
    useCanvasStore.getState().setPerformanceMode('auto', 'manual')
    const state = useCanvasStore.getState()
    expect(state.performanceMode).toBe('auto')
    expect(state.performanceReason).toBe('manual')
    expect(state.performanceManualLocked).toBe(true)
  })
})

describe('reason 码映射文案', () => {
  test('每个原因码在 zh-CN / en-US 都有非空译文', () => {
    const zh = zhCN as Record<string, string>
    const en = enUS as Record<string, string>
    for (const reason of Object.keys(PERFORMANCE_REASON_KEY)) {
      const key = PERFORMANCE_REASON_KEY[reason as keyof typeof PERFORMANCE_REASON_KEY]
      const zhValue = zh[key] ?? ''
      const enValue = en[key] ?? ''
      expect(typeof zhValue).toBe('string')
      expect(zhValue.length).toBeGreaterThan(0)
      expect(typeof enValue).toBe('string')
      expect(enValue.length).toBeGreaterThan(0)
    }
  })
})
