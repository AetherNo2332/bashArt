import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Switch } from '@/shared/ui/switch'
import { Tag } from '@/shared/ui/tag'
import { Textarea } from '@/shared/ui/textarea'
import type { AdminConfigData } from '../hooks/use-admin-data'
import { useResponseInterception } from '../hooks/use-response-interception'
import type { AdminPorts } from '../model/ports'
import {
  INTERCEPTION_MAX_CONTAINS_RUNES,
  INTERCEPTION_MAX_RULES,
  INTERCEPTION_MAX_REPLACE_RUNES,
  type InterceptionFieldError,
  type InterceptionPreviewReason,
  type InterceptionRuleDraft,
} from '../model/response-interception-form'
import type { AdminConfig } from '../model/types'

/**
 * 模型响应拦截管理面（policysettings `response_interception` 键）：
 * 行内规则表（增行 / 删行 / 就地编辑）+ 本地预览，保存走策略端点并带 `expected_revision` CAS。
 *
 * 字段形状由 `@/capabilities/policysettings` 的 `RESPONSE_INTERCEPTION_SHAPE` 持有
 * （开关 `enabled` + 规则数组 `rules[{contains, replace}]`）；视图只做绑定与求值结果呈现。
 * 视图只消费 hook 状态与端口结果，不直接取数 / 拼 wire。
 */

const ERROR_KEY: Record<InterceptionFieldError, MessageKey> = {
  required: 'admin.responseInterception.error.required',
  tooLong: 'admin.responseInterception.error.tooLong',
}

const PREVIEW_KEY: Record<InterceptionPreviewReason, MessageKey> = {
  disabled: 'admin.responseInterception.preview.disabled',
  noRules: 'admin.responseInterception.preview.noRules',
  emptySample: 'admin.responseInterception.preview.emptySample',
  matched: 'admin.responseInterception.preview.matched',
  noMatch: 'admin.responseInterception.preview.noMatch',
}

function RuleRow(props: {
  index: number
  rule: InterceptionRuleDraft
  errors: { contains?: InterceptionFieldError; replace?: InterceptionFieldError }
  hit: boolean
  locked: boolean
  onChange: (key: keyof InterceptionRuleDraft, value: string) => void
  onRemove: () => void
}) {
  const t = useT()
  const containsErrorId = `ri-rule-${props.index}-contains-error`
  const replaceErrorId = `ri-rule-${props.index}-replace-error`

  const errorText = (code: InterceptionFieldError, max: number): string =>
    code === 'tooLong'
      ? t(ERROR_KEY[code], { max: String(max) })
      : t(ERROR_KEY[code])

  return (
    <div className="flex flex-col gap-1.5 border-b border-line-subtle pb-3 last:border-b-0 last:pb-0">
      <div className="flex flex-wrap items-start gap-2">
        <span className="w-12 shrink-0 pt-2 text-caption text-muted">
          {t('admin.responseInterception.rule.ordinal', { index: String(props.index + 1) })}
        </span>
        <div className="flex min-w-48 flex-1 flex-col gap-1">
          <Input
            value={props.rule.contains}
            disabled={props.locked}
            aria-label={t('admin.responseInterception.column.contains')}
            aria-invalid={props.errors.contains === undefined ? undefined : true}
            aria-describedby={props.errors.contains === undefined ? undefined : containsErrorId}
            onChange={(event) => props.onChange('contains', event.target.value)}
          />
          {props.errors.contains ? (
            <p id={containsErrorId} className="text-caption text-danger">
              {errorText(props.errors.contains, INTERCEPTION_MAX_CONTAINS_RUNES)}
            </p>
          ) : null}
        </div>
        <div className="flex min-w-48 flex-1 flex-col gap-1">
          <Input
            value={props.rule.replace}
            disabled={props.locked}
            aria-label={t('admin.responseInterception.column.replace')}
            aria-invalid={props.errors.replace === undefined ? undefined : true}
            aria-describedby={props.errors.replace === undefined ? undefined : replaceErrorId}
            onChange={(event) => props.onChange('replace', event.target.value)}
          />
          {props.errors.replace ? (
            <p id={replaceErrorId} className="text-caption text-danger">
              {errorText(props.errors.replace, INTERCEPTION_MAX_REPLACE_RUNES)}
            </p>
          ) : null}
        </div>
        <div className="flex items-center gap-1 pt-1">
          {props.hit ? <Tag tone="success">{t('admin.responseInterception.preview.hitTag')}</Tag> : null}
          <Button variant="ghost" size="sm" disabled={props.locked} onClick={props.onRemove}>
            {t('admin.responseInterception.removeRule')}
          </Button>
        </div>
      </div>
    </div>
  )
}

