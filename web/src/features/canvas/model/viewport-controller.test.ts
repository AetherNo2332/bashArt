import { describe, expect, test } from 'bun:test'
import { createViewportController } from './viewport-controller'

describe('viewport-controller', () => {
  test('初始 live 与 committed 同位姿且引用稳定', () => {
    const controller = createViewportController({ initial: { x: 1, y: 2, scale: 1 }, onDirty: () => {} })
    expect(controller.getPose()).toEqual({ x: 1, y: 2, scale: 1 })
    expect(controller.getCommittedPose()).toBe(controller.getPose())
    expect(controller.getCommittedPose()).toBe(controller.getCommittedPose())
    expect(controller.isInteracting()).toBe(false)
  })

  test('setPose 只改 live、变化时调 onDirty、不通知 committed 订阅者；等值写入返回 false', () => {
    let dirty = 0
    let notified = 0
    const controller = createViewportController({
      initial: { x: 0, y: 0, scale: 1 },
      onDirty: () => {
        dirty += 1
      },
    })
    const committedBefore = controller.getCommittedPose()
    controller.subscribeCommitted(() => {
      notified += 1
    })

    expect(controller.setPose({ x: 10, y: 0, scale: 1 })).toBe(true)
    expect(controller.getPose()).toEqual({ x: 10, y: 0, scale: 1 })
    expect(dirty).toBe(1)
    expect(notified).toBe(0)
    expect(controller.getCommittedPose()).toBe(committedBefore)

    expect(controller.setPose({ x: 10, y: 0, scale: 1 })).toBe(false)
    expect(dirty).toBe(1)
  })

  test('手势：begin/end 支持嵌套，计数归零才提交并通知一次；无变化不通知', () => {
    let notified = 0
    let last = { x: 0, y: 0, scale: 1 }
    const controller = createViewportController({ initial: { x: 0, y: 0, scale: 1 }, onDirty: () => {} })
    controller.subscribeCommitted((pose) => {
      notified += 1
      last = pose
    })

    controller.beginGesture('pan')
    controller.beginGesture('wheel')
    expect(controller.isInteracting()).toBe(true)
    controller.setPose({ x: 30, y: 40, scale: 1 })
    controller.endGesture()
    expect(controller.isInteracting()).toBe(true)
    expect(notified).toBe(0)
    expect(controller.getCommittedPose()).toEqual({ x: 0, y: 0, scale: 1 })

    controller.endGesture()
    expect(controller.isInteracting()).toBe(false)
    expect(notified).toBe(1)
    expect(last).toEqual({ x: 30, y: 40, scale: 1 })
    expect(controller.getCommittedPose()).toBe(controller.getPose())

    // 没有新的 live 变化时再开合手势不重复通知。
    controller.beginGesture('pan')
    controller.endGesture()
    expect(notified).toBe(1)
  })

  test('endGesture 在无手势时是 no-op', () => {
    let notified = 0
    const controller = createViewportController({ initial: { x: 0, y: 0, scale: 1 }, onDirty: () => {} })
    controller.subscribeCommitted(() => {
      notified += 1
    })
    controller.endGesture()
    expect(notified).toBe(0)
    expect(controller.isInteracting()).toBe(false)
  })

  test('applyCommitted 同时写 live 与 committed 并通知；相同提交不重复通知', () => {
    let dirty = 0
    let notified = 0
    const controller = createViewportController({
      initial: { x: 0, y: 0, scale: 1 },
      onDirty: () => {
        dirty += 1
      },
    })
    controller.subscribeCommitted(() => {
      notified += 1
    })

    controller.applyCommitted({ x: 5, y: 6, scale: 1.5 })
    expect(controller.getPose()).toEqual({ x: 5, y: 6, scale: 1.5 })
    expect(controller.getCommittedPose()).toEqual({ x: 5, y: 6, scale: 1.5 })
    expect(controller.getCommittedPose()).toBe(controller.getPose())
    expect(dirty).toBe(1)
    expect(notified).toBe(1)

    controller.applyCommitted({ x: 5, y: 6, scale: 1.5 })
    expect(dirty).toBe(1)
    expect(notified).toBe(1)
  })

  test('panBy 走 live 通道：改 live、调 onDirty、不通知 committed', () => {
    let dirty = 0
    let notified = 0
    const controller = createViewportController({
      initial: { x: 1, y: 2, scale: 2 },
      onDirty: () => {
        dirty += 1
      },
    })
    controller.subscribeCommitted(() => {
      notified += 1
    })
    controller.panBy(10, -4)
    expect(controller.getPose()).toEqual({ x: 11, y: -2, scale: 2 })
    expect(dirty).toBe(1)
    expect(notified).toBe(0)

    controller.panBy(0, 0)
    expect(dirty).toBe(1)
  })

  test('退订后不再收到通知；destroy 清空订阅并冻结写入口', () => {
    let dirty = 0
    let notified = 0
    const controller = createViewportController({
      initial: { x: 0, y: 0, scale: 1 },
      onDirty: () => {
        dirty += 1
      },
    })
    const unsubscribe = controller.subscribeCommitted(() => {
      notified += 1
    })
    unsubscribe()
    controller.applyCommitted({ x: 1, y: 1, scale: 1 })
    expect(notified).toBe(0)
    expect(dirty).toBe(1)

    controller.subscribeCommitted(() => {
      notified += 1
    })
    controller.destroy()
    expect(controller.setPose({ x: 9, y: 9, scale: 1 })).toBe(false)
    controller.applyCommitted({ x: 7, y: 7, scale: 1 })
    expect(notified).toBe(0)
    expect(controller.getPose()).toEqual({ x: 1, y: 1, scale: 1 })
  })
})