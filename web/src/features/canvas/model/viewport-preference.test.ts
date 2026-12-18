import { describe, expect, test } from 'bun:test'
import {
  parseViewportPreference,
  serializeViewportPreference,
  VIEWPORT_PREFERENCE_VERSION,
} from './viewport-preference'

describe('视口相机本机偏好', () => {
  test('序列化与解析互逆', () => {
    const pose = { x: -120.5, y: 64, scale: 1.25 }
    expect(parseViewportPreference(serializeViewportPreference(pose))).toEqual(pose)
  })

  test('版本号写入存盘形状', () => {
    const parsed = JSON.parse(serializeViewportPreference({ x: 1, y: 2, scale: 1 }))
    expect(parsed).toEqual({ v: VIEWPORT_PREFERENCE_VERSION, x: 1, y: 2, scale: 1 })
  })

  test('空值 / 坏 JSON / 非对象 / 版本不符返回 null', () => {
    expect(parseViewportPreference(null)).toBeNull()
    expect(parseViewportPreference(undefined)).toBeNull()
    expect(parseViewportPreference('')).toBeNull()
    expect(parseViewportPreference('{not json')).toBeNull()
    expect(parseViewportPreference('[]')).toBeNull()
    expect(parseViewportPreference(JSON.stringify({ v: 2, x: 0, y: 0, scale: 1 }))).toBeNull()
    expect(parseViewportPreference(JSON.stringify({ x: 0, y: 0, scale: 1 }))).toBeNull()
  })

  test('非有限数 / 非正 scale / 错类型返回 null', () => {
    expect(parseViewportPreference(JSON.stringify({ v: 1, x: '0', y: 0, scale: 1 }))).toBeNull()
    expect(parseViewportPreference(JSON.stringify({ v: 1, x: null, y: 0, scale: 1 }))).toBeNull()
    expect(parseViewportPreference(JSON.stringify({ v: 1, x: 0, y: 0, scale: 0 }))).toBeNull()
    expect(parseViewportPreference(JSON.stringify({ v: 1, x: 0, y: 0, scale: -1 }))).toBeNull()
    // JSON 里无法表达 NaN/Infinity（会变成 null），这里直接测解析后的数学校验分支。
    expect(parseViewportPreference('{"v":1,"x":1e999,"y":0,"scale":1}')).toBeNull()
  })

  test('scale 超出画布合法区间时夹取（与视口 clampScale 同口径）', () => {
    expect(parseViewportPreference(JSON.stringify({ v: 1, x: 0, y: 0, scale: 99 }))?.scale).toBe(2)
    expect(parseViewportPreference(JSON.stringify({ v: 1, x: 0, y: 0, scale: 0.0001 }))?.scale).toBe(0.05)
  })
})