/**
 * 装配层（app/）自己的文案落点：产品外壳、主题/语言控件与错误页。
 * 只放译文；key 一律 `app.` 前缀，与各业务域（`canvas.` 等）不重叠。
 */
const messages = {
  'app.brand.name': 'bashArt',
  'app.nav.label': '主导航',
  'app.nav.creation': '创作',
  'app.nav.canvas': '画布',
  'app.nav.assets': '资产',
  'app.nav.tasks': '任务',
  'app.nav.workbench': '工作台',
  'app.nav.drama': '短剧',
  'app.nav.ecommerce': '电商',
  'app.nav.skills': '技能',
  'app.nav.settings': '设置',
  'app.nav.admin': '后台',
  'app.route.auth': '登录与注册',
  'app.route.welcome': '欢迎页',
  'app.route.shareCanvas': '画布分享',
  'app.placeholder.title': '页面占位',
  'app.placeholder.body': '该路由已注册，页面内容将在后续批次接入。',
  'app.theme.label': '外观',
  'app.theme.light': '浅色',
  'app.theme.dark': '深色',
  'app.theme.system': '跟随系统',
  'app.language.label': '语言',
  'app.error.routeTitle': '页面加载失败',
  'app.error.routeBody': '请刷新重试；连续失败请查看控制台。',
  'app.notFound.title': '页面不存在',
  'app.notFound.body': '该地址没有对应页面。',
  'app.notFound.back': '返回首页',
} as const

export default messages