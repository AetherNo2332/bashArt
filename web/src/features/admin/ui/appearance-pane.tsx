import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Textarea } from '@/shared/ui/textarea'
import type { AdminConfigData } from '../hooks/use-admin-data'
import { useAppearanceSettings } from '../hooks/use-appearance-settings'
import type { AdminPorts } from '../model/ports'
import {
  APPEARANCE_UPDATE_BLOCK_TYPES,
  APPEARANCE_UPDATE_LAYOUTS,
  isAppearanceTextBlockType,
  type AppearanceUpdateBlockType,
  type AppearanceUpdateLayout,
} from '../model/appearance-vocab'
import type {
  AppearanceUpdateBlockDraft,
  AppearanceUpdateReleaseDraft,
  UpdateBlockError,
  UpdateReleaseError,
} from '../model/appearance-updates-form'
import type { AdminConfig, AdminRow, ConfigField } from '../model/types'

/** 块类型 → 文案 key（闭词表来自能力包，此处只做 key 映射，不另列枚举）。 */
const BLOCK_TYPE_LABEL_KEY: Record<AppearanceUpdateBlockType, MessageKey> = {
  text: 'admin.appearance.block.type.text',
  image: 'admin.appearance.block.type.image',
  video: 'admin.appearance.block.type.video',
}

/** 布局 → 文案 key（闭词表来自能力包，此处只做 key 映射，不另列枚举）。 */
const BLOCK_LAYOUT_LABEL_KEY: Record<AppearanceUpdateLayout, MessageKey> = {
  full: 'admin.appearance.block.layout.full',
  half: 'admin.appearance.block.layout.half',
}

/**
 * 站点外观管理面（policysettings `site_appearance` 键）：
 * 品牌标量字段 + 版本更新公告子结构（发布 / 块增删排序、类型条件显隐、校验）同页编辑，
 * 单键 CAS 保存。视图只消费 hook 状态与端口结果，不直接取数 / 拼 wire。
 */

const ERROR_KEY: Record<UpdateBlockError, MessageKey> = {
  invalidId: 'admin.appearance.error.invalidId' as MessageKey,
  duplicateId: 'admin.appearance.error.duplicateId' as MessageKey,
  requiredText: 'admin.appearance.error.requiredText' as MessageKey,
  requiredMedia: 'admin.appearance.error.requiredMedia' as MessageKey,
  textWithMedia: 'admin.appearance.error.textWithMedia' as MessageKey,
  mediaWithText: 'admin.appearance.error.mediaWithText' as MessageKey,
  badType: 'admin.appearance.error.badType' as MessageKey,
  badLayout: 'admin.appearance.error.badLayout' as MessageKey,
  tooLongText: 'admin.appearance.error.tooLongText' as MessageKey,
  tooLongCaption: 'admin.appearance.error.tooLongCaption' as MessageKey,
  tooLongMedia: 'admin.appearance.error.tooLongMedia' as MessageKey,
}

const RELEASE_ERROR_KEY: Record<UpdateReleaseError, MessageKey> = {
  invalidId: 'admin.appearance.error.invalidId' as MessageKey,
  duplicateId: 'admin.appearance.error.duplicateId' as MessageKey,
  invalidVersion: 'admin.appearance.error.invalidVersion' as MessageKey,
  duplicateVersion: 'admin.appearance.error.duplicateVersion' as MessageKey,
  tooLongTitle: 'admin.appearance.error.tooLongTitle' as MessageKey,
  invalidDate: 'admin.appearance.error.invalidDate' as MessageKey,
  emptyBlocks: 'admin.appearance.error.emptyBlocks' as MessageKey,
  tooManyBlocks: 'admin.appearance.error.tooManyBlocks' as MessageKey,
}

