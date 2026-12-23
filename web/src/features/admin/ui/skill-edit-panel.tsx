import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { EmptyState } from '@/shared/ui/empty-state'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Textarea } from '@/shared/ui/textarea'
import { useSkillEdit } from '../hooks/use-skill-edit'
import { StatusBadge } from './controls/status-badge'
import type { AdminPorts } from '../model/ports'

/**
 * 后台「技能编辑」面板：编辑元数据（CAS expectedRevision）与包文件（CAS baseVersionId）。
 */
export function SkillEditPanel(props: {
  skillId: string
  ports: AdminPorts
  onNavigate?: (to: string) => void
}) {
  const t = useT()
  const edit = useSkillEdit(props.ports, props.skillId, () => {
    props.onNavigate?.('/admin/skills')
  })

  const activeFile = edit.files[edit.activeFileIndex] ?? null

  if (edit.loading) {
    return <p className="text-caption text-muted">{t('admin.common.loading')}</p>
  }

  if (edit.loadFailed || edit.detail === null) {
    return (
      <div className="flex flex-col gap-3">
        <Notice tone="danger">{t('admin.skillEdit.loadFailed')}</Notice>
        <div className="flex items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => props.onNavigate?.('/admin/skills')}>
            {t('admin.skillEdit.action.back')}
          </Button>
          <Button variant="ghost" size="sm" onClick={() => void edit.load()}>
            {t('admin.skills.action.refresh')}
          </Button>
        </div>
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="ghost" size="sm" onClick={() => props.onNavigate?.('/admin/skills')}>
            {t('admin.skillEdit.action.back')}
          </Button>
          <StatusBadge status={edit.detail.status} />
          <span className="font-mono text-caption text-muted">
            {edit.detail.id} · v{edit.detail.revision}
          </span>
        </div>
        <div className="flex items-center gap-2">
          <Button variant="ghost" size="sm" onClick={() => void edit.load()}>
            {t('admin.skills.action.refresh')}
          </Button>
          <Button
            variant="danger"
            size="sm"
            disabled={edit.deleting}
            onClick={() => edit.setConfirmDeleteOpen(true)}
          >
            {t('admin.common.delete')}
          </Button>
        </div>
      </div>

      {edit.notice ? (
        <Notice tone={edit.notice.tone}>
          {t(edit.notice.messageKey)}
          {edit.notice.detail ? ` · ${edit.notice.detail}` : ''}
        </Notice>
      ) : null}

      <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <h2 className="text-ui font-semibold text-fg">{t('admin.skillEdit.section.metadata')}</h2>
        <div className="grid gap-3 sm:grid-cols-2">
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.field.name')}</span>
            <Input
              value={edit.name}
              aria-label={t('admin.field.name')}
              disabled={edit.savingMeta}
              onChange={(event) => edit.setName(event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.skillEdit.field.categoryId')}</span>
            <Input
              value={edit.categoryId}
              aria-label={t('admin.skillEdit.field.categoryId')}
              disabled={edit.savingMeta}
              onChange={(event) => edit.setCategoryId(event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1 sm:col-span-2">
            <span className="text-caption text-muted">{t('admin.field.summary')}</span>
            <Textarea
              rows={2}
              value={edit.summary}
              aria-label={t('admin.field.summary')}
              disabled={edit.savingMeta}
              onChange={(event) => edit.setSummary(event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1 sm:col-span-2">
            <span className="text-caption text-muted">{t('admin.skillEdit.field.tags')}</span>
            <Input
              value={edit.tagsText}
              placeholder={t('admin.skillEdit.field.tagsPlaceholder')}
              aria-label={t('admin.skillEdit.field.tags')}
              disabled={edit.savingMeta}
              onChange={(event) => edit.setTagsText(event.target.value)}
            />
          </label>
        </div>
        <div className="flex justify-end">
          <Button
            variant="default"
            size="sm"
            disabled={edit.savingMeta}
            onClick={() => void edit.saveMetadata()}
          >
            {t('admin.skillEdit.action.saveMetadata')}
          </Button>
        </div>
      </section>

      <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-ui font-semibold text-fg">{t('admin.skillEdit.section.files')}</h2>
            <p className="font-mono text-caption text-muted">
              {t('admin.skillEdit.field.baseVersion')}: {edit.baseVersionId || '—'}
            </p>
          </div>
          <Button variant="outline" size="sm" onClick={edit.addFile}>
            {t('admin.skillEdit.action.addFile')}
          </Button>
        </div>

        <div className="grid gap-3 sm:grid-cols-2">
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.skillEdit.field.versionLabel')}</span>
            <Input
              value={edit.versionLabel}
              aria-label={t('admin.skillEdit.field.versionLabel')}
              disabled={edit.savingFiles}
              onChange={(event) => edit.setVersionLabel(event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.skillEdit.field.changeSummary')}</span>
            <Input
              value={edit.filesSummary}
              aria-label={t('admin.skillEdit.field.changeSummary')}
              disabled={edit.savingFiles}
              onChange={(event) => edit.setFilesSummary(event.target.value)}
            />
          </label>
        </div>

        {edit.files.length === 0 ? (
          <EmptyState
            title={t('admin.common.emptyTitle')}
            description={t('admin.skillEdit.filesEmpty')}
          />
        ) : (
          <div className="grid gap-3 lg:grid-cols-[240px_1fr]">
            <div className="flex flex-col gap-1 rounded-md border border-line bg-raised p-2">
              {edit.files.map((file, index) => (
                <div
                  key={`${index}:${file.path}`}
                  className="flex items-center justify-between gap-1"
                >
                  <button
                    type="button"
                    onClick={() => edit.setActiveFileIndex(index)}
                    className={`min-w-0 flex-1 truncate rounded px-2 py-1.5 text-left font-mono text-caption ${
                      index === edit.activeFileIndex
                        ? 'bg-control-selected-bg text-fg'
                        : 'text-muted hover:bg-surface hover:text-fg'
                    }`}
                  >
                    {file.path || t('admin.skillEdit.field.untitledFile')}
                  </button>
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={edit.savingFiles}
                    onClick={() => edit.removeFile(index)}
                  >
                    {t('admin.common.delete')}
                  </Button>
                </div>
              ))}
            </div>

            {activeFile ? (
              <div className="flex flex-col gap-2">
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-muted">{t('admin.skillEdit.field.filePath')}</span>
                  <Input
                    value={activeFile.path}
                    aria-label={t('admin.skillEdit.field.filePath')}
                    disabled={edit.savingFiles}
                    onChange={(event) =>
                      edit.updateFile(edit.activeFileIndex, { path: event.target.value })
                    }
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-muted">{t('admin.skillEdit.field.fileContent')}</span>
                  <Textarea
                    rows={12}
                    value={activeFile.content}
                    aria-label={t('admin.skillEdit.field.fileContent')}
                    disabled={edit.savingFiles}
                    className="font-mono"
                    onChange={(event) =>
                      edit.updateFile(edit.activeFileIndex, { content: event.target.value })
                    }
                  />
                </label>
              </div>
            ) : null}
          </div>
        )}

        <div className="flex justify-end">
          <Button
            variant="default"
            size="sm"
            disabled={edit.savingFiles}
            onClick={() => void edit.saveFiles()}
          >
            {t('admin.skillEdit.action.saveFiles')}
          </Button>
        </div>
      </section>

      <ConfirmDialog
        open={edit.confirmDeleteOpen}
        title={t('admin.skills.confirm.deleteTitle')}
        description={t('admin.skills.confirm.deleteBody', { name: edit.detail.name })}
        confirmLabel={t('admin.common.delete')}
        cancelLabel={t('admin.common.cancel')}
        danger
        onConfirm={() => void edit.confirmDelete()}
        onCancel={() => edit.setConfirmDeleteOpen(false)}
      />
    </div>
  )
}
