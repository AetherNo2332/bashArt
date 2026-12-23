import { useCallback, useEffect, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { failureOf, formatFailure } from '../model/action'
import type { AdminPorts } from '../model/ports'
import type { AdminSkillDetail, AdminSkillFileInput } from '../model/types'

/**
 * 后台「技能编辑」面板 hook：
 * - 加载技能详情与当前包文件快照；
 * - 元数据更新（CAS `expectedRevision`）与包文件保存（CAS `baseVersionId`）；
 * - 409 冲突显式提示刷新，不静默覆盖。
 */

export interface SkillEditNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  detail?: string
}

export interface EditableSkillFile {
  path: string
  content: string
  mimeType: string
}

function parseTags(raw: string): string[] {
  return raw
    .split(',')
    .map((tag) => tag.trim())
    .filter((tag) => tag.length > 0)
}

export function useSkillEdit(
  ports: AdminPorts,
  skillId: string,
  onDeleted?: () => void,
) {
  const [detail, setDetail] = useState<AdminSkillDetail | null>(null)
  const [loading, setLoading] = useState(false)
  const [loadFailed, setLoadFailed] = useState(false)
  const [savingMeta, setSavingMeta] = useState(false)
  const [savingFiles, setSavingFiles] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [confirmDeleteOpen, setConfirmDeleteOpen] = useState(false)
  const [notice, setNotice] = useState<SkillEditNotice | null>(null)

  const [name, setName] = useState('')
  const [summary, setSummary] = useState('')
  const [tagsText, setTagsText] = useState('')
  const [categoryId, setCategoryId] = useState('')

  const [baseVersionId, setBaseVersionId] = useState('')
  const [versionLabel, setVersionLabel] = useState('')
  const [filesSummary, setFilesSummary] = useState('')
  const [files, setFiles] = useState<EditableSkillFile[]>([])
  const [activeFileIndex, setActiveFileIndex] = useState(0)

  const hydrateDetail = useCallback((next: AdminSkillDetail) => {
    setDetail(next)
    setName(next.name)
    setSummary(next.summary)
    setTagsText(next.tags.join(', '))
    setCategoryId(next.categoryId)
  }, [])

  const hydrateFiles = useCallback(
    (versionId: string, nextFiles: Array<{ path: string; content: string; mimeType: string }>) => {
      setBaseVersionId(versionId)
      const mapped = nextFiles.map((file) => ({
        path: file.path,
        content: file.content,
        mimeType: file.mimeType,
      }))
      setFiles(mapped)
      setActiveFileIndex(0)
    },
    [],
  )

  const load = useCallback(async () => {
    const trimmed = skillId.trim()
    if (!trimmed) {
      setDetail(null)
      setLoadFailed(true)
      return
    }
    setLoading(true)
    setLoadFailed(false)
    setNotice(null)
    try {
      const [loadedDetail, loadedFiles] = await Promise.all([
        ports.getAdminSkill(trimmed),
        ports.readAdminSkillFiles(trimmed),
      ])
      if (loadedDetail === null) {
        setDetail(null)
        setLoadFailed(true)
      } else {
        hydrateDetail(loadedDetail)
        if (loadedFiles !== null) {
          hydrateFiles(loadedFiles.versionId, loadedFiles.files)
          setVersionLabel(loadedFiles.versionLabel)
        } else {
          hydrateFiles(loadedDetail.currentVersionId, loadedDetail.files)
          setVersionLabel(loadedDetail.versionLabel)
        }
      }
    } catch {
      setDetail(null)
      setLoadFailed(true)
    } finally {
      setLoading(false)
    }
  }, [ports, skillId, hydrateDetail, hydrateFiles])

  useEffect(() => {
    void load()
  }, [load])

  const saveMetadata = useCallback(async () => {
    if (detail === null || savingMeta) return
    if (name.trim().length === 0) {
      setNotice({ tone: 'danger', messageKey: 'admin.skillEdit.error.nameRequired' })
      return
    }
    setSavingMeta(true)
    setNotice(null)
    try {
      const result = await ports.updateAdminSkill(detail.id, {
        name: name.trim(),
        summary: summary.trim(),
        tags: parseTags(tagsText),
        categoryId: categoryId.trim(),
        expectedRevision: detail.revision,
      })
      if (result.ok) {
        hydrateDetail(result.detail)
        setNotice({ tone: 'info', messageKey: 'admin.skillEdit.notice.metaSaved' })
      } else if (result.kind === 'conflict') {
        setNotice({
          tone: 'warning',
          messageKey: 'admin.skillEdit.notice.conflict',
          detail: result.message || undefined,
        })
      } else {
        setNotice({
          tone: 'danger',
          messageKey: 'admin.skillEdit.notice.metaFailed',
          detail: formatFailure(result),
        })
      }
    } catch (err) {
      setNotice({
        tone: 'danger',
        messageKey: 'admin.skillEdit.notice.metaFailed',
        detail: formatFailure(failureOf(err)),
      })
    } finally {
      setSavingMeta(false)
    }
  }, [detail, savingMeta, name, summary, tagsText, categoryId, ports, hydrateDetail])

  const addFile = useCallback(() => {
    setFiles((prev) => {
      const next = [...prev, { path: `file-${prev.length + 1}.md`, content: '', mimeType: 'text/markdown' }]
      setActiveFileIndex(next.length - 1)
      return next
    })
  }, [])

  const updateFile = useCallback((index: number, patch: Partial<EditableSkillFile>) => {
    setFiles((prev) =>
      prev.map((file, idx) => (idx === index ? { ...file, ...patch } : file)),
    )
  }, [])

  const removeFile = useCallback((index: number) => {
    setFiles((prev) => {
      const next = prev.filter((_, idx) => idx !== index)
      setActiveFileIndex((curr) => Math.max(0, Math.min(curr, next.length - 1)))
      return next
    })
  }, [])

  const saveFiles = useCallback(async () => {
    if (detail === null || savingFiles) return
    if (baseVersionId.trim().length === 0) {
      setNotice({ tone: 'danger', messageKey: 'admin.skillEdit.error.baseVersionMissing' })
      return
    }
    const payload: AdminSkillFileInput[] = files.map((file) => ({
      path: file.path.trim(),
      content: file.content,
      ...(file.mimeType.trim() ? { mimeType: file.mimeType.trim() } : {}),
    }))
    if (payload.some((file) => file.path.length === 0)) {
      setNotice({ tone: 'danger', messageKey: 'admin.skillEdit.error.filePathRequired' })
      return
    }
    setSavingFiles(true)
    setNotice(null)
    try {
      const result = await ports.saveAdminSkillFiles(detail.id, {
        baseVersionId,
        ...(versionLabel.trim() ? { versionLabel: versionLabel.trim() } : {}),
        ...(filesSummary.trim() ? { summary: filesSummary.trim() } : {}),
        files: payload,
      })
      if (result.ok) {
        const saved = result.result
        setDetail((current) =>
          current
            ? {
                ...current,
                revision: saved.revision,
                currentVersionId: saved.versionId,
                versionLabel: saved.versionLabel,
                fileCount: saved.fileCount,
                totalBytes: saved.totalBytes,
                files: saved.files,
              }
            : current,
        )
        hydrateFiles(saved.versionId, saved.files)
        setVersionLabel(saved.versionLabel)
        setFilesSummary('')
        setNotice({ tone: 'info', messageKey: 'admin.skillEdit.notice.filesSaved' })
      } else if (result.kind === 'conflict') {
        setNotice({
          tone: 'warning',
          messageKey: 'admin.skillEdit.notice.conflict',
          detail: result.message || undefined,
        })
      } else {
        setNotice({
          tone: 'danger',
          messageKey: 'admin.skillEdit.notice.filesFailed',
          detail: formatFailure(result),
        })
      }
    } catch (err) {
      setNotice({
        tone: 'danger',
        messageKey: 'admin.skillEdit.notice.filesFailed',
        detail: formatFailure(failureOf(err)),
      })
    } finally {
      setSavingFiles(false)
    }
  }, [detail, savingFiles, baseVersionId, files, versionLabel, filesSummary, ports, hydrateFiles])

  const confirmDelete = useCallback(async () => {
    if (detail === null || deleting) return
    setDeleting(true)
    setNotice(null)
    try {
      const result = await ports.deleteAdminSkill(detail.id)
      setConfirmDeleteOpen(false)
      if (result.ok) {
        onDeleted?.()
      } else {
        setNotice({
          tone: 'danger',
          messageKey: 'admin.skillEdit.notice.deleteFailed',
          detail: formatFailure(result),
        })
      }
    } catch (err) {
      setConfirmDeleteOpen(false)
      setNotice({
        tone: 'danger',
        messageKey: 'admin.skillEdit.notice.deleteFailed',
        detail: formatFailure(failureOf(err)),
      })
    } finally {
      setDeleting(false)
    }
  }, [detail, deleting, ports, onDeleted])

  return {
    detail,
    loading,
    loadFailed,
    savingMeta,
    savingFiles,
    deleting,
    confirmDeleteOpen,
    setConfirmDeleteOpen,
    notice,
    name,
    setName,
    summary,
    setSummary,
    tagsText,
    setTagsText,
    categoryId,
    setCategoryId,
    baseVersionId,
    versionLabel,
    setVersionLabel,
    filesSummary,
    setFilesSummary,
    files,
    activeFileIndex,
    setActiveFileIndex,
    load,
    saveMetadata,
    addFile,
    updateFile,
    removeFile,
    saveFiles,
    confirmDelete,
  }
}
