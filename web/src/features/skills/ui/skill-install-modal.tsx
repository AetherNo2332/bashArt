import * as Dialog from '@radix-ui/react-dialog'
import { Upload } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Segmented } from '@/shared/ui/segmented'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Textarea } from '@/shared/ui/textarea'
import type { SkillInstallSession } from '../hooks/use-skill-install'
import type { SkillLibraryCategory, SkillInstallMode } from '../model/types'

export interface SkillInstallModalProps {
  install: SkillInstallSession
  categories: SkillLibraryCategory[]
}

/** 安装技能弹窗：Markdown / ZIP / GitHub 三来源外壳；分类、可见性字段齐备，提交走端口占位。 */
export function SkillInstallModal(props: SkillInstallModalProps) {
  const t = useT()
  const { install, categories } = props
  const { draft, unavailable, submitting } = install

  if (!install.open) return null

  const modeOptions: { value: SkillInstallMode; label: string }[] = [
    { value: 'markdown', label: t('skills.install.mode.markdown') },
    { value: 'zip', label: t('skills.install.mode.zip') },
    { value: 'github', label: t('skills.install.mode.github') },
  ]

  const categoryOptions = categories.map((category) => ({ value: category.id, label: category.name }))
  const visibilityOptions = [
    { value: 'public', label: t('skills.install.visibility.public') },
    { value: 'private', label: t('skills.install.visibility.private') },
  ]

  return (
    <Dialog.Root open={install.open} onOpenChange={(next) => (next ? undefined : install.closeModal())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal w-[min(var(--modal-width-standard),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-2xl border border-line bg-elevated shadow-xl">
          <Dialog.Title className="px-4 pt-3 text-heading font-semibold text-fg">
            {t('skills.install.title')}
          </Dialog.Title>

          <div className="flex flex-col gap-3 px-4 py-3">
            <Segmented
              options={modeOptions}
              value={draft.mode}
              onValueChange={(value) => install.setMode(value)}
            />

            {draft.mode === 'markdown' ? (
              <label className="flex flex-col gap-1.5">
                <span className="text-label text-muted">{t('skills.install.markdownLabel')}</span>
                <Textarea
                  rows={8}
                  disabled={unavailable}
                  placeholder={t('skills.install.markdownPlaceholder')}
                  value={draft.markdown}
                  onChange={(event) => install.patchDraft({ markdown: event.target.value })}
                />
              </label>
            ) : null}

            {draft.mode === 'zip' ? (
              <div className="flex flex-col items-center gap-2 rounded-lg border border-dashed border-line-strong bg-sunken px-4 py-8">
                <Upload className="size-6 text-faint" />
                <p className="text-caption text-muted">{t('skills.install.zipHint')}</p>
                <Button variant="outline" size="sm" disabled={unavailable}>
                  {t('skills.install.mode.zip')}
                </Button>
              </div>
            ) : null}

            {draft.mode === 'github' ? (
              <div className="flex flex-col gap-3">
                <label className="flex flex-col gap-1.5">
                  <span className="text-label text-muted">{t('skills.install.githubUrl')}</span>
                  <Input
                    disabled={unavailable}
                    placeholder="https://github.com/owner/repo"
                    value={draft.githubUrl}
                    onChange={(event) => install.patchDraft({ githubUrl: event.target.value })}
                  />
                </label>
                <div className="grid grid-cols-2 gap-3">
                  <label className="flex flex-col gap-1.5">
                    <span className="text-label text-muted">{t('skills.install.githubRef')}</span>
                    <Input
                      disabled={unavailable}
                      value={draft.githubRef}
                      onChange={(event) => install.patchDraft({ githubRef: event.target.value })}
                    />
                  </label>
                  <label className="flex flex-col gap-1.5">
                    <span className="text-label text-muted">{t('skills.install.githubSubdir')}</span>
                    <Input
                      disabled={unavailable}
                      value={draft.githubSubdir}
                      onChange={(event) => install.patchDraft({ githubSubdir: event.target.value })}
                    />
                  </label>
                </div>
                <label className="flex items-center gap-2 text-ui text-fg">
                  <Switch
                    checked={draft.autoSync}
                    disabled={unavailable}
                    onCheckedChange={(checked) => install.patchDraft({ autoSync: checked })}
                  />
                  {t('skills.install.githubAutoSync')}
                </label>
              </div>
            ) : null}

            <div className="grid grid-cols-2 gap-3">
              <label className="flex flex-col gap-1.5">
                <span className="text-label text-muted">{t('skills.install.category')}</span>
                <Select
                  options={categoryOptions}
                  disabled={unavailable}
                  placeholder={t('skills.category.all')}
                  value={draft.categoryId ?? ''}
                  onValueChange={(value) => install.patchDraft({ categoryId: value || null })}
                />
              </label>
              <label className="flex flex-col gap-1.5">
                <span className="text-label text-muted">{t('skills.install.visibility')}</span>
                <Segmented
                  options={visibilityOptions}
                  value={draft.visibility}
                  onValueChange={(value) => install.patchDraft({ visibility: value as 'public' | 'private' })}
                />
              </label>
            </div>

            {unavailable ? (
              <p className="rounded-md bg-warning-soft px-3 py-2 text-caption text-warning">
                {t('skills.install.unavailable')}
              </p>
            ) : null}
          </div>

          <div className="flex justify-end gap-2 px-4 pb-3">
            <Button variant="ghost" size="sm" onClick={install.closeModal}>
              {t('skills.install.cancel')}
            </Button>
            <Button
              variant="default"
              size="sm"
              disabled={unavailable || submitting}
              onClick={() => void install.submit()}
            >
              {t('skills.install.submit')}
            </Button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
