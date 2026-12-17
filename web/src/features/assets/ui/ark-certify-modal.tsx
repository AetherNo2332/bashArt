import * as Dialog from '@radix-ui/react-dialog'
import { ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Segmented } from '@/shared/ui/segmented'
import { Select } from '@/shared/ui/select'
import { Tag } from '@/shared/ui/tag'
import type { ArkCertifyApi } from '../hooks/use-ark-certify'

export interface ArkCertifyModalProps {
  open: boolean
  onClose: () => void
  api: ArkCertifyApi
}

/** ARK 认证弹窗：认证类型 real/virtual、素材组选择 / 虚拟组就地新建、状态校验、提交审核（B-06 占位）。 */
export function ArkCertifyModal(props: ArkCertifyModalProps) {
  const t = useT()
  const { open, onClose, api } = props
  const [mode, setMode] = useState<'real' | 'virtual'>('real')
  const [groupId, setGroupId] = useState('')
  const [virtualGroupName, setVirtualGroupName] = useState('')

  const groupOptions = [
    { value: '', label: t('assets.ark.group') },
    ...api.groups.map((group) => ({ value: group.id, label: group.name })),
  ]

  const canSubmit = api.enabled && (mode === 'real' ? groupId !== '' : virtualGroupName.trim() !== '')

  const submit = () => {
    if (!canSubmit) return
    void api.submit({
      groupId: mode === 'real' ? groupId : '',
      virtualGroupName: mode === 'virtual' ? virtualGroupName.trim() : null,
      assetIds: [],
      mode,
    })
  }

  return (
    <Dialog.Root open={open} onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal w-[min(var(--modal-width-compact),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-2xl border border-line bg-elevated shadow-xl">
          <Dialog.Title className="flex items-center gap-2 px-4 pt-3 text-heading font-semibold text-fg">
            <ShieldCheck className="size-5" />
            {t('assets.ark.title')}
          </Dialog.Title>

          <div className="flex flex-col gap-4 px-4 py-4">
            <Segmented
              value={mode}
              onValueChange={(value) => setMode(value as 'real' | 'virtual')}
              options={[
                { value: 'real', label: t('assets.ark.mode.real') },
                { value: 'virtual', label: t('assets.ark.mode.virtual') },
              ]}
              aria-label={t('assets.ark.mode.real')}
            />

            {mode === 'real' ? (
              <Select
                value={groupId}
                onValueChange={setGroupId}
                options={groupOptions}
                disabled={!api.enabled}
                aria-label={t('assets.ark.group')}
              />
            ) : (
              <label className="flex flex-col gap-1">
                <span className="text-caption font-medium text-muted">{t('assets.ark.groupName')}</span>
                <Input
                  value={virtualGroupName}
                  onChange={(event) => setVirtualGroupName(event.target.value)}
                  placeholder={t('assets.ark.newVirtualGroup')}
                  disabled={!api.enabled}
                />
              </label>
            )}

            {api.groups.length > 0 ? (
              <ul className="flex flex-col gap-2">
                {api.groups.map((group) => (
                  <li key={group.id} className="flex items-center justify-between rounded-md border border-line bg-surface px-3 py-2">
                    <span className="text-ui text-fg">{group.name}</span>
                    <Tag tone={group.certified ? 'success' : 'warning'}>
                      {t(group.certified ? 'assets.ark.status.certified' : 'assets.ark.status.pending')}
                    </Tag>
                  </li>
                ))}
              </ul>
            ) : null}

            {!api.enabled ? <p className="text-caption text-faint">{t('assets.ark.gap')}</p> : null}
          </div>

          <div className="flex justify-end gap-2 px-4 pb-3">
            <Button variant="ghost" size="sm" onClick={onClose}>
              {t('assets.common.cancel')}
            </Button>
            <Button variant="default" size="sm" disabled={!canSubmit} onClick={submit}>
              {t('assets.ark.submit')}
            </Button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
