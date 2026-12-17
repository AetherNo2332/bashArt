/**
 * tasks 域文案（en-US）。key 与占位符必须与 zh-CN.ts 完全一致。
 */
const messages = {
  'tasks.common.confirm': 'Confirm',
  'tasks.common.cancel': 'Cancel',
  'tasks.common.close': 'Close',
  'tasks.common.retry': 'Retry',
  'tasks.common.loading': 'Loading…',
  'tasks.common.copy': 'Copy',
  'tasks.common.copied': 'Copied',

  'tasks.page.title': 'Task Center',
  'tasks.page.subtitle': 'Track progress, results and failure reasons of submitted generation tasks',
  'tasks.page.new': 'New Task',
  'tasks.page.gap': 'The task backend capability is not wired yet (B-04 / B-02); this is a UI placeholder',

  'tasks.status.all': 'All',
  'tasks.status.active': 'Active',
  'tasks.status.succeeded': 'Completed',
  'tasks.status.failed': 'Failed',
  'tasks.status.queued': 'Queued',
  'tasks.status.running': 'Running',
  'tasks.status.cancelled': 'Cancelled',

  'tasks.view.list': 'List',
  'tasks.view.grid': 'Grid',
  'tasks.view.groupByCanvas': 'Group by canvas',

  'tasks.search.placeholder': 'Search by task title, model, canvas or prompt',

  'tasks.filter.canvas.all': 'All canvases',
  'tasks.filter.kind.all': 'All types',
  'tasks.filter.model.all': 'All models',

  'tasks.kind.image': 'Image',
  'tasks.kind.video': 'Video',
  'tasks.kind.text': 'Text',
  'tasks.kind.audio': 'Audio',
  'tasks.kind.script': 'Script',
  'tasks.kind.drawing': 'Drawing',
  'tasks.kind.frame': 'Frame',

  'tasks.row.credits': '{credits} credits',
  'tasks.row.error': 'Failure reason',
  'tasks.row.details': 'Details',
  'tasks.row.emptyReason': 'No error message',
  'tasks.row.retry': 'Retry',

  'tasks.group.active': 'Active {count}',
  'tasks.group.succeeded': 'Completed {count}',
  'tasks.group.failed': 'Failed {count}',

  'tasks.empty.title': 'No tasks yet',
  'tasks.empty.description': 'Submitted generation tasks will show their progress and results here',
  'tasks.empty.filteredTitle': 'No matching tasks',
  'tasks.empty.filteredDescription': 'Adjust the filters or search keyword and try again',

  'tasks.detail.title': 'Task details',
  'tasks.detail.gallery': 'Result gallery',
  'tasks.detail.prompt': 'Prompt',
  'tasks.detail.logs': 'Run logs',
  'tasks.detail.parameters': 'Parameters',
  'tasks.detail.rawResult': 'Raw result',
  'tasks.detail.model': 'Model',
  'tasks.detail.canvas': 'Canvas',
  'tasks.detail.kind': 'Type',
  'tasks.detail.time': 'Submitted',
  'tasks.detail.id': 'Task ID',
  'tasks.detail.errorTitle': 'Task failed',
  'tasks.detail.exportDiagnostics': 'Export diagnostics',
  'tasks.detail.queryProvider': 'Query provider',
  'tasks.detail.recoverMedia': 'Recover media',
  'tasks.detail.copyId': 'Copy ID',
  'tasks.detail.gapAction': 'This action awaits the backend task capability (B-04)',
  'tasks.detail.noPrompt': 'No prompt yet',
  'tasks.detail.noLogs': 'No run logs yet',
  'tasks.detail.noParameters': 'No parameters yet',
  'tasks.detail.noRawResult': 'No raw result yet',
  'tasks.detail.noGallery': 'No result media yet',

  'tasks.sync.title': 'Media cloud sync',
  'tasks.sync.description': 'Control how media copies are synced at project, canvas and single-item level',
  'tasks.sync.mode.project': 'Project',
  'tasks.sync.mode.canvas': 'Canvas',
  'tasks.sync.mode.single': 'Single item',
  'tasks.sync.localOnly': 'Local cache only',
  'tasks.sync.cloudCopy': 'Cloud copy available',
  'tasks.sync.estimate': 'Capacity will be estimated and confirmed before enabling',
  'tasks.sync.backfill': 'Backfill',
  'tasks.sync.deleteCopy': 'Delete copy',
  'tasks.sync.enable': 'Enable sync',
  'tasks.sync.gap': 'The media sync endpoint awaits the task capability package (B-04)',

  'tasks.action.retryFailed': 'Retry failed task',
  'tasks.action.retryBlocked': 'Retry unavailable for this status',
}

export default messages
