import { useCallback, useState } from 'react'
import type { SkillsPorts } from '../model/ports'
import { emptyInstallDraft } from '../model/types'
import type { SkillInstallDraft, SkillInstallMode } from '../model/types'

export interface SkillInstallSession {
  open: boolean
  draft: SkillInstallDraft
  submitting: boolean
  unavailable: boolean
  openModal: () => void
  closeModal: () => void
  setMode: (mode: SkillInstallMode) => void
  patchDraft: (patch: Partial<SkillInstallDraft>) => void
  submit: () => Promise<boolean>
}

/**
 * 安装弹窗会话：三来源（Markdown / ZIP / GitHub）草稿本地持有，提交走端口。
 * 端口未接入时提交拒绝并由 UI 标注缺口；不造本地假成功回执。
 */
export function useSkillInstall(ports: SkillsPorts): SkillInstallSession {
  const [open, setOpen] = useState(false)
  const [draft, setDraft] = useState<SkillInstallDraft>(emptyInstallDraft())
  const [submitting, setSubmitting] = useState(false)

  const unavailable = !ports.available

  const openModal = useCallback(() => {
    setDraft(emptyInstallDraft())
    setOpen(true)
  }, [])

  const closeModal = useCallback(() => setOpen(false), [])

  const setMode = useCallback((mode: SkillInstallMode) => {
    setDraft((prev) => ({ ...prev, mode }))
  }, [])

  const patchDraft = useCallback((patch: Partial<SkillInstallDraft>) => {
    setDraft((prev) => ({ ...prev, ...patch }))
  }, [])

  const submit = useCallback(async (): Promise<boolean> => {
    if (submitting) return false
    setSubmitting(true)
    try {
      const result = await ports.installSkill(draft)
      return result !== null
    } catch {
      return false
    } finally {
      setSubmitting(false)
    }
  }, [ports, draft, submitting])

  return { open, draft, submitting, unavailable, openModal, closeModal, setMode, patchDraft, submit }
}
