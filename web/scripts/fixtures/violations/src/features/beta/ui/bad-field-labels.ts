// 夹具：key→文案映射表（`canvas.nodePanel.field.*`）→ 触发 declaration-mirror（标签侧）。
// 字段标签的约定是 `canvas.field.<key>`，由 i18n:gen 对照声明校验；mapping 表即第二份字段清单。
export const LABELS = {
  prompt: 'canvas.nodePanel.field.prompt',
  count: 'canvas.nodePanel.field.count',
} as const