import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  filterComposerCandidates,
  insertToken,
  parseComposerToken,
  type ComposerTokenCandidate,
} from '../model/composer-tokens'
import type { SkillSummary } from '../model/types'

/**
 * 输入器候选浮层状态：token 解析、候选过滤、高亮下标与键盘导航。
 * 监听全部走 React capture 属性（onKeyDownCapture），不在此挂 window 监听；
 * 选定后由调用方回填草稿并恢复输入框焦点。
 */

export interface MentionCandidate {
  id: string
  label: string
}

export interface UseComposerCandidatesArgs {
  draft: string
  skills: readonly SkillSummary[]
  mentions: readonly MentionCandidate[]
  onInsert: (draft: string) => void
}

export interface ComposerCandidates {
  open: boolean
  items: readonly ComposerTokenCandidate[]
  activeIndex: number
  kind: 'skill' | 'mention' | null
  onKeyDownCapture: (event: React.KeyboardEvent<HTMLTextAreaElement>) => void
  onHover: (index: number) => void
  onPick: (index: number) => void
  close: () => void
}

export function useComposerCandidates({
  draft,
  skills,
  mentions,
  onInsert,
}: UseComposerCandidatesArgs): ComposerCandidates {
  const [activeIndex, setActiveIndex] = useState(0)
  const [dismissed, setDismissed] = useState(false)
  const token = useMemo(() => parseComposerToken(draft), [draft])

  useEffect(() => {
    setDismissed(false)
    setActiveIndex(0)
  }, [token])

  const items = useMemo<ComposerTokenCandidate[]>(() => {
    if (!token) return []
    const source: ComposerTokenCandidate[] =
      token.kind === 'skill'
        ? skills.map((skill) => ({
            id: skill.id,
            label: skill.label,
            description: skill.description,
            kind: 'skill',
          }))
        : mentions.map((mention) => ({ id: mention.id, label: mention.label, kind: 'mention' }))
    return filterComposerCandidates(token.query, source)
  }, [token, skills, mentions])

  const close = useCallback(() => {
    setDismissed(true)
    setActiveIndex(0)
  }, [])

  const onHover = useCallback((index: number) => setActiveIndex(index), [])

  const pick = useCallback(
    (index: number) => {
      if (!token) return
      const item = items[index]
      if (!item) return
      const replacement = token.kind === 'skill' ? `@[skill:${item.id}]` : `@${item.label}`
      onInsert(insertToken(draft, token, replacement))
      setDismissed(false)
      setActiveIndex(0)
    },
    [token, items, draft, onInsert],
  )

  const onKeyDownCapture = useCallback(
    (event: React.KeyboardEvent<HTMLTextAreaElement>) => {
      if (!token || items.length === 0) return
      if (event.key === 'ArrowDown') {
        event.preventDefault()
        event.stopPropagation()
        setActiveIndex((current) => (current + 1) % items.length)
        return
      }
      if (event.key === 'ArrowUp') {
        event.preventDefault()
        event.stopPropagation()
        setActiveIndex((current) => (current - 1 + items.length) % items.length)
        return
      }
      if (event.key === 'Enter' || event.key === 'Tab') {
        event.preventDefault()
        event.stopPropagation()
        pick(activeIndex)
        return
      }
      if (event.key === 'Escape') {
        event.preventDefault()
        event.stopPropagation()
        close()
      }
    },
    [token, items.length, activeIndex, pick, close],
  )

  return {
    open: token !== null && !dismissed,
    items,
    activeIndex,
    kind: token?.kind ?? null,
    onKeyDownCapture,
    onHover,
    onPick: pick,
    close,
  }
}
