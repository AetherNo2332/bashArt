import { useRef, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Notice } from '@/shared/ui/notice'
import type { AdminPorts } from '../model/ports'
import {
  initialVersionChoiceId,
  type SkillSearchOption,
  skillVersionChoices,
} from '../model/skill-curation-options'
import type { AdminSkillDetail } from '../model/types'
import { SkillSearchPicker } from './skill-search-picker'
import { SkillVersionSelect } from './skill-version-select'

interface DetailLoadState {
  status: 'idle' | 'loading' | 'ready' | 'missing'
  detail: AdminSkillDetail | null
}

export interface SkillDefaultsComposerProps {
  ports: AdminPorts
  existingSkillIds: readonly string[]
  loadSkillDetail: (
    skillId: string,
    options?: { force?: boolean },
  ) => Promise<AdminSkillDetail | null>
  onAdd: (skillId: string, versionId: string) => void
}

/**
 * Add-default-skill composer: keyword search -> pick a skill -> load its
 * versions -> choose a concrete version -> add to the local draft. Saving the
 * draft still goes through the existing CAS path in `useSkillCuration`.
 */
export function SkillDefaultsComposer(props: SkillDefaultsComposerProps) {
  const t = useT()
  const [picked, setPicked] = useState<SkillSearchOption | null>(null)
  const [detailState, setDetailState] = useState<DetailLoadState>({ status: 'idle', detail: null })
  const [versionId, setVersionId] = useState('')
  const requestRef = useRef(0)

  const loadPicked = (option: SkillSearchOption, force: boolean) => {
    const seq = ++requestRef.current
    setDetailState({ status: 'loading', detail: null })
    setVersionId('')
    void props.loadSkillDetail(option.id, { force }).then((detail) => {
      if (seq !== requestRef.current) return
      if (!detail) {
        setDetailState({ status: 'missing', detail: null })
        return
      }
      setDetailState({ status: 'ready', detail })
      setVersionId(initialVersionChoiceId(detail))
    })
  }

  const handlePick = (option: SkillSearchOption) => {
    setPicked(option)
    loadPicked(option, true)
  }

  const detail = detailState.status === 'ready' ? detailState.detail : null
  const choices = detail ? skillVersionChoices(detail, versionId) : []
  const selectedChoice = choices.find((choice) => choice.id === versionId) ?? null
  const duplicate = picked !== null && props.existingSkillIds.includes(picked.id)
  const canAdd = picked !== null && detail !== null && selectedChoice !== null && !duplicate

  const handleAdd = () => {
    if (!picked || !detail || !selectedChoice || duplicate) return
    props.onAdd(picked.id, selectedChoice.id)
    requestRef.current += 1
    setPicked(null)
    setDetailState({ status: 'idle', detail: null })
    setVersionId('')
  }

  return (
    <section
      data-defaults-composer
      className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4"
    >
      <div className="flex flex-col gap-1">
        <h2 className="text-ui font-semibold text-fg">
          {t('admin.skillCuration.defaults.composer.title')}
        </h2>
        <p className="text-caption text-muted">
          {t('admin.skillCuration.defaults.composer.hint')}
        </p>
      </div>

      <div className="flex flex-wrap items-start gap-2">
        <SkillSearchPicker
          ports={props.ports}
          name="defaults"
          className="relative min-w-64"
          value={picked?.id ?? ''}
          onChange={handlePick}
          placeholder={t('admin.skillCuration.picker.choose')}
          ariaLabel={t('admin.skillCuration.picker.label')}
        />

        {detailState.status === 'loading' ? (
          <p data-defaults-version-loading className="text-caption text-muted">
            {t('admin.skillCuration.version.loading')}
          </p>
        ) : null}

        {detailState.status === 'missing' ? (
          <Notice tone="danger">
            <span className="flex flex-wrap items-center gap-2">
              <span data-defaults-version-failed>
                {t('admin.skillCuration.version.failed')}
              </span>
              {picked ? (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  data-defaults-version-retry
                  onClick={() => loadPicked(picked, true)}
                >
                  {t('admin.skillCuration.picker.retry')}
                </Button>
              ) : null}
            </span>
          </Notice>
        ) : null}

        {detail ? (
          <SkillVersionSelect
            name="defaults"
            className="relative min-w-44"
            detail={detail}
            value={versionId}
            onChange={setVersionId}
            ariaLabel={t('admin.skillCuration.version.label')}
            placeholder={t('admin.skillCuration.version.choose')}
          />
        ) : null}

        <Button
          type="button"
          variant="outline"
          size="sm"
          data-defaults-add
          disabled={!canAdd}
          onClick={handleAdd}
        >
          {t('admin.skillCuration.defaults.action.add')}
        </Button>
      </div>

      {duplicate ? (
        <p data-defaults-duplicate className="text-caption text-warning">
          {t('admin.skillCuration.defaults.composer.duplicate')}
        </p>
      ) : null}

      {detail && !detail.currentVersionId.trim() ? (
        <p data-defaults-version-fallback className="text-caption text-muted">
          {t('admin.skillCuration.version.emptyHint')}
        </p>
      ) : null}
    </section>
  )
}
