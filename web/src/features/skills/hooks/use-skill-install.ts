import { useCallback, useEffect, useState } from 'react'
import type { SkillsPorts } from '../model/ports'
import { emptyInstallDraft } from '../model/types'
import type {
  SkillInstallDraft,
  SkillInstallMode,
  SkillZipBundleCandidate,
  SkillZipBundleInstallResult,
} from '../model/types'

/** ZIP 检查阶段：single=仅一个候选（走既有单技能安装），bundle=多候选清单。 */
export type SkillZipInstallPhase = 'idle' | 'inspecting' | 'single' | 'bundle' | 'error'

export interface SkillInstallSession {
  open: boolean
  draft: SkillInstallDraft
  submitting: boolean
  unavailable: boolean
  error: string | null
  /** 压缩包检查失败时的真实原因（与提交错误分开呈现）；未检查/成功为 null。 */
  inspectError: string | null
  /** 当前 ZIP 归档的检查状态；非 ZIP 模式 / 未选文件为 idle。 */
  zipPhase: SkillZipInstallPhase
  /** 当前预览的候选技能根：single 恰一项，bundle 为完整清单，其余为空。 */
  zipCandidates: SkillZipBundleCandidate[]
  /** 多技能清单中已勾选的候选 path（仅 valid 项；预览完成时默认全选 valid）。 */
  selectedZipPaths: string[]
  /** 多技能安装的逐项真实结果；null 表示尚未提交或提交整体失败。 */
  bundleResult: SkillZipBundleInstallResult | null
  openModal: () => void
  closeModal: () => void
  setMode: (mode: SkillInstallMode) => void
  patchDraft: (patch: Partial<SkillInstallDraft>) => void
  toggleZipPath: (path: string) => void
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
 * 安装弹窗会话：四来源（Markdown / Blank / ZIP 本地上传 / GitHub）草稿本地持有，提交走端口。
 *
 * ZIP 来源先检查归档再安装，禁止选中后直接盲传：
 * - 恰一个候选 → 沿用 `/skills/install/zip` 单技能路径（候选无效则展示原因并禁用提交）；
 * - 多个候选 → 展示清单，仅可勾选 valid 项（默认全选 valid），按选中 paths 调批量安装；
 * - 空归档 / 检查失败 → 错误提示并禁用提交。
 * 批量安装逐项返回真实结果（允许部分成功 / 部分失败），结果保留在会话中供弹窗逐项展示。
 * Markdown / Blank / GitHub 与既有成功 / 失败行为保持不变。
 */
export function useSkillInstall(
  ports: SkillsPorts,
  options?: { onInstalled?: (skillId: string) => void },
): SkillInstallSession {
  const [open, setOpen] = useState(false)
  const [draft, setDraft] = useState<SkillInstallDraft>(emptyInstallDraft())
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [inspectError, setInspectError] = useState<string | null>(null)
  const [zipPhase, setZipPhase] = useState<SkillZipInstallPhase>('idle')
  const [zipCandidates, setZipCandidates] = useState<SkillZipBundleCandidate[]>([])
  const [selectedZipPaths, setSelectedZipPaths] = useState<string[]>([])
  const [bundleResult, setBundleResult] = useState<SkillZipBundleInstallResult | null>(null)

  const unavailable = !ports.available
  const zipFile = draft.zipFile
  const zipPath = draft.zipSubdir.trim()
  const mode = draft.mode

  useEffect(() => {
    if (!open || mode !== 'zip' || zipFile === null || unavailable) {
      setZipPhase('idle')
      setZipCandidates([])
      setSelectedZipPaths([])
      setBundleResult(null)
      return
    }
    const controller = new AbortController()
    let alive = true
    setZipPhase('inspecting')
    setZipCandidates([])
    setSelectedZipPaths([])
    setBundleResult(null)
    setError(null)
    setInspectError(null)
    ports
      .inspectSkillZipBundle(zipFile, zipPath ? { path: zipPath } : undefined, controller.signal)
      .then((preview) => {
        if (!alive) return
        setError(null)
        setInspectError(null)
        if (preview.items.length === 0) {
          setZipPhase('error')
          setZipCandidates([])
          setSelectedZipPaths([])
          setError('bundle_empty')
          return
        }
        setZipCandidates(preview.items)
        if (preview.items.length === 1) {
          setZipPhase('single')
          setSelectedZipPaths([])
          return
        }
        // A scoped preview must keep the directory visible until the user clears it.
        if (zipPath) setDraft((prev) => ({ ...prev, splitZip: true }))
        setZipPhase('bundle')
        setSelectedZipPaths(preview.items.filter((item) => item.valid).map((item) => item.path))
      })
      .catch((err: unknown) => {
        if (!alive || controller.signal.aborted) return
        setError(null)
        setZipPhase('error')
        setZipCandidates([])
        setSelectedZipPaths([])
        setInspectError(errorMessageOf(err) || 'inspect_failed')
      })
    return () => {
      alive = false
      controller.abort()
    }
  }, [open, mode, zipFile, zipPath, unavailable, ports])

  const openModal = useCallback(() => {
    setDraft(emptyInstallDraft())
    setError(null)
    setInspectError(null)
    setZipPhase('idle')
    setZipCandidates([])
    setSelectedZipPaths([])
    setBundleResult(null)
    setOpen(true)
  }, [])

  const closeModal = useCallback(() => {
    setError(null)
    setInspectError(null)
    setOpen(false)
  }, [])

  const setMode = useCallback((nextMode: SkillInstallMode) => {
    setError(null)
    setInspectError(null)
    setDraft((prev) => ({ ...prev, mode: nextMode }))
  }, [])

  const patchDraft = useCallback((patch: Partial<SkillInstallDraft>) => {
    setError(null)
    setInspectError(null)
    setDraft((prev) => {
      const next = { ...prev, ...patch }
      if (patch.zipFile !== undefined || patch.splitZip === false) {
        next.zipSubdir = ''
        next.splitZip = false
      }
      return next
    })
  }, [])

  const toggleZipPath = useCallback(
    (path: string) => {
      const candidate = zipCandidates.find((item) => item.path === path)
      if (!candidate || !candidate.valid) return
      setSelectedZipPaths((prev) =>
        prev.includes(path) ? prev.filter((item) => item !== path) : [...prev, path],
      )
    },
    [zipCandidates],
  )

  const submit = useCallback(async (): Promise<boolean> => {
    if (submitting || unavailable) return false

    if (draft.mode === 'zip') {
      if (draft.zipFile === null) {
        setError('zip_required')
        return false
      }
      if (zipPhase === 'idle' || zipPhase === 'inspecting') {
        setError('inspect_required')
        return false
      }
      if (zipPhase === 'error') {
        if (error === null && inspectError === null) setError('inspect_required')
        return false
      }
      const collection = zipPhase === 'bundle' && !draft.splitZip
      if (zipPhase === 'single' || collection) {
        const candidate = zipCandidates.find((item) => !item.valid)
        if (candidate || !zipCandidates.length) {
          setError(candidate?.error || 'bundle_item_invalid')
          return false
        }
        setSubmitting(true)
        setError(null)
        setInspectError(null)
        try {
          const result = await ports.installSkillZip(draft.zipFile, {
            categoryId: draft.categoryId,
            ...(collection ? { collection: true } : { path: draft.zipSubdir }),
            name: draft.name,
            summary: draft.summary,
          })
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
      }

      const validPaths = new Set(
        zipCandidates.filter((item) => item.valid).map((item) => item.path),
      )
      const paths = selectedZipPaths.filter((path) => validPaths.has(path))
      if (paths.length === 0) {
        setError('bundle_selection_required')
        return false
      }
      setSubmitting(true)
      setError(null)
      setInspectError(null)
      setBundleResult(null)
      try {
        const result = await ports.installSkillZipBundle(draft.zipFile, {
          paths,
          ...(zipPath ? { path: zipPath } : {}),
          ...(draft.categoryId ? { categoryId: draft.categoryId } : {}),
        })
        setBundleResult(result)
        const installed = result.items.find((item) => item.success && item.skillId !== '')
        if (installed) options?.onInstalled?.(installed.skillId)
        return result.failed === 0 && result.succeeded > 0
      } catch (err) {
        setError(errorMessageOf(err) || 'install_failed')
        return false
      } finally {
        setSubmitting(false)
      }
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
    setInspectError(null)
    try {
      const result = await ports.installSkill(draft)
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
  }, [
    ports,
    draft,
    submitting,
    unavailable,
    options,
    zipPhase,
    zipCandidates,
    selectedZipPaths,
    zipPath,
    error,
    inspectError,
  ])

  return {
    open,
    draft,
    submitting,
    unavailable,
    error,
    inspectError,
    zipPhase,
    zipCandidates,
    selectedZipPaths,
    bundleResult,
    openModal,
    closeModal,
    setMode,
    patchDraft,
    toggleZipPath,
    submit,
  }
}
