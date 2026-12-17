import { Image as ImageIcon } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Textarea } from '@/shared/ui/textarea'
import type { DramaDraft } from '../../model/types'
import { FieldLabel, OptionCard, SectionCard } from './compose-controls'

interface MaterialColumnProps {
  draft: DramaDraft
  unavailable: boolean
  setDraft: (patch: Partial<DramaDraft>) => void
}

/** 中栏：参考素材 / 分镜规则 / 审阅方式选择。 */
export function MaterialColumn({ draft, unavailable, setDraft }: MaterialColumnProps) {
  const t = useT()

  return (
    <main className="flex flex-col gap-3">
      <SectionCard
        title={t('drama.create.column.material.title')}
        description={t('drama.create.column.material.subtitle')}
      >
        <div className="flex flex-col gap-1">
          <FieldLabel>{t('drama.create.material.referenceImages')}</FieldLabel>
          <div className="flex flex-col items-center gap-2 rounded-md border border-dashed border-line-subtle bg-sunken px-3 py-6 text-center">
            <ImageIcon className="text-faint" />
            <p className="text-caption text-faint">{t('drama.create.material.referenceImagesHint')}</p>
          </div>
        </div>
        <div className="flex flex-col gap-1">
          <FieldLabel>{t('drama.create.material.storyboardRules')}</FieldLabel>
          <Textarea
            rows={4}
            placeholder={t('drama.create.material.storyboardRulesPlaceholder')}
            value=""
            disabled
          />
        </div>
        <div className="flex flex-col gap-1">
          <FieldLabel>{t('drama.create.material.review')}</FieldLabel>
          <div className="grid gap-2 sm:grid-cols-3">
            <OptionCard
              selected={draft.reviewMode === 'sample'}
              disabled={unavailable}
              label={t('drama.create.review.sample')}
              onClick={() => setDraft({ reviewMode: 'sample' })}
            />
            <OptionCard
              selected={draft.reviewMode === 'promptPerEpisode'}
              disabled={unavailable}
              label={t('drama.create.review.promptPerEpisode')}
              onClick={() => setDraft({ reviewMode: 'promptPerEpisode' })}
            />
            <OptionCard
              selected={draft.reviewMode === 'automatic'}
              disabled={unavailable}
              label={t('drama.create.review.automatic')}
              onClick={() => setDraft({ reviewMode: 'automatic' })}
            />
          </div>
        </div>
      </SectionCard>
    </main>
  )
}
