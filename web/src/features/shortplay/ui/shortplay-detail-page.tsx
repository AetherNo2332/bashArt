import { useState } from 'react'
import { useT } from '@/i18n/react'
import { createUnavailableShortplayPorts } from '../api/unavailable-ports'
import { useShortplayAssets } from '../hooks/use-shortplay-assets'
import { useShortplayDetail } from '../hooks/use-shortplay-detail'
import { useShortplaySettings } from '../hooks/use-shortplay-settings'
import { useShortplayVocab } from '../hooks/use-shortplay-vocab'
import type { ShortplayPorts } from '../model/ports'
import type { DetailTab } from '../model/types'
import { AssetsTab } from './assets-tab'
import { EpisodesTab } from './episodes-tab'
import { SettingsTab } from './settings-tab'
import { TabStrip } from './tab-strip'

/** 详情页装配：三标签（分集 / 资产与提取 / 设置）；读模型与动作经 hooks 与端口。 */
export interface ShortplayDetailPageProps {
  /** 路由动态段，由路由层 useParams 传入。 */
  projectId: string
  /** 装配层注入的端口；缺省回退未接入占位，页面仍完整渲染三标签外壳。 */
  ports?: ShortplayPorts
}

export function ShortplayDetailPage({ projectId, ports: propPorts }: ShortplayDetailPageProps) {
  const t = useT()
  const ports = propPorts ?? createUnavailableShortplayPorts()
  const detail = useShortplayDetail(ports, projectId)
  const assets = useShortplayAssets(ports, projectId)
  const settings = useShortplaySettings(ports, projectId)
  const vocab = useShortplayVocab(ports)
  const [tab, setTab] = useState<DetailTab>('episodes')

  const project = detail.detail?.project

  return (
    <div className="flex h-full flex-col gap-3 p-4">
      <header className="flex flex-col gap-1">
        <h1 className="text-title font-semibold text-fg">
          {project?.name ?? t('shortplay.list.title')}
        </h1>
        <p className="text-body text-muted">
          {project
            ? `${project.aspectRatio} · ${t('shortplay.list.episodeCount', { count: project.episodeCount })}`
            : t('shortplay.list.unavailableNotice')}
        </p>
      </header>

      <TabStrip
        aria-label={t('shortplay.detail.tab.episodes')}
        tabs={[
          { id: 'episodes', label: t('shortplay.detail.tab.episodes') },
          { id: 'assets', label: t('shortplay.detail.tab.assets') },
          { id: 'settings', label: t('shortplay.detail.tab.settings') },
        ]}
        active={tab}
        onChange={setTab}
      />

      {tab === 'episodes' ? (
        <EpisodesTab
          episodes={detail.detail?.episodes ?? []}
          available={ports.available}
          onOpenEpisode={detail.openEpisodeCanvas}
        />
      ) : null}

      {tab === 'assets' ? (
        <AssetsTab
          assets={assets.assets}
          available={ports.available}
          onExtract={assets.extract}
          onRequestImage={assets.requestImage}
          onRequestAudio={assets.requestAudio}
          onRetry={assets.retry}
          onToggleLock={assets.toggleLock}
        />
      ) : null}

      {tab === 'settings' ? (
        <SettingsTab
          settings={settings.settings}
          styles={vocab.styles}
          languages={vocab.languages}
          schemes={vocab.schemes}
          modelSlots={vocab.modelSlots}
          dirty={settings.dirty}
          saving={settings.saving}
          available={ports.available}
          onPatch={settings.patch}
          onSetModelSlot={settings.setModelSlot}
          onSave={settings.save}
          onReset={settings.reset}
        />
      ) : null}
    </div>
  )
}
