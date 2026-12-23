import * as Dialog from '@radix-ui/react-dialog'
import { Upload } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { Textarea } from '@/shared/ui/textarea'
import { validateArkAssetId } from '../model/format'
import type { AssetFormDraft, AssetItem, AssetKind } from '../model/types'
import { ASSET_KINDS } from '../model/types'
import { ASSET_LABEL_KEYS } from '../model/labels'

export interface AssetFormModalProps {
  open: boolean
  editing: AssetItem | null
  available: boolean
  /** 后端是否已有资源元数据写端点；当前 false → 保存恒 disabled 并显示缺口。 */
  editable: boolean
  categories: string[]
  onSubmit: (draft: AssetFormDraft) => void
  onCancel: () => void
}

/** 新建 / 编辑素材表单：类型、分类、标题、封面、标签、方舟 ID、来源、备注、正文 / 上传区 + 预览壳。 */
export function AssetFormModal(props: AssetFormModalProps) {
  const t = useT()
  const { open, editing, available, editable, categories, onSubmit, onCancel } = props

  const [kind, setKind] = useState<AssetKind>('image')
  const [category, setCategory] = useState('')
  const [name, setName] = useState('')
  const [tags, setTags] = useState('')
  const [arkAssetId, setArkAssetId] = useState('')
  const [source, setSource] = useState('')
  const [note, setNote] = useState('')
  const [body, setBody] = useState('')

  useEffect(() => {
    if (!open) return
    if (editing) {
      setKind(editing.kind)
      setCategory(editing.category)
      setName(editing.name)
      setTags(editing.tags.join(', '))
      setArkAssetId(editing.arkAssetId ?? '')
      setSource(editing.source)
      setNote(editing.note)
      setBody('')
    } else {
      setKind('image')
      setCategory('')
      setName('')
      setTags('')
      setArkAssetId('')
      setSource('')
      setNote('')
      setBody('')
    }
  }, [open, editing])

  const arkInvalid = arkAssetId.trim() !== '' && !validateArkAssetId(arkAssetId)
  const canSubmit = available && editable && name.trim() !== '' && !arkInvalid

  const submit = () => {
    if (!canSubmit) return
    const draft: AssetFormDraft = {
      kind,
      category,
      name: name.trim(),
      tags: tags.split(',').map((tag) => tag.trim()).filter(Boolean),
      arkAssetId: arkAssetId.trim() === '' ? null : arkAssetId.trim(),
      source,
      note,
      body,
    }
    onSubmit(draft)
  }

  const kindOptions = ASSET_KINDS.map((option) => ({
    value: option,
    label: t(ASSET_LABEL_KEYS.kind[option]),
  }))
  const categoryOptions = [
    { value: '', label: t('assets.form.category') },
    ...categories.map((cat) => ({ value: cat, label: cat })),
  ]

  return (
    <Dialog.Root open={open} onOpenChange={(next) => (next ? undefined : onCancel())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal w-[min(var(--modal-width-standard),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-2xl border border-line bg-elevated shadow-xl">
          <Dialog.Title className="px-4 pt-3 text-heading font-semibold text-fg">
            {editing ? t('assets.form.editTitle') : t('assets.form.newTitle')}
          </Dialog.Title>

          <div className="grid gap-4 px-4 py-4 md:grid-cols-[1fr_220px]">
            <div className="flex flex-col gap-3">
              <label className="flex flex-col gap-1">
                <span className="text-caption font-medium text-muted">{t('assets.form.kind')}</span>
                <Select value={kind} onValueChange={(value) => setKind(value as AssetKind)} options={kindOptions} />
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-caption font-medium text-muted">{t('assets.form.category')}</span>
                <Select value={category} onValueChange={setCategory} options={categoryOptions} disabled={!available} />
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-caption font-medium text-muted">{t('assets.form.title')}</span>
                <Input value={name} onChange={(event) => setName(event.target.value)} placeholder={t('assets.form.title')} />
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-caption font-medium text-muted">{t('assets.form.tags')}</span>
                <Input value={tags} onChange={(event) => setTags(event.target.value)} placeholder={t('assets.form.tags')} />
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-caption font-medium text-muted">{t('assets.form.arkAssetId')}</span>
                <Input
                  value={arkAssetId}
                  onChange={(event) => setArkAssetId(event.target.value)}
                  placeholder="asset-…"
                  aria-invalid={arkInvalid}
                />
                {arkInvalid ? <span className="text-caption text-danger">{t('assets.form.arkAssetIdInvalid')}</span> : null}
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-caption font-medium text-muted">{t('assets.form.source')}</span>
                <Input value={source} onChange={(event) => setSource(event.target.value)} placeholder={t('assets.form.source')} />
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-caption font-medium text-muted">{t('assets.form.note')}</span>
                <Textarea value={note} onChange={(event) => setNote(event.target.value)} rows={3} />
              </label>
              {kind === 'text' ? (
                <label className="flex flex-col gap-1">
                  <span className="text-caption font-medium text-muted">{t('assets.form.body')}</span>
                  <Textarea value={body} onChange={(event) => setBody(event.target.value)} rows={5} />
                </label>
              ) : null}
            </div>

            <div className="flex flex-col gap-3">
              <p className="text-label uppercase tracking-[var(--ls-caps)] text-muted">{t('assets.form.preview')}</p>
              <div className="flex h-40 flex-col items-center justify-center gap-2 rounded-lg border border-dashed border-line-strong bg-sunken p-3 text-center">
                <Upload className="size-6 text-faint" aria-hidden />
                <span className="text-caption text-muted">{t('assets.form.uploadArea')}</span>
              </div>
              <div className="flex flex-col gap-1">
                <span className="text-caption text-muted">{t('assets.form.progress', { progress: 0 })}</span>
                <div className="h-1.5 overflow-hidden rounded-full bg-control-surface">
                  <div className="h-full w-0 bg-accent" />
                </div>
              </div>
              {!available || !editable ? (
                <p className="text-caption text-muted">{t('assets.form.gap')}</p>
              ) : null}
            </div>
          </div>

          <div className="flex justify-end gap-2 px-4 pb-3">
            <Button variant="ghost" size="sm" onClick={onCancel}>
              {t('assets.form.cancel')}
            </Button>
            <Button variant="default" size="sm" disabled={!canSubmit} onClick={submit}>
              {t('assets.form.submit')}
            </Button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