export function ResponseInterceptionPane(props: {
  config: AdminConfig
  data: AdminConfigData
  ports: AdminPorts
}) {
  const t = useT()
  const scope = props.config.policyKey ?? props.config.id
  const onReload = props.data.reload
  const ctrl = useResponseInterception(
    props.ports,
    scope,
    props.data.record,
    onReload ?? ((): void => {}),
  )
  const { form } = ctrl

  if (form === null) {
    return (
      <EmptyState
        variant="muted"
        title={t('admin.responseInterception.unavailable')}
        description={t('admin.responseInterception.description')}
      />
    )
  }

  const locked = ctrl.saving
  const hasErrors = ctrl.errors.tooManyRules || Object.keys(ctrl.errors.rules).length > 0
  const previewTone =
    ctrl.preview.reason === 'disabled' || ctrl.preview.reason === 'noRules' ? 'warning' : 'info'

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <label className="flex items-center gap-2 text-ui text-fg">
          <Switch
            checked={form.enabled}
            disabled={locked}
            onCheckedChange={ctrl.patchEnabled}
            aria-label={t('admin.responseInterception.enabled')}
          />
          {t('admin.responseInterception.enabled')}
        </label>
        {ctrl.revision === null ? null : (
          <Tag tone="default">
            {t('admin.responseInterception.revision', { revision: String(ctrl.revision) })}
          </Tag>
        )}
      </div>

      <Notice tone="info">{t('admin.responseInterception.hint.enabled')}</Notice>

      <div className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="text-caption font-semibold text-muted">
            {t('admin.responseInterception.section.rules')}
          </p>
          <Button variant="outline" size="sm" disabled={locked || !ctrl.canAddRule} onClick={ctrl.addRule}>
            {t('admin.responseInterception.addRule')}
          </Button>
        </div>

        <p className="text-caption text-muted">
          {t('admin.responseInterception.hint.limit', {
            max: String(INTERCEPTION_MAX_RULES),
            count: String(form.rules.length),
          })}
        </p>

        {form.rules.length === 0 ? (
          <p className="text-caption text-muted">{t('admin.responseInterception.rules.empty')}</p>
        ) : (
          <div className="flex flex-col gap-3">
            <div className="flex flex-wrap items-center gap-2">
              <span className="w-12 shrink-0" />
              <span className="min-w-48 flex-1 text-caption text-muted">
                {t('admin.responseInterception.column.contains')}
              </span>
              <span className="min-w-48 flex-1 text-caption text-muted">
                {t('admin.responseInterception.column.replace')}
              </span>
              <span className="w-24 shrink-0" />
            </div>
            {form.rules.map((rule, index) => (
              <RuleRow
                key={index}
                index={index}
                rule={rule}
                errors={ctrl.errors.rules[index] ?? {}}
                hit={ctrl.preview.matchedIndex === index}
                locked={locked}
                onChange={(key, value) => ctrl.patchRule(index, key, value)}
                onRemove={() => ctrl.removeRule(index)}
              />
            ))}
          </div>
        )}

        {ctrl.errors.tooManyRules ? (
          <p className="text-caption text-danger">
            {t('admin.responseInterception.error.tooManyRules', {
              max: String(INTERCEPTION_MAX_RULES),
              count: String(form.rules.length),
            })}
          </p>
        ) : null}
      </div>

      <div className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <p className="text-caption font-semibold text-muted">
          {t('admin.responseInterception.section.preview')}
        </p>
        <p className="text-caption text-muted">{t('admin.responseInterception.preview.hint')}</p>
        <Textarea
          rows={3}
          value={ctrl.sample}
          disabled={locked}
          placeholder={t('admin.responseInterception.preview.samplePlaceholder')}
          aria-label={t('admin.responseInterception.preview.sample')}
          onChange={(event) => ctrl.patchSample(event.target.value)}
        />
        <Notice tone={previewTone}>
          {t(PREVIEW_KEY[ctrl.preview.reason], {
            index:
              ctrl.preview.matchedIndex === null ? '' : String(ctrl.preview.matchedIndex + 1),
          })}
        </Notice>
        {ctrl.preview.reason === 'matched' || ctrl.preview.reason === 'noMatch' ? (
          <div className="flex flex-col gap-1">
            <p className="text-caption text-muted">
              {t('admin.responseInterception.preview.output')}
            </p>
            <div className="whitespace-pre-wrap break-words rounded-md border border-line bg-app p-3 text-ui text-fg">
              {ctrl.preview.output}
            </div>
          </div>
        ) : null}
      </div>

      {ctrl.notice ? (
        <Notice tone={ctrl.notice.tone}>
          {t(ctrl.notice.messageKey)}
          {ctrl.notice.detail ? ': ' + ctrl.notice.detail : ''}
        </Notice>
      ) : null}

      {ctrl.dirty ? <Notice tone="warning">{t('admin.responseInterception.dirtyHint')}</Notice> : null}

      <div className="flex flex-wrap items-center gap-2">
        <Button
          variant="default"
          size="sm"
          disabled={!ctrl.canSave || !ctrl.dirty || hasErrors}
          onClick={ctrl.save}
        >
          {ctrl.saving
            ? t('admin.responseInterception.saving')
            : t('admin.responseInterception.save')}
        </Button>
        <Button variant="ghost" size="sm" disabled={locked || !ctrl.dirty} onClick={ctrl.discard}>
          {t('admin.responseInterception.discard')}
        </Button>
        <Button variant="ghost" size="sm" disabled={locked} onClick={ctrl.reload}>
          {t('admin.responseInterception.reload')}
        </Button>
      </div>
    </div>
  )
}
