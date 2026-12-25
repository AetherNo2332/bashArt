import { describe, expect, test } from 'bun:test'
import { win } from '../ui/test-dom.test'
import type { SkillSummary } from '../model/types'
import type { ComposerCandidates, UseComposerCandidatesArgs } from './use-composer-candidates'

/**
 * `/` 技能候选的结构化选中：只移除触发 token，不写 `@[skill:…]`；
 * `@` 引用候选仍按原行为把 `@label` 插入草稿。默认 / 锁定与已选技能不进候选。
 */

const SKILLS: SkillSummary[] = [
  { id: 'sk-default', label: '默认分镜', description: '自动生效', locked: true, source: 'default' },
  { id: 'sk-locked', label: '锁定镜头', description: '只读', locked: true, source: 'installed' },
  { id: 'sk-align', label: 'Align 对齐镜头', description: '统一景别', locked: false, source: 'installed' },
  { id: 'sk-tone', label: '调色', description: '统一色调', locked: false, source: 'installed' },
]

interface Mounted {
  api: ComposerCandidates
  inserted: string[]
  selected: string[]
  setDraft: (next: string) => Promise<void>
  pick: (index: number) => Promise<void>
  key: (key: string) => Promise<{ prevented: boolean; stopped: boolean }>
  unmount: () => Promise<void>
}

type MountArgs = Pick<UseComposerCandidatesArgs, 'draft' | 'skills' | 'mentions' | 'onInsert'> &
  Partial<Pick<UseComposerCandidatesArgs, 'selectedSkillIds' | 'onSelectSkill'>>

