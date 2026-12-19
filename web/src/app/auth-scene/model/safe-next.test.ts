import { describe, expect, test } from 'bun:test'
import { resolveSafeNext } from './safe-next'

describe('resolveSafeNext 站内回跳白名单', () => {
  test('保留合法的单个 / 开头站内绝对路径（含 query / hash）', () => {
    expect(resolveSafeNext('/')).toBe('/')
    expect(resolveSafeNext('/workspace')).toBe('/workspace')
    expect(resolveSafeNext('/workspace?from=nav#top')).toBe('/workspace?from=nav#top')
    expect(resolveSafeNext('/canvas/123/frame-1')).toBe('/canvas/123/frame-1')
  })

  test('空值回退 /', () => {
    expect(resolveSafeNext(null)).toBe('/')
    expect(resolveSafeNext(undefined)).toBe('/')
    expect(resolveSafeNext('')).toBe('/')
  })

  test('防开放重定向：拒绝 // 协议相对 URL', () => {
    expect(resolveSafeNext('//evil.com')).toBe('/')
    expect(resolveSafeNext('//evil.com/path?x=1')).toBe('/')
    expect(resolveSafeNext('///evil.com')).toBe('/')
  })

  test('防开放重定向：拒绝非 / 开头的协议头与相对路径', () => {
    expect(resolveSafeNext('https://evil.com/steal')).toBe('/')
    expect(resolveSafeNext('http://evil.com')).toBe('/')
    expect(resolveSafeNext('javascript:alert(1)')).toBe('/')
    expect(resolveSafeNext('data:text/html,<script>')).toBe('/')
    expect(resolveSafeNext('workspace/home')).toBe('/')
    expect(resolveSafeNext(' /workspace')).toBe('/')
  })

  test('防开放重定向：拒绝反斜杠变形（浏览器把 \\ 当 / 解析）', () => {
    expect(resolveSafeNext('/\\evil.com')).toBe('/')
    expect(resolveSafeNext('/\\\\evil.com')).toBe('/')
    expect(resolveSafeNext('/ok\\evil.com')).toBe('/')
  })

  test('防开放重定向：拒绝控制字符（浏览器剥离后可拼出 //evil.com）', () => {
    expect(resolveSafeNext('/\t/evil.com')).toBe('/')
    expect(resolveSafeNext('/\n/evil.com')).toBe('/')
    expect(resolveSafeNext('/\r/evil.com')).toBe('/')
    expect(resolveSafeNext('/\u0000/evil.com')).toBe('/')
  })
})
