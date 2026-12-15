/**
 * 纯几何吸附：拖动中节点矩形 vs 其它节点，在阈值内对齐 X 左 / 中 / 右、Y 上 / 中 / 下。
 * 零 React、零 DOM；阈值由调用方传入（世界坐标），hook 层从 `model/viewport` 读常量。
 */

export interface SizeRect {
  x: number
  y: number
  width: number
  height: number
}

export interface AlignmentGuide {
  /** `x` = 竖线（比较水平位置），`y` = 横线。 */
  orientation: 'x' | 'y'
  /** 世界坐标：竖线取 x，横线取 y。 */
  position: number
  /** 线段两端（世界坐标）：竖线为 y 起止，横线为 x 起止。 */
  start: number
  end: number
}

export interface SnapResult {
  /** 需要额外施加的世界位移，与原始指针位移叠加。 */
  dx: number
  dy: number
  guides: AlignmentGuide[]
}

function anchorsX(rect: SizeRect): readonly [number, number, number] {
  // 优先级：中心 > 左 > 右；等距时先命中中心锚点。
  return [rect.x + rect.width / 2, rect.x, rect.x + rect.width]
}

function anchorsY(rect: SizeRect): readonly [number, number, number] {
  // 优先级：中线 > 顶 > 底；等距时先命中中线锚点。
  return [rect.y + rect.height / 2, rect.y, rect.y + rect.height]
}

interface AxisMatch {
  /** 把移动矩形对齐到锚点需要施加的位移。 */
  diff: number
  /** 对齐线在对方锚点上的世界坐标。 */
  position: number
  start: number
  end: number
}

function bestAxis(
  moving: SizeRect,
  others: readonly SizeRect[],
  threshold: number,
  axis: 'x' | 'y',
): AxisMatch | null {
  const movingAnchors = axis === 'x' ? anchorsX(moving) : anchorsY(moving)
  let best: AxisMatch | null = null

  for (const other of others) {
    const otherAnchors = axis === 'x' ? anchorsX(other) : anchorsY(other)
    for (let index = 0; index < movingAnchors.length; index += 1) {
      const movingAnchor = movingAnchors[index]
      const otherAnchor = otherAnchors[index]
      if (movingAnchor === undefined || otherAnchor === undefined) continue
      const diff = otherAnchor - movingAnchor
      if (diff === 0) continue
      if (Math.abs(diff) > threshold) continue
      if (best !== null && Math.abs(diff) >= Math.abs(best.diff)) continue

      const start =
        axis === 'x' ? Math.min(moving.y, other.y) : Math.min(moving.x, other.x)
      const end =
        axis === 'x'
          ? Math.max(moving.y + moving.height, other.y + other.height)
          : Math.max(moving.x + moving.width, other.x + other.width)
      best = { diff, position: otherAnchor, start, end }
    }
  }

  return best
}

/**
 * 阈值内取距离最近的一组 X 锚点与一组 Y 锚点，互相独立：
 * 两个方向都对齐时各出一条辅助线；任一方向没有命中则该方向位移为 0、不出线。
 */
export function computeSnap(
  moving: SizeRect,
  others: readonly SizeRect[],
  threshold: number,
): SnapResult {
  const xMatch = bestAxis(moving, others, threshold, 'x')
  const yMatch = bestAxis(moving, others, threshold, 'y')

  const guides: AlignmentGuide[] = []
  if (xMatch) {
    guides.push({ orientation: 'x', position: xMatch.position, start: xMatch.start, end: xMatch.end })
  }
  if (yMatch) {
    guides.push({ orientation: 'y', position: yMatch.position, start: yMatch.start, end: yMatch.end })
  }

  return { dx: xMatch?.diff ?? 0, dy: yMatch?.diff ?? 0, guides }
}
