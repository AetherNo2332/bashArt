import { useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Textarea } from '@/shared/ui/textarea'
import { FieldRow } from '@/shared/ui/field-row'
import { Notice } from '@/shared/ui/notice'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

/**
 * RunningHub 工作流：API Key + workflow/app id + 字段映射 JSON。
 * provider 合同未对齐（B-03），拉取与保存 disabled，只渲染外壳。
 */
export function RunningHubPane(_props: PaneProps) {
  const t = useT()
  const [apiKey, setApiKey] = useState('')
  const [workflowId, setWorkflowId] = useState('')
  const [appId, setAppId] = useState('')
  const [mappingJson, setMappingJson] = useState('')

  return (
    <SettingsCard title={t('account.runninghub.title')} description={t('account.runninghub.description')}>
      <div className="grid gap-4 sm:grid-cols-2">
        <FieldRow label={t('account.runninghub.apiKey')} htmlFor="account-rh-apikey">
          <Input
            id="account-rh-apikey"
            type="password"
            value={apiKey}
            disabled
            onChange={(event) => setApiKey(event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('account.runninghub.workflowId')} htmlFor="account-rh-workflow">
          <Input
            id="account-rh-workflow"
            value={workflowId}
            disabled
            onChange={(event) => setWorkflowId(event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('account.runninghub.appId')} htmlFor="account-rh-app">
          <Input
            id="account-rh-app"
            value={appId}
            disabled
            onChange={(event) => setAppId(event.target.value)}
          />
        </FieldRow>
      </div>
      <FieldRow label={t('account.runninghub.mappingJson')} hint={t('account.runninghub.mappingHint')}>
        <Textarea
          rows={6}
          value={mappingJson}
          disabled
          placeholder={t('account.runninghub.mappingPlaceholder')}
          onChange={(event) => setMappingJson(event.target.value)}
        />
      </FieldRow>
      <div className="flex justify-end gap-2">
        <Button variant="outline" size="sm" disabled>
          {t('account.runninghub.pull')}
        </Button>
        <Button variant="default" size="sm" disabled>
          {t('account.runninghub.save')}
        </Button>
      </div>
      <Notice radius="lg" tone="warning">{t('account.runninghub.unavailable')}</Notice>
    </SettingsCard>
  )
}
