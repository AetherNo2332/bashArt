import { useCallback, useRef, useState } from 'react'
import type { ShortplayPorts } from '../model/ports'
import type {
  AspectRatio,
  EpisodeDraft,
  ShortplayDraft,
  ShortplayProject,
} from '../model/types'
import type { DraftIssue } from '../model/rules'
import {
  appendEpisode,
  canSubmit,
  createDraft,
  draftIssues,
  emptyEpisode,
  patchEpisode,
  removeEpisode,
  selectAspect,
  selectLanguage,
  selectStyle,
  setDraftName,
} from '../model/rules'

/**
 * 新建页表单投影：草稿 + 提交门禁 + 建档动作。
 *
 * 后端建档 / 任务链路（B-04 / B-06）未接入前：submit 只做门禁判断，不追加假记录、
 * 不伪造回执；端口不可用时提交返回 null，由视图展示缺口文案。真实提交接入后，
 * 端口回执在此投影。
 */
export interface ShortplayCreateApi {
  draft: ShortplayDraft
  issues: DraftIssue[]
  ready: boolean
  busy: boolean
  setName: (name: string) => void
  selectAspect: (ratio: AspectRatio) => void
  selectStyle: (id: string | null) => void
  selectLanguage: (id: string | null) => void
  appendEpisode: () => void
  removeEpisode: (id: string) => void
  patchEpisode: (id: string, patch: Partial<Pick<EpisodeDraft, 'title' | 'scriptText'>>) => void
  submit: () => Promise<ShortplayProject | null>
}

export function useShortplayCreate(ports: ShortplayPorts): ShortplayCreateApi {
  const [draft, setDraft] = useState<ShortplayDraft>(() => createDraft())
  const [busy, setBusy] = useState(false)
  const idSeq = useRef(0)

  const nextId = useCallback(() => {
    idSeq.current += 1
    return `episode-${idSeq.current}`
  }, [])

  const setName = useCallback((name: string) => {
    setDraft((d) => setDraftName(d, name))
  }, [])

  const onSelectAspect = useCallback((ratio: AspectRatio) => {
    setDraft((d) => selectAspect(d, ratio))
  }, [])

  const onSelectStyle = useCallback((id: string | null) => {
    setDraft((d) => selectStyle(d, id))
  }, [])

  const onSelectLanguage = useCallback((id: string | null) => {
    setDraft((d) => selectLanguage(d, id))
  }, [])

  const onAppendEpisode = useCallback(() => {
    setDraft((d) => appendEpisode(d, emptyEpisode(nextId())))
  }, [nextId])

  const onRemoveEpisode = useCallback((id: string) => {
    setDraft((d) => removeEpisode(d, id))
  }, [])

  const onPatchEpisode = useCallback(
    (id: string, patch: Partial<Pick<EpisodeDraft, 'title' | 'scriptText'>>) => {
      setDraft((d) => patchEpisode(d, id, patch))
    },
    [],
  )

  const submit = useCallback(async (): Promise<ShortplayProject | null> => {
    if (!canSubmit(draft) || !ports.available) return null
    setBusy(true)
    try {
      return await ports.projects.createProject(draft)
    } catch {
      return null
    } finally {
      setBusy(false)
    }
  }, [draft, ports])

  return {
    draft,
    issues: draftIssues(draft),
    ready: canSubmit(draft),
    busy,
    setName,
    selectAspect: onSelectAspect,
    selectStyle: onSelectStyle,
    selectLanguage: onSelectLanguage,
    appendEpisode: onAppendEpisode,
    removeEpisode: onRemoveEpisode,
    patchEpisode: onPatchEpisode,
    submit,
  }
}
