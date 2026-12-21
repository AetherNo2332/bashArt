import { useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Textarea } from '@/shared/ui/textarea'
import { FieldRow } from '@/shared/ui/field-row'
import type { AdminRow, LogicalModelDraft } from '../../model/types'

/**
 * 逻辑模型编辑器弹窗（新建 / 编辑共用）。纯展示 + 回调；不直接发 IO，提交态与端口调用由 hook 注入。
 *
 * 行投影（AdminRow）只含 id/name/code/capability/status/revision/time，不含
 * icon / description / sortOrder / pricePolicy / billingMode。编辑态这些字段无法回填，
 * 沿用默认值；后端 UpdateModel 按传入值覆盖，因此编辑会把它们重置为默认——
 * 该限制在当前行投影下如实接受，待投影扩展后再回填真实值。
 */

const CAPABILITIES = ['text', 'image', 'video', 'audio'] as const
type Capability = (typeof CAPABILITIES)[number]
const CAPABILITY_OPTIONS = CAPABILITIES.map((value) => ({ value, label: value }))

function rowString(row: AdminRow | null, key: string): string {
  const value = row?.[key]
  return typeof value === 'string' ? value : ''
}

function initialCapability(row: AdminRow | null): Capability {
  const value = rowString(row, 'capability')
  return CAPABILITIES.includes(value as Capability) ? (value as Capability) : 'text'
}

function LogicalModelDialogBody(props: {
  open: boolean
  initial: AdminRow | null
  submitting: boolean
  onSubmit: (input: LogicalModelDraft) => void
  onCancel: () => void
}) {
  const t = useT()
  const editing = props.initial !== null
  const [code, setCode] = useState(() => rowString(props.initial, 'code'))
  const [name, setName] = useState(() => rowString(props.initial, 'name'))
  const [icon, setIcon] = useState('')
  const [description, setDescription] = useState('')
  const [capability, setCapability] = useState<Capability>(() => initialCapability(props.initial))
  const [enabled, setEnabled] = useState(() => props.initial?.status === 'enabled')
  const [sortOrder, setSortOrder] = useState(0)
  const [pricePolicy, setPricePolicy] = useState('')
  const [billingMode, setBillingMode] = useState('')
  const [error, setError] = useState<MessageKey | null>(null)

  if (!props.open) return null

  const handleConfirm = () => {
    if (code.trim() === '' || name.trim() === '') {
      setError('admin.error.empty')
      return
    }
    // 防御性校验：capability 来自固定选项下拉，正常路径不会落到这里；
    // 复用通用必填/无效文案（H 面未提供专用 key）。
    if (!CAPABILITIES.includes(capability)) {
      setError('admin.error.empty')
      return
    }
    setError(null)
    props.onSubmit({
      code: code.trim(),
      name: name.trim(),
      icon: icon.trim(),
      description: description.trim(),
      capability,
      enabled,
      sortOrder,
      pricePolicy: pricePolicy.trim(),
      billingMode: billingMode.trim(),
    })
  }

  return (
    <ConfirmDialog
      open
      title={t(editing ? 'admin.logicalModel.dialog.edit' : 'admin.logicalModel.dialog.create')}
      confirmLabel={t('admin.common.save')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={handleConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex max-h-[70vh] flex-col gap-3 overflow-y-auto px-4 pb-2">
        <div className="grid grid-cols-2 gap-3">
          <FieldRow label={t('admin.logicalModel.field.code')} htmlFor="logical-model-code">
            <Input
              id="logical-model-code"
              value={code}
              onChange={(event) => setCode(event.target.value)}
            />
          </FieldRow>
          <FieldRow label={t('admin.logicalModel.field.name')} htmlFor="logical-model-name">
            <Input
              id="logical-model-name"
              value={name}
              onChange={(event) => setName(event.target.value)}
            />
          </FieldRow>
        </div>
        <div className="grid grid-cols-2 gap-3">
          <FieldRow label={t('admin.logicalModel.field.capability')} htmlFor="logical-model-capability">
            <Select
              value={capability}
              options={CAPABILITY_OPTIONS}
              onValueChange={(next) => setCapability(next as Capability)}
              aria-label={t('admin.logicalModel.field.capability')}
            />
          </FieldRow>
          <FieldRow label={t('admin.logicalModel.field.icon')} htmlFor="logical-model-icon">
            <Input
              id="logical-model-icon"
              value={icon}
              onChange={(event) => setIcon(event.target.value)}
            />
          </FieldRow>
        </div>
        <FieldRow label={t('admin.logicalModel.field.description')} htmlFor="logical-model-description">
          <Textarea
            id="logical-model-description"
            rows={2}
            value={description}
            onChange={(event) => setDescription(event.target.value)}
          />
        </FieldRow>
        <div className="grid grid-cols-3 gap-3">
          <FieldRow label={t('admin.logicalModel.field.sortOrder')}>
            <InputNumber value={sortOrder} min={0} onChange={(next) => setSortOrder(next ?? 0)} />
          </FieldRow>
          <FieldRow label={t('admin.logicalModel.field.pricePolicy')} htmlFor="logical-model-price-policy">
            <Input
              id="logical-model-price-policy"
              value={pricePolicy}
              onChange={(event) => setPricePolicy(event.target.value)}
            />
          </FieldRow>
          <FieldRow label={t('admin.logicalModel.field.billingMode')} htmlFor="logical-model-billing-mode">
            <Input
              id="logical-model-billing-mode"
              value={billingMode}
              onChange={(event) => setBillingMode(event.target.value)}
            />
          </FieldRow>
        </div>
        <FieldRow label={t('admin.logicalModel.field.enabled')}>
          <div className="flex h-9 items-center">
            <Switch checked={enabled} onCheckedChange={setEnabled} />
          </div>
        </FieldRow>
        {error !== null ? <p className="text-caption text-danger">{t(error)}</p> : null}
        {props.submitting ? (
          <p className="text-caption text-muted">{t('admin.dialog.submitting')}</p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}

export function LogicalModelDialog(props: {
  open: boolean
  initial: AdminRow | null
  submitting: boolean
  onSubmit: (input: LogicalModelDraft) => void
  onCancel: () => void
}) {
  if (!props.open) return null
  // 打开 / 切换编辑行都重挂 body，按当前 initial 重新初始化草稿字段。
  const draftKey =
    props.initial === null ? 'create' : `edit:${String(props.initial.id ?? props.initial.code ?? '')}`
  return <LogicalModelDialogBody key={draftKey} {...props} />
}
