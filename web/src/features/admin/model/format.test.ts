import { describe, expect, test } from 'bun:test'
import { formatDurationMillis, formatUptime, summarizeUserAgent } from './format'

describe('summarizeUserAgent', () => {
  test('空值 / 空白占位为 —', () => {
    expect(summarizeUserAgent('')).toBe('—')
    expect(summarizeUserAgent(null)).toBe('—')
    expect(summarizeUserAgent('   ')).toBe('—')
  })

  test('按关键字识别常见终端族', () => {
    expect(summarizeUserAgent('Mozilla/5.0 (Linux; Android 14) Chrome/120')).toBe('Android')
    expect(summarizeUserAgent('Mozilla/5.0 (iPhone; CPU iPhone OS 17) Safari/604')).toBe('iOS')
    expect(summarizeUserAgent('Mozilla/5.0 (Windows NT 10.0) Chrome/120')).toBe('Windows')
    expect(summarizeUserAgent('Mozilla/5.0 (Mac OS X 14_2) Safari/605')).toBe('macOS')
    expect(summarizeUserAgent('Mozilla/5.0 X11; Linux x86_64 Firefox/121')).toBe('Linux')
  })

  test('未命中关键字回退原值，超长裁剪', () => {
    const raw = 'Mozilla/5.0 (UnknownDevice; WebKit/537) MyBrowser/99'
    expect(summarizeUserAgent(raw)).toBe(raw.length > 24 ? `${raw.slice(0, 24)}…` : raw)
  })
})

describe('formatDurationMillis', () => {
  test('零 / 非法值兜底为 —', () => {
    expect(formatDurationMillis(0)).toBe('—')
    expect(formatDurationMillis(-1)).toBe('—')
    expect(formatDurationMillis(Number.NaN)).toBe('—')
  })

  test('不足一分钟秒数带 s 后缀，满一分钟按 m:ss', () => {
    expect(formatDurationMillis(24_000)).toBe('24s')
    expect(formatDurationMillis(90_000)).toBe('1:30')
  })
})

describe('formatUptime', () => {
  test('零与非法值兜底', () => {
    expect(formatUptime(0)).toBe('0s')
    expect(formatUptime(-1)).toBe('—')
    expect(formatUptime(Number.NaN)).toBe('—')
  })

  test('分段换算', () => {
    expect(formatUptime(3_661)).toBe('1h 1m 1s')
    expect(formatUptime(90_061)).toBe('1d 1h 1m 1s')
  })
})
