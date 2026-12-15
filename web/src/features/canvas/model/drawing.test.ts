import { describe, expect, test } from 'bun:test'
import { parseDrawing, serializeDrawing, type DrawingStroke } from './drawing'

describe('绘图笔画序列化 / 解析', () => {
  const strokes: DrawingStroke[] = [
    [{ x: 100, y: 200 }, { x: 300, y: 400 }],
    [{ x: 0, y: 0 }],
  ]

  test('往返一致', () => {
    expect(parseDrawing(serializeDrawing(strokes))).toEqual(strokes)
  })

  test('空串 / null / undefined 返回 []', () => {
    expect(parseDrawing('')).toEqual([])
    expect(parseDrawing(null)).toEqual([])
    expect(parseDrawing(undefined)).toEqual([])
  })

  test('非法 JSON 与形状不符返回 []', () => {
    expect(parseDrawing('not json')).toEqual([])
    expect(parseDrawing('{"x":1}')).toEqual([])
    expect(parseDrawing('[[1,2]]')).toEqual([])
  })
})
