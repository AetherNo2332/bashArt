import { useCallback, useEffect, useMemo, useState } from 'react'
import type { DramaPorts } from '../model/ports'
import type {
  CastItem,
  DramaEpisode,
  DramaProject,
  InboxItem,
  ModelOption,
  QueueItem,
} from '../model/types'
import { filterEpisodes } from '../model/rules'
import { CAST_KINDS } from '../model/types'

/** 制作台顶栏四视图：制作 / 设定 / 待处理 / 设置。 */
export type StudioView = 'production' | 'settings' | 'inbox' | 'setup'
/** 单集三标签：剧本 / 分镜 / 成片。 */
export type EpisodeTab = 'script' | 'storyboard' | 'final'

export interface DramaStudioApi {
  project: DramaProject | null
  episodes: DramaEpisode[]
  cast: CastItem[]
  inbox: InboxItem[]
  queue: QueueItem[]
  models: ModelOption[]
  view: StudioView
  setView: (view: StudioView) => void
  activeEpisodeId: string | null
  selectEpisode: (id: string) => void
  episodeTab: EpisodeTab
  setEpisodeTab: (tab: EpisodeTab) => void
  segmentOpen: boolean
  openSegment: (segmentId: string) => void
  closeSegment: () => void
  episodeSearch: string
  setEpisodeSearch: (query: string) => void
  renameEpisode: (episodeId: string, title: string) => void
  addEpisode: (afterId: string | null) => void
  deleteEpisode: (episodeId: string) => void
  handoffToCanvas: () => Promise<{ canvasId: string } | null>
  unavailable: boolean
}

/**
 * 制作台读模型：项目摘要 / 剧集 / 设定 / 收件箱 / 队列 / 模型目录经端口读取；
 * 视图 / 选中集 / 标签 / 段弹窗 / 搜索为本地 UI 态。
 *
 * 后端未接入（B-06 读模型 / B-04 任务 / B-02 订阅）时各列表为空，所有生成与画布联动
 * 操作 disabled；真实进度订阅与结果回写由装配层接入适配器后替换本投影。
 */
export function useDramaStudio(
  ports: DramaPorts,
  projectId: string,
  episodeId?: string,
): DramaStudioApi {
  const [project, setProject] = useState<DramaProject | null>(null)
  const [episodes, setEpisodes] = useState<DramaEpisode[]>([])
  const [cast, setCast] = useState<CastItem[]>([])
  const [inbox, setInbox] = useState<InboxItem[]>([])
  const [queue, setQueue] = useState<QueueItem[]>([])
  const [models, setModels] = useState<ModelOption[]>([])

  const [view, setView] = useState<StudioView>('production')
  const [activeEpisodeId, setActiveEpisodeId] = useState<string | null>(episodeId ?? null)
  const [episodeTab, setEpisodeTab] = useState<EpisodeTab>('storyboard')
  const [segmentOpen, setSegmentOpen] = useState(false)
  const [episodeSearch, setEpisodeSearch] = useState('')

  const reload = useCallback(() => {
    if (!ports.available) return
    const controller = new AbortController()
    void ports
      .getProject(projectId)
      .then(setProject)
      .catch(() => undefined)
    void ports
      .listEpisodes(projectId)
      .then(setEpisodes)
      .catch(() => undefined)
    void Promise.all(CAST_KINDS.map((kind) => ports.listCast(projectId, kind)))
      .then((groups) => setCast(groups.flat()))
      .catch(() => undefined)
    void ports
      .listInbox(projectId)
      .then(setInbox)
      .catch(() => undefined)
    void ports
      .listQueue(projectId)
      .then(setQueue)
      .catch(() => undefined)
    void ports
      .listModels()
      .then(setModels)
      .catch(() => undefined)
    return () => controller.abort()
  }, [ports, projectId])

  useEffect(() => {
    const dispose = reload()
    return dispose ?? undefined
  }, [reload])

  // 剧集载入后：URL 定位集优先，否则落到第一集。
  useEffect(() => {
    if (episodes.length === 0) return
    const designated = episodes.find((episode) => episode.id === episodeId)
    if (designated) {
      setActiveEpisodeId(designated.id)
      return
    }
    setActiveEpisodeId((prev) => prev ?? episodes[0]?.id ?? null)
  }, [episodes, episodeId])

  const selectEpisode = useCallback((id: string) => {
    setActiveEpisodeId(id)
  }, [])

  const openSegment = useCallback((segmentId: string) => {
    void segmentId
    setSegmentOpen(true)
  }, [])

  const closeSegment = useCallback(() => {
    setSegmentOpen(false)
  }, [])

  const renameEpisode = useCallback(
    (episodeId: string, title: string) => {
      void ports
        .renameEpisode(projectId, episodeId, title)
        .then(() => reload())
        .catch(() => undefined)
    },
    [ports, projectId, reload],
  )

  const addEpisode = useCallback(
    (afterId: string | null) => {
      void ports
        .addEpisode(projectId, afterId)
        .then(() => reload())
        .catch(() => undefined)
    },
    [ports, projectId, reload],
  )

  const deleteEpisode = useCallback(
    (episodeId: string) => {
      void ports
        .deleteEpisode(projectId, episodeId)
        .then(() => reload())
        .catch(() => undefined)
    },
    [ports, projectId, reload],
  )

  const handoffToCanvas = useCallback(async () => {
    return ports.handoffToCanvas({
      projectId,
      episodeId: activeEpisodeId,
      segmentId: null,
    })
  }, [ports, projectId, activeEpisodeId])

  const filteredEpisodes = useMemo(
    () => filterEpisodes(episodes, episodeSearch),
    [episodes, episodeSearch],
  )

  return {
    project,
    episodes: filteredEpisodes,
    cast,
    inbox,
    queue,
    models,
    view,
    setView,
    activeEpisodeId,
    selectEpisode,
    episodeTab,
    setEpisodeTab,
    segmentOpen,
    openSegment,
    closeSegment,
    episodeSearch,
    setEpisodeSearch,
    renameEpisode,
    addEpisode,
    deleteEpisode,
    handoffToCanvas,
    unavailable: !ports.available,
  }
}