async function mountCandidates(
  overrides: MountArgs,
): Promise<Mounted> {
  const { act, createElement, useState } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { useComposerCandidates } = await import('./use-composer-candidates')
  const inserted: string[] = []
  const selected: string[] = []
  let current!: ComposerCandidates
  let setDraftExternal!: (next: string) => void

  function Harness() {
    const [draft, setDraft] = useState(overrides.draft)
    const [selectedIds, setSelectedIds] = useState<readonly string[]>(overrides.selectedSkillIds ?? [])
    setDraftExternal = setDraft
    current = useComposerCandidates({
      ...overrides,
      draft,
      selectedSkillIds: selectedIds,
      onInsert: (next) => {
        inserted.push(next)
        overrides.onInsert?.(next)
        setDraft(next)
      },
      onSelectSkill: (id) => {
        selected.push(id)
        overrides.onSelectSkill?.(id)
        setSelectedIds((prev) => (prev.includes(id) ? prev : [...prev, id]))
      },
    })
    return null
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(createElement(Harness))
  })

  return {
    get api() {
      return current
    },
    inserted,
    selected,
    async setDraft(next) {
      await act(async () => {
        setDraftExternal(next)
      })
    },
    async pick(index) {
      await act(async () => {
        current.onPick(index)
      })
    },
    async key(key) {
      const state = { prevented: false, stopped: false }
      await act(async () => {
        current.onKeyDownCapture({
          key,
          preventDefault: () => {
            state.prevented = true
          },
          stopPropagation: () => {
            state.stopped = true
          },
        } as unknown as Parameters<ComposerCandidates['onKeyDownCapture']>[0])
      })
      return state
    },
    async unmount() {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

describe('useComposerCandidates / 技能候选', () => {
  test('输入 / 或 /ali 出现技能候选：排除默认、锁定与已选，保留查询过滤', async () => {
    const m = await mountCandidates({
      draft: '/',
      skills: SKILLS,
      mentions: [],
      selectedSkillIds: ['sk-tone'],
      onInsert: () => undefined,
      onSelectSkill: () => undefined,
    })
    try {
      expect(m.api.open).toBe(true)
      expect(m.api.kind).toBe('skill')
      expect(m.api.items.map((item) => item.id)).toEqual(['sk-align'])

      await m.setDraft('/ali')
      expect(m.api.items.map((item) => item.id)).toEqual(['sk-align'])

      await m.setDraft('/调')
      expect(m.api.items).toEqual([])

      await m.setDraft('普通文本')
      expect(m.api.open).toBe(false)
      expect(m.api.kind).toBeNull()
      expect(m.api.items).toEqual([])
    } finally {
      await m.unmount()
    }
  })

  test('选中技能：回调选中 id，仅移除触发 token，不写 @[skill:…]', async () => {
    const m = await mountCandidates({
      draft: '帮我写 /ali',
      skills: SKILLS,
      mentions: [],
      onInsert: () => undefined,
      onSelectSkill: () => undefined,
    })
    try {
      await m.pick(0)
      expect(m.selected).toEqual(['sk-align'])
      expect(m.inserted).toEqual(['帮我写 '])
      expect(m.inserted[0]).not.toContain('@[skill:')
      expect(m.api.open).toBe(false)
      expect(m.api.items).toEqual([])
    } finally {
      await m.unmount()
    }
  })

  test('前导空白、单独 / 的边界：保留其余文本或清成空草稿', async () => {
    const leading = await mountCandidates({
      draft: '  /ali',
      skills: SKILLS,
      mentions: [],
      onInsert: () => undefined,
      onSelectSkill: () => undefined,
    })
    try {
      await leading.pick(0)
      expect(leading.inserted).toEqual(['  '])
      expect(leading.selected).toEqual(['sk-align'])
    } finally {
      await leading.unmount()
    }

    const lone = await mountCandidates({
      draft: '/',
      skills: SKILLS,
      mentions: [],
      onInsert: () => undefined,
      onSelectSkill: () => undefined,
    })
    try {
      await lone.pick(0)
      expect(lone.inserted).toEqual([''])
      expect(lone.selected).toEqual(['sk-align'])
    } finally {
      await lone.unmount()
    }
  })

  test('无可用技能（全为默认 / 锁定或已选）时候选为空，不会把默认当可选项', async () => {
    const m = await mountCandidates({
      draft: '/',
      skills: SKILLS.filter((skill) => skill.locked || skill.source === 'default' || skill.id === 'sk-tone'),
      mentions: [],
      selectedSkillIds: ['sk-tone'],
      onInsert: () => undefined,
      onSelectSkill: () => undefined,
    })
    try {
      expect(m.api.open).toBe(true)
      expect(m.api.items).toEqual([])
    } finally {
      await m.unmount()
    }
  })
})

describe('useComposerCandidates / @ 引用候选', () => {
  test('@ mention 仍插入 @label 并补空格，不触发技能选中', async () => {
    const m = await mountCandidates({
      draft: '引用 @镜',
      skills: SKILLS,
      mentions: [
        { id: 'm-1', label: '镜头规划' },
        { id: 'm-2', label: '人物设定' },
      ],
      onInsert: () => undefined,
      onSelectSkill: () => undefined,
    })
    try {
      expect(m.api.kind).toBe('mention')
      expect(m.api.items.map((item) => item.id)).toEqual(['m-1'])
      await m.pick(0)
      expect(m.inserted).toEqual(['引用 @镜头规划 '])
      expect(m.selected).toEqual([])
      expect(m.api.open).toBe(false)
    } finally {
      await m.unmount()
    }
  })
})

describe('useComposerCandidates / 键盘与关闭', () => {
  test('Enter 选中当前项、ArrowDown 切换高亮、Escape 关闭候选浮层', async () => {
    const m = await mountCandidates({
      draft: '/',
      skills: SKILLS,
      mentions: [],
      onInsert: () => undefined,
      onSelectSkill: () => undefined,
    })
    try {
      expect(m.api.items.map((item) => item.id)).toEqual(['sk-align', 'sk-tone'])
      await m.key('ArrowDown')
      expect(m.api.activeIndex).toBe(1)
      await m.key('ArrowUp')
      expect(m.api.activeIndex).toBe(0)

      const enter = await m.key('Enter')
      expect(enter).toEqual({ prevented: true, stopped: true })
      expect(m.selected).toEqual(['sk-align'])
      expect(m.inserted).toEqual([''])
      expect(m.api.open).toBe(false)

      await m.setDraft('/调')
      expect(m.api.open).toBe(true)
      const escape = await m.key('Escape')
      expect(escape).toEqual({ prevented: true, stopped: true })
      expect(m.api.open).toBe(false)
      await m.setDraft('/调色')
      expect(m.api.open).toBe(true)
    } finally {
      await m.unmount()
    }
  })
})
