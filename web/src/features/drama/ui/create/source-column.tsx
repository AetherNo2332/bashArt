import { useT } from '@/i18n/react'
import { InputNumber } from '@/shared/ui/input-number'
import { Segmented } from '@/shared/ui/segmented'
import { Textarea } from '@/shared/ui/textarea'
import type { DraftIssue } from '../../model/draft.rules'
import type { DramaDraft } from '../../model/types'
import { FieldLabel, SectionCard } from './compose-controls'

interface SourceColumnProps {
  draft: DramaDraft
  issues: DraftIssue[]
  setDraft: (patch: Partial<DramaDraft>) => void
}

/** 左栏：原文格式 / 正文 / 分集方式 / 章节选择占位。 */
export function SourceColumn({ draft, issues, setDraft }: SourceColumnProps) {
  const t = useT()
  const hasIssue = (issue: DraftIssue) => issues.includes(issue)

  return (
    <aside className="flex flex-col gap-3">
      <SectionCard
        title={t('drama.create.column.source.title')}
        description={t('drama.create.column.source.subtitle')}
      >
        <FieldLabel>{t('drama.create.source.format.novel')}</FieldLabel>
        <Segmented
          className="w-full"
          options={[
            { value: 'novel', label: t('drama.create.source.format.novel') },
            { value: 'script', label: t('drama.create.source.format.script') },
            { value: 'storyboard', label: t('drama.create.source.format.storyboard') },
          ]}
          value={draft.sourceFormat}
          onValueChange={(value) => setDraft({ sourceFormat: value as DramaDraft['sourceFormat'] })}
        />
        <Textarea
          rows={8}
          placeholder={t('drama.create.source.textPlaceholder')}
          value={draft.sourceText}
          onChange={(event) => setDraft({ sourceText: event.target.value })}
        />
        {hasIssue('sourceEmpty') ? (
          <p className="text-caption text-danger">{t('drama.create.issue.sourceEmpty')}</p>
        ) : null}
        <FieldLabel>{t('drama.create.split.byChapter')}</FieldLabel>
        <Segmented
          className="w-full"
          options={[
            { value: 'byChapter', label: t('drama.create.split.byChapter') },
            { value: 'whole', label: t('drama.create.split.whole') },
          ]}
          value={draft.splitMode}
          onValueChange={(value) => setDraft({ splitMode: value as DramaDraft['splitMode'] })}
        />
        <div className="flex flex-col gap-1">
          <FieldLabel>{t('drama.create.split.chaptersPerEpisode')}</FieldLabel>
          <InputNumber
            min={1}
            max={12}
            disabled={draft.splitMode === 'whole'}
            value={draft.chaptersPerEpisode}
            onChange={(value) => setDraft({ chaptersPerEpisode: value ?? 1 })}
          />
        </div>
        <div className="flex flex-col gap-2 rounded-md border border-dashed border-line-subtle p-3">
          <FieldLabel>{t('drama.create.chapters.title')}</FieldLabel>
          <p className="text-caption text-muted">{t('drama.create.chapters.empty')}</p>
        </div>
      </SectionCard>
    </aside>
  )
}
