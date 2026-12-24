import { describe, expect, test } from 'bun:test'
import { bannerRunsText, emptyBannerRun, isBannerRunsEmpty } from './banner-runs'

describe('banner 分段编辑器辅助', () => {
  test('新分段默认值样式为空', () => {
    expect(emptyBannerRun()).toEqual({ text: '', font_size: 0, font_weight: '', font_family: '', color: '' })
  })

  test('空态判定与文本汇总', () => {
    expect(isBannerRunsEmpty([])).toBe(true)
    expect(isBannerRunsEmpty([{ text: '  ' }])).toBe(true)
    expect(isBannerRunsEmpty([{ text: '降价' }, { text: '' }])).toBe(false)
    expect(bannerRunsText([{ text: '降价' }, { text: '通知' }])).toBe('降价通知')
  })
})
