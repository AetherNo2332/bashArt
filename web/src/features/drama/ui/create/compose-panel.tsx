import type { DraftIssue } from '../../model/rules'
import type { DramaDraft, DramaQuote, ModelOption } from '../../model/types'
import { MaterialColumn } from './material-column'
import { SettingsColumn } from './settings-column'
import { SourceColumn } from './source-column'

interface ComposePanelProps {
  draft: DramaDraft
  issues: DraftIssue[]
  canCreate: boolean
  quote: DramaQuote
  models: ModelOption[]
  unavailable: boolean
  modelsAvailable: boolean
  setDraft: (patch: Partial<DramaDraft>) => void
  setModel: (id: string | null) => void
  toggleChapter: (chapterId: string) => void
  onSubmit: () => void
  onSaveDraft: () => void
}

/** 新建项目三栏编排：原文与选章 / 素材与分集 / 制作配置 + 报价预估 + 审阅选择。 */
export function ComposePanel({
  draft,
  issues,
  canCreate,
  quote,
  models,
  unavailable,
  modelsAvailable,
  setDraft,
  setModel,
  onSubmit,
  onSaveDraft,
}: ComposePanelProps) {
  return (
    <div className="grid min-h-0 flex-1 gap-4 overflow-y-auto xl:grid-cols-[280px_minmax(0,1fr)_300px]">
      <SourceColumn draft={draft} issues={issues} setDraft={setDraft} />
      <MaterialColumn draft={draft} unavailable={unavailable} setDraft={setDraft} />
      <SettingsColumn
        draft={draft}
        issues={issues}
        canCreate={canCreate}
        quote={quote}
        models={models}
        unavailable={unavailable}
        modelsAvailable={modelsAvailable}
        setDraft={setDraft}
        setModel={setModel}
        onSubmit={onSubmit}
        onSaveDraft={onSaveDraft}
      />
    </div>
  )
}
