import { describe, expect, test } from 'bun:test'
import { readFileSync } from 'node:fs'
import { DRAMA_LIMITS } from './limits'

/**
 * 限额表真源 = 后端生成物 `./generated/drama-limits.json`。
 *
 * 期望值**从生成物现场读出**（不手写任何数值、不硬编码键名）：
 * 一旦有人把 `DRAMA_LIMITS` 换回手抄表，本用例即红。
 */
const artifact = JSON.parse(
  readFileSync(new URL('./generated/drama-limits.json', import.meta.url), 'utf8'),
) as Record<string, number>

describe('DRAMA_LIMITS', () => {
  test('取值与后端生成物逐项一致', () => {
    expect({ ...DRAMA_LIMITS } as Record<string, number>).toEqual(artifact)
  })

  test('导出面与生成物同键集（不多不少，不挑拣）', () => {
    expect(Object.keys(DRAMA_LIMITS).sort()).toEqual(Object.keys(artifact).sort())
  })
})
