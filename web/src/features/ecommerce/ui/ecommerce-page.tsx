import { useCallback, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { useEcommerceCatalog } from '../hooks/use-ecommerce-catalog'
import { useEcommerceDraft } from '../hooks/use-ecommerce-draft'
import { useEcommerceHistory } from '../hooks/use-ecommerce-history'
import { useEcommerceRounds } from '../hooks/use-ecommerce-rounds'
import type {
  EcommerceAssetPort,
  EcommerceCatalogPort,
  EcommerceDeliveryPort,
  EcommerceGenerationPort,
  EcommerceNavigationPort,
  EcommerceProjectPort,
  EcommerceQuotePort,
  EcommerceResult,
} from '../model/ports'
import type { EcommerceReferenceRef, EcommerceReferenceRole, EcommerceUrlParams } from '../model/types'
import { emptyUrlParams, flowSteps, parseEcommerceUrlParams, summaryRows } from '../model/rules'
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
  /** 目录轴：场景 / 平台 / 语言 / 地区 / 模型 / 比例 / 清晰度 / 创意 / 短语。 */
  catalog?: EcommerceCatalogPort
  /** 素材引用轴：从素材库挑选引用。 */
  assets?: EcommerceAssetPort
  /** 生成与轮次轴：提交 / 轮次 / 重试 / 取消 / 方向。 */
  generation?: EcommerceGenerationPort
  /** 项目 / 草稿轴：列表 / 载入 / 保存草稿 / 删除。 */
  project?: EcommerceProjectPort
  /** 报价轴：积分估算。 */
  quote?: EcommerceQuotePort
  /** 交付产物轴：ZIP / 长图下载。 */
  delivery?: EcommerceDeliveryPort
  /** 跨域导航轴：视频工作台 / 资产库。 */
  navigation?: EcommerceNavigationPort
  /** 账号作用域：账号切换后旧结果由消费方丢弃；不作为端口轴打包。 */
  accountScope?: string
  /** 外部深链入参；缺省空入参。feature 内不读 window.location / router。 */
  initialUrlParams?: EcommerceUrlParams
  /** app 路由注入的 location.search 原文；由本域纯函数解析，feature 不读 window.location。 */
  initialSearch?: string
}

/**
 * 电商创作单页：左作品区（流程 / 审阅 / 画廊 / 交付），右创作面板（场景 → 素材 → 需求 →
 * 市场 → 规格 → 创意）。页面只做编排：取数与写操作经 hooks 与端口，视图不直接摸 IO。
 */
export function EcommercePage(props: EcommercePageProps) {
  const t = useT()
  const urlParams =
    props.initialUrlParams ??
    (props.initialSearch !== undefined ? parseEcommerceUrlParams(props.initialSearch) : emptyUrlParams())

  const catalog = useEcommerceCatalog(props.catalog, props.accountScope)
  const draft = useEcommerceDraft(props.quote, urlParams, props.accountScope)
  const rounds = useEcommerceRounds(props.generation, props.delivery, props.navigation)
  const history = useEcommerceHistory(props.project)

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

  const pickReference = useCallback(
    async (role: EcommerceReferenceRole, refs: EcommerceReferenceRef[]): Promise<EcommerceResult<void>> => {
      if (!props.assets) return { ok: false, failure: { reason: 'unavailable' } }
      const result = await props.assets.pickRefs(role, refs)
      if (result.ok) draft.replaceReferences(role, result.value)
      return result.ok ? { ok: true, value: undefined } : { ok: false, failure: result.failure }
    },
    [props.assets, draft.replaceReferences],
  )

  const handlePickReference = useCallback(
    (role: EcommerceReferenceRole, refs: EcommerceReferenceRef[]) => {
      void pickReference(role, refs)
    },
    [pickReference],
  )

  const submit = useCallback(() => {
    if (!props.generation) return
    void props.generation.submit(draft.draft).then((result) => {
      if (result.ok) {
        setConfirmOpen(false)
        rounds.reload()
      }
    })
  }, [props.generation, draft.draft, rounds.reload])

  const saveDraft = useCallback(() => {
    if (!props.project) return
    void props.project.saveDraft(draft.draft)
  }, [props.project, draft.draft])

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
            <Button variant="ghost" size="sm" disabled={history.unavailable} onClick={saveDraft}>
              {t('ecommerce.header.saveDraft')}
            </Button>
            <Button variant="ghost" size="sm" onClick={() => setHistoryOpen(true)}>
              {t('ecommerce.header.history')}
            </Button>
            <Button variant="ghost" size="sm" onClick={draft.resetDraft}>
              {t('ecommerce.header.newProject')}
            </Button>
          </div>
        </div>
        {rounds.generationUnavailable ? (
          <p className="rounded-md bg-warning-soft px-3 py-2 text-caption text-fg">
            {t('ecommerce.page.featureClosed')}
          </p>
        ) : null}
      </header>

      <div className="grid min-h-0 flex-1 gap-4 lg:grid-cols-[minmax(360px,420px)_minmax(0,1fr)]">
        <div className="flex min-h-0 flex-col gap-3">
          <FlowSteps steps={flowSteps('ai')} current={0} />
          <ReviewSection items={[]} unavailable={rounds.generationUnavailable} onRevise={() => undefined} onExclude={() => undefined} />
          <DirectionSection directions={[]} unavailable={rounds.generationUnavailable} onSelect={() => undefined} onSkip={() => undefined} />
          <GallerySection
            rounds={rounds.rounds}
            filter={rounds.filter}
            statusCounts={rounds.statusCounts}
            unavailable={rounds.generationUnavailable}
            onFilter={rounds.setFilter}
            onRetry={rounds.retry}
            onCancel={rounds.cancel}
            onRefresh={rounds.reload}
          />
          <DeliverySection
            currentRoundId={currentRoundId}
            deliveryUnavailable={rounds.deliveryUnavailable}
            navigationUnavailable={rounds.navigationUnavailable}
            nextBatchDisabled={rounds.generationUnavailable}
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
            unavailable={catalog.unavailable}
            onSelect={draft.setScene}
          />
          <ReferenceSection
            references={draft.draft.references}
            method={draft.draft.referenceMethod}
            unavailable={props.assets === undefined}
            onMethodChange={draft.setReferenceMethod}
            onPick={handlePickReference}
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
            unavailable={catalog.unavailable}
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
            unavailable={catalog.unavailable}
            onModel={draft.setModel}
            onRatio={draft.setRatio}
            onClarity={draft.setClarity}
            onCount={draft.setCount}
            onToggleModelPhotos={draft.toggleModelPhotos}
          />
          <CreativeSection
            options={catalog.creativeOptions}
            creative={draft.draft.creative}
            unavailable={catalog.unavailable}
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
        onDelete={(id) => void history.remove(id)}
        onClose={() => setHistoryOpen(false)}
      />
    </div>
  )
}
