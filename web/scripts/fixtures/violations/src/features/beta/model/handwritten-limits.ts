// 夹具：手写第二份跨端数值清单（生成物派生键名 → 字面量数值）→ 触发 handwritten-limit-mirror。
// 真源在后端生成物 web/src/features/drama/model/generated/drama-limits.json，前端只许 import 它。
export const LIMITS = {
  maxConcurrency: 16,
  maxChapterChars: 60000,
}
