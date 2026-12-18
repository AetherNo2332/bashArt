/**
 * workbench 域唯一文案落点（zh-CN 为源语言）。
 * 只放译文，不放逻辑；新增 key 必须同批补全所有支持语言，占位符两语言一致。
 */
const messages = {
  'workbench.common.close': '关闭',
  'workbench.common.retry': '重试',
  'workbench.common.cancel': '取消',
  'workbench.common.refresh': '刷新',

  'workbench.page.title.image': '图片工作台',
  'workbench.page.title.video': '视频工作台',
  'workbench.page.subtitle.image': '选择场景与参考素材，描述画面并生成图片',
  'workbench.page.subtitle.video': '选择场景与参考素材，描述镜头并生成视频',
  'workbench.page.tab.compose': '创作',
  'workbench.page.tab.gallery': '作品',

  'workbench.scene.label': '出品场景',
  'workbench.scene.current': '当前场景',
  'workbench.scene.openLibrary': '全部场景',
  'workbench.scene.freeCreate': '自由创作',

  'workbench.sceneLibrary.title': '出品场景库',
  'workbench.sceneLibrary.searchPlaceholder': '搜索场景名称、描述',
  'workbench.sceneLibrary.allCategories': '全部分类',
  'workbench.sceneLibrary.emptyTitle': '暂无可用场景',

  'workbench.reference.label': '参考素材',
  'workbench.reference.slot.firstFrame': '首帧',
  'workbench.reference.slot.lastFrame': '尾帧',
  'workbench.reference.slot.reference': '参考',
  'workbench.reference.chooseFromLibrary': '从素材库选择',
  'workbench.reference.emptySlot': '未添加素材',

  'workbench.prompt.label': '画面描述',
  'workbench.prompt.placeholder': '描述想要的画面，输入 @ 可引用参考素材',
  'workbench.prompt.remaining': '还可输入 {count} 字',
  'workbench.prompt.presets': '场景预设',
  'workbench.prompt.phraseTab.background': '背景',
  'workbench.prompt.phraseTab.light': '光线',
  'workbench.prompt.phraseTab.composition': '构图',
  'workbench.prompt.phraseTab.style': '风格',
  'workbench.prompt.phraseTab.camera': '运镜',
  'workbench.prompt.phraseTab.rhythm': '节奏',
  'workbench.prompt.phraseTab.atmosphere': '氛围',
  'workbench.prompt.mentionEmpty': '暂无可引用的素材',
  'workbench.prompt.mentionTrigger': '引用素材',

  'workbench.spec.model': '模型',
  'workbench.spec.specification': '规格',
  'workbench.spec.audio': '生成音频',
  'workbench.spec.watermark': '水印',

  'workbench.count.label': '生成数量',
  'workbench.count.max': '单次最多 {max} 张',

  'workbench.footer.quoteUnavailable': '报价暂不可用',
  'workbench.footer.quoteEstimate': '预计 {credits} 积分',
  'workbench.footer.submit': '开始生成',
  'workbench.footer.submitGap': '生成与任务链路待接入，暂不可提交',

  'workbench.gallery.filter.all': '全部',
  'workbench.gallery.filter.running': '进行中',
  'workbench.gallery.filter.succeeded': '已完成',
  'workbench.gallery.filter.failed': '失败',
  'workbench.gallery.searchPlaceholder': '搜索提示词、模型、规格',
  'workbench.gallery.emptyTitle': '暂无生成记录',
  'workbench.gallery.emptyBody': '提交生成后，批次作品会展示在这里',
  'workbench.gallery.moreRecordsHint': '更早的记录可在任务中心查看',
  'workbench.gallery.action.reuseParams': '复用参数',
  'workbench.gallery.action.copyPrompt': '复制提示词',
  'workbench.gallery.action.downloadAll': '下载全部',
  'workbench.gallery.action.more': '更多操作',

  'workbench.viewer.title': '作品预览',
  'workbench.viewer.download': '下载',
  'workbench.viewer.useAsReference': '用作参考图',
  'workbench.viewer.makeVideo': '做成视频',
  'workbench.viewer.actionGap': '素材与产物操作待接入',

  'workbench.error.unavailable': '功能待接入，暂不可用',
  'workbench.error.validation': '提交内容不合法，请检查后重试',
  'workbench.error.conflict': '状态已变更，请刷新后重试',
  'workbench.error.not_found': '记录不存在或已被删除',
  'workbench.error.unknown': '操作失败，请稍后重试',
}

export default messages
