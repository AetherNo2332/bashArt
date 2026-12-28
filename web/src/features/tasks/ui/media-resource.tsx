import { useCallback, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import type {
  TaskAssetResolveMode,
  TaskResolvedAssetURL,
} from '../model/ports'
import type { TaskMedia } from '../model/types'

/**
 * 产物资源行：预览 / 播放 / 下载地址按需经 assets 访问轴签出。
 *
 * 纪律：点开时才 resolve（不轮询、不批量预签）；每次点击只签当前这一项；
 * 失败诚实提示，不伪造直链；不在这里重复资产 wire 类型。
 */

/** 预览模式：视频 / 音频走播放流，其余走原始文件。 */
const PREVIEW_MODE_BY_KIND: Readonly<Record<TaskMedia['kind'], TaskAssetResolveMode>> = {
  image: 'file',
  video: 'playback',
  text: 'file',
  audio: 'playback',
  agent: 'file',
  agent_model_step: 'file',
  other: 'file',
}

type ResolveState =
  | { status: 'idle' }
  | { status: 'loading' }
  | { status: 'ready'; url: string; mode: TaskAssetResolveMode }
  | { status: 'error' }

export interface TaskMediaResourceProps {
  media: TaskMedia
  resolve: (resourceId: string, mode: TaskAssetResolveMode) => Promise<TaskResolvedAssetURL>
}

export function TaskMediaResource({ media, resolve }: TaskMediaResourceProps) {
  const t = useT()
  const [state, setState] = useState<ResolveState>({ status: 'idle' })

  const previewMode = PREVIEW_MODE_BY_KIND[media.kind]

  const open = useCallback(
    async (mode: TaskAssetResolveMode) => {
      setState({ status: 'loading' })
      try {
        const result = await resolve(media.mediaId, mode)
        setState({ status: 'ready', url: result.url, mode })
      } catch {
        setState({ status: 'error' })
      }
    },
    [media.mediaId, resolve],
  )

  const busy = state.status === 'loading'

  return (
    <div className="flex min-w-0 flex-col gap-1">
      <div className="flex items-center gap-2">
        <Button variant="ghost" size="sm" disabled={busy} onClick={() => void open(previewMode)}>
          {t('tasks.action.preview')}
        </Button>
        <Button variant="ghost" size="sm" disabled={busy} onClick={() => void open('file')}>
          {t('tasks.action.download')}
        </Button>
      </div>
      {state.status === 'ready' && state.url !== '' ? (
        <a
          href={state.url}
          target="_blank"
          rel="noopener noreferrer"
          className="truncate text-caption text-accent underline"
        >
          {state.mode === 'playback' ? t('tasks.action.preview') : t('tasks.action.download')}
        </a>
      ) : null}
      {state.status === 'error' ? (
        <p className="truncate text-caption text-danger">{t('tasks.media.resolveError')}</p>
      ) : null}
    </div>
  )
}
