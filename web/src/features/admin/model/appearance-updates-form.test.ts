import { describe, expect, test } from 'bun:test'
import type { AdminRow } from './types'
import {
  draftToWire,
  emptyUpdatesDraft,
  evaluateUpdates,
  updatesFromRow,
  UPDATES_MAX_BLOCKS,
  UPDATES_MAX_RELEASES,
  type AppearanceUpdatesDraft,
} from './appearance-updates-form'

function validDraft(): AppearanceUpdatesDraft {
  return {
    enabled: true,
    currentVersion: 'v1.0.0',
    releases: [
      {
        id: 'r1',
        version: 'v1.0.0',
        title: '首次发布',
        date: '2026-12-20',
        blocks: [
          { id: 'b1', type: 'text', text: '更新内容', mediaUrl: '', caption: '', layout: 'full' },
        ],
      },
    ],
  }
}

describe('admin appearance updates form', () => {
  test('合法开启草稿通过校验，row 携带 snake_case 公告对象', () => {
    const evaluation = evaluateUpdates(validDraft())
    expect(evaluation.errors).toMatchObject({
      enabledNoRelease: false,
      currentVersionMismatch: false,
      tooManyReleases: false,
      totalBytesTooLong: false,
    })
    expect(evaluation.row).not.toBeNull()
    const wire = (evaluation.row as AdminRow)['updates']
    expect(wire).toEqual({
      enabled: true,
      current_version: 'v1.0.0',
      releases: [
        {
          id: 'r1',
          version: 'v1.0.0',
          title: '首次发布',
          date: '2026-12-20',
          blocks: [
            { id: 'b1', type: 'text', text: '更新内容', media_url: '', caption: '', layout: 'full' },
          ],
        },
      ],
    })
  })

  test('开启展示但无发布 → enabledNoRelease；当前版本不命中 → currentVersionMismatch', () => {
    const noRelease = evaluateUpdates({ enabled: true, currentVersion: 'v1', releases: [] })
    expect(noRelease.errors.enabledNoRelease).toBe(true)
    expect(noRelease.row).toBeNull()

    const mismatch = evaluateUpdates(validDraft())
    // 基线合法；改 currentVersion 不匹配
    const draft = validDraft()
    draft.currentVersion = 'v9.9.9'
    expect(evaluateUpdates(draft).errors.currentVersionMismatch).toBe(true)
  })

  test('关闭展示允许空发布，不下发 current_version', () => {
    const evaluation = evaluateUpdates({ enabled: false, currentVersion: '', releases: [] })
    expect(evaluation.row).not.toBeNull()
    expect((evaluation.row as AdminRow)['updates']).toEqual({ enabled: false, releases: [] })
  })

  test('重复发布 id / 版本号 / 块 id 被拒绝', () => {
    const draft = validDraft()
    draft.releases.push({ ...draft.releases[0]!, blocks: [{ ...draft.releases[0]!.blocks[0]! }] })
    const errors = evaluateUpdates(draft).errors
    expect(errors.releases[1]?.release).toBeDefined()
    expect(errors.releases[1]?.blocks[0]).toBeDefined()
  })

  test('类型必填：文本块须有正文且不带媒体；媒体块须有地址且不带正文', () => {
    const draft = validDraft()
    const text = draft.releases[0]!.blocks[0]!
    text.text = ''
    expect(evaluateUpdates(draft).errors.releases[0]?.blocks[0]).toBe('requiredText')

    text.text = '正文'
    text.mediaUrl = 'media://x'
    expect(evaluateUpdates(draft).errors.releases[0]?.blocks[0]).toBe('textWithMedia')

    const media = validDraft()
    media.releases[0]!.blocks[0] = { id: 'b2', type: 'image', text: '', mediaUrl: '', caption: '', layout: '' }
    expect(evaluateUpdates(media).errors.releases[0]?.blocks[0]).toBe('requiredMedia')

    media.releases[0]!.blocks[0] = { id: 'b2', type: 'image', text: '正文', mediaUrl: 'media://x', caption: '', layout: '' }
    expect(evaluateUpdates(media).errors.releases[0]?.blocks[0]).toBe('mediaWithText')
  })

  test('闭词表：未知类型 / 布局被拒绝；日期须为 YYYY-MM-DD', () => {
    const badType = validDraft()
    badType.releases[0]!.blocks[0]!.type = 'audio'
    expect(evaluateUpdates(badType).errors.releases[0]?.blocks[0]).toBe('badType')

    const badLayout = validDraft()
    badLayout.releases[0]!.blocks[0]!.layout = 'center'
    expect(evaluateUpdates(badLayout).errors.releases[0]?.blocks[0]).toBe('badLayout')

    const badDate = validDraft()
    badDate.releases[0]!.date = '2026/12/20'
    expect(evaluateUpdates(badDate).errors.releases[0]?.release).toBe('invalidDate')
  })

  test('条数上限：发布 ≤ 30、块 ≤ 50', () => {
    const tooManyReleases = validDraft()
    tooManyReleases.releases = Array.from({ length: UPDATES_MAX_RELEASES + 1 }, (_, i) => ({
      id: `r${i}`,
      version: `v${i}`,
      title: '',
      date: '',
      blocks: [{ id: `b${i}`, type: 'text', text: 'x', mediaUrl: '', caption: '', layout: '' }],
    }))
    expect(evaluateUpdates(tooManyReleases).errors.tooManyReleases).toBe(true)

    const tooManyBlocks = validDraft()
    tooManyBlocks.releases[0]!.blocks = Array.from({ length: UPDATES_MAX_BLOCKS + 1 }, (_, i) => ({
      id: `b${i}`,
      type: 'text',
      text: 'x',
      mediaUrl: '',
      caption: '',
      layout: '',
    }))
    expect(evaluateUpdates(tooManyBlocks).errors.releases[0]?.release).toBe('tooManyBlocks')
  })

  test('updatesFromRow 解析 wire 对象；缺行 / 畸形按空草稿', () => {
    const row: AdminRow = {
      updates: {
        enabled: true,
        current_version: 'v1',
        releases: [{ id: 'r1', version: 'v1', title: 't', date: '', blocks: [] }],
      },
    }
    const draft = updatesFromRow(row)
    expect(draft.enabled).toBe(true)
    expect(draft.currentVersion).toBe('v1')
    expect(draft.releases).toHaveLength(1)

    expect(updatesFromRow({})).toEqual(emptyUpdatesDraft())
    expect(updatesFromRow({ updates: null })).toEqual(emptyUpdatesDraft())
  })

  test('draftToWire 空版本号不落 current_version 字段', () => {
    const wire = draftToWire({ enabled: false, currentVersion: '  ', releases: [] })
    expect(wire['enabled']).toBe(false)
    expect('current_version' in wire).toBe(false)
    expect(wire['releases']).toEqual([])
  })
})
