import { createUnavailableCreationPorts } from '../api/unavailable-ports'
import { useComposer } from '../hooks/use-composer'
import { useCreationSession } from '../hooks/use-creation-session'
import { useHistoryDrawer } from '../hooks/use-history-drawer'
import type { CreationPorts } from '../model/ports'
import { shotRailFromMessages } from '../model/session'
import { HistoryDrawer } from './thread/history-drawer'
import { MessageFlow } from './thread/message-flow'
import { ThreadComposer } from './thread/composer'
import { ThreadToolbar } from './thread/thread-toolbar'

/**
 * 会话流态（`/create`）：工具条 + 消息流 + 底部 composer + 历史抽屉编排。
 * 无会话数据时渲染空态；生成 / 结果 / 进度链路（B-03/B-04）未接入，不造假结果。
 */
export function CreatePage({
  ports,
  onRequireAuth,
}: {
  ports?: CreationPorts
  onRequireAuth?: () => boolean | Promise<boolean>
}) {
  const resolved = ports ?? createUnavailableCreationPorts()
  const session = useCreationSession(resolved, onRequireAuth)
  const composer = useComposer(resolved)
  const drawer = useHistoryDrawer(resolved)
  const shots = shotRailFromMessages(session.messages)

  return (
    <div className="flex h-full min-h-0 flex-col">
      <ThreadToolbar
        shots={shots}
        onNew={session.reset}
        onOpenHistory={() => drawer.setOpen(true)}
        onContinue={() => undefined}
      />
      <MessageFlow messages={session.messages} />
      <ThreadComposer composer={composer} session={session} />
      <HistoryDrawer drawer={drawer} available={resolved.available} />
    </div>
  )
}
