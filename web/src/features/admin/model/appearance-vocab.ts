/**
 * 站点外观「版本更新公告」闭词表与分类描述的本域再导出（唯一真源 policysettings 能力包）。
 *
 * G31 只允许 features 以 `import type` 引用能力包合同；闭词表常量 / 类型 / 纯判断函数
 * 经本域 model 再导出交给 form 与 pane 消费，不在 admin 域复制第二份枚举或类型分支。
 */
export {
  APPEARANCE_UPDATE_BLOCK_TYPES,
  APPEARANCE_UPDATE_LAYOUTS,
  isAppearanceTextBlockType,
  type AppearanceUpdateBlockType,
  type AppearanceUpdateLayout,
} from '@/capabilities/policysettings'
