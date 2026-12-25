import { useMemo, useState } from 'react'
import { PanelLeft } from 'lucide-react'
import { useT } from '@/i18n/react'
import { useDevice } from '@/shared/device/device-context'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Segmented } from '@/shared/ui/segmented'
import { createUnavailableSkillsPorts } from '../api/unavailable'
import { useIdeSession } from '../hooks/use-ide-session'
import type { SkillsPorts } from '../model/ports'
import type { IdeViewMode } from '../model/types'
import { IdeConflictDialog } from './ide-conflict-dialog'
import { IdeEditor } from './ide-editor'
import { IdeExplorer } from './ide-explorer'
import { IdeStatusBar } from './ide-status-bar'
import { IdeTabs } from './ide-tabs'

export interface SkillIdePageProps {
  /** 路由层传入的技能 ID；工作台按它读取文件清单。 */
  skillId: string
  /** 装配层注入的端口；缺省回退只读占位外壳。 */
  ports?: SkillsPorts
}

/** 技能工作台 IDE 页面：支持新建 / 重命名 / 删除文件草稿、乐观并发保存与冲突处理。 */
export function SkillIdePage(props: SkillIdePageProps) {
  const t = useT()
  const device = useDevice()
  const ports = useMemo(() => props.ports ?? createUnavailableSkillsPorts(), [props.ports])
  const ide = useIdeSession(ports, props.skillId)
  const [pathMode, setPathMode] = useState<'new' | 'rename' | null>(null)
  const [pathInput, setPathInput] = useState('')
  const [pathError, setPathError] = useState<string | null>(null)

  const viewOptions: { value: IdeViewMode; label: string }[] = [
    { value: 'edit', label: t('skills.ide.view.edit') },
    { value: 'split', label: t('skills.ide.view.split') },
    { value: 'preview', label: t('skills.ide.view.preview') },
  ]

  const startNewFile = () => {
    setPathMode('new')
    setPathInput('')
    setPathError(null)
  }

  const startRename = () => {
    if (!ide.activePath) return
    setPathMode('rename')
    setPathInput(ide.activePath)
    setPathError(null)
  }

  const commitPathAction = () => {
    const ok =
      pathMode === 'new'
        ? ide.createFile(pathInput)
        : pathMode === 'rename' && ide.activePath
          ? ide.renameFile(ide.activePath, pathInput)
          : false
    if (!ok) {
      setPathError(t('skills.ide.file.invalidPath'))
      return
    }
    setPathMode(null)
    setPathInput('')
    setPathError(null)
  }

  return (
    <div className="flex h-full flex-col">
      <header className="flex h-12 items-center gap-2 border-b border-line bg-surface px-3">
        <Button variant="ghost" size="icon-sm" onClick={ide.toggleExplorer} aria-label={t('skills.ide.shortcut.toggleExplorer')}>
          <PanelLeft />
        </Button>
        <div className="min-w-0 flex-1">
          <h1 className="truncate text-body font-semibold text-fg">
            {ide.skillName || t('skills.ide.title')}
          </h1>
          <p className="truncate text-caption text-muted">{ide.skillId}</p>
        </div>
        <Segmented options={viewOptions} value={ide.view} onValueChange={(value) => ide.setView(value)} />
        <Button
          variant="ghost"
          size="sm"
          disabled={ide.readonly || ide.dirtyCount === 0 || ide.conflict.status === 'submitting'}
          onClick={ide.discardAll}
        >
          {t('skills.ide.action.discardAll')}
        </Button>
        <Button
          variant="default"
          size="sm"
          disabled={ide.readonly || ide.dirtyCount === 0 || ide.conflict.status === 'submitting'}
          onClick={() => void ide.save()}
        >
          {t('skills.ide.action.save')}
        </Button>
      </header>

      {ide.saveError ? (
        <div role="alert" className="border-b border-line bg-danger-soft px-3 py-1.5 text-caption text-danger">
          {t('skills.ide.saveFailed')}
        </div>
      ) : null}

      {pathMode !== null ? (
        <div className="flex items-center gap-2 border-b border-line bg-sunken px-3 py-2">
          <Input
            className="max-w-sm"
            placeholder={pathMode === 'new' ? 'references/guide.md' : t('skills.ide.file.rename')}
            value={pathInput}
            onChange={(event) => {
              setPathInput(event.target.value)
              setPathError(null)
            }}
            onKeyDown={(event) => {
              if (event.key === 'Enter') {
                event.preventDefault()
                commitPathAction()
              } else if (event.key === 'Escape') {
                setPathMode(null)
                setPathError(null)
              }
            }}
          />
          <Button variant="default" size="sm" onClick={commitPathAction}>
            {t('skills.common.confirm')}
          </Button>
          <Button
            variant="ghost"
            size="sm"
            onClick={() => {
              setPathMode(null)
              setPathError(null)
            }}
          >
            {t('skills.common.cancel')}
          </Button>
          {pathError ? <span className="text-caption text-danger">{pathError}</span> : null}
        </div>
      ) : null}

      <div className="flex min-h-0 flex-1">
        {ide.explorerOpen ? (
          <IdeExplorer
            files={ide.files}
            activePath={ide.activePath}
            width={ide.explorerWidth}
            quickOpenSignal={ide.quickOpenSignal}
            disabled={ide.readonly}
            onOpen={ide.openFile}
            onNewFile={startNewFile}
            onRename={startRename}
            onDelete={() => {
              if (ide.activePath) ide.deleteFile(ide.activePath)
            }}
          />
        ) : null}

        <main className="flex min-w-0 flex-1 flex-col">
          <IdeTabs tabs={ide.tabs} activePath={ide.activePath} onSelect={ide.openFile} onClose={ide.closeFile} />
          <IdeEditor
            view={ide.view}
            content={ide.activeContent}
            readonly={ide.readonly}
            activePath={ide.activePath}
            onChange={ide.updateContent}
          />
        </main>
      </div>

      <IdeStatusBar dirtyCount={ide.dirtyCount} readonly={ide.readonly} language={ide.activeLanguage} />

      <IdeConflictDialog
        conflict={ide.conflict}
        onAdoptServer={ide.adoptServer}
        onKeepDraft={() => ide.requestResolution('keepDraft')}
        onExportDraft={() => {
          const files = ide.exportDraft()
          const blob = new Blob([JSON.stringify({ skillId: ide.skillId, files }, null, 2)], {
            type: 'application/json',
          })
          const url = device.download.createObjectUrl(blob)
          try {
            device.download.triggerDownload(url, `skill-${ide.skillId}-draft.json`)
          } finally {
            setTimeout(() => device.download.revokeObjectUrl(url), 1000)
          }
          ide.cancelResolution()
        }}
        onConfirm={() => void ide.save()}
        onCancel={ide.cancelResolution}
      />
    </div>
  )
}
