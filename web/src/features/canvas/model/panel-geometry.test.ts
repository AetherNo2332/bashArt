import { describe, expect, test } from 'bun:test'
import {
  PANEL_GAP,
  PANEL_NODE_GAP,
  PANEL_WIDTH_MAX,
  PANEL_WIDTH_MIN,
  panelWidthFor,
  placePanel,
} from './panel-geometry'

const viewport = { width: 1440, height: 900 }

/** 节点屏幕矩形：宽高按世界尺寸 × 缩放给出（面板只认屏幕量）。 */
function anchor(x: number, y: number, width: number, height: number) {
  return { x, y, width, height }
}

describe('面板宽度派生（老 composer 口径）', () => {
  test('节点屏宽 × 1.5 落在 680–920 区间内', () => {
    // 屏宽 400 × 1.5 = 600 → 抬到下限 680
    expect(panelWidthFor({ nodeScreenWidth: 400, viewportWidth: 1440 })).toBe(PANEL_WIDTH_MIN)
    // 屏宽 800 × 1.5 = 1200 → 压到上限 920
    expect(panelWidthFor({ nodeScreenWidth: 800, viewportWidth: 1440 })).toBe(PANEL_WIDTH_MAX)
    // 屏宽 480 × 1.5 = 720 → 落在区间中段，原样返回
    expect(panelWidthFor({ nodeScreenWidth: 480, viewportWidth: 1440 })).toBe(720)
  })

  test('跟随节点屏宽单调递增（缩放变化等价于屏宽变化）', () => {
    const narrow = panelWidthFor({ nodeScreenWidth: 480, viewportWidth: 1440 })
    const wider = panelWidthFor({ nodeScreenWidth: 560, viewportWidth: 1440 })
    const zoomed = panelWidthFor({ nodeScreenWidth: 576, viewportWidth: 1440 })
    expect(wider).toBeGreaterThan(narrow)
    expect(zoomed).toBeGreaterThan(narrow)
  })

  test('窄视口：退化为 视口宽 − 2×GAP，绝不越界', () => {
    const width = panelWidthFor({ nodeScreenWidth: 480, viewportWidth: 640 })
    expect(width).toBe(640 - PANEL_GAP * 2)
    expect(width).toBeLessThan(PANEL_WIDTH_MIN)
  })

  test('极小视口也不出现非正宽度', () => {
    expect(panelWidthFor({ nodeScreenWidth: 480, viewportWidth: 4 })).toBe(1)
  })
})

describe('面板落位（下方居中 / 上方翻转 / 视口夹取）', () => {
  const size = { width: 720, height: 300 }

  test('空间充足：挂在节点下方居中，与节点留 10px', () => {
    const { left, top, placement } = placePanel({
      anchor: anchor(600, 200, 300, 200), // 中心 750
      size,
      viewport,
    })
    expect(placement).toBe('below')
    expect(left).toBe(750 - size.width / 2)
    expect(top).toBe(200 + 200 + PANEL_NODE_GAP)
  })

  test('下方放不下且上方放得下：翻到节点上方', () => {
    const { top, placement } = placePanel({
      anchor: anchor(600, 620, 300, 200), // 下方 830 + 300 越界
      size,
      viewport,
    })
    expect(placement).toBe('above')
    expect(top).toBe(620 - size.height - PANEL_NODE_GAP)
  })

  test('贴右边缘不越界：按面板宽度夹到视口内', () => {
    const { left } = placePanel({ anchor: anchor(1380, 200, 200, 120), size, viewport })
    expect(left).toBe(viewport.width - size.width - PANEL_GAP)
    expect(left).toBeLessThanOrEqual(viewport.width - size.width)
  })

  test('窄视口：面板比视口还宽时退回左边距，不出现负坐标', () => {
    const { left } = placePanel({
      anchor: anchor(900, 40, 240, 120),
      size: { width: 640, height: 300 },
      viewport: { width: 480, height: 800 },
    })
    expect(left).toBe(PANEL_GAP)
  })

  test('上下都放不下：贴住下沿而不是跑到视口外', () => {
    const { top } = placePanel({
      anchor: anchor(100, 500, 200, 200),
      size: { width: 420, height: 700 },
      viewport,
    })
    expect(top).toBe(viewport.height - 700 - PANEL_GAP)
  })

  test('无锚点（节点还没量到）落右下默认位', () => {
    const { left, top } = placePanel({ anchor: null, size, viewport })
    expect(left).toBe(viewport.width - size.width - PANEL_GAP)
    expect(top).toBe(viewport.height - size.height - PANEL_GAP)
  })
})