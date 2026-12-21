import { useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Textarea } from '@/shared/ui/textarea'
import { FieldRow } from '@/shared/ui/field-row'
import type { LogicalRevisionDraft } from '../../model/types'

/**
 * 逻辑模型修订发布弹窗。纯展示 + 回调；不直接发 IO，提交态与端口调用由 hook 注入。
 * 两个 JSON 字段在提交前本地 parse 校验，非法 JSON 只落错误态、不发请求。
 */

function LogicalRevisionDialogBody(props: {
  open: boolean
  modelId: string
  code: string
  submitting: boolean
  onSubmit: (input: LogicalRevisionDraft) => void
  onCancel: () => void
}) {
  const t = useT()
  const [spec, setSpec] = useState('{}')
  const [defaults, setDefaults] = useState('{}')
  const [error, setError] = useState<MessageKey | null>(null)

  if (!props.open) return null

  const handleConfirm = () => {
    try {
      JSON.parse(spec)
      JSON.parse(defaults)
    } catch {
      setError('admin.error.json')
      return
    }
    setError(null)
    props.onSubmit({
      capabilitySpecJson: spec.trim(),
      defaultOptionsJson: defaults.trim(),
    })
  }

  return (
    <ConfirmDialog
      open
      title={t('admin.logicalModel.dialog.publish')}
      description={props.code}
      confirmLabel={t('admin.common.save')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={handleConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex flex-col gap-3 px-4 pb-2">
        <FieldRow label={t('admin.logicalModel.field.spec')} htmlFor="logical-revision-spec">
          <Textarea
            id="logical-revision-spec"
            rows={6}
            value={spec}
            onChange={(event) => setSpec(event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('admin.logicalModel.field.defaults')} htmlFor="logical-revision-defaults">
          <Textarea
            id="logical-revision-defaults"
            rows={6}
            value={defaults}
            onChange={(event) => setDefaults(event.target.value)}
          />
        </FieldRow>
        {error !== null ? <p className="text-caption text-danger">{t(error)}</p> : null}
        {props.submitting ? (
          <p className="text-caption text-muted">{t('admin.dialog.submitting')}</p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}

export function LogicalRevisionDialog(props: {
  open: boolean
  modelId: string
  code: string
  submitting: boolean
  onSubmit: (input: LogicalRevisionDraft) => void
  onCancel: () => void
}) {
  if (!props.open) return null
  // 切换发布目标模型时重挂 body，避免上一模型的草稿残留。
  return <LogicalRevisionDialogBody key={props.modelId} {...props} />
}
