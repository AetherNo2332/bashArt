import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Notice } from '@/shared/ui/notice'
import { Segmented } from '@/shared/ui/segmented'
import { Switch } from '@/shared/ui/switch'
import { useSkillCuration } from '../hooks/use-skill-curation'
import { StatCard } from './controls/stat-card'
import { StatusBadge } from './controls/status-badge'
import type { AdminPorts } from '../model/ports'
import type { AdminSkillDefaultScope } from '../model/types'

/**
 * 后台「技能分类与默认配置」双页签面板：
 * - Tab 1：策划树（roots / categories / assignments）CAS 保存；
 * - Tab 2：AgentSkillDefaults（global / canvas / drama）增删改序启停、dangling 告警与 token 估算、CAS 保存。
 */
export function SkillCurationPanel(props: { ports: AdminPorts }) {
  const t = useT()
  const state = useSkillCuration(props.ports)

  const tabOptions = [
    { value: 'curation' as const, label: t('admin.skillCuration.tab.curation') },
    { value: 'defaults' as const, label: t('admin.skillCuration.tab.defaults') },
  ]

  const scopeOptions = [
    { value: 'global' as const, label: t('admin.skillCuration.defaults.scope.global') },
    { value: 'platform' as const, label: t('admin.skillCuration.defaults.scope.platform') },
    { value: 'canvas' as const, label: t('admin.skillCuration.defaults.scope.canvas') },
    { value: 'drama' as const, label: t('admin.skillCuration.defaults.scope.drama') },
  ]

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Segmented
          options={tabOptions}
          value={state.tab}
          onValueChange={(next) => {
            state.setNotice(null)
            state.setTab(next)
          }}
          aria-label={t('admin.config.skill-curation.title')}
        />
      </div>

      {state.notice ? (
        <Notice tone={state.notice.tone}>
          {t(state.notice.messageKey)}
          {state.notice.detail ? ` · ${state.notice.detail}` : ''}
        </Notice>
      ) : null}

      {state.tab === 'curation' ? (
        state.curationLoading ? (
          <p className="text-caption text-muted">{t('admin.common.loading')}</p>
        ) : state.curationFailed ? (
          <div className="flex flex-col gap-3">
            <Notice tone="danger">{t('admin.skillCuration.loadFailed')}</Notice>
            <div>
              <Button variant="ghost" size="sm" onClick={() => void state.loadCuration()}>
                {t('admin.skills.action.refresh')}
              </Button>
            </div>
          </div>
        ) : (
          <div className="flex flex-col gap-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="font-mono text-caption text-muted">
                v{state.curationRevision}
              </span>
              <div className="flex items-center gap-2">
                <Button variant="ghost" size="sm" onClick={() => void state.loadCuration()}>
                  {t('admin.skills.action.refresh')}
                </Button>
                <Button
                  variant="default"
                  size="sm"
                  disabled={state.savingCuration}
                  onClick={() => void state.saveCuration()}
                >
                  {t('admin.common.save')}
                </Button>
              </div>
            </div>

            {/* Roots */}
            <section className="flex flex-col gap-2 rounded-md border border-line bg-surface p-4">
              <div className="flex items-center justify-between">
                <h2 className="text-ui font-semibold text-fg">
                  {t('admin.skillCuration.section.roots')}
                </h2>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() =>
                    state.setRoots((prev) => [
                      ...prev,
                      {
                        id: '',
                        rootTag: '',
                        label: '',
                        icon: '',
                        sortOrder: prev.length,
                        enabled: true,
                      },
                    ])
                  }
                >
                  {t('admin.skillCuration.action.addRoot')}
                </Button>
              </div>
              {state.roots.length === 0 ? (
                <p className="text-caption text-muted">{t('admin.common.emptyTitle')}</p>
              ) : (
                state.roots.map((root, idx) => (
                  <div key={idx} className="grid gap-2 sm:grid-cols-[1fr_1fr_1fr_100px_auto_auto] items-center">
                    <Input
                      value={root.id}
                      placeholder={t('admin.skillCuration.field.id')}
                      onChange={(event) =>
                        state.setRoots((prev) =>
                          prev.map((item, i) => (i === idx ? { ...item, id: event.target.value } : item)),
                        )
                      }
                    />
                    <Input
                      value={root.rootTag}
                      placeholder={t('admin.skillCuration.field.rootTag')}
                      onChange={(event) =>
                        state.setRoots((prev) =>
                          prev.map((item, i) =>
                            i === idx ? { ...item, rootTag: event.target.value } : item,
                          ),
                        )
                      }
                    />
                    <Input
                      value={root.label}
                      placeholder={t('admin.skillCuration.field.label')}
                      onChange={(event) =>
                        state.setRoots((prev) =>
                          prev.map((item, i) =>
                            i === idx ? { ...item, label: event.target.value } : item,
                          ),
                        )
                      }
                    />
                    <InputNumber
                      value={root.sortOrder}
                      min={0}
                      onChange={(next) =>
                        state.setRoots((prev) =>
                          prev.map((item, i) =>
                            i === idx ? { ...item, sortOrder: next ?? 0 } : item,
                          ),
                        )
                      }
                    />
                    <Switch
                      checked={root.enabled}
                      onCheckedChange={(checked) =>
                        state.setRoots((prev) =>
                          prev.map((item, i) => (i === idx ? { ...item, enabled: checked } : item)),
                        )
                      }
                    />
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => state.setRoots((prev) => prev.filter((_, i) => i !== idx))}
                    >
                      {t('admin.common.delete')}
                    </Button>
                  </div>
                ))
              )}
            </section>

            {/* Categories */}
            <section className="flex flex-col gap-2 rounded-md border border-line bg-surface p-4">
              <div className="flex items-center justify-between">
                <h2 className="text-ui font-semibold text-fg">
                  {t('admin.skillCuration.section.categories')}
                </h2>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() =>
                    state.setCategories((prev) => [
                      ...prev,
                      { id: '', rootTag: '', name: '', sortOrder: prev.length, enabled: true },
                    ])
                  }
                >
                  {t('admin.skillCuration.action.addCategory')}
                </Button>
              </div>
              {state.categories.length === 0 ? (
                <p className="text-caption text-muted">{t('admin.common.emptyTitle')}</p>
              ) : (
                state.categories.map((cat, idx) => (
                  <div key={idx} className="grid gap-2 sm:grid-cols-[1fr_1fr_1fr_100px_auto_auto] items-center">
                    <Input
                      value={cat.id}
                      placeholder={t('admin.skillCuration.field.id')}
                      onChange={(event) =>
                        state.setCategories((prev) =>
                          prev.map((item, i) => (i === idx ? { ...item, id: event.target.value } : item)),
                        )
                      }
                    />
                    <Input
                      value={cat.rootTag}
                      placeholder={t('admin.skillCuration.field.rootTag')}
                      onChange={(event) =>
                        state.setCategories((prev) =>
                          prev.map((item, i) =>
                            i === idx ? { ...item, rootTag: event.target.value } : item,
                          ),
                        )
                      }
                    />
                    <Input
                      value={cat.name}
                      placeholder={t('admin.field.name')}
                      onChange={(event) =>
                        state.setCategories((prev) =>
                          prev.map((item, i) =>
                            i === idx ? { ...item, name: event.target.value } : item,
                          ),
                        )
                      }
                    />
                    <InputNumber
                      value={cat.sortOrder}
                      min={0}
                      onChange={(next) =>
                        state.setCategories((prev) =>
                          prev.map((item, i) =>
                            i === idx ? { ...item, sortOrder: next ?? 0 } : item,
                          ),
                        )
                      }
                    />
                    <Switch
                      checked={cat.enabled}
                      onCheckedChange={(checked) =>
                        state.setCategories((prev) =>
                          prev.map((item, i) => (i === idx ? { ...item, enabled: checked } : item)),
                        )
                      }
                    />
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() =>
                        state.setCategories((prev) => prev.filter((_, i) => i !== idx))
                      }
                    >
                      {t('admin.common.delete')}
                    </Button>
                  </div>
                ))
              )}
            </section>

            {/* Assignments */}
            <section className="flex flex-col gap-2 rounded-md border border-line bg-surface p-4">
              <div className="flex items-center justify-between">
                <h2 className="text-ui font-semibold text-fg">
                  {t('admin.skillCuration.section.assignments')}
                </h2>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() =>
                    state.setAssignments((prev) => [
                      ...prev,
                      { skillId: '', rootTag: '', categoryId: '' },
                    ])
                  }
                >
                  {t('admin.skillCuration.action.addAssignment')}
                </Button>
              </div>
              {state.assignments.length === 0 ? (
                <p className="text-caption text-muted">{t('admin.common.emptyTitle')}</p>
              ) : (
                state.assignments.map((assignment, idx) => (
                  <div key={idx} className="grid gap-2 sm:grid-cols-[1fr_1fr_1fr_auto] items-center">
                    <Input
                      value={assignment.skillId}
                      placeholder={t('admin.skillCuration.field.skillId')}
                      onChange={(event) =>
                        state.setAssignments((prev) =>
                          prev.map((item, i) =>
                            i === idx ? { ...item, skillId: event.target.value } : item,
                          ),
                        )
                      }
                    />
                    <Input
                      value={assignment.rootTag}
                      placeholder={t('admin.skillCuration.field.rootTag')}
                      onChange={(event) =>
                        state.setAssignments((prev) =>
                          prev.map((item, i) =>
                            i === idx ? { ...item, rootTag: event.target.value } : item,
                          ),
                        )
                      }
                    />
                    <Input
                      value={assignment.categoryId}
                      placeholder={t('admin.skillEdit.field.categoryId')}
                      onChange={(event) =>
                        state.setAssignments((prev) =>
                          prev.map((item, i) =>
                            i === idx ? { ...item, categoryId: event.target.value } : item,
                          ),
                        )
                      }
                    />
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() =>
                        state.setAssignments((prev) => prev.filter((_, i) => i !== idx))
                      }
                    >
                      {t('admin.common.delete')}
                    </Button>
                  </div>
                ))
              )}
            </section>
          </div>
        )
      ) : (
        <div className="flex flex-col gap-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Segmented
              options={scopeOptions}
              value={state.scope}
              onValueChange={(next) => {
                state.setNotice(null)
                state.setScope(next as AdminSkillDefaultScope)
              }}
              aria-label={t('admin.skillCuration.defaults.scopeLabel')}
            />
            <div className="flex items-center gap-2">
              <span className="font-mono text-caption text-muted">
                v{state.defaultsRevision}
              </span>
              <Button
                variant="ghost"
                size="sm"
                onClick={() => void state.loadDefaults(state.scope)}
              >
                {t('admin.skills.action.refresh')}
              </Button>
              <Button
                variant="default"
                size="sm"
                disabled={state.savingDefaults || state.defaultsFailed}
                onClick={() => void state.saveDefaults()}
              >
                {t('admin.common.save')}
              </Button>
            </div>
          </div>

          {state.defaultsLoading ? (
            <p className="text-caption text-muted">{t('admin.common.loading')}</p>
          ) : state.defaultsFailed ? (
            <Notice tone="danger">{t('admin.skillCuration.defaults.loadFailed')}</Notice>
          ) : (
            <>
              <div className="grid gap-3 sm:grid-cols-3">
                <StatCard
                  label={t('admin.skillCuration.defaults.stats.tokens')}
                  value={String(state.defaultsSnapshot?.estimatedTokens ?? 0)}
                />
                <StatCard
                  label={t('admin.skillCuration.defaults.stats.bytes')}
                  value={String(state.defaultsSnapshot?.totalBytes ?? 0)}
                />
                <StatCard
                  label={t('admin.skillCuration.defaults.stats.dangling')}
                  value={String(state.defaultsSnapshot?.danglingCount ?? 0)}
                />
              </div>

              {(state.defaultsSnapshot?.danglingCount ?? 0) > 0 ? (
                <Notice tone="warning">
                  {t('admin.skillCuration.defaults.danglingWarning', {
                    count: state.defaultsSnapshot?.danglingCount ?? 0,
                  })}
                </Notice>
              ) : null}

              <div className="flex flex-wrap items-center gap-2 rounded-md border border-line bg-surface p-3">
                <Input
                  value={state.newSkillId}
                  placeholder={t('admin.skillCuration.field.skillId')}
                  aria-label={t('admin.skillCuration.field.skillId')}
                  className="max-w-56"
                  onChange={(event) => state.setNewSkillId(event.target.value)}
                />
                <Input
                  value={state.newVersionId}
                  placeholder={t('admin.skillCuration.defaults.field.versionId')}
                  aria-label={t('admin.skillCuration.defaults.field.versionId')}
                  className="max-w-56"
                  onChange={(event) => state.setNewVersionId(event.target.value)}
                />
                <Button variant="outline" size="sm" onClick={state.addDefaultItem}>
                  {t('admin.skillCuration.defaults.action.add')}
                </Button>
              </div>

              {state.defaultsItems.length === 0 ? (
                <EmptyState
                  title={t('admin.common.emptyTitle')}
                  description={t('admin.skillCuration.defaults.emptyHint')}
                />
              ) : (
                <div className="overflow-x-auto rounded-md border border-line bg-surface">
                  <table className="w-full border-collapse text-ui">
                    <thead>
                      <tr className="border-b border-line bg-raised">
                        <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                          {t('admin.skillCuration.field.skillId')}
                        </th>
                        <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                          {t('admin.column.status')}
                        </th>
                        <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
                          {t('admin.skillCuration.defaults.stats.tokens')}
                        </th>
                        <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                          {t('admin.field.enabled')}
                        </th>
                        <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
                          {t('admin.common.actions')}
                        </th>
                      </tr>
                    </thead>
                    <tbody>
                      {state.defaultsItems.map((item, idx) => (
                        <tr
                          key={item.skillId}
                          className="h-11 border-b border-line last:border-b-0 hover:bg-raised"
                        >
                          <td className="px-3 py-2">
                            <div className="flex flex-col">
                              <span className="font-mono text-caption text-fg">{item.skillId}</span>
                              {item.skillName ? (
                                <span className="text-caption text-muted">{item.skillName}</span>
                              ) : null}
                            </div>
                          </td>
                          <td className="px-3 py-2">
                            {item.dangling ? (
                              <StatusBadge status="dangling" />
                            ) : (
                              <StatusBadge status={item.skillStatus || 'ok'} />
                            )}
                          </td>
                          <td className="px-3 py-2 text-right text-caption text-fg">
                            {item.estimatedTokens}
                          </td>
                          <td className="px-3 py-2">
                            <Switch
                              checked={item.enabled}
                              onCheckedChange={(checked) =>
                                state.toggleDefaultItem(item.skillId, checked)
                              }
                            />
                          </td>
                          <td className="px-3 py-2">
                            <div className="flex justify-end gap-1">
                              <Button
                                variant="ghost"
                                size="sm"
                                disabled={idx === 0}
                                onClick={() => state.moveDefaultItem(idx, -1)}
                              >
                                {t('admin.action.moveUp')}
                              </Button>
                              <Button
                                variant="ghost"
                                size="sm"
                                disabled={idx === state.defaultsItems.length - 1}
                                onClick={() => state.moveDefaultItem(idx, 1)}
                              >
                                {t('admin.action.moveDown')}
                              </Button>
                              <Button
                                variant="danger"
                                size="sm"
                                onClick={() => state.removeDefaultItem(item.skillId)}
                              >
                                {t('admin.common.delete')}
                              </Button>
                            </div>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </>
          )}
        </div>
      )}
    </div>
  )
}