function BrandFieldControl(props: {
  field: ConfigField
  value: AdminRow[string]
  disabled: boolean
  onChange: (value: AdminRow[string]) => void
}) {
  const { field, value, disabled, onChange } = props
  if (field.kind === 'switch') {
    return (
      <Switch checked={value === true} disabled={disabled} onCheckedChange={(next) => onChange(next)} />
    )
  }
  if (field.kind === 'textarea') {
    return (
      <Textarea
        rows={3}
        value={typeof value === 'string' ? value : ''}
        disabled={disabled}
        onChange={(event) => onChange(event.target.value)}
      />
    )
  }
  return (
    <Input
      value={typeof value === 'string' ? value : ''}
      disabled={disabled}
      placeholder=""
      onChange={(event) => onChange(event.target.value)}
    />
  )
}

function BlockEditor(props: {
  releaseIndex: number
  blockIndex: number
  block: AppearanceUpdateBlockDraft
  error?: UpdateBlockError
  locked: boolean
  onChange: (key: 'id' | 'type' | 'text' | 'mediaUrl' | 'caption' | 'layout', value: string) => void
  onRemove: () => void
  onMove: (direction: -1 | 1) => void
}) {
  const t = useT()
  const { block, error, locked } = props
  const isText = isAppearanceTextBlockType(block.type)
  const isMedia = !isText
  return (
    <div className="flex flex-col gap-2 rounded-md border border-line-subtle p-3">
      <div className="flex flex-wrap items-center gap-2">
        <Input
          aria-label={t('admin.appearance.block.id')}
          value={block.id}
          disabled={locked}
          placeholder={t('admin.appearance.block.id.placeholder')}
          onChange={(event) => props.onChange('id', event.target.value)}
        />
        <Select
          aria-label={t('admin.appearance.block.type')}
          value={block.type || 'text'}
          options={APPEARANCE_UPDATE_BLOCK_TYPES.map((type) => ({
            value: type,
            label: t(BLOCK_TYPE_LABEL_KEY[type]),
          }))}
          disabled={locked}
          onValueChange={(next) => props.onChange('type', next)}
        />
        <Select
          aria-label={t('admin.appearance.block.layout')}
          value={block.layout || 'full'}
          options={APPEARANCE_UPDATE_LAYOUTS.map((layout) => ({
            value: layout,
            label: t(BLOCK_LAYOUT_LABEL_KEY[layout]),
          }))}
          disabled={locked}
          onValueChange={(next) => props.onChange('layout', next)}
        />
        <div className="flex items-center gap-1">
          <Button variant="ghost" size="sm" disabled={locked} onClick={() => props.onMove(-1)}>
            ↑
          </Button>
          <Button variant="ghost" size="sm" disabled={locked} onClick={() => props.onMove(1)}>
            ↓
          </Button>
          <Button variant="ghost" size="sm" disabled={locked} onClick={props.onRemove}>
            {t('admin.appearance.block.remove')}
          </Button>
        </div>
      </div>

      {isText ? (
        <Textarea
          rows={3}
          aria-label={t('admin.appearance.block.text')}
          value={block.text}
          disabled={locked}
          placeholder={t('admin.appearance.block.text.placeholder')}
          onChange={(event) => props.onChange('text', event.target.value)}
        />
      ) : null}
      {isMedia ? (
        <Input
          aria-label={t('admin.appearance.block.mediaUrl')}
          value={block.mediaUrl}
          disabled={locked}
          placeholder={t('admin.appearance.block.mediaUrl.placeholder')}
          onChange={(event) => props.onChange('mediaUrl', event.target.value)}
        />
      ) : null}
      <Input
        aria-label={t('admin.appearance.block.caption')}
        value={block.caption}
        disabled={locked}
        placeholder={t('admin.appearance.block.caption.placeholder')}
        onChange={(event) => props.onChange('caption', event.target.value)}
      />
      {error ? <p className="text-caption text-danger">{t(ERROR_KEY[error])}</p> : null}
    </div>
  )
}

