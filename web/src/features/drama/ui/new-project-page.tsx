import { useT } from '@/i18n/react'
import { createUnavailableDramaPorts } from '../api/unavailable-ports'
import { useDramaDraft } from '../hooks/use-drama-draft'
import type { DramaPorts } from '../model/ports'
import { ComposePanel } from './create/compose-panel'

export interface NewProjectPageProps {
  ports?: DramaPorts
  onNavigate?: (to: string) => void
}

/** 新建短剧（`/projects/new`）：三栏表单 + 报价预估 + 审阅选择；未接入链路全部 disabled。 */
export function NewProjectPage({ ports: propPorts, onNavigate }: NewProjectPageProps) {
  const t = useT()
  const ports = propPorts ?? createUnavailableDramaPorts()
  const draft = useDramaDraft(ports)

  const onSubmit = () => {
    void draft.submit().then((result) => {
      if (result?.projectId) onNavigate?.(`/projects/${result.projectId}`)
    })
  }

  const onSaveDraft = () => {
    void draft.saveDraft()
  }

  return (
    <div className="flex h-full flex-col gap-4 p-4">
      <header className="flex flex-col gap-1">
        <h1 className="text-title font-semibold text-fg">{t('drama.create.title')}</h1>
        {draft.unavailable ? (
          <p className="text-caption text-faint">{t('drama.list.unavailable')}</p>
        ) : null}
      </header>

      <ComposePanel
        draft={draft.draft}
        issues={draft.issues}
        canCreate={draft.canCreate}
        quote={draft.quote}
        models={draft.models}
        unavailable={draft.unavailable}
        setDraft={draft.setDraft}
        setModel={draft.setModel}
        toggleChapter={draft.toggleChapter}
        onSubmit={onSubmit}
        onSaveDraft={onSaveDraft}
      />
    </div>
  )
}
