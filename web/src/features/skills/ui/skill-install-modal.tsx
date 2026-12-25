import { useRef, useState } from 'react'
import * as Dialog from '@radix-ui/react-dialog'
import { Upload } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Segmented } from '@/shared/ui/segmented'
import { Select } from '@/shared/ui/select'
import { Textarea } from '@/shared/ui/textarea'
import { cn } from '@/shared/ui/cn'
import type { SkillInstallSession } from '../hooks/use-skill-install'
import type { SkillLibraryCategory, SkillInstallMode } from '../model/types'

export interface SkillInstallModalProps {
  install: SkillInstallSession
  categories: SkillLibraryCategory[]
}

/** 安装技能弹窗：Markdown / 从空白创建 / 本地 ZIP 上传 / GitHub 四来源。 */
export function SkillInstallModal(props: SkillInstallModalProps) {
  const t = useT()
  const { install, categories } = props
  const { draft, unavailable, submitting, error } = install
  const fileInputRef = useRef<HTMLInputElement>(null)
  const [dragOver, setDragOver] = useState(false)

  if (!install.open) return null

  const modeOptions: { value: SkillInstallMode; label: string }[] = [
    { value: 'markdown', label: t('skills.install.mode.markdown') },
    { value: 'blank', label: t('skills.install.mode.blank') },
    { value: 'zip', label: t('skills.install.mode.zip') },
    { value: 'github', label: t('skills.install.mode.github') },
  ]

  const categoryOptions = categories.map((category) => ({ value: category.id, label: category.name }))

  const pickFile = (fileList: FileList | null) => {
    const file = fileList?.[0] ?? null
    if (file !== null) install.patchDraft({ zipFile: file })
  }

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
              <div className="flex flex-col gap-2">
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
              </div>
            ) : null}

            {draft.mode === 'blank' ? (
              <div className="flex flex-col gap-3">
                <label className="flex flex-col gap-1.5">
                  <span className="text-label text-muted">{t('skills.editor.name')}</span>
                  <Input
                    disabled={unavailable}
                    value={draft.name}
                    onChange={(event) => install.patchDraft({ name: event.target.value })}
                  />
                </label>
                <label className="flex flex-col gap-1.5">
                  <span className="text-label text-muted">{t('skills.editor.summary')}</span>
                  <Textarea
                    rows={3}
                    disabled={unavailable}
                    value={draft.summary}
                    onChange={(event) => install.patchDraft({ summary: event.target.value })}
                  />
                </label>
              </div>
            ) : null}

            {draft.mode === 'zip' ? (
              <div className="flex flex-col gap-3">
                <div
                  role="button"
                  tabIndex={0}
                  onDragOver={(event) => {
                    event.preventDefault()
                    if (!unavailable) setDragOver(true)
                  }}
                  onDragLeave={() => setDragOver(false)}
                  onDrop={(event) => {
                    event.preventDefault()
                    setDragOver(false)
                    if (!unavailable) pickFile(event.dataTransfer.files)
                  }}
                  onClick={() => {
                    if (!unavailable) fileInputRef.current?.click()
                  }}
                  onKeyDown={(event) => {
                    if ((event.key === 'Enter' || event.key === ' ') && !unavailable) {
                      event.preventDefault()
                      fileInputRef.current?.click()
                    }
                  }}
                  className={cn(
                    'flex cursor-pointer flex-col items-center gap-2 rounded-lg border border-dashed border-line-strong bg-sunken px-4 py-8 transition-colors',
                    dragOver && 'border-accent bg-accent-soft',
                    unavailable && 'cursor-not-allowed opacity-60',
                  )}
                >
                  <input
                    ref={fileInputRef}
                    type="file"
                    accept=".zip,application/zip"
                    className="hidden"
                    disabled={unavailable}
                    onChange={(event) => {
                      pickFile(event.target.files)
                      event.target.value = ''
                    }}
                  />
                  <Upload className="size-6 text-faint" />
                  <p className="text-caption text-muted">
                    {draft.zipFile ? draft.zipFile.name : t('skills.install.zipHint')}
                  </p>
                  <Button variant="outline" size="sm" type="button" disabled={unavailable}>
                    {draft.zipFile ? t('skills.install.zipChange') : t('skills.install.zipPick')}
                  </Button>
                </div>
                <div className="flex flex-col gap-1.5">
                  <label className="flex flex-col gap-1.5">
                    <span className="text-label text-muted">{t('skills.install.githubSubdir')}</span>
                    <Input
                      disabled={unavailable}
                      placeholder="skills/example"
                      aria-describedby="skill-install-zip-subdir-hint"
                      value={draft.zipSubdir}
                      onChange={(event) => install.patchDraft({ zipSubdir: event.target.value })}
                    />
                  </label>
                  <p
                    id="skill-install-zip-subdir-hint"
                    className="text-caption leading-[var(--lh-body)] text-muted"
                  >
                    {t('skills.install.zipSubdirHint')}
                  </p>
                </div>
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
              </div>
            ) : null}

            {categoryOptions.length > 0 ? (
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
            ) : null}

            {error ? (
              <p role="alert" className="rounded-md bg-danger-soft px-3 py-2 text-caption text-danger">
                {error === 'zip_required'
                  ? t('skills.install.error.zipRequired')
                  : error === 'name_required'
                    ? t('skills.install.error.nameRequired')
                    : error === 'markdown_required'
                      ? t('skills.install.error.markdownRequired')
                      : error === 'github_url_required'
                        ? t('skills.install.error.githubUrlRequired')
                        : t('skills.install.error.failed', { reason: error })}
              </p>
            ) : null}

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
