import { useCallback, useState } from 'react'
import type { SkillsPorts } from '../model/ports'
import { emptyEditorDraft } from '../model/types'
import type { SkillEditorDraft, SkillItem } from '../model/types'

export interface SkillEditorSession {
  open: boolean
  skill: SkillItem | null
  draft: SkillEditorDraft
  submitting: boolean
  unavailable: boolean
  error: string | null
  openEditor: (skill: SkillItem) => void
  close: () => void
  patchDraft: (patch: Partial<SkillEditorDraft>) => void
  submit: () => Promise<boolean>
}

function errorMessageOf(err: unknown): string {
  if (typeof err === 'object' && err !== null && 'message' in err) {
    const msg = (err as { message?: unknown }).message
    if (typeof msg === 'string' && msg.trim() !== '') return msg.trim()
  }
  return ''
}

/**
 * 技能编辑抽屉会话：仅编辑元数据（名称 / 分类 / 简介）。
 * 指令正文归技能包文件，通过工作台 IDE 原子保存。
 */
export function useSkillEditorDrawer(
  ports: SkillsPorts,
  options?: { onSaved?: (skillId: string) => void },
): SkillEditorSession {
  const [open, setOpen] = useState(false)
  const [skill, setSkill] = useState<SkillItem | null>(null)
  const [draft, setDraft] = useState<SkillEditorDraft>(emptyEditorDraft())
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const unavailable = !ports.available

  const openDrawer = useCallback((next: SkillItem) => {
    setSkill(next)
    setDraft({
      name: next.name,
      categoryId: next.category,
      summary: next.summary,
    })
    setError(null)
    setOpen(true)
  }, [])

  const close = useCallback(() => {
    setError(null)
    setOpen(false)
    setSkill(null)
  }, [])

  const patchDraft = useCallback((patch: Partial<SkillEditorDraft>) => {
    setError(null)
    setDraft((prev) => ({ ...prev, ...patch }))
  }, [])

  const submit = useCallback(async (): Promise<boolean> => {
    if (skill === null || submitting || unavailable) return false
    if (draft.name.trim() === '') {
      setError('name_required')
      return false
    }
    setSubmitting(true)
    setError(null)
    try {
      const ok = await ports.updateSkill(skill.id, draft)
      if (!ok) {
        setError('update_failed')
        return false
      }
      const savedId = skill.id
      setOpen(false)
      setSkill(null)
      options?.onSaved?.(savedId)
      return true
    } catch (err) {
      setError(errorMessageOf(err) || 'update_failed')
      return false
    } finally {
      setSubmitting(false)
    }
  }, [ports, skill, draft, submitting, unavailable, options])

  return {
    open,
    skill,
    draft,
    submitting,
    unavailable,
    error,
    openEditor: openDrawer,
    close,
    patchDraft,
    submit,
  }
}
