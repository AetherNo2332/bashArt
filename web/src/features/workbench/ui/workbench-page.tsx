import { useState } from 'react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import { useWorkbenchBatches } from '../hooks/use-workbench-batches'
import { useWorkbenchCatalog } from '../hooks/use-workbench-catalog'
import { useWorkbenchDraft } from '../hooks/use-workbench-draft'
import type {
  WorkbenchActionOutcome,
  WorkbenchAssetsPort,
  WorkbenchCatalogPort,
  WorkbenchGenerationPort,
  WorkbenchNavigationPort,
  WorkbenchOutputPort,
  WorkbenchQuotePort,
  WorkbenchReferenceOutcome,
  WorkbenchReferencePort,
} from '../model/ports'
import type {
  WorkbenchKind,
  WorkbenchOutput,
  WorkbenchPromptPreset,
  WorkbenchSlotKind,
  WorkbenchSlotRef,
} from '../model/types'
import { ComposerFooter } from './composer-footer'
import { CountStepper } from './count-stepper'
import { PromptSection } from './prompt-section'
import { ReferenceSection } from './reference-section'
import { SceneLibraryModal } from './scene-library-modal'
import { SceneSection } from './scene-section'
import { SpecControls } from './spec-controls'
import { WorkbenchGallery } from './workbench-gallery'
import { WorkbenchViewer } from './workbench-viewer'

export interface WorkbenchPageProps {
  kind: WorkbenchKind
  /** 账号作用域：账号切换后旧结果由 hook 丢弃（session scope）；缺省 = 未接入账号。 */
  accountScope?: string
  /** 目录读端口（分类 / 场景 / 模型 / 规格 / 预设）；缺省该轴不可用。 */
  catalog?: WorkbenchCatalogPort
  /** 素材选择端口；缺省该轴不可用。 */
  assets?: WorkbenchAssetsPort
  /** 生成提交与批次端口；缺省该轴不可用。 */
  generation?: WorkbenchGenerationPort
  /** 积分报价端口；缺省该轴不可用，报价为未知占位。 */
  quote?: WorkbenchQuotePort
  /** 产物操作端口（下载等）；缺省该轴不可用。 */
  output?: WorkbenchOutputPort
  /** 产物转参考图端口；缺省该轴不可用。 */
  reference?: WorkbenchReferencePort
  /** 跨域导航 / 他域动作端口；缺省该轴不可用。 */
  navigation?: WorkbenchNavigationPort
}

/**
 * 工作台单页双壳：左创作区（场景 / 参考 / 描述 / 规格 / 数量 / 提交），右批次画廊。
 * 页面只做编排：取数与写操作经 hooks 与端口，视图不直接摸 IO。
 * 各轴端口缺省即不可用，页面仍渲染表单、空态与外壳，不造本地假成功链路。
 */
