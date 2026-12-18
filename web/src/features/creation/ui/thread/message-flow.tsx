import { useT } from '@/i18n/react'
import type { CreationMessage } from '../../model/types'

/**
 * 消息流：用户 / 助手气泡 + 结果占位卡。结果链路（B-03/B-04）未接入前
 * 不渲染假媒体，只展示占位槽位与空态。
 */
export function MessageFlow({ messages }: { messages: CreationMessage[] }) {
  const t = useT()

  if (messages.length === 0) {
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-2 px-4 py-10">
        <p className="text-ui text-muted">{t('creation.thread.empty')}</p>
        <p className="max-w-md text-center text-caption leading-[var(--lh-body)] text-muted">
          {t('creation.thread.emptyHint')}
        </p>
      </div>
    )
  }

  return (
    <div className="flex flex-1 flex-col gap-4 overflow-y-auto px-4 py-6">
      {messages.map((message) => {
        const isUser = message.role === 'user'
        const bubbleClass = isUser
          ? 'rounded-lg rounded-tr-xs bg-control-surface px-3 py-2 text-body text-fg shadow-xs'
          : 'px-3 py-2 text-body text-fg'
        return (
          <div
            key={message.id}
            className={isUser ? 'flex justify-end' : 'flex justify-start'}
          >
            <div className="flex max-w-2xl flex-col gap-2">
              <div className={bubbleClass}>
                {message.text}
              </div>
              {message.results.length > 0 ? (
                <div className="flex flex-wrap gap-2">
                  {message.results.map((result) => (
                    <div
                      key={result.id}
                      className="flex h-24 w-40 items-center justify-center rounded-md border border-dashed border-line-subtle bg-sunken text-caption text-muted"
                    >
                      {t('creation.thread.resultPlaceholder')}
                    </div>
                  ))}
                </div>
              ) : null}
            </div>
          </div>
        )
      })}
    </div>
  )
}
