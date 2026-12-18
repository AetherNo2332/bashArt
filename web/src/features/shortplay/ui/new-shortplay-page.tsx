import { Plus } from 'lucide-react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Segmented } from '@/shared/ui/segmented'
import { Select } from '@/shared/ui/select'
import { useT } from '@/i18n/react'
import { createUnavailableShortplayPorts } from '../api/unavailable-ports'
import { useShortplayCreate } from '../hooks/use-shortplay-create'
import { useShortplayVocab } from '../hooks/use-shortplay-vocab'
import type { ShortplayPorts } from '../model/ports'
import { ASPECT_RATIO_VALUES } from '../model/types'
import { EpisodeFormBlock } from './episode-form-block'
import { GapBanner } from './gap-banner'

/** 新建页装配：作品名 / 画幅 / 风格 / 语言 / 多集原文；建档动作经 hooks 与端口。 */
export interface NewShortplayPageProps {
  /** 装配层注入的端口；缺省回退未接入占位，页面仍完整渲染表单外壳。 */
  ports?: ShortplayPorts
}

export function NewShortplayPage({ ports: propPorts }: NewShortplayPageProps) {
  const t = useT()
  const ports = propPorts ?? createUnavailableShortplayPorts()
  const create = useShortplayCreate(ports)
  const vocab = useShortplayVocab(ports)

  const submit = () => {
    void create.submit()
  }

  const vocabEmpty = vocab.styles.length === 0 && vocab.languages.length === 0

  return (
    <div className="flex h-full flex-col gap-4 p-4">
      <header className="flex flex-col gap-1">
        <h1 className="text-title font-semibold text-fg">{t('shortplay.create.title')}</h1>
        <p className="text-body text-muted">{t('shortplay.create.subtitle')}</p>
      </header>

      <div className="grid min-h-0 flex-1 gap-4 lg:grid-cols-[minmax(320px,360px)_minmax(0,1fr)]">
        <section className="flex flex-col gap-4">
          <div className="flex flex-col gap-1">
            <span className="text-caption font-medium text-muted">{t('shortplay.create.nameLabel')}</span>
            <Input
              value={create.draft.name}
              placeholder={t('shortplay.create.namePlaceholder')}
              disabled={!ports.available}
              onChange={(event) => create.setName(event.target.value)}
            />
          </div>
          <div className="flex flex-col gap-1">
            <span className="text-caption font-medium text-muted">{t('shortplay.create.aspectLabel')}</span>
            <Segmented
              value={create.draft.aspectRatio}
              options={ASPECT_RATIO_VALUES.map((ratio) => ({ value: ratio, label: ratio }))}
              onValueChange={create.selectAspect}
            />
          </div>
          <div className="flex flex-col gap-1">
            <span className="text-caption font-medium text-muted">{t('shortplay.create.styleLabel')}</span>
            <Select
              value={create.draft.styleId ?? ''}
              disabled={!ports.available || vocab.styles.length === 0}
              options={vocab.styles.map((style) => ({ value: style.id, label: style.label }))}
              onValueChange={(id) => create.selectStyle(id === '' ? null : id)}
            />
          </div>
          <div className="flex flex-col gap-1">
            <span className="text-caption font-medium text-muted">{t('shortplay.create.languageLabel')}</span>
            <Select
              value={create.draft.languageId ?? ''}
              disabled={!ports.available || vocab.languages.length === 0}
              options={vocab.languages.map((language) => ({ value: language.id, label: language.label }))}
              onValueChange={(id) => create.selectLanguage(id === '' ? null : id)}
            />
          </div>
          {vocabEmpty ? <GapBanner noticeKey="shortplay.create.vocabUnavailable" /> : null}
        </section>

        <section className="flex flex-col gap-3">
          <div className="flex items-center justify-between gap-2">
            <h2 className="text-caption font-medium text-muted">{t('shortplay.create.episodesLabel')}</h2>
            <Button
              variant="outline"
              size="sm"
              disabled={!ports.available}
              onClick={create.appendEpisode}
            >
              <Plus className="size-4" aria-hidden />
              {t('shortplay.create.addEpisode')}
            </Button>
          </div>
          <div className="flex flex-col gap-3">
            {create.draft.episodes.map((episode, index) => (
              <EpisodeFormBlock
                key={episode.id}
                index={index}
                episode={episode}
                canRemove={create.draft.episodes.length > 1}
                available={ports.available}
                onChange={(patch) => create.patchEpisode(episode.id, patch)}
                onRemove={() => create.removeEpisode(episode.id)}
              />
            ))}
          </div>
        </section>
      </div>

      <footer className="flex items-center justify-between gap-2">
        <span className="text-caption text-muted">{t('shortplay.create.submitDisabledHint')}</span>
        <Button
          variant="default"
          disabled={!create.ready || !ports.available || create.busy}
          onClick={submit}
        >
          {create.busy ? t('shortplay.create.submitting') : t('shortplay.create.submit')}
        </Button>
      </footer>
    </div>
  )
}
