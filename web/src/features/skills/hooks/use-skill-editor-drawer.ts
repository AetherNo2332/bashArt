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
  openEditor: (skill: SkillItem) => void
  close: () => void
  patchDraft: (patch: Partial<SkillEditorDraft>) => void
  submit: () => Promise<boolean>
}

/**
 * 技能编辑抽屉会话：名称 / 分类 / 简介 / 指令草稿本地持有，提交走端口。
 * 端口未接入时提交拒绝并由 UI 标注缺口；不造本地假成功回执。
 */
export function useSkillEditorDrawer(ports: SkillsPorts): SkillEditorSession {
  const [open, setOpen] = useState(false)
  const [skill, setSkill] = useState<SkillItem | null>(null)
  const [draft, setDraft] = useState<SkillEditorDraft>(emptyEditorDraft())
  const [submitting, setSubmitting] = useState(false)

  const unavailable = !ports.available

  const openDrawer = useCallback((next: SkillItem) => {
    setSkill(next)
    setDraft({
      name: next.name,
      categoryId: next.category,
      summary: next.summary,
      instructions: next.description,
    })
    setOpen(true)
  }, [])

  const close = useCallback(() => {
    setOpen(false)
    setSkill(null)
  }, [])

  const patchDraft = useCallback((patch: Partial<SkillEditorDraft>) => {
    setDraft((prev) => ({ ...prev, ...patch }))
  }, [])

  const submit = useCallback(async (): Promise<boolean> => {
    if (skill === null || submitting) return false
    setSubmitting(true)
    try {
      const ok = await ports.updateSkill(skill.id, draft)
      return ok
    } catch {
      return false
    } finally {
      setSubmitting(false)
    }
  }, [ports, skill, draft, submitting])

  return { open, skill, draft, submitting, unavailable, openEditor: openDrawer, close, patchDraft, submit }
}
