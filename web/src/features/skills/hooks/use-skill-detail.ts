import { useCallback, useEffect, useState } from 'react'
import type { SkillsPorts } from '../model/ports'
import { defaultSelectedPath } from '../model/file-tree'
import type { DetailFileView, SkillItem } from '../model/types'

export interface SkillDetailSession {
  open: boolean
  skill: SkillItem | null
  loading: boolean
  view: DetailFileView
  selectedPath: string | null
  openDetail: (skill: SkillItem) => void
  close: () => void
  setView: (view: DetailFileView) => void
  selectPath: (path: string) => void
}

/**
 * 技能详情弹窗会话：选中技能后经端口刷新详情与文件清单，视图（Markdown / 源码）与
 * 选中文件本地持有。端口未接入时保留列表传入的快照渲染外壳。
 */
export function useSkillDetail(ports: SkillsPorts): SkillDetailSession {
  const [skill, setSkill] = useState<SkillItem | null>(null)
  const [open, setOpen] = useState(false)
  const [loading, setLoading] = useState(false)
  const [view, setView] = useState<DetailFileView>('markdown')
  const [selectedPath, setSelectedPath] = useState<string | null>(null)

  useEffect(() => {
    if (!open || skill === null) return
    let alive = true
    setLoading(true)
    ports
      .getSkillDetail(skill.id)
      .then((detail) => {
        if (!alive) return
        if (detail !== null) {
          setSkill(detail)
          setSelectedPath((prev) =>
            prev !== null && detail.files.some((file) => file.path === prev)
              ? prev
              : defaultSelectedPath(detail.files.map((file) => file.path)),
          )
        }
      })
      .catch(() => undefined)
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [ports, open, skill?.id])

  const openDetail = useCallback((next: SkillItem) => {
    setSkill(next)
    setOpen(true)
    setView('markdown')
    setSelectedPath(defaultSelectedPath(next.files.map((file) => file.path)))
  }, [])

  const close = useCallback(() => {
    setOpen(false)
    setSkill(null)
    setSelectedPath(null)
  }, [])

  const selectPath = useCallback((path: string) => setSelectedPath(path), [])

  return { open, skill, loading, view, selectedPath, openDetail, close, setView, selectPath }
}