function ReleaseEditor(props: {
  index: number
  release: AppearanceUpdateReleaseDraft
  releaseError?: UpdateReleaseError
  blockErrors: Record<number, UpdateBlockError>
  locked: boolean
  controller: ReturnType<typeof useAppearanceSettings>
}) {
  const t = useT()
  const { release, releaseError, blockErrors, locked, controller } = props
  return (
    <div className="flex flex-col gap-2 rounded-md border border-line bg-surface p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="w-16 text-caption text-muted">
          {t('admin.appearance.release.ordinal', { index: String(props.index + 1) })}
        </span>
        <Input
          aria-label={t('admin.appearance.release.id')}
          value={release.id}
          disabled={locked}
          placeholder={t('admin.appearance.release.id.placeholder')}
          onChange={(event) => controller.patchRelease(props.index, 'id', event.target.value)}
        />
        <Input
          aria-label={t('admin.appearance.release.version')}
          value={release.version}
          disabled={locked}
          placeholder={t('admin.appearance.release.version.placeholder')}
          onChange={(event) => controller.patchRelease(props.index, 'version', event.target.value)}
        />
        <Input
          aria-label={t('admin.appearance.release.title')}
          value={release.title}
          disabled={locked}
          placeholder={t('admin.appearance.release.title.placeholder')}
          onChange={(event) => controller.patchRelease(props.index, 'title', event.target.value)}
        />
        <Input
          aria-label={t('admin.appearance.release.date')}
          value={release.date}
          disabled={locked}
          placeholder="YYYY-MM-DD"
          onChange={(event) => controller.patchRelease(props.index, 'date', event.target.value)}
        />
        <div className="flex items-center gap-1">
          <Button variant="ghost" size="sm" disabled={locked} onClick={() => controller.moveRelease(props.index, -1)}>
            ↑
          </Button>
          <Button variant="ghost" size="sm" disabled={locked} onClick={() => controller.moveRelease(props.index, 1)}>
            ↓
          </Button>
          <Button variant="ghost" size="sm" disabled={locked} onClick={() => controller.removeRelease(props.index)}>
            {t('admin.appearance.release.remove')}
          </Button>
        </div>
      </div>
      {releaseError ? <p className="text-caption text-danger">{t(RELEASE_ERROR_KEY[releaseError])}</p> : null}

      <div className="flex flex-col gap-2">
        {release.blocks.map((block, blockIndex) => (
          <BlockEditor
            key={blockIndex}
            releaseIndex={props.index}
            blockIndex={blockIndex}
            block={block}
            error={blockErrors[blockIndex]}
            locked={locked}
            onChange={(key, value) => controller.patchBlock(props.index, blockIndex, key, value)}
            onRemove={() => controller.removeBlock(props.index, blockIndex)}
            onMove={(direction) => controller.moveBlock(props.index, blockIndex, direction)}
          />
        ))}
      </div>
      <Button
        variant="outline"
        size="sm"
        disabled={locked}
        onClick={() => controller.addBlock(props.index)}
      >
        {t('admin.appearance.block.add')}
      </Button>
    </div>
  )
}

