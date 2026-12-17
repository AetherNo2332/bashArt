import { useState } from 'react'
import { File, Film, Image as ImageIcon, Music, X } from 'lucide-react'
import { useT } from '@/i18n/react'
import { MediaImage } from '@/shared/ui/media-image'
import type { MediaAttachment } from '../model/types'

/**
 * 消息附件网格：图片缩略图 3 列、hover 缩放、点击本地预览；非图片保留图标方块。
 * 上传 / 失败 / 缺失态外壳先行；重试动作随 B-04 接通，当前为 disabled 占位。
 */

const ATTACHMENT_ICON = {
  image: ImageIcon,
  video: Film,
  audio: Music,
  file: File,
} as const

interface AgentMessageAttachmentsProps {
  attachments: readonly MediaAttachment[]
  onPreview?: (attachment: MediaAttachment) => void
}

function StatusOverlay({ attachment }: { attachment: MediaAttachment }) {
  const t = useT()
  if (attachment.status === 'uploading') {
    return <span className="absolute inset-x-0 bottom-0 bg-line-subtle px-1 py-0.5 text-label text-muted">{t('agent.message.attachments.uploading')}</span>
  }
  if (attachment.status === 'missing') {
    return <span className="absolute inset-x-0 bottom-0 bg-line-subtle px-1 py-0.5 text-label text-muted">{t('agent.message.attachments.missing')}</span>
  }
  if (attachment.status === 'failed') {
    return (
      <span className="absolute inset-x-0 bottom-0 flex items-center justify-between bg-line-subtle px-1 py-0.5 text-label text-danger">
        {t('agent.message.attachments.failed')}
        {attachment.retryable ? (
          <button type="button" disabled className="text-label text-muted">
            {t('agent.message.attachments.retry')}
          </button>
        ) : null}
      </span>
    )
  }
  return null
}

export function AgentMessageAttachments({ attachments, onPreview }: AgentMessageAttachmentsProps) {
  const t = useT()
  const [previewed, setPreviewed] = useState<MediaAttachment | null>(null)

  if (attachments.length === 0) return null

  return (
    <>
      <div className="mt-2 grid grid-cols-3 gap-1.5">
        {attachments.map((attachment) => {
          const Icon = ATTACHMENT_ICON[attachment.kind]
          if (attachment.previewUrl) {
            return (
              <button
                key={attachment.id}
                type="button"
                aria-label={t('agent.message.attachments.preview', { name: attachment.label })}
                onClick={() => {
                  setPreviewed(attachment)
                  onPreview?.(attachment)
                }}
                className="group relative aspect-square overflow-hidden rounded-lg"
              >
                <MediaImage
                  priority="lazy"
                  src={attachment.previewUrl}
                  alt={attachment.label}
                  className="size-full object-cover transition-transform group-hover:scale-105"
                />
                <StatusOverlay attachment={attachment} />
              </button>
            )
          }
          return (
            <div
              key={attachment.id}
              className="relative flex aspect-square flex-col items-center justify-center gap-1 rounded-lg border border-line-subtle bg-sunken px-1"
            >
              <Icon className="size-4 text-muted" />
              <span className="max-w-full truncate text-label text-muted">{attachment.label}</span>
              <StatusOverlay attachment={attachment} />
            </div>
          )
        })}
      </div>

      {previewed ? (
        <div
          role="dialog"
          aria-modal="true"
          className="fixed inset-0 z-modal flex items-center justify-center bg-overlay p-6"
          onClick={() => setPreviewed(null)}
        >
          <button
            type="button"
            aria-label={t('agent.header.close')}
            onClick={() => setPreviewed(null)}
            className="absolute right-5 top-5 inline-flex size-10 items-center justify-center rounded-full bg-control-surface text-fg transition-colors hover:bg-control-surface-hover"
          >
            <X className="size-5" />
          </button>
          <MediaImage
            priority="eager"
            src={previewed.previewUrl}
            alt={previewed.label}
            className="max-h-[90vh] max-w-[92vw] rounded-xl object-contain"
            onClick={(event) => event.stopPropagation()}
          />
        </div>
      ) : null}
    </>
  )
}
