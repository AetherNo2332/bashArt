import * as Dialog from '@radix-ui/react-dialog'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Textarea } from '@/shared/ui/textarea'
import { normalizeManifestFields } from '../model/manifest'
import type { PluginItem, PluginManifestField } from '../model/types'

export interface PluginSettingsModalProps {
  plugin: PluginItem | null
  values: Record<string, string | boolean | number>
  saving: boolean
  unavailable: boolean
  onPatch: (key: string, value: string | boolean | number) => void
  onSave: () => void
  onClose: () => void
}

function FieldControl(props: {
  field: PluginManifestField
  value: string | boolean | number
  disabled: boolean
  onPatch: (value: string | boolean | number) => void
}) {
  const { field, value, disabled, onPatch } = props

  switch (field.kind) {
    case 'switch':
      return (
        <Switch checked={Boolean(value)} disabled={disabled} onCheckedChange={onPatch} />
      )
    case 'select':
      return (
        <Select
          options={field.options}
          disabled={disabled}
          value={String(value)}
          onValueChange={onPatch}
        />
      )
    case 'number':
      return (
        <InputNumber
          disabled={disabled}
          value={typeof value === 'number' ? value : Number(value) || 0}
          onChange={(next) => onPatch(next ?? 0)}
        />
      )
    case 'textarea':
      return (
        <Textarea
          rows={4}
          disabled={disabled}
          placeholder={field.placeholder}
          value={String(value)}
          onChange={(event) => onPatch(event.target.value)}
        />
      )
    default:
      return (
        <Input
          disabled={disabled}
          type={field.kind === 'url' ? 'url' : 'text'}
          placeholder={field.placeholder}
          value={String(value)}
          onChange={(event) => onPatch(event.target.value)}
        />
      )
  }
}

/** 插件设置弹窗：按 manifest 声明字段动态渲染控件；端口缺失时空态与保存 disabled。 */
export function PluginSettingsModal(props: PluginSettingsModalProps) {
  const t = useT()
  const { plugin, values, saving, unavailable, onPatch, onSave, onClose } = props

  if (plugin === null) return null
  const fields = normalizeManifestFields(plugin.manifestFields)

  return (
    <Dialog.Root open onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal w-[min(var(--modal-width-standard),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-2xl border border-line bg-elevated shadow-xl">
          <Dialog.Title className="px-4 pt-3 text-heading font-semibold text-fg">
            {t('skills.plugins.settings.title')}
          </Dialog.Title>

          <div className="flex max-h-[60vh] flex-col gap-3 overflow-y-auto px-4 py-3">
            {fields.length === 0 ? (
              <p className="text-caption text-faint">{t('skills.plugins.settings.unavailable')}</p>
            ) : (
              fields.map((field) => (
                <label key={field.key} className="flex flex-col gap-1.5">
                  <span className="text-label text-muted">
                    {field.label}
                    {field.required ? ' *' : ''}
                  </span>
                  <FieldControl
                    field={field}
                    value={values[field.key] ?? field.defaultValue ?? ''}
                    disabled={unavailable}
                    onPatch={(next) => onPatch(field.key, next)}
                  />
                  {field.help ? <span className="text-caption text-faint">{field.help}</span> : null}
                </label>
              ))
            )}

            {unavailable ? (
              <p className="rounded-md bg-warning-soft px-3 py-2 text-caption text-warning">
                {t('skills.plugins.settings.unavailable')}
              </p>
            ) : null}
          </div>

          <div className="flex justify-end gap-2 px-4 pb-3">
            <Button variant="ghost" size="sm" onClick={onClose}>
              {t('skills.plugins.settings.cancel')}
            </Button>
            <Button variant="default" size="sm" disabled={unavailable || saving} onClick={() => void onSave()}>
              {t('skills.plugins.settings.save')}
            </Button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
