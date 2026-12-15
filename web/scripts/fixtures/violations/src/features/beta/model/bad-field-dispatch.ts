// 夹具：按声明字段名分派控件（`field.key === 'prompt'`）→ 触发 declaration-mirror（控件侧）。
// 控件形状必须来自声明的 `control`，面板不得二次判断字段名。
export function controlFor(field: { key: string }): 'textarea' | 'input' {
  return field.key === 'prompt' ? 'textarea' : 'input'
}