import { useT } from '@/i18n/react'
import type { DramaCanvasHandoff, DramaWorkspacePorts } from '../../model/ports'
import { useDramaStudio } from '../../hooks/use-drama-studio'
import { EpisodeRail } from './episode-rail'
import { EpisodeViews } from './episode-views'
import { InboxPanel } from './inbox-panel'
import { QueueBar } from './queue-bar'
import { SegmentDialog } from './segment-dialog'
import { SettingsPanel } from './settings-panel'
import { StudioEmpty } from './studio-empty'
import { StudioTopbar } from './studio-topbar'

export interface DramaStudioProps extends DramaWorkspacePorts {
  projectId: string
  episodeId?: string
  onNavigate?: (to: string) => void
  /** 转画布交接动作回调；缺省即交接轴不可用。 */
  onHandoff?: DramaCanvasHandoff
}

/** 制作台外壳：顶栏四视图 + 剧集 rail + 单集三标签 + 设定 / 收件箱 + 队列条 + 段弹窗。 */
export function DramaStudio({
  projectId,
  episodeId,
  onNavigate,
  onHandoff,
  ...ports
}: DramaStudioProps) {
  const t = useT()
  const studio = useDramaStudio(ports, projectId, episodeId)

  const activeEpisode =
    studio.episodes.find((episode) => episode.id === studio.activeEpisodeId) ?? null

  return (
    <div className="relative flex h-full flex-col">
      <StudioTopbar
        title={studio.project?.title ?? projectId}
        status={studio.project?.status ?? 'draft'}
        view={studio.view}
        onView={studio.setView}
        inboxCount={studio.inbox.length}
        unavailable={studio.unavailable}
        onBack={() => onNavigate?.('/projects')}
        onHandoff={
          onHandoff
            ? () => onHandoff({ projectId, episodeId: studio.activeEpisodeId, segmentId: null })
            : undefined
        }
      />

      <div className="flex min-h-0 flex-1">
        {studio.error ? (
          <div role="alert" className="absolute inset-x-4 top-16 z-panel rounded-md border border-danger-soft bg-danger-soft px-3 py-2 text-ui text-danger">
            {studio.error}
          </div>
        ) : null}
        <EpisodeRail
          episodes={studio.episodes}
          activeId={studio.activeEpisodeId}
          search={studio.episodeSearch}
          onSearch={studio.setEpisodeSearch}
          onSelect={studio.selectEpisode}
        />

        <main className="flex min-w-0 flex-1 flex-col">
          {studio.view === 'production' ? (
            <EpisodeViews
              episode={activeEpisode}
              tab={studio.episodeTab}
              onTab={studio.setEpisodeTab}
              onOpenSegment={() => studio.openSegment(activeEpisode?.id ?? 'segment')}
              unavailable={studio.unavailable}
            />
          ) : null}
          {studio.view === 'settings' ? (
            <SettingsPanel cast={studio.cast} />
          ) : null}
          {studio.view === 'inbox' ? (
            <InboxPanel inbox={studio.inbox} unavailable={studio.unavailable} />
          ) : null}
          {studio.view === 'setup' ? (
            <StudioEmpty
              title={t('drama.studio.setup.empty')}
              hint={t('drama.studio.unavailableHint')}
            />
          ) : null}
        </main>
      </div>

      <QueueBar queue={studio.queue} unavailable={studio.unavailable} />
      <SegmentDialog
        open={studio.segmentOpen}
        onClose={studio.closeSegment}
        unavailable={studio.unavailable}
      />
    </div>
  )
}
