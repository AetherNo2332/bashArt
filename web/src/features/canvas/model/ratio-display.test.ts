import { describe, expect, test } from 'bun:test'
import { ratioIconBox } from './ratio-display'

describe('ratioIconBox 比例图标几何换算', () => {
  test('横图：宽钉在 24，高按比例缩放', () => {
    expect(ratioIconBox('16:9')).toEqual({ width: 24, height: 13.5 })
    expect(ratioIconBox('4:3')).toEqual({ width: 24, height: 18 })
  })

  test('竖图：高钉在 24，宽按比例缩放', () => {
    expect(ratioIconBox('9:16')).toEqual({ width: 13.5, height: 24 })
    expect(ratioIconBox('3:4')).toEqual({ width: 18, height: 24 })
  })

  test('方图与自定义最大值', () => {
    expect(ratioIconBox('1:1')).toEqual({ width: 24, height: 24 })
    expect(ratioIconBox('16:9', 12)).toEqual({ width: 12, height: 6.75 })
  })

  test('非法 / 非正比例返回 null（不编造图标）', () => {
    expect(ratioIconBox('auto')).toBeNull()
    expect(ratioIconBox('')).toBeNull()
    expect(ratioIconBox('0:9')).toBeNull()
    expect(ratioIconBox('16:-9')).toBeNull()
  })

  test('宽x高像素串（protocol capabilities 的 Sora 比例形状）按同一几何换算', () => {
    expect(ratioIconBox('1280x720')).toEqual({ width: 24, height: 13.5 })
    expect(ratioIconBox('720x1280')).toEqual({ width: 13.5, height: 24 })
    expect(ratioIconBox('1024×1024')).toEqual({ width: 24, height: 24 })
    expect(ratioIconBox('0x720')).toBeNull()
  })
})