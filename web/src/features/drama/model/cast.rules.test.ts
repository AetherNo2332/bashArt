import { describe, expect, test } from 'bun:test'
import { castKinds, groupCast } from './cast.rules'
import type { CastItem } from './types'

describe('groupCast', () => {
  const hero: CastItem = { id: 'c1', kind: 'character', label: 'Hero', locked: false, referenceId: null }
  const key: CastItem = { id: 'p1', kind: 'prop', label: 'Key', locked: false, referenceId: null }
  const cast = [hero, key]

  test('按分组归一，空分组保留', () => {
    const groups = groupCast(cast)
    expect(groups.character).toEqual([hero])
    expect(groups.prop).toEqual([key])
    expect(groups.scene).toEqual([])
  })
})

describe('常量', () => {
  test('设定分组只读列表：四个分组', () => {
    expect(castKinds()).toEqual(['character', 'prop', 'scene', 'look'])
  })
})
