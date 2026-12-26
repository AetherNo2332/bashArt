/**
 * 跨 feature 的技能目录变更通知（仅事件名与轻薄订阅封装，无状态、无业务语义）。
 * 技能页在安装 / 加入 / 移除 / 保存 / 发布 / 删除成功后发出；Agent 侧边栏订阅后重拉 listSkills。
 */

export const SKILLS_CHANGED_EVENT = 'bashcanvas:skills-changed'

export function emitSkillsChanged(): void {
  if (typeof window === 'undefined' || typeof window.dispatchEvent !== 'function') return
  window.dispatchEvent(new Event(SKILLS_CHANGED_EVENT))
}

export function subscribeSkillsChanged(listener: () => void): () => void {
  if (typeof window === 'undefined' || typeof window.addEventListener !== 'function') {
    return () => {}
  }
  window.addEventListener(SKILLS_CHANGED_EVENT, listener)
  return () => {
    window.removeEventListener(SKILLS_CHANGED_EVENT, listener)
  }
}
