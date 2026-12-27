import { describe, expect, test } from 'bun:test'
import { DECLARED_NODE_TYPES, KNOWN_NODE_TYPE_SET } from './node-type-vocabulary'
import { parseNodeType } from './document'
import artifact from './generated/node-declarations.json'

/** 生成物声明的类型 id 名称集合（不锁数量，只锁名称集合与不变量）。 */
const DECLARED_IDS = new Set(artifact.types.map((entry) => entry.type))

describe('节点类型词表（生成物派生）', () => {
  test('派生清单与生成物声明 id 名称集合一致', () => {
    expect(new Set(DECLARED_NODE_TYPES)).toEqual(DECLARED_IDS)
    expect(KNOWN_NODE_TYPE_SET).toEqual(DECLARED_IDS)
  })

  test('生成物声明的类型经 parseNodeType 原样保留', () => {
    for (const id of DECLARED_IDS) expect(parseNodeType(id)).toBe(id)
  })

  test('未声明 id 回退 unknown，不猜测', () => {
    for (const id of ['convert', 'hologram', '']) expect(parseNodeType(id)).toBe('unknown')
  })
})
