import { useState } from 'react'
import { ChevronDown, ChevronUp } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Notice } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { useStorageJobs } from '../hooks/use-storage-jobs'
import type { AdminPorts } from '../model/ports'
import type { AdminStorageJobRow } from '../model/types'

/**
 * 卸载 / 删除 outbox 作业展开区域：两条运维读轴各自成表，按状态筛选。
 * 数据经 `use-storage-jobs` 从 `AdminPorts` 注入；未接通 / 失败展示空态外壳，不造假回执。
 */

function jobStatusOptions(t: ReturnType<typeof useT>) {
  return [
    { value: '', label: t('admin.resources.jobs.statusAll') },
    { value: 'pending', label: t('admin.resources.jobs.statusPending') },
    { value: 'failed', label: t('admin.resources.jobs.statusFailed') },
  ]
}

function JobTable(props: { title: string; rows: AdminStorageJobRow[]; emptyText: string }) {
  const t = useT()
  const { title, rows, emptyText } = props
  return (
    <div className="overflow-x-auto rounded-md border border-line bg-surface">
      <p className="border-b border-line bg-raised px-3 py-2 text-caption font-semibold text-muted">{title}</p>
      {rows.length === 0 ? (
        <p className="px-3 py-4 text-caption text-muted">{emptyText}</p>
      ) : (
        <table className="w-full border-collapse text-ui">
          <thead>
            <tr className="border-b border-line bg-raised">
              <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                {t('admin.resources.jobs.resourceId')}
              </th>
              <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                {t('admin.resources.jobs.userId')}
              </th>
              <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                {t('admin.resources.jobs.location')}
              </th>
              <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                {t('admin.resources.jobs.attempts')}
              </th>
              <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                {t('admin.resources.jobs.lastError')}
              </th>
              <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                {t('admin.resources.jobs.nextAttemptAt')}
              </th>
            </tr>
          </thead>
          <tbody>
            {rows.map((job) => (
              <tr key={job.id} className="border-b border-line last:border-b-0 hover:bg-raised">
                <td className="max-w-64 truncate px-3 py-2 text-fg">{job.resourceId}</td>
                <td className="max-w-40 truncate px-3 py-2 text-fg">{job.userId}</td>
                <td className="max-w-64 truncate px-3 py-2 text-fg">{job.location}</td>
                <td className="px-3 py-2 text-fg">{job.attempts}</td>
                <td className="max-w-72 truncate px-3 py-2 text-fg">{job.lastError}</td>
                <td className="px-3 py-2 text-fg">{job.nextAttemptAt}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  )
}

export function StorageJobsSection({ ports }: { ports: AdminPorts }) {
  const t = useT()
  const [expanded, setExpanded] = useState(false)
  const { offload, deletion, status, setStatus, loadFailed } = useStorageJobs(ports, expanded)

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Button
          variant="ghost"
          size="sm"
          aria-label={t('admin.resources.jobs.title')}
          onClick={() => setExpanded((current) => !current)}
        >
          {expanded ? <ChevronUp className="h-4 w-4" /> : <ChevronDown className="h-4 w-4" />}
          {t('admin.resources.jobs.title')}
        </Button>
        {expanded ? (
          <Select
            value={status}
            onValueChange={setStatus}
            options={jobStatusOptions(t)}
            aria-label={t('admin.resources.filter.status')}
            className="max-w-40"
          />
        ) : null}
      </div>

      {expanded ? (
        loadFailed ? (
          <Notice tone="danger">{t('admin.resources.jobs.loadFailed')}</Notice>
        ) : (
          <div className="flex flex-col gap-3">
            <JobTable title={t('admin.resources.jobs.offload')} rows={offload} emptyText={t('admin.resources.jobs.empty')} />
            <JobTable title={t('admin.resources.jobs.deletion')} rows={deletion} emptyText={t('admin.resources.jobs.empty')} />
          </div>
        )
      ) : null}
    </div>
  )
}
