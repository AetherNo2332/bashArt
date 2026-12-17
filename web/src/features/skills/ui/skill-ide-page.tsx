import { useMemo } from 'react'
import { PanelLeft } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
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

/** 技能工作台 IDE 页面：只做编排，文件 / 标签 / 脏检查 / 冲突状态机经 hooks 与 model。 */
export function SkillIdePage(props: SkillIdePageProps) {
  const t = useT()
  const ports = useMemo(() => props.ports ?? createUnavailableSkillsPorts(), [props.ports])
  const ide = useIdeSession(ports, props.skillId)

  const viewOptions: { value: IdeViewMode; label: string }[] = [
    { value: 'edit', label: t('skills.ide.view.edit') },
    { value: 'split', label: t('skills.ide.view.split') },
    { value: 'preview', label: t('skills.ide.view.preview') },
  ]

  return (
    <div className="flex h-full flex-col">
      <header className="flex h-12 items-center gap-2 border-b border-line bg-surface px-3">
        <Button variant="ghost" size="icon-sm" onClick={ide.toggleExplorer} aria-label={t('skills.ide.shortcut.toggleExplorer')}>
          <PanelLeft />
        </Button>
        <div className="min-w-0 flex-1">
          <h1 className="truncate text-heading font-semibold text-fg">{t('skills.ide.title')}</h1>
          <p className="truncate text-caption text-muted">{ide.skillId}</p>
        </div>
        <Segmented options={viewOptions} value={ide.view} onValueChange={(value) => ide.setView(value)} />
        <Button
          variant="ghost"
          size="sm"
          disabled={ide.readonly || ide.dirtyCount === 0}
          onClick={ide.discardAll}
        >
          {t('skills.ide.action.discardAll')}
        </Button>
        <Button
          variant="default"
          size="sm"
          disabled={ide.readonly || ide.dirtyCount === 0}
          onClick={() => void ide.save()}
        >
          {t('skills.ide.action.save')}
        </Button>
      </header>

      <div className="flex min-h-0 flex-1">
        {ide.explorerOpen ? (
          <IdeExplorer
            files={ide.files}
            activePath={ide.activePath}
            width={ide.explorerWidth}
            quickOpenSignal={ide.quickOpenSignal}
            disabled={ide.readonly}
            onOpen={ide.openFile}
            onNewFile={() => undefined}
            onNewFolder={() => undefined}
            onRename={() => undefined}
            onDelete={() => undefined}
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

      <IdeStatusBar dirtyCount={ide.dirtyCount} readonly={ide.readonly} />

      <IdeConflictDialog
        conflict={ide.conflict}
        onAdoptServer={ide.adoptServer}
        onKeepDraft={() => ide.requestResolution('keepDraft')}
        onExportDraft={() => {
          ide.exportDraft()
          ide.cancelResolution()
        }}
        onConfirm={() => void ide.save()}
        onCancel={ide.cancelResolution}
      />
    </div>
  )
}
