import { useRef, useState } from 'react'
import * as Dialog from '@radix-ui/react-dialog'
import { Upload } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Segmented } from '@/shared/ui/segmented'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Textarea } from '@/shared/ui/textarea'
import { cn } from '@/shared/ui/cn'
import type { SkillInstallSession } from '../hooks/use-skill-install'
import type { SkillLibraryCategory, SkillInstallMode } from '../model/types'

export interface SkillInstallModalProps {
  install: SkillInstallSession
  categories: SkillLibraryCategory[]
}

function installErrorText(t: ReturnType<typeof useT>, error: string): string {
  switch (error) {
    case 'zip_required':
      return t('skills.install.error.zipRequired')
    case 'name_required':
      return t('skills.install.error.nameRequired')
    case 'markdown_required':
      return t('skills.install.error.markdownRequired')
    case 'github_url_required':
      return t('skills.install.error.githubUrlRequired')
    case 'inspect_required':
      return t('skills.install.error.inspectRequired')
    case 'bundle_selection_required':
      return t('skills.install.error.selectionRequired')
    case 'bundle_empty':
      return t('skills.install.error.bundleEmpty')
    case 'bundle_item_invalid':
      return t('skills.install.error.bundleItemInvalid')
    default:
      return t('skills.install.error.failed', { reason: error })
  }
}

