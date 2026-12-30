import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import { ArrowDown, ArrowUp, GripVertical } from 'lucide-react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { moveOrderItem } from '../../model/channel-workspace'
import type { AdminActionResult } from '../../model/ports'
import { ResultFailureNotice, WorkspaceDialog } from './dialog'

export interface OrderEntry {
  id: string
  name: string
  enabled: boolean
}

/**
 * 渠道 / 模型展示顺序调整（含全部条目，不受搜索与分页影响）。
 * 移动只在本地投影，保存时一次性提交完整 id 顺序；失败保留分类化原因。
 */
export function ChannelOrderDialog(props: {
  open: boolean
  busy: boolean
  target: 'channels' | 'models'
  items: OrderEntry[]
  onClose: () => void
  onSave: (ids: string[]) => Promise<AdminActionResult>
}) {
  const t = useT()
  const [ordered, setOrdered] = useState<OrderEntry[]>([])
  const [targetId, setTargetId] = useState('')
  const [position, setPosition] = useState('')
  const [failure, setFailure] = useState<{ ok: false; kind: string; message: string } | null>(null)

  useEffect(() => {
    if (!props.open) return
    setOrdered(props.items)
    setTargetId('')
    setPosition('')
    setFailure(null)
  }, [props.open, props.items])

  const original = props.items.map((item) => item.id).join(',')
  const changed = ordered.map((item) => item.id).join(',') !== original
  const pos = Number(position)

  const save = async () => {
    if (!changed || props.busy) return
    const result = await props.onSave(ordered.map((item) => item.id))
    if (result.ok) {
      props.onClose()
      return
    }
    setFailure(result)
  }

  return (
    <WorkspaceDialog
      open={props.open}
      title={t(props.target === 'channels' ? 'admin.channelWorkspace.order.channelsTitle' : 'admin.channelWorkspace.order.modelsTitle')}
      description={t('admin.channelWorkspace.order.description')}
      busy={props.busy}
      onClose={props.onClose}
      footer={
        <>
          <Button variant="ghost" size="sm" disabled={props.busy} onClick={props.onClose}>
            {t('admin.common.cancel')}
          </Button>
          <Button
            variant="default"
            size="sm"
            disabled={props.busy || !changed}
            onClick={() => void save()}
          >
            {t('admin.channelWorkspace.order.save')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        {failure ? <ResultFailureNotice result={failure} /> : null}
        <div className="flex flex-wrap items-center gap-2">
          <Select
            className="min-w-48 flex-1"
            aria-label={t(props.target === 'channels' ? 'admin.channelWorkspace.order.selectChannel' : 'admin.channelWorkspace.order.selectModel')}
            placeholder={t('admin.channelWorkspace.order.selectPlaceholder')}
            value={targetId}
            options={ordered.map((item, index) => ({
              value: item.id,
              label: `${index + 1}. ${item.name}${item.enabled ? '' : ` (${t('admin.channelWorkspace.status.disabled')})`}`,
            }))}
            onValueChange={(id) => {
              setTargetId(id)
              setPosition(String(ordered.findIndex((item) => item.id === id) + 1))
            }}
          />
          <Input
            type="number"
            min={1}
            max={Math.max(ordered.length, 1)}
            className="w-24"
            aria-label={t('admin.channelWorkspace.order.targetPosition')}
            placeholder={t('admin.channelWorkspace.order.positionPlaceholder')}
            value={position}
            onChange={(event) => setPosition(event.target.value)}
          />
          <Button
            size="sm"
            disabled={!targetId || !Number.isInteger(pos) || pos < 1 || pos > ordered.length}
            onClick={() => setOrdered((current) => moveOrderItem(current, targetId, pos - 1))}
          >
            {t('admin.channelWorkspace.order.moveTo')}
          </Button>
        </div>
        {ordered.length === 0 ? (
          <p className="text-caption text-muted">{t('admin.channelWorkspace.order.empty')}</p>
        ) : (
          <div className="flex max-h-[55vh] flex-col gap-2 overflow-y-auto" role="list">
            {ordered.map((item, index) => (
              <div
                key={item.id}
                role="listitem"
                className="flex items-center gap-3 rounded-md border border-line bg-surface px-3 py-2"
              >
                <GripVertical aria-hidden="true" className="size-4 shrink-0 text-muted" />
                <span className="text-caption text-muted tabular-nums">{index + 1}</span>
                <span className="min-w-0 flex-1 truncate text-ui text-fg">
                  {item.name}
                  {!item.enabled ? (
                    <span className="ml-2 text-caption text-muted">
                      {t('admin.channelWorkspace.status.disabled')}
                    </span>
                  ) : null}
                </span>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  disabled={props.busy || index === 0}
                  aria-label={`${t('admin.channelWorkspace.order.moveUp')} ${item.name}`}
                  onClick={() => setOrdered((current) => moveOrderItem(current, item.id, index - 1))}
                >
                  <ArrowUp className="size-4" />
                </Button>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  disabled={props.busy || index === ordered.length - 1}
                  aria-label={`${t('admin.channelWorkspace.order.moveDown')} ${item.name}`}
                  onClick={() => setOrdered((current) => moveOrderItem(current, item.id, index + 1))}
                >
                  <ArrowDown className="size-4" />
                </Button>
              </div>
            ))}
          </div>
        )}
      </div>
    </WorkspaceDialog>
  )
}
