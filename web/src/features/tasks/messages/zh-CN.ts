/**
 * tasks 域唯一文案落点（zh-CN 为源语言）。
 * 只放译文，不放逻辑；新增 key 必须同批补全所有支持语言，占位符两语言一致。
 */
const messages = {
  'tasks.common.confirm': '确定',
  'tasks.common.cancel': '取消',
  'tasks.common.close': '关闭',
  'tasks.common.retry': '重试',
  'tasks.common.loading': '加载中…',
  'tasks.common.copy': '复制',
  'tasks.common.copied': '已复制',

  'tasks.page.title': '任务中心',
  'tasks.page.subtitle': '查看提交生成任务的进度、结果与失败原因',
  'tasks.page.new': '新建任务',
  'tasks.page.gap': '任务后端能力尚未接入（B-04 / B-02），当前为界面占位',

  'tasks.status.all': '全部',
  'tasks.status.active': '进行中',
  'tasks.status.succeeded': '已完成',
  'tasks.status.failed': '失败',
  'tasks.status.queued': '排队中',
  'tasks.status.running': '生成中',
  'tasks.status.cancelled': '已取消',

  'tasks.view.list': '列表',
  'tasks.view.grid': '网格',
  'tasks.view.groupByCanvas': '按画布分组',

  'tasks.search.placeholder': '搜索任务标题、模型、画布或提示词',

  'tasks.filter.canvas.all': '全部画布',
  'tasks.filter.kind.all': '全部类型',
  'tasks.filter.model.all': '全部模型',

  'tasks.kind.image': '图片',
  'tasks.kind.video': '视频',
  'tasks.kind.text': '文本',
  'tasks.kind.audio': '音频',
  'tasks.kind.script': '脚本',
  'tasks.kind.drawing': '绘图',
  'tasks.kind.frame': '分镜',

  'tasks.row.credits': '{credits} 积分',
  'tasks.row.error': '失败原因',
  'tasks.row.details': '详情',
  'tasks.row.emptyReason': '无错误信息',
  'tasks.row.retry': '重试',

  'tasks.group.active': '进行中 {count}',
  'tasks.group.succeeded': '已完成 {count}',
  'tasks.group.failed': '失败 {count}',

  'tasks.empty.title': '暂无任务',
  'tasks.empty.description': '提交生成任务后，会在这里展示进度与结果',
  'tasks.empty.filteredTitle': '没有匹配的任务',
  'tasks.empty.filteredDescription': '调整筛选条件或搜索关键词后重试',

  'tasks.detail.title': '任务详情',
  'tasks.detail.gallery': '结果画廊',
  'tasks.detail.prompt': '提示词',
  'tasks.detail.logs': '运行日志',
  'tasks.detail.parameters': '参数',
  'tasks.detail.rawResult': '原始结果',
  'tasks.detail.model': '模型',
  'tasks.detail.canvas': '所属画布',
  'tasks.detail.kind': '类型',
  'tasks.detail.time': '提交时间',
  'tasks.detail.id': '任务 ID',
  'tasks.detail.errorTitle': '任务失败',
  'tasks.detail.exportDiagnostics': '导出诊断',
  'tasks.detail.queryProvider': '查询上游',
  'tasks.detail.recoverMedia': '恢复媒体',
  'tasks.detail.copyId': '复制 ID',
  'tasks.detail.gapAction': '该动作待后端任务能力接入（B-04）',
  'tasks.detail.noPrompt': '暂无提示词',
  'tasks.detail.noLogs': '暂无运行日志',
  'tasks.detail.noParameters': '暂无参数',
  'tasks.detail.noRawResult': '暂无原始结果',
  'tasks.detail.noGallery': '暂无结果媒体',

  'tasks.sync.title': '媒体云同步',
  'tasks.sync.description': '控制媒体副本在项目、画布与单图级别的同步规则',
  'tasks.sync.mode.project': '项目级',
  'tasks.sync.mode.canvas': '画布级',
  'tasks.sync.mode.single': '单图级',
  'tasks.sync.localOnly': '仅本机缓存',
  'tasks.sync.cloudCopy': '已有云端副本',
  'tasks.sync.estimate': '开启前将预估占用容量并确认',
  'tasks.sync.backfill': '补传',
  'tasks.sync.deleteCopy': '删除副本',
  'tasks.sync.enable': '开启同步',
  'tasks.sync.gap': '媒体同步端点待任务能力包接入（B-04）',

  'tasks.action.retryFailed': '重试失败任务',
  'tasks.action.retryBlocked': '当前状态不可重试',
}

export default messages
