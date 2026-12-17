import { useState } from 'react'
import { useT } from '@/i18n/react'
import { createUnavailableWorkbenchPorts } from '../api/unavailable-ports'
import { useWorkbenchBatches } from '../hooks/use-workbench-batches'
import { useWorkbenchCatalog } from '../hooks/use-workbench-catalog'
import { useWorkbenchDraft } from '../hooks/use-workbench-draft'
import type { WorkbenchPorts } from '../model/ports'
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
  /** 装配层注入的端口；缺省回退未接入占位，页面仍完整渲染表单、空态与外壳。 */
  ports?: WorkbenchPorts
}

/**
 * 工作台单页双壳：左创作区（场景 / 参考 / 描述 / 规格 / 数量 / 提交），右批次画廊。
 * 页面只做编排：取数与写操作经 hooks 与端口，视图不直接摸 IO。
 */
export function WorkbenchPage({ kind, ports: propPorts }: WorkbenchPageProps) {
  const t = useT()
  const ports = propPorts ?? createUnavailableWorkbenchPorts()

  const catalog = useWorkbenchCatalog(ports, kind)
  const draft = useWorkbenchDraft(ports, kind)
  const batches = useWorkbenchBatches(ports)

  const [sceneLibraryOpen, setSceneLibraryOpen] = useState(false)
  const [viewerOutput, setViewerOutput] = useState<WorkbenchOutput | null>(null)
  const [mobileTab, setMobileTab] = useState<'compose' | 'gallery'>('compose')

  const pickScene = (id: string) => {
    draft.setScene(id === '' ? null : id)
  }

  const pickReference = (slotKind: WorkbenchSlotKind, current: WorkbenchSlotRef[]) => {
    void ports.assets
      .pickRefs(kind, slotKind, current)
      .then((refs) => draft.replaceSlotRefs(slotKind, refs))
      .catch(() => undefined)
  }

  const applyPreset = (preset: WorkbenchPromptPreset) => {
    const next = draft.draft.prompt.trim()
    draft.setPrompt(next === '' ? preset.title : `${next} ${preset.title}`)
  }

  const submit = () => {
    if (batches.unavailable) return
    void ports.generation
      .submit(draft.draft)
      .then(() => batches.reload())
      .catch(() => undefined)
  }

  const useAsReference = (output: WorkbenchOutput) => {
    void batches
      .useAsReference(output)
      .then((ref) => {
        if (ref) draft.replaceSlotRefs('reference', [ref])
      })
      .finally(() => setViewerOutput(null))
  }

  const makeVideo = (output: WorkbenchOutput) => {
    batches.makeVideo(output)
    setViewerOutput(null)
  }

  const titleKey = kind === 'image' ? 'workbench.page.title.image' : 'workbench.page.title.video'
  const subtitleKey =
    kind === 'image' ? 'workbench.page.subtitle.image' : 'workbench.page.subtitle.video'

  return (
    <div className="flex h-full flex-col gap-3 p-4">
      <header className="flex flex-col gap-1">
        <h1 className="text-title font-semibold text-fg">{t(titleKey)}</h1>
        <p className="text-body text-muted">{t(subtitleKey)}</p>
      </header>

      <div className="flex items-center gap-2 lg:hidden">
        <button
          type="button"
          aria-pressed={mobileTab === 'compose'}
          onClick={() => setMobileTab('compose')}
          className="rounded-md px-3 py-1.5 text-ui text-muted"
        >
          {t('workbench.page.tab.compose')}
        </button>
        <button
          type="button"
          aria-pressed={mobileTab === 'gallery'}
          onClick={() => setMobileTab('gallery')}
          className="rounded-md px-3 py-1.5 text-ui text-muted"
        >
          {t('workbench.page.tab.gallery')}
        </button>
      </div>

      <div className="grid min-h-0 flex-1 gap-3 lg:grid-cols-[minmax(360px,400px)_minmax(0,1fr)]">
        <div
          className={
            mobileTab === 'compose' ? 'flex min-h-0 flex-col gap-4' : 'hidden lg:flex lg:flex-col lg:gap-4'
          }
        >
          <SceneSection
            currentScene={catalog.scenes.find((scene) => scene.id === draft.draft.sceneId) ?? null}
            quickScenes={catalog.scenes}
            onSelectScene={pickScene}
            onOpenLibrary={() => setSceneLibraryOpen(true)}
          />
          <ReferenceSection
            slots={draft.draft.slots}
            unavailable={batches.unavailable}
            onPick={pickReference}
          />
          <PromptSection
            kind={kind}
            prompt={draft.draft.prompt}
            presets={catalog.presets}
            mentionRefs={draft.draft.slots.flatMap((slot) => slot.refs)}
            onPrompt={draft.setPrompt}
            onApplyPreset={applyPreset}
            onPickMention={draft.insertMention}
          />
          <SpecControls
            models={catalog.models}
            specs={catalog.specs}
            modelId={draft.draft.modelId}
            specId={draft.draft.specId}
            audio={draft.draft.audio}
            watermark={draft.draft.watermark}
            unavailable={batches.unavailable}
            onModel={draft.setModel}
            onSpec={draft.setSpec}
            onAudio={draft.toggleAudio}
            onWatermark={draft.toggleWatermark}
          />
          <CountStepper
            kind={kind}
            count={draft.draft.count}
            unavailable={batches.unavailable}
            onChange={draft.setCount}
          />
          <ComposerFooter
            quote={draft.quote}
            canSubmit={draft.canSubmit}
            unavailable={batches.unavailable}
            onSubmit={submit}
          />
        </div>

        <div
          className={
            mobileTab === 'gallery' ? 'flex min-h-0 flex-col' : 'hidden lg:flex lg:flex-col'
          }
        >
          <WorkbenchGallery
            batches={batches.batches}
            filter={batches.filter}
            onFilter={batches.setFilter}
            onRefresh={batches.reload}
            onOpenOutput={setViewerOutput}
            onRetry={batches.retry}
            onCancel={batches.cancel}
            unavailable={batches.unavailable}
          />
        </div>
      </div>

      <SceneLibraryModal
        open={sceneLibraryOpen}
        categories={catalog.categories}
        scenes={catalog.scenes}
        selectedSceneId={draft.draft.sceneId}
        onSelect={pickScene}
        onClose={() => setSceneLibraryOpen(false)}
      />

      <WorkbenchViewer
        output={viewerOutput}
        unavailable={batches.unavailable}
        onClose={() => setViewerOutput(null)}
        onDownload={batches.download}
        onUseAsReference={useAsReference}
        onMakeVideo={makeVideo}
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