export function WorkbenchPage({
  kind,
  accountScope,
  catalog,
  assets,
  generation,
  quote,
  output,
  reference,
  navigation,
}: WorkbenchPageProps) {
  const t = useT()

  const catalogApi = useWorkbenchCatalog({ catalog, accountScope }, kind)
  const draftApi = useWorkbenchDraft({ quote, accountScope }, kind)
  const batchesApi = useWorkbenchBatches({ generation, output, reference, navigation })

  const [sceneLibraryOpen, setSceneLibraryOpen] = useState(false)
  const [viewerOutput, setViewerOutput] = useState<WorkbenchOutput | null>(null)
  const [mobileTab, setMobileTab] = useState<'compose' | 'gallery'>('compose')

  const pickScene = (id: string) => {
    draftApi.setScene(id === '' ? null : id)
  }

  const pickReference = (slotKind: WorkbenchSlotKind, current: WorkbenchSlotRef[]) => {
    if (!assets) return
    void assets
      .pickRefs(kind, slotKind, current)
      .then((refs) => draftApi.replaceSlotRefs(slotKind, refs))
      .catch(() => undefined)
  }

  const applyPreset = (preset: WorkbenchPromptPreset) => {
    const next = draftApi.draft.prompt.trim()
    draftApi.setPrompt(next === '' ? preset.title : `${next} ${preset.title}`)
  }

  const submit = () => {
    if (!generation) return
    void batchesApi
      .submit(draftApi.draft)
      .then((outcome) => {
        if (outcome.ok) batchesApi.reload()
      })
  }

  const handleUseAsReference = async (output: WorkbenchOutput): Promise<WorkbenchReferenceOutcome> => {
    const outcome = await batchesApi.useAsReference(output)
    if (outcome.ok) draftApi.replaceSlotRefs('reference', [outcome.ref])
    setViewerOutput(null)
    return outcome
  }

  const handleMakeVideo = async (output: WorkbenchOutput): Promise<WorkbenchActionOutcome> => {
    const outcome = await batchesApi.makeVideo(output)
    setViewerOutput(null)
    return outcome
  }

  const titleKey = kind === 'image' ? 'workbench.page.title.image' : 'workbench.page.title.video'
  const subtitleKey =
    kind === 'image' ? 'workbench.page.subtitle.image' : 'workbench.page.subtitle.video'

  return (
    <div className="flex h-full flex-col gap-4 px-4 py-3">
      <header className="flex flex-col gap-1">
        <h1 className="text-title font-semibold text-fg">{t(titleKey)}</h1>
        <p className="text-body text-muted">{t(subtitleKey)}</p>
      </header>

      <div className="flex items-center gap-2 lg:hidden">
        <button
          type="button"
          aria-pressed={mobileTab === 'compose'}
          onClick={() => setMobileTab('compose')}
          className={cn(
            'h-7 rounded-md px-3 text-ui transition-colors',
            mobileTab === 'compose'
              ? 'bg-control-selected-bg text-control-selected-fg'
              : 'text-muted hover:bg-line-subtle hover:text-fg',
          )}
        >
          {t('workbench.page.tab.compose')}
        </button>
        <button
          type="button"
          aria-pressed={mobileTab === 'gallery'}
          onClick={() => setMobileTab('gallery')}
          className={cn(
            'h-7 rounded-md px-3 text-ui transition-colors',
            mobileTab === 'gallery'
              ? 'bg-control-selected-bg text-control-selected-fg'
              : 'text-muted hover:bg-line-subtle hover:text-fg',
          )}
        >
          {t('workbench.page.tab.gallery')}
        </button>
      </div>

      <div className="grid min-h-0 flex-1 gap-4 lg:grid-cols-[minmax(360px,400px)_minmax(0,1fr)]">
        <div
          className={
            mobileTab === 'compose' ? 'flex min-h-0 flex-col gap-4' : 'hidden lg:flex lg:flex-col lg:gap-4'
          }
        >
          <SceneSection
            currentScene={catalogApi.scenes.find((scene) => scene.id === draftApi.draft.sceneId) ?? null}
            quickScenes={catalogApi.scenes}
            onSelectScene={pickScene}
            onOpenLibrary={() => setSceneLibraryOpen(true)}
          />
          <ReferenceSection
            slots={draftApi.draft.slots}
            unavailable={!assets}
            onPick={pickReference}
          />
          <PromptSection
            kind={kind}
            prompt={draftApi.draft.prompt}
            presets={catalogApi.presets}
            mentionRefs={draftApi.draft.slots.flatMap((slot) => slot.refs)}
            onPrompt={draftApi.setPrompt}
            onApplyPreset={applyPreset}
            onPickMention={draftApi.insertMention}
          />
          <SpecControls
            models={catalogApi.models}
            specs={catalogApi.specs}
            modelId={draftApi.draft.modelId}
            specId={draftApi.draft.specId}
            audio={draftApi.draft.audio}
            watermark={draftApi.draft.watermark}
            unavailable={!generation}
            onModel={draftApi.setModel}
            onSpec={draftApi.setSpec}
            onAudio={draftApi.toggleAudio}
            onWatermark={draftApi.toggleWatermark}
          />
          <CountStepper
            kind={kind}
            count={draftApi.draft.count}
            unavailable={!generation}
            onChange={draftApi.setCount}
          />
          <ComposerFooter
            quote={draftApi.quote}
            canSubmit={draftApi.canSubmit}
            unavailable={!generation}
            onSubmit={submit}
          />
        </div>

        <div
          className={
            mobileTab === 'gallery' ? 'flex min-h-0 flex-col' : 'hidden lg:flex lg:flex-col'
          }
        >
          <WorkbenchGallery
            batches={batchesApi.batches}
            filter={batchesApi.filter}
            onFilter={batchesApi.setFilter}
            onRefresh={batchesApi.reload}
            onOpenOutput={setViewerOutput}
            onRetry={batchesApi.retry}
            onCancel={batchesApi.cancel}
            unavailable={!generation}
          />
        </div>
      </div>

      <SceneLibraryModal
        open={sceneLibraryOpen}
        categories={catalogApi.categories}
        scenes={catalogApi.scenes}
        selectedSceneId={draftApi.draft.sceneId}
        onSelect={pickScene}
        onClose={() => setSceneLibraryOpen(false)}
      />

      <WorkbenchViewer
        output={viewerOutput}
        outputAvailable={batchesApi.outputAvailable}
        referenceAvailable={batchesApi.referenceAvailable}
        navigationAvailable={batchesApi.navigationAvailable}
        onClose={() => setViewerOutput(null)}
        onDownload={batchesApi.download}
        onUseAsReference={handleUseAsReference}
        onMakeVideo={handleMakeVideo}
      />
    </div>
  )
}

/** 图片工作台薄壳：供 `/toolbox/image` 路由接线。 */
export function ImageWorkbenchPage(props: Omit<WorkbenchPageProps, 'kind'>) {
  return <WorkbenchPage kind="image" {...props} />
}

/** 视频工作台薄壳：供 `/toolbox/video` 路由接线。 */
export function VideoWorkbenchPage(props: Omit<WorkbenchPageProps, 'kind'>) {
  return <WorkbenchPage kind="video" {...props} />
}