export function AppearancePane(props: { config: AdminConfig; data: AdminConfigData; ports: AdminPorts }) {
  const t = useT()
  const scope = props.config.policyKey ?? props.config.id
  const fields = props.config.fields ?? []
  const controller = useAppearanceSettings(props.ports, scope, fields, props.data.record, props.data.reload ?? (() => {}))

  if (props.data.status === 'unavailable') {
    return (
      <EmptyState
        variant="muted"
        title={t('admin.appearance.unavailable')}
        description={t('admin.appearance.description')}
      />
    )
  }

  const { updatesErrors } = controller
  const topLevelErrors: MessageKey[] = [
    updatesErrors.tooManyReleases ? ('admin.appearance.error.tooManyReleases' as MessageKey) : null,
    updatesErrors.enabledNoRelease ? ('admin.appearance.error.enabledNoRelease' as MessageKey) : null,
    updatesErrors.currentVersionMismatch
      ? ('admin.appearance.error.currentVersionMismatch' as MessageKey)
      : null,
    updatesErrors.totalBytesTooLong
      ? ('admin.appearance.error.totalBytesTooLong' as MessageKey)
      : null,
    updatesErrors.tooLongCurrentVersion
      ? ('admin.appearance.error.currentVersionTooLong' as MessageKey)
      : null,
  ].filter((key): key is MessageKey => key !== null)

  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-4 sm:grid-cols-2">
        {fields.map((field) => (
          <FieldRow
            key={field.key}
            label={t(field.labelKey as MessageKey)}
            hint={field.hintKey ? t(field.hintKey as MessageKey) : undefined}
            htmlFor={`appearance-${field.key}`}
          >
            <BrandFieldControl
              field={field}
              value={controller.scalar[field.key] ?? null}
              disabled={controller.saving}
              onChange={(value) => controller.patchScalar(field.key, value)}
            />
          </FieldRow>
        ))}
      </div>

      <div className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <div className="flex flex-wrap items-center gap-3">
          <label className="flex items-center gap-2 text-ui text-fg">
            <Switch
              checked={controller.updates.enabled}
              disabled={controller.saving}
              onCheckedChange={controller.patchEnabled}
              aria-label={t('admin.appearance.updatesEnabled')}
            />
            {t('admin.appearance.updatesEnabled')}
          </label>
          {controller.revision !== null ? (
            <span className="text-caption text-muted">
              {t('admin.appearance.revision', { revision: String(controller.revision) })}
            </span>
          ) : null}
        </div>

        <FieldRow label={t('admin.appearance.currentVersion')} htmlFor="appearance-current-version">
          <Input
            id="appearance-current-version"
            value={controller.updates.currentVersion}
            disabled={controller.saving}
            placeholder={t('admin.appearance.currentVersion.placeholder')}
            onChange={(event) => controller.patchCurrentVersion(event.target.value)}
          />
        </FieldRow>

        <div className="flex items-center justify-between">
          <p className="text-caption font-semibold text-muted">{t('admin.appearance.releases')}</p>
          <Button variant="outline" size="sm" disabled={controller.saving} onClick={controller.addRelease}>
            {t('admin.appearance.release.add')}
          </Button>
        </div>

        {controller.updates.releases.length === 0 ? (
          <p className="text-caption text-muted">{t('admin.appearance.releases.empty')}</p>
        ) : (
          <div className="flex flex-col gap-3">
            {controller.updates.releases.map((release, index) => (
              <ReleaseEditor
                key={index}
                index={index}
                release={release}
                releaseError={updatesErrors.releases[index]?.release}
                blockErrors={updatesErrors.releases[index]?.blocks ?? {}}
                locked={controller.saving}
                controller={controller}
              />
            ))}
          </div>
        )}

        {topLevelErrors.map((key) => (
          <p key={key} className="text-caption text-danger">
            {t(key)}
          </p>
        ))}
      </div>

      {controller.notice ? (
        <Notice tone={controller.notice.tone}>
          {t(controller.notice.messageKey)}
          {controller.notice.detail ? `: ${controller.notice.detail}` : ''}
        </Notice>
      ) : null}

      {controller.dirty ? <Notice tone="warning">{t('admin.appearance.dirtyHint')}</Notice> : null}

      <div className="flex flex-wrap items-center gap-2">
        <Button
          variant="default"
          size="sm"
          disabled={!controller.canSave || !controller.dirty}
          onClick={controller.save}
        >
          {controller.saving ? t('admin.common.saving') : t('admin.common.save')}
        </Button>
        <Button variant="ghost" size="sm" disabled={controller.saving || !controller.dirty} onClick={controller.discard}>
          {t('admin.common.reset')}
        </Button>
        <Button variant="ghost" size="sm" disabled={controller.saving} onClick={controller.reload}>
          {t('admin.appearance.reload')}
        </Button>
      </div>
    </div>
  )
}
