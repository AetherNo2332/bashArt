import { describe, expect, test } from 'bun:test'
import {
  ANNOUNCEMENT_CONTENT_MAX_RUNES,
  ANNOUNCEMENT_IMAGE_ID_MAX_RUNES,
  ANNOUNCEMENT_TITLE_MAX_RUNES,
  isValidBannerColor,
  isValidBannerFamily,
  isValidBannerWeight,
  runeCount,
  validateAnnouncementDraft,
  validateBannerLink,
  validateBannerRuns,
  type BannerRunDraft,
} from './announcement-validation'

describe('announcement 草稿校验', () => {
  test('runeCount 按码点计数，代理对计一个 rune', () => {
    expect(runeCount('界界')).toBe(2)
    expect(runeCount('😀a')).toBe(2)
  })

  test('标题必填，过长 / 分级非法分别报错', () => {
    expect(validateAnnouncementDraft({ title: '', content: '', imageResourceId: '', level: 'info' }).title).toBe('empty')
    expect(
      validateAnnouncementDraft({
        title: 'x'.repeat(ANNOUNCEMENT_TITLE_MAX_RUNES + 1),
        content: '',
        imageResourceId: '',
        level: 'info',
      }).title,
    ).toBe('too_long')
    expect(
      validateAnnouncementDraft({ title: 't', content: '', imageResourceId: '', level: 'nope' }).level,
    ).toBe('invalid_level')
  })

  test('正文 / 配图 ID 过长报错，合法草稿通过', () => {
    expect(
      validateAnnouncementDraft({
        title: 't',
        content: 'x'.repeat(ANNOUNCEMENT_CONTENT_MAX_RUNES + 1),
        imageResourceId: '',
        level: 'success',
      }).content,
    ).toBe('too_long')
    expect(
      validateAnnouncementDraft({
        title: 't',
        content: '',
        imageResourceId: 'x'.repeat(ANNOUNCEMENT_IMAGE_ID_MAX_RUNES + 1),
        level: 'warning',
      }).imageResourceId,
    ).toBe('too_long')
    expect(
      validateAnnouncementDraft({ title: 't', content: '正文', imageResourceId: 'img-1', level: 'critical' }),
    ).toEqual({})
  })
})

describe('banner 链接校验', () => {
  test('空串 / 站内路径 / http(s) 通过', () => {
    expect(validateBannerLink('')).toBeNull()
    expect(validateBannerLink('/announcements/1')).toBeNull()
    expect(validateBannerLink('https://example.com/path')).toBeNull()
  })

  test('非 http(s) scheme 与非法形态拒绝', () => {
    expect(validateBannerLink('ftp://example.com')).toBe('invalid_scheme')
    expect(validateBannerLink('javascript:alert(1)')).toBe('invalid_scheme')
    expect(validateBannerLink('/\\evil.com')).toBe('invalid_scheme')
    expect(validateBannerLink('not a url')).toBe('invalid_scheme')
  })

  test('http 外链按后端放行（AllowInsecure），站内路径放行', () => {
    expect(validateBannerLink('http://example.com')).toBeNull()
  })

  test('链接过长报错', () => {
    expect(validateBannerLink('https://example.com/' + 'x'.repeat(500))).toBe('too_long')
  })
})

describe('banner 分段白名单', () => {
  test('颜色 / 字重 / 字体词表判定', () => {
    expect(isValidBannerColor('#fff')).toBe(true)
    expect(isValidBannerColor('#a1B2c3')).toBe(true)
    expect(isValidBannerColor('#12')).toBe(false)
    expect(isValidBannerColor('rgb(1,2,3)')).toBe(false)
    expect(isValidBannerWeight('600')).toBe(true)
    expect(isValidBannerWeight('300')).toBe(false)
    expect(isValidBannerFamily('mono')).toBe(true)
    expect(isValidBannerFamily('cursive')).toBe(false)
  })

  test('条数超限 / 非法样式 / 合计过长分别报错', () => {
    const many: BannerRunDraft[] = Array.from({ length: 61 }, () => ({ text: 'a' }))
    expect(validateBannerRuns(many)).toBe('too_many_runs')

    expect(validateBannerRuns([{ text: 'a', font_weight: '300' }])).toBe('invalid_weight')
    expect(validateBannerRuns([{ text: 'a', font_family: 'cursive' }])).toBe('invalid_family')
    expect(validateBannerRuns([{ text: 'a', color: '#12' }])).toBe('invalid_color')
    expect(validateBannerRuns([{ text: 'a', font_size: 21 }])).toBe('invalid_font_size')
    expect(validateBannerRuns([{ text: 'a', font_size: 9 }])).toBe('invalid_font_size')

    const long: BannerRunDraft[] = [{ text: 'x'.repeat(ANNOUNCEMENT_TITLE_MAX_RUNES + 1) }]
    expect(validateBannerRuns(long)).toBe('title_too_long')
  })

  test('合法分段通过', () => {
    const runs: BannerRunDraft[] = [
      { text: '降价', font_size: 14, font_weight: '700', font_family: 'sans', color: '#fff' },
      { text: '通知', font_size: 12 },
    ]
    expect(validateBannerRuns(runs)).toBeNull()
  })
})
