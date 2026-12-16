// 夹具：手写第二份字段清单（无 generated import + path 字面量）→ 触发 declaration-mirror。
export const FIELDS = [
  { key: 'x', path: 'geometry.x', domain: 'structural', kind: 'number' },
  { key: 'content', path: 'content.text', domain: 'content', kind: 'string' },
]