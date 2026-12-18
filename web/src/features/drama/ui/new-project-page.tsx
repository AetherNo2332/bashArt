import { useT } from '@/i18n/react'
import type {
  DramaModelCatalogPort,
  DramaProjectCommandPort,
  DramaQuotePort,
} from '../model/ports'
import { useDramaDraft } from '../hooks/use-drama-draft'
import { ComposePanel } from './create/compose-panel'

export interface NewProjectPageProps {
  /** 模型目录轴；缺省时模型候选为空、模型选择禁用。 */
  modelCatalog?: DramaModelCatalogPort
  /** 报价轴；缺省时报价为未知占位。 */
  quote?: DramaQuotePort
  /** 项目命令轴；缺省时提交 / 存草稿返回 unavailable。 */
  projectCommand?: DramaProjectCommandPort
  onNavigate?: (to: string) => void
}

/** 新建短剧（`/projects/new`）：三栏表单 + 报价预估 + 审阅选择；未接入链路全部 disabled。 */
export function NewProjectPage({
  modelCatalog,
  quote,
  projectCommand,
  onNavigate,
}: NewProjectPageProps) {
  const t = useT()
  const draft = useDramaDraft(modelCatalog, quote, projectCommand)

  const onSubmit = () => {
    void draft.submit().then((result) => {
      if (result.ok) onNavigate?.(`/projects/${result.projectId}`)
    })
  }

  const onSaveDraft = () => {
    void draft.saveDraft()
  }

  return (
    <div className="flex h-full flex-col gap-4 p-4">
      <header className="flex flex-col gap-1">
        <h1 className="text-title font-semibold text-fg">{t('drama.create.title')}</h1>
        {!draft.commandAvailable ? (
          <p className="text-caption text-muted">{t('drama.list.unavailable')}</p>
        ) : null}
      </header>

      <ComposePanel
        draft={draft.draft}
        issues={draft.issues}
        canCreate={draft.canCreate}
        quote={draft.quote}
        models={draft.models}
        unavailable={!draft.commandAvailable}
        modelsAvailable={draft.modelsAvailable}
        setDraft={draft.setDraft}
        setModel={draft.setModel}
        toggleChapter={draft.toggleChapter}
        onSubmit={onSubmit}
        onSaveDraft={onSaveDraft}
      />
    </div>
  )
}
