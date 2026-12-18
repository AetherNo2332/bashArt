import { describe, expect, test } from 'bun:test'
import { matchesNavigation, normalizeText, scoreNavigation, splitQuery } from './navigation-search'

describe('admin 导航搜索', () => {
  test('normalizeText 归一化大小写与空白', () => {
    expect(normalizeText('  Channel  Management ')).toBe('channel management')
  })

  test('splitQuery 多词拆分', () => {
    expect(splitQuery('  model  catalog ')).toEqual(['model', 'catalog'])
  })

  test('精确相等计分最高', () => {
    expect(scoreNavigation('Users', 'users')).toBe(3)
    expect(scoreNavigation('Users', 'user')).toBe(2)
    expect(scoreNavigation('Users', 'er')).toBe(1)
  })

  test('任一查询词缺失返回 0（AND）', () => {
    expect(scoreNavigation('Channel', 'channel model')).toBe(0)
    expect(matchesNavigation('Channel', 'channel model')).toBe(false)
  })

  test('空查询不计分', () => {
    expect(scoreNavigation('Users', '')).toBe(0)
    expect(matchesNavigation('Users', '')).toBe(false)
  })
})
