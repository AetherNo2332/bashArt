/**
 * 回跳路径安全收敛（纯函数）：只放行以单个 `/` 开头的站内绝对路径。
 *
 * 登录成功后的 `next` 来自 URL 参数，属不可信输入；开放重定向的所有常见变形一律回退 '/'
 * ——不把用户送到别的站点，也不把外部 URL 交给 router：
 *  - 非 `/` 开头：`https://evil.com`、`javascript:…`、相对路径；
 *  - `//` / `///` 开头：协议相对 URL（`//evil.com`）；
 *  - 含反斜杠：浏览器把 `\` 归一成 `/`，`/\evil.com` 等价于 `//evil.com`；
 *  - 含控制字符：浏览器解析 URL 时剥离 `\t` `\n` `\r`，可拼出协议相对 URL。
 *
 * 纯值进纯值出，不依赖 router / DOM / React，落在 model/ 保持可窄测。
 */
export function resolveSafeNext(raw: string | null | undefined): string {
  if (!raw || !raw.startsWith('/')) return '/'
  if (raw.startsWith('//')) return '/'
  if (raw.includes('\\')) return '/'
  if (/[\u0000-\u001F\u007F]/.test(raw)) return '/'
  return raw
}
