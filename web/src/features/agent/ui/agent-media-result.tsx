import { useEffect, useState } from 'react'
import { Download, Expand, LoaderCircle, Film, ImagePlus } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Artifact, ArtifactHeader, ArtifactTitle, ArtifactActions, ArtifactContent } from '@/shared/ui/ai-elements/artifact'
import { Button, buttonVariants } from '@/shared/ui/button'
import { MediaImage } from '@/shared/ui/media-image'
import { MediaVideo } from '@/shared/ui/media-video'
import type { AgentMediaTaskRef } from '../model/types'
import type { AgentMediaTaskPort } from '../api/ports'

const MEDIA_TASK_STATUS_KEY: Record<AgentMediaTaskRef['status'], MessageKey> = {
  queued: 'agent.mediaTask.status.queued',
  running: 'agent.mediaTask.status.running',
  succeeded: 'agent.mediaTask.status.succeeded',
  failed: 'agent.mediaTask.status.failed',
  cancelled: 'agent.mediaTask.status.cancelled',
}

export function AgentMediaResult({task, mediaTasks}: {task: AgentMediaTaskRef; mediaTasks?: AgentMediaTaskPort}) {
  const t = useT()
  const [media, setMedia] = useState<readonly { resourceId: string; kind: 'image' | 'video'; label: string; url: string }[]>([])
  const [taskStatus, setTaskStatus] = useState<AgentMediaTaskRef['status']>(task.status)
  const [refreshKey, setRefreshKey] = useState(0)
  const [taskError, setTaskError] = useState('')
  const [cancelling, setCancelling] = useState(false)

  useEffect(() => {
    const taskId = task.taskId
    if (!taskId || !mediaTasks) return
    let stopped = false
    let timer: ReturnType<typeof setTimeout> | undefined
    const refresh = async () => {
      try {
        const snapshot = await mediaTasks.get(taskId)
        if (stopped) return
        setTaskStatus(snapshot.status)
        setTaskError('')
        const resolved = await Promise.all(snapshot.media.map(async (item) => ({
          ...item,
          url: await mediaTasks.resolve(item.resourceId),
        })))
        if (stopped) return
        if (snapshot.status === 'succeeded' && !resolved.some((item) => item.url)) {
          setTaskError(t('agent.mediaTask.loadFailed'))
        }
        setMedia(resolved.filter((item) => item.url !== ''))
        if (snapshot.status === 'queued' || snapshot.status === 'running') timer = setTimeout(() => void refresh(), 2500)
      } catch {
        if (!stopped) setTaskError(t('agent.mediaTask.loadFailed'))
      }
    }
    void refresh()
    return () => {
      stopped = true
      if (timer) clearTimeout(timer)
    }
  }, [task.taskId, mediaTasks, t, refreshKey])

  const cancelMediaTask = async () => {
    const taskId = task.taskId
    if (!taskId || !mediaTasks || cancelling) return
    setCancelling(true)
    try {
      await mediaTasks.cancel(taskId)
      setRefreshKey((value) => value + 1)
    } catch {
      setTaskError(t('agent.mediaTask.cancelFailed'))
    } finally {
      setCancelling(false)
    }
  }

  const active = taskStatus === 'queued' || taskStatus === 'running'
  const Icon = task.kind === 'image' ? ImagePlus : Film
  return (
    <Artifact className={task.kind === 'image' ? 'my-2 w-full max-w-[min(30rem,48vh)]' : 'my-2 w-full max-w-lg'} data-agent-media-task={task.taskId}>
      <ArtifactHeader className="flex-wrap gap-2 px-3 py-2">
        <ArtifactTitle className="flex items-center gap-2">
          {active ? <LoaderCircle className="size-4 animate-spin" /> : <Icon className="size-4" />}
          {t(task.kind === 'image' ? 'agent.mediaTask.image' : 'agent.mediaTask.video')}
          <span role="status" className={taskStatus === 'failed' ? 'text-danger' : 'text-caption text-muted'}>{t(MEDIA_TASK_STATUS_KEY[taskStatus])}</span>
        </ArtifactTitle>
        <ArtifactActions>
          {active && mediaTasks && <Button size="sm" variant="ghost" disabled={cancelling} onClick={cancelMediaTask}>
            {t(cancelling ? 'agent.mediaTask.cancelling' : 'agent.mediaTask.cancel')}
          </Button>}
          {media.map((item) => (
            <a key={item.resourceId} className={buttonVariants({size:'sm', variant:'ghost'})} href={item.url} download={item.label}
              target="_blank" rel="noreferrer" aria-label={t('agent.mediaTask.download', {label:item.label})}>
              <Download className="size-4" />{t('agent.activity.download')}
            </a>
          ))}
        </ArtifactActions>
      </ArtifactHeader>
      <ArtifactContent className="bg-sunken p-0">
        {taskError ? <div role="alert" className="flex items-center justify-between gap-2 p-3 text-caption text-danger">
          {taskError}
          <Button size="sm" variant="outline" onClick={() => setRefreshKey((value) => value + 1)}>{t('agent.message.error.retry')}</Button>
        </div> : media.map((item) => item.kind === 'video' ? (
          <MediaVideo key={item.resourceId} controls muted={false} loop={false} preload="metadata" src={item.url} className="max-h-[60vh] w-full" />
        ) : (
          <a key={item.resourceId} href={item.url} target="_blank" rel="noreferrer" className="group relative block" aria-label={t('agent.mediaTask.preview',{label:item.label})}>
            <MediaImage src={item.url} alt={item.label} className="max-h-[48vh] w-full object-contain" />
            <Expand className="absolute bottom-3 right-3 size-8 rounded-md bg-surface p-2 text-fg group-hover:bg-raised" />
          </a>
        ))}
      </ArtifactContent>
    </Artifact>
  )
}
