import { useCallback } from 'react'
import { computeSnap, type SizeRect, type SnapResult } from '../model/alignment'
import { ALIGN_SNAP_THRESHOLD } from '../model/viewport'

/**
 * 吸附门面：阈值从 `model/viewport` 唯一常量源读取，几何规则在 `model/alignment`。
 */
export function useCanvasAlignment() {
  const compute = useCallback(
    (moving: SizeRect, others: readonly SizeRect[]): SnapResult =>
      computeSnap(moving, others, ALIGN_SNAP_THRESHOLD),
    [],
  )

  return { compute }
}
