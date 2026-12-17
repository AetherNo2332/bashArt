import type { ViewportState } from './viewport'

/**
 * 视口控制器（视口/交互通道唯一真源，纯 TS）。
 *
 * 双通道硬边界（设计 §3.1）：本文件只依赖 `model/viewport.ts` 的位姿类型，
 * 不 import store / selectors / commands / 节点类型；手势期只写 live 位姿并调 `onDirty`
 * 请求下一帧，不通知 React；只有手势结束或离散操作才写 committed 并通知订阅者。
 *
 * 两个通知面：
 * - `onDirty`：帧调度器的 `invalidate`，每帧合帧一次 DOM 表面写；
 * - `subscribeCommitted`：提交位姿订阅（React `useSyncExternalStore`），每手势最多一次。
 */

export type ViewportListener = (pose: ViewportState) => void
export type GestureKind = 'pan' | 'wheel' | 'minimap' | 'program'

export interface ViewportController {
  /** 实时位姿（事件换算 / 帧任务读）。 */
  getPose(): ViewportState
  /** 最近一次提交位姿（稳定引用：仅 commit 时换新对象）。 */
  getCommittedPose(): ViewportState
  isInteracting(): boolean
  /** 写 live；变化时调 `onDirty`；不通知 committed 订阅者。返回是否发生变化。 */
  setPose(next: ViewportState): boolean
  /** 相对平移（小地图/键盘），走 live 通道。 */
  panBy(dx: number, dy: number): void
  beginGesture(kind: GestureKind): void
  /** 结束手势：手势计数归零时写 committed 并通知订阅者。 */
  endGesture(): void
  /** 离散操作（按钮缩放/适配/居中/重置）：写 live + committed 并通知。 */
  applyCommitted(next: ViewportState): void
  subscribeCommitted(listener: ViewportListener): () => void
  destroy(): void
}

function samePose(a: ViewportState, b: ViewportState): boolean {
  return a.x === b.x && a.y === b.y && a.scale === b.scale
}

function copyPose(pose: ViewportState): ViewportState {
  return { x: pose.x, y: pose.y, scale: pose.scale }
}

export function createViewportController(options: {
  initial: ViewportState
  onDirty: () => void
}): ViewportController {
  let pose: ViewportState = copyPose(options.initial)
  let committed: ViewportState = pose
  let gestureDepth = 0
  let destroyed = false
  const listeners = new Set<ViewportListener>()

  const notify = () => {
    for (const listener of [...listeners]) listener(committed)
  }

  return {
    getPose() {
      return pose
    },
    getCommittedPose() {
      return committed
    },
    isInteracting() {
      return gestureDepth > 0
    },
    setPose(next) {
      if (destroyed) return false
      if (samePose(pose, next)) return false
      pose = copyPose(next)
      options.onDirty()
      return true
    },
    panBy(dx, dy) {
      if (destroyed) return
      if (dx === 0 && dy === 0) return
      const next: ViewportState = { x: pose.x + dx, y: pose.y + dy, scale: pose.scale }
      if (samePose(pose, next)) return
      pose = next
      options.onDirty()
    },
    beginGesture(_kind) {
      if (destroyed) return
      gestureDepth += 1
    },
    endGesture() {
      if (destroyed) return
      if (gestureDepth === 0) return
      gestureDepth -= 1
      if (gestureDepth > 0) return
      if (samePose(committed, pose)) return
      committed = pose
      notify()
    },
    applyCommitted(next) {
      if (destroyed) return
      const normalized = copyPose(next)
      const liveChanged = !samePose(pose, normalized)
      const commitChanged = !samePose(committed, normalized)
      pose = normalized
      if (commitChanged) committed = normalized
      if (liveChanged) options.onDirty()
      if (commitChanged) notify()
    },
    subscribeCommitted(listener) {
      if (destroyed) return () => {}
      listeners.add(listener)
      return () => {
        listeners.delete(listener)
      }
    },
    destroy() {
      if (destroyed) return
      destroyed = true
      listeners.clear()
      gestureDepth = 0
    },
  }
}