/** 安装技能弹窗：Markdown / 从空白创建 / 本地 ZIP 上传 / GitHub 四来源。 */
export function SkillInstallModal(props: SkillInstallModalProps) {
  const t = useT()
  const { install, categories } = props
  const {
    draft,
    unavailable,
    submitting,
    error,
    inspectError,
    zipPhase,
    zipCandidates,
    selectedZipPaths,
    bundleResult,
  } = install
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
  const busy = unavailable || submitting
  const singleCandidate = zipPhase === 'single' ? (zipCandidates[0] ?? null) : null
  const selectedValidCount = zipCandidates.filter(
    (item) => item.valid && selectedZipPaths.includes(item.path),
  ).length
  const zipReady =
    draft.mode !== 'zip' ||
    (draft.zipFile !== null &&
      ((zipPhase === 'single' && singleCandidate?.valid === true) ||
        (zipPhase === 'bundle' && (draft.splitZip ? selectedValidCount > 0 : zipCandidates.every((item) => item.valid)))))
  const submitDisabled = busy || !zipReady
  const alertText = error
    ? installErrorText(t, error)
    : inspectError === null || inspectError === 'inspect_failed'
      ? t('skills.install.error.inspectFailed')
      : t('skills.install.error.inspectFailedReason', { reason: inspectError })

  const pickFile = (fileList: FileList | null) => {
    const file = fileList?.[0] ?? null
    if (file !== null) install.patchDraft({ zipFile: file })
  }

  return (
    <Dialog.Root open={install.open} onOpenChange={(next) => (next ? undefined : install.closeModal())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal max-h-[calc(100vh-2rem)] w-[min(var(--modal-width-standard),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 overflow-y-auto rounded-2xl border border-line bg-elevated shadow-xl">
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
                    if (!busy) setDragOver(true)
                  }}
                  onDragLeave={() => setDragOver(false)}
                  onDrop={(event) => {
                    event.preventDefault()
                    setDragOver(false)
                    if (!busy) pickFile(event.dataTransfer.files)
                  }}
                  onClick={() => {
                    if (!busy) fileInputRef.current?.click()
                  }}
                  onKeyDown={(event) => {
                    if ((event.key === 'Enter' || event.key === ' ') && !busy) {
                      event.preventDefault()
                      fileInputRef.current?.click()
                    }
                  }}
                  className={cn(
                    'flex cursor-pointer flex-col items-center gap-2 rounded-lg border border-dashed border-line-strong bg-sunken px-4 py-8 transition-colors',
                    dragOver && 'border-accent bg-accent-soft',
                    busy && 'cursor-not-allowed opacity-60',
                  )}
                >
                  <input
                    ref={fileInputRef}
                    type="file"
                    accept=".zip,application/zip"
                    className="hidden"
                    disabled={busy}
                    onChange={(event) => {
                      pickFile(event.target.files)
                      event.target.value = ''
                    }}
                  />
                  <Upload className="size-6 text-faint" />
                  <p className="text-caption text-muted">
                    {draft.zipFile ? draft.zipFile.name : t('skills.install.zipHint')}
                  </p>
                  <Button variant="outline" size="sm" type="button" disabled={busy}>
                    {draft.zipFile ? t('skills.install.zipChange') : t('skills.install.zipPick')}
                  </Button>
                </div>

                {draft.zipFile !== null && zipPhase === 'inspecting' ? (
                  <p
                    role="status"
                    data-skill-install-inspect="inspecting"
                    className="text-caption text-muted"
                  >
                    {t('skills.install.inspect.inspecting')}
                  </p>
                ) : null}

                {singleCandidate !== null ? (
                  <div
                    data-skill-install-inspect="single"
                    className="flex flex-col gap-1 rounded-md border border-line bg-sunken px-3 py-2"
                  >
                    <p className="text-label text-fg">
                      {t('skills.install.bundle.singleFound', {
                        name: singleCandidate.name || singleCandidate.path,
                      })}
                    </p>
                    <p className="text-caption text-muted">
                      {t('skills.install.bundle.meta', {
                        files: singleCandidate.fileCount,
                        bytes: singleCandidate.totalBytes,
                      })}
                    </p>
                    {singleCandidate.valid ? null : (
                      <p role="alert" className="text-caption text-danger">
                        {singleCandidate.error
                          ? t('skills.install.bundle.invalidReason', {
                              reason: singleCandidate.error,
                            })
                          : t('skills.install.bundle.invalid')}
                      </p>
                    )}
                  </div>
                ) : null}

                {zipPhase === 'bundle' ? (
                  <fieldset
                    data-skill-install-inspect="bundle"
                    className="flex min-w-0 flex-col gap-2 rounded-md border border-line bg-sunken px-3 py-2"
                  >
                    <legend className="px-1 text-label text-muted">
                      {t(draft.splitZip ? 'skills.install.bundle.checklistTitle' : 'skills.install.bundle.collection', { count: zipCandidates.length })}
                    </legend>
                    <label className="flex items-center gap-2 text-label text-fg">
                      <Switch
                        size="sm"
                        data-skill-split-zip=""
                        checked={!!draft.splitZip}
                        disabled={busy || bundleResult !== null}
                        onCheckedChange={(splitZip) => install.patchDraft({ splitZip })}
                      />
                      {t('skills.install.bundle.split')}
                    </label>
                    <ul className="flex max-h-56 flex-col gap-1.5 overflow-y-auto">
                      {zipCandidates.map((item, index) => (
                        <li
                          key={`${item.path}-${index}`}
                          data-skill-bundle-item={item.path}
                          data-skill-bundle-valid={item.valid ? 'true' : 'false'}
                          className={cn(
                            'rounded-md border border-line px-2.5 py-1.5',
                            !item.valid && 'bg-sunken opacity-80',
                          )}
                        >
                          <label className="flex items-start gap-2">
                            <input
                              type="checkbox"
                              className="mt-0.5 size-4 shrink-0 accent-[var(--color-accent)]"
                              checked={item.valid && selectedZipPaths.includes(item.path)}
                              hidden={!draft.splitZip}
                              disabled={!draft.splitZip || busy || !item.valid || bundleResult !== null}
                              aria-label={item.name || item.path}
                              onChange={() => install.toggleZipPath(item.path)}
                            />
                            <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                              <span className="truncate text-label font-medium text-fg">
                                {item.name || item.path}
                              </span>
                              <span className="truncate text-caption text-faint">{item.path}</span>
                              <span className="text-caption text-muted">
                                {t('skills.install.bundle.meta', {
                                  files: item.fileCount,
                                  bytes: item.totalBytes,
                                })}
                              </span>
                              {item.valid ? null : (
                                <span className="text-caption text-danger">
                                  {item.error
                                    ? t('skills.install.bundle.invalidReason', {
                                        reason: item.error,
                                      })
                                    : t('skills.install.bundle.invalid')}
                                </span>
                              )}
                            </span>
                          </label>
                        </li>
                      ))}
                    </ul>
                    <p className="text-caption text-muted">
                      {draft.splitZip ? t('skills.install.bundle.selectedSummary', {
                        selected: selectedValidCount,
                        total: zipCandidates.length,
                      }) : t('skills.install.bundle.hint')}
                    </p>
                  </fieldset>
                ) : null}

                {zipPhase !== 'bundle' || draft.splitZip ? (
                  <div className="flex flex-col gap-1.5">
                    <label className="flex flex-col gap-1.5">
                      <span className="text-label text-muted">{t('skills.install.githubSubdir')}</span>
                      <Input
                        disabled={busy}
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
                ) : null}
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

            {bundleResult !== null ? (
              <section
                data-skill-install-results
                className="flex flex-col gap-1.5 rounded-md border border-line bg-sunken px-3 py-2"
              >
                <h3 className="text-label font-medium text-fg">{t('skills.install.result.title')}</h3>
                <p role="status" className="text-caption text-muted">
                  {t('skills.install.result.summary', {
                    succeeded: bundleResult.succeeded,
                    failed: bundleResult.failed,
                  })}
                </p>
                <ul className="flex flex-col gap-1">
                  {bundleResult.items.map((item, index) => (
                    <li
                      key={`${item.path}-${index}`}
                      data-skill-bundle-result={item.success ? 'success' : 'failure'}
                      className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5"
                    >
                      <span className="truncate text-label text-fg">
                        {item.name || item.path}
                      </span>
                      <span
                        className={cn(
                          'text-caption',
                          item.success ? 'text-success' : 'text-danger',
                        )}
                      >
                        {item.success
                          ? t('skills.install.result.success')
                          : t('skills.install.result.failure')}
                      </span>
                      {!item.success && item.error ? (
                        <span className="w-full text-caption text-danger">
                          {t('skills.install.result.reason', { reason: item.error })}
                        </span>
                      ) : null}
                    </li>
                  ))}
                </ul>
              </section>
            ) : null}

            {error || inspectError ? (
              <p role="alert" className="rounded-md bg-danger-soft px-3 py-2 text-caption text-danger">
                {alertText}
              </p>
            ) : null}

            {unavailable ? (
              <p className="rounded-md bg-warning-soft px-3 py-2 text-caption text-warning">
                {t('skills.install.unavailable')}
              </p>
            ) : null}
          </div>

          <div className="flex justify-end gap-2 px-4 pb-3">
            {bundleResult !== null ? (
              <Button variant="default" size="sm" onClick={install.closeModal}>
                {t('skills.install.done')}
              </Button>
            ) : (
              <>
                <Button
                  variant="ghost"
                  size="sm"
                  disabled={submitting}
                  onClick={install.closeModal}
                >
                  {t('skills.install.cancel')}
                </Button>
                <Button
                  variant="default"
                  size="sm"
                  disabled={submitDisabled}
                  onClick={() => void install.submit()}
                >
                  {t('skills.install.submit')}
                </Button>
              </>
            )}
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
