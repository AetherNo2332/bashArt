import { useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { FieldRow } from '@/shared/ui/field-row'
import { Notice } from '@/shared/ui/notice'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

/**
 * OSS 存储配置：endpoint / bucket / region / 密钥 / 路径前缀。
 * 存储合同未对齐，表单与保存 disabled，只渲染外壳。
 */
export function StoragePane(_props: PaneProps) {
  const t = useT()
  const [endpoint, setEndpoint] = useState('')
  const [bucket, setBucket] = useState('')
  const [region, setRegion] = useState('')
  const [accessKey, setAccessKey] = useState('')
  const [secretKey, setSecretKey] = useState('')
  const [prefix, setPrefix] = useState('')

  return (
    <SettingsCard title={t('account.storage.title')} description={t('account.storage.description')}>
      <div className="grid gap-4 sm:grid-cols-2">
        <FieldRow label={t('account.storage.endpoint')} htmlFor="account-storage-endpoint">
          <Input
            id="account-storage-endpoint"
            value={endpoint}
            disabled
            onChange={(event) => setEndpoint(event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('account.storage.bucket')} htmlFor="account-storage-bucket">
          <Input
            id="account-storage-bucket"
            value={bucket}
            disabled
            onChange={(event) => setBucket(event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('account.storage.region')} htmlFor="account-storage-region">
          <Input
            id="account-storage-region"
            value={region}
            disabled
            onChange={(event) => setRegion(event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('account.storage.prefix')} htmlFor="account-storage-prefix">
          <Input
            id="account-storage-prefix"
            value={prefix}
            disabled
            onChange={(event) => setPrefix(event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('account.storage.accessKey')} htmlFor="account-storage-access">
          <Input
            id="account-storage-access"
            value={accessKey}
            disabled
            onChange={(event) => setAccessKey(event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('account.storage.secretKey')} htmlFor="account-storage-secret">
          <Input
            id="account-storage-secret"
            type="password"
            value={secretKey}
            disabled
            onChange={(event) => setSecretKey(event.target.value)}
          />
        </FieldRow>
      </div>
      <div className="flex justify-end">
        <Button variant="default" size="sm" disabled>
          {t('account.storage.save')}
        </Button>
      </div>
      <Notice radius="lg" tone="warning">{t('account.storage.unavailable')}</Notice>
    </SettingsCard>
  )
}
