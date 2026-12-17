import { AtSign } from 'lucide-react'
import { useMemo, useState } from 'react'
import type { MessageKey } from '@/i18n/index'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Popover } from '@/shared/ui/popover'
import { Segmented } from '@/shared/ui/segmented'
import { Textarea } from '@/shared/ui/textarea'
import { mentionMatches, promptRemaining } from '../model/rules'
import type {
  WorkbenchKind,
  WorkbenchPromptPreset,
  WorkbenchSlotRef,
} from '../model/types'

const IMAGE_TABS = ['background', 'light', 'composition', 'style'] as const
const VIDEO_TABS = ['camera', 'rhythm', 'light', 'atmosphere'] as const

type PhraseTab = (typeof IMAGE_TABS)[number] | (typeof VIDEO_TABS)[number]

const TAB_KEYS: Record<PhraseTab, MessageKey> = {
  background: 'workbench.prompt.phraseTab.background',
  light: 'workbench.prompt.phraseTab.light',
  composition: 'workbench.prompt.phraseTab.composition',
  style: 'workbench.prompt.phraseTab.style',
  camera: 'workbench.prompt.phraseTab.camera',
  rhythm: 'workbench.prompt.phraseTab.rhythm',
  atmosphere: 'workbench.prompt.phraseTab.atmosphere',
}

interface PromptSectionProps {
  kind: WorkbenchKind
  prompt: string
  presets: WorkbenchPromptPreset[]
  mentionRefs: WorkbenchSlotRef[]
  onPrompt: (text: string) => void
  onApplyPreset: (preset: WorkbenchPromptPreset) => void
  onPickMention: (ref: WorkbenchSlotRef) => void
}

/** 画面描述：词组 tabs + 预设 chips + @ 引用素材候选浮层。 */
export function PromptSection({
  kind,
  prompt,
  presets,
  mentionRefs,
  onPrompt,
  onApplyPreset,
  onPickMention,
}: PromptSectionProps) {
  const t = useT()
  const tabs = kind === 'image' ? IMAGE_TABS : VIDEO_TABS
  const [activeTab, setActiveTab] = useState<PhraseTab>(tabs[0])

  const filteredPresets = useMemo(
    () => presets.filter((preset) => preset.category === activeTab),
    [presets, activeTab],
  )
  const candidates = useMemo(() => mentionMatches('', mentionRefs), [mentionRefs])
  const remaining = promptRemaining(kind, prompt)

  return (
    <section className="flex flex-col gap-2">
      <div className="flex items-center justify-between">
        <span className="text-label uppercase tracking-[var(--ls-caps)] text-faint">
          {t('workbench.prompt.label')}
        </span>
        <span className="text-caption text-faint">
          {t('workbench.prompt.remaining', { count: remaining })}
        </span>
      </div>

      <Segmented
        aria-label={t('workbench.prompt.label')}
        options={tabs.map((tab) => ({ value: tab, label: t(TAB_KEYS[tab]) }))}
        value={activeTab}
        onValueChange={(value) => setActiveTab(value as PhraseTab)}
      />

      {filteredPresets.length === 0 ? null : (
        <div className="flex flex-wrap gap-1.5">
          {filteredPresets.map((preset) => (
            <button
              key={preset.id}
              type="button"
              onClick={() => onApplyPreset(preset)}
              className="inline-flex items-center gap-1 rounded-md border border-tag-border bg-tag-bg px-2 py-1 text-caption text-tag-fg transition-colors hover:bg-line-subtle"
            >
              {preset.title}
            </button>
          ))}
        </div>
      )}

      <div className="flex flex-col gap-2">
        <Textarea
          value={prompt}
          onChange={(event) => onPrompt(event.target.value)}
          placeholder={t('workbench.prompt.placeholder')}
          aria-label={t('workbench.prompt.label')}
          className="min-h-[var(--composer-editor-min-h)]"
        />
        <Popover
          trigger={
            <Button variant="subtle" size="sm">
              <AtSign />
              {t('workbench.prompt.mentionTrigger')}
            </Button>
          }
          width={280}
        >
          {candidates.length === 0 ? (
            <div className="py-2 text-body text-faint">{t('workbench.prompt.mentionEmpty')}</div>
          ) : (
            <div className="flex flex-col gap-1">
              {candidates.map((ref) => (
                <button
                  key={ref.resourceId}
                  type="button"
                  onClick={() => onPickMention(ref)}
                  className="flex items-center gap-2 rounded-md px-2 py-1.5 text-left text-ui text-fg hover:bg-line-subtle"
                >
                  <span className="truncate">{ref.label}</span>
                </button>
              ))}
            </div>
          )}
        </Popover>
      </div>
    </section>
  )
}
