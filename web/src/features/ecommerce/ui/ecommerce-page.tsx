import { useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { createUnavailableEcommercePorts } from '../api/unavailable-ports'
import { useEcommerceCatalog } from '../hooks/use-ecommerce-catalog'
import { useEcommerceDraft } from '../hooks/use-ecommerce-draft'
import { useEcommerceHistory } from '../hooks/use-ecommerce-history'
import { useEcommerceRounds } from '../hooks/use-ecommerce-rounds'
import { useEcommerceUrlParams } from '../hooks/use-ecommerce-url-params'
import type { EcommercePorts } from '../model/ports'
import type { EcommerceReferenceRole, EcommerceUrlParams } from '../model/types'
import { flowSteps, summaryRows } from '../model/rules'
import { ConfirmDialogSection } from './confirm-dialog'
import { CreativeSection } from './creative-section'
import { DeliverySection } from './delivery-section'
import { DirectionSection } from './direction-section'
import { FlowSteps } from './flow-steps'
import { GallerySection } from './gallery-section'
import { HistoryDialog } from './history-dialog'
import { MarketSection } from './market-section'
import { ModelSettingsSection } from './model-settings-section'
import { ProductSection } from './product-section'
import { ReferenceSection } from './reference-section'
import { ReviewSection } from './review-section'
import { SceneSection } from './scene-section'

export interface EcommercePageProps {
  /** 装配层注入的端口；缺省回退未接入占位，页面仍完整渲染表单、空态与外壳。 */
  ports?: EcommercePorts
  /** 外部深链入参（画布 Agent 节点跳入等）；缺省由 URL 入参 hook 读取。 */
  initialUrlParams?: EcommerceUrlParams
}

/**
 * 电商创作单页：左作品区（流程 / 审阅 / 画廊 / 交付），右创作面板（场景 → 素材 → 需求 →
 * 市场 → 规格 → 创意）。页面只做编排：取数与写操作经 hooks 与端口，视图不直接摸 IO。
 */
export function EcommercePage(props: EcommercePageProps) {
  const t = useT()
  const ports = props.ports ?? createUnavailableEcommercePorts()
  const urlParams = props.initialUrlParams ?? useEcommerceUrlParams()

  const catalog = useEcommerceCatalog(ports)
  const draft = useEcommerceDraft(ports, urlParams)
  const rounds = useEcommerceRounds(ports)
  const history = useEcommerceHistory(ports)

  const [historyOpen, setHistoryOpen] = useState(false)
  const [confirmOpen, setConfirmOpen] = useState(false)
  const [dontShowAgain, setDontShowAgain] = useState(false)

  const sceneLabel = (id: string) => catalog.scenes.find((scene) => scene.id === id)?.label ?? id
  const platformLabel = (id: string) => catalog.platforms.find((platform) => platform.id === id)?.label ?? id
  const languageLabel = (id: string) => catalog.languages.find((language) => language.id === id)?.label ?? id
  const modelLabel = (id: string) => catalog.models.find((model) => model.id === id)?.label ?? id
  const ratioLabel = (id: string) => catalog.ratios.find((ratio) => ratio.id === id)?.label ?? id
  const clarityLabel = (id: string) => catalog.clarities.find((clarity) => clarity.id === id)?.label ?? id
  const creativeLabel = (id: string) =>
    catalog.creativeOptions.find((option) => option.id === id)?.label ?? id

  const resolveValue = (row: { id: string; value: string }): string => {
    switch (row.id) {
      case 'scene':
        return row.value === '' ? '—' : sceneLabel(row.value)
      case 'references':
        return row.value
      case 'productName':
        return row.value === '' ? '—' : row.value
      case 'market':
        return row.value === '' ? '—' : row.value.split(',').map(platformLabel).join(', ')
      case 'language':
        return row.value === '' ? '—' : languageLabel(row.value)
      case 'model':
        return row.value === '' ? '—' : modelLabel(row.value)
      case 'ratio':
        return row.value === '' ? '—' : row.value.split(' / ').map((part) => ratioLabel(part) || clarityLabel(part)).join(' / ')
      case 'count':
        return row.value
      case 'creative':
        return row.value === '' ? '—' : row.value.split(',').map(creativeLabel).join(', ')
      default:
        return row.value
    }
  }

  const pickReference = (role: EcommerceReferenceRole, refs: { resourceId: string; version: number | null; label: string }[]) => {
    void ports.assets
      .pickRefs(role, refs)
      .then((nextRefs) => draft.replaceReferences(role, nextRefs))
      .catch(() => undefined)
  }

  const submit = () => {
    void ports.generation
      .submit(draft.draft)
      .then(() => {
        setConfirmOpen(false)
        rounds.reload()
      })
      .catch(() => undefined)
  }

  const currentRoundId = rounds.rounds[0]?.id ?? null

  return (
    <div className="flex h-full flex-col gap-3 p-4">
      <header className="flex flex-col gap-1">
        <div className="flex items-center justify-between gap-2">
          <div className="flex flex-col gap-0.5">
            <h1 className="text-title font-semibold text-fg">{t('ecommerce.page.title')}</h1>
            <p className="text-body text-muted">{t('ecommerce.page.subtitle')}</p>
          </div>
          <div className="flex gap-1.5">
            <Button variant="ghost" size="sm" disabled={rounds.unavailable} onClick={() => void ports.generation.saveDraft(draft.draft).catch(() => undefined)}>
              {t('ecommerce.header.saveDraft')}
            </Button>
            <Button variant="ghost" size="sm" onClick={() => setHistoryOpen(true)}>
              {t('ecommerce.header.history')}
            </Button>
            <Button variant="ghost" size="sm" disabled={rounds.unavailable} onClick={draft.resetDraft}>
              {t('ecommerce.header.newProject')}
            </Button>
          </div>
        </div>
        {rounds.unavailable ? <p className="text-caption text-warning">{t('ecommerce.page.featureClosed')}</p> : null}
      </header>

      <div className="grid min-h-0 flex-1 gap-3 lg:grid-cols-[minmax(360px,420px)_minmax(0,1fr)]">
        <div className="flex min-h-0 flex-col gap-3">
          <FlowSteps steps={flowSteps('ai')} current={0} />
          <ReviewSection items={[]} unavailable={rounds.unavailable} onRevise={() => undefined} onExclude={() => undefined} />
          <DirectionSection directions={[]} unavailable={rounds.unavailable} onSelect={() => undefined} onSkip={() => undefined} />
          <GallerySection
            rounds={rounds.rounds}
            filter={rounds.filter}
            statusCounts={rounds.statusCounts}
            unavailable={rounds.unavailable}
            onFilter={rounds.setFilter}
            onRetry={rounds.retry}
            onCancel={rounds.cancel}
            onRefresh={rounds.reload}
          />
          <DeliverySection
            currentRoundId={currentRoundId}
            unavailable={rounds.unavailable}
            onZip={rounds.downloadZip}
            onLongImage={rounds.downloadLongImage}
            onVideo={rounds.openVideoWorkbench}
            onNextBatch={draft.resetDraft}
            onAssetLibrary={rounds.openAssetLibrary}
          />
        </div>

        <div className="flex min-h-0 flex-col gap-3 overflow-y-auto">
          <SceneSection
            scenes={catalog.scenes}
            selectedId={draft.draft.sceneId}
            unavailable={rounds.unavailable}
            onSelect={draft.setScene}
          />
          <ReferenceSection
            references={draft.draft.references}
            method={draft.draft.referenceMethod}
            unavailable={rounds.unavailable}
            onMethodChange={draft.setReferenceMethod}
            onPick={pickReference}
          />
          <ProductSection
            productName={draft.draft.productName}
            phrases={draft.draft.phrases}
            prompt={draft.draft.prompt}
            phraseOptions={catalog.phrases}
            issues={draft.issues}
            onProductName={draft.setProductName}
            onTogglePhrase={draft.togglePhrase}
            onPrompt={draft.setPrompt}
          />
          <MarketSection
            platforms={catalog.platforms}
            languages={catalog.languages}
            regions={catalog.regions}
            selectedPlatforms={draft.draft.platformIds}
            languageId={draft.draft.languageId}
            selectedRegions={draft.draft.regionIds}
            unavailable={rounds.unavailable}
            onTogglePlatform={draft.togglePlatform}
            onLanguage={draft.setLanguage}
            onToggleRegion={draft.toggleRegion}
          />
          <ModelSettingsSection
            models={catalog.models}
            ratios={catalog.ratios}
            clarities={catalog.clarities}
            modelId={draft.draft.modelId}
            ratioId={draft.draft.ratioId}
            clarityId={draft.draft.clarityId}
            count={draft.draft.count}
            modelPhotos={draft.draft.modelPhotos}
            unavailable={rounds.unavailable}
            onModel={draft.setModel}
            onRatio={draft.setRatio}
            onClarity={draft.setClarity}
            onCount={draft.setCount}
            onToggleModelPhotos={draft.toggleModelPhotos}
          />
          <CreativeSection
            options={catalog.creativeOptions}
            creative={draft.draft.creative}
            unavailable={rounds.unavailable}
            onCreative={draft.setCreative}
          />
          <div className="flex justify-end gap-2 pt-1">
            <Button variant="default" size="md" disabled={!draft.canSubmit} onClick={() => setConfirmOpen(true)}>
              {t('ecommerce.confirm.submit')}
            </Button>
          </div>
        </div>
      </div>

      <ConfirmDialogSection
        open={confirmOpen}
        rows={summaryRows(draft.draft)}
        quote={draft.quote}
        dontShowAgain={dontShowAgain}
        canSubmit={draft.canSubmit}
        onToggleDontShow={setDontShowAgain}
        onConfirm={submit}
        onCancel={() => setConfirmOpen(false)}
        resolveValue={resolveValue}
      />

      <HistoryDialog
        open={historyOpen}
        projects={history.projects}
        loading={history.loading}
        unavailable={history.unavailable}
        onLoad={(id) => void history.load(id)}
        onDelete={history.remove}
        onClose={() => setHistoryOpen(false)}
      />
    </div>
  )
}
