import { useCallback, useState } from 'react'
import type { SkillsPorts } from '../model/ports'
import { emptyInstallDraft } from '../model/types'
import type { SkillInstallDraft, SkillInstallMode } from '../model/types'

export interface SkillInstallSession {
  open: boolean
  draft: SkillInstallDraft
  submitting: boolean
  unavailable: boolean
  error: string | null
  openModal: () => void
  closeModal: () => void
  setMode: (mode: SkillInstallMode) => void
  patchDraft: (patch: Partial<SkillInstallDraft>) => void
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
 * 安装弹窗会话：四来源（Markdown / Blank / ZIP 本地上传 / GitHub）草稿本地持有，
 * 提交走端口；成功后自动关闭并回调 `onInstalled`，失败保留弹窗并透出错误。
 */
export function useSkillInstall(
  ports: SkillsPorts,
  options?: { onInstalled?: (skillId: string) => void },
): SkillInstallSession {
  const [open, setOpen] = useState(false)
  const [draft, setDraft] = useState<SkillInstallDraft>(emptyInstallDraft())
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const unavailable = !ports.available

  const openModal = useCallback(() => {
    setDraft(emptyInstallDraft())
    setError(null)
    setOpen(true)
  }, [])

  const closeModal = useCallback(() => {
    setError(null)
    setOpen(false)
  }, [])

  const setMode = useCallback((mode: SkillInstallMode) => {
    setError(null)
    setDraft((prev) => ({ ...prev, mode }))
  }, [])

  const patchDraft = useCallback((patch: Partial<SkillInstallDraft>) => {
    setError(null)
    setDraft((prev) => ({ ...prev, ...patch }))
  }, [])

  const submit = useCallback(async (): Promise<boolean> => {
    if (submitting || unavailable) return false
    if (draft.mode === 'zip' && draft.zipFile === null) {
      setError('zip_required')
      return false
    }
    if (draft.mode === 'blank' && draft.name.trim() === '') {
      setError('name_required')
      return false
    }
    if (draft.mode === 'markdown' && draft.markdown.trim() === '') {
      setError('markdown_required')
      return false
    }
    if (draft.mode === 'github' && draft.githubUrl.trim() === '') {
      setError('github_url_required')
      return false
    }
    setSubmitting(true)
    setError(null)
    try {
      const result =
        draft.mode === 'zip' && draft.zipFile !== null
          ? await ports.installSkillZip(draft.zipFile, {
              categoryId: draft.categoryId,
              path: draft.zipSubdir,
              name: draft.name,
              summary: draft.summary,
            })
          : await ports.installSkill(draft)
      if (result === null) {
        setError('install_failed')
        return false
      }
      setOpen(false)
      options?.onInstalled?.(result.skillId)
      return true
    } catch (err) {
      setError(errorMessageOf(err) || 'install_failed')
      return false
    } finally {
      setSubmitting(false)
    }
  }, [ports, draft, submitting, unavailable, options])

  return {
    open,
    draft,
    submitting,
    unavailable,
    error,
    openModal,
    closeModal,
    setMode,
    patchDraft,
    submit,
  }
}
