import { describe, expect, test } from 'bun:test'
import { DECLARED_NODE_TYPES, KNOWN_NODE_TYPE_SET } from './node-type-vocabulary'
import type { KnownNodeType } from './types'
import { parseNodeType } from './document'
import artifact from './generated/node-declarations.json'

/** 生成物声明的类型 id 名称集合（不锁数量，只锁名称集合与不变量）。 */
const DECLARED_IDS = artifact.types.map((entry) => entry.type)

// 类型级夹具：闭包联合生效——未声明 id 不能赋给 `KnownNodeType`。
// 若 `KnownNodeType` 退化成 `string`，下面的赋值不再报错，`@ts-expect-error` 反而会变成
// "unused directive" 让 typecheck 红；以此守住字面量联合没有被拆开。
// @ts-expect-error 'hologram' 不在生成物字面量联合内
const undeclaredNodeType: KnownNodeType = 'hologram'
void undeclaredNodeType

describe('节点类型词表（生成物派生）', () => {
  test('TS mirror 元组顺序与名称集合同 JSON 生成物 types[].type 一致', () => {
    expect([...DECLARED_NODE_TYPES] as string[]).toEqual(DECLARED_IDS)
    expect(new Set([...DECLARED_NODE_TYPES] as string[])).toEqual(new Set(DECLARED_IDS))
    expect(KNOWN_NODE_TYPE_SET).toEqual(new Set(DECLARED_IDS))
  })

  test('生成物声明的类型经 parseNodeType 原样保留', () => {
    for (const id of DECLARED_IDS) expect(parseNodeType(id)).toBe(id as KnownNodeType)
  })

  test('未声明 id 回退 unknown，不猜测', () => {
    for (const id of ['convert', 'hologram', '']) expect(parseNodeType(id)).toBe('unknown')
  })
})
