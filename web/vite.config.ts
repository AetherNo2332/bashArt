import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { relative } from 'node:path'
import { fileURLToPath, URL } from 'node:url'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig, type Plugin } from 'vite'

const webRoot = fileURLToPath(new URL('.', import.meta.url))

/**
 * dev 代理目标默认 8080，对应后端 `BASHART_HTTP_ADDR` 的默认值（`:8080`）。
 * 本机 8080 若被其他进程占用，用 `VITE_API_PROXY_TARGET` 指到本项目后端实际端口。
 * 生产环境由部署层反代 `/api`，不走此 dev proxy；仅 `server.proxy` 生效，不改 fetch 的 `/api` 基址。
 */
const apiTarget = process.env.VITE_API_PROXY_TARGET ?? 'http://127.0.0.1:8080'

/** 把 Rollup 的 module id 归一化成守卫可读路径；虚拟模块（\0 前缀）原样保留。 */
function normalizeModuleId(id: string): string {
  if (id.startsWith('\0')) return id
  const rel = relative(webRoot, id).replace(/\\/g, '/')
  return rel.startsWith('..') ? id.replace(/\\/g, '/') : rel
}

/**
 * Vite/Rolldown 的 build manifest 只有 file/src/imports，不含模块级来源，
 * 产物侧无法核验分层归属。该 plugin 在 generateBundle 把每个 chunk 的
 * module id 列表写成 sidecar，供 bundle-guard.mjs 执行 B1/B2/B3 结构判据。
 */
function bundleModuleSidecar(): Plugin {
  return {
    name: 'bundle-module-sidecar',
    apply: 'build',
    generateBundle(_options, bundle) {
      const sidecar: Record<string, string[]> = {}
      for (const [fileName, output] of Object.entries(bundle)) {
        if (output.type !== 'chunk') continue
        sidecar[fileName] = Object.keys(output.modules).map(normalizeModuleId)
      }
      const outDir = fileURLToPath(new URL('./dist/.vite/', import.meta.url))
      mkdirSync(outDir, { recursive: true })
      writeFileSync(
        fileURLToPath(new URL('./dist/.vite/bundle-modules.json', import.meta.url)),
        JSON.stringify(sidecar, null, 2) + '\n',
        'utf8',
      )
    },
  }
}

/**
 * 启动壳文案注入：index.html 在入口模块执行前就要显示文字，无法等到 i18n runtime。
 * 真源仍是 src/app/messages/<locale>.ts；gen-i18n 生成 boot-messages.json，这里在 dev/build
 * 时替换 index.html 的 `/*__BOOT_I18N__* / null` 占位（源码不包含任何硬编码文案）。
 */
function bootI18n(): Plugin {
  return {
    name: 'boot-i18n',
    transformIndexHtml(html) {
      const marker = '/*__BOOT_I18N__*/ null'
      if (!html.includes(marker)) {
        throw new Error('index.html 缺少启动壳文案占位 /*__BOOT_I18N__*/ null')
      }
      const file = fileURLToPath(new URL('./src/i18n/generated/boot-messages.json', import.meta.url))
      const json = JSON.stringify(JSON.parse(readFileSync(file, 'utf8')))
      return html.replace(marker, json)
    },
  }
}

/**
 * 资源模型（对应 docs/gen2 §4）：
 * - 唯一稳定 index.html，hash 产物长缓存；
 * - 不设递归合并 vendor group，避免 L2/L3 资源被拖进入口图；
 * - 当前路由 chunk 由 app/router 懒加载，入口只含壳与 i18n 门。
 */
export default defineConfig({
  plugins: [bootI18n(), react(), tailwindcss(), bundleModuleSidecar()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  build: {
    target: 'es2022',
    sourcemap: false,
    manifest: true,
    rollupOptions: {
      output: {
        // 只按"运行时边界"分组：框架运行时 + React。业务代码一律按路由/功能切。
        manualChunks(id) {
          if (id.includes('node_modules/react') || id.includes('node_modules/scheduler')) {
            return 'vendor-react'
          }
          return undefined
        },
      },
    },
  },
  server: {
    port: 5273,
    proxy: {
      // 后端实际挂在 /api/* 的路由保留前缀；其余（如 /identity/*、/admin/*、/assets/*）
      // 挂在根路径，转发时剥掉 /api 前缀避免 404。
      '/api': {
        target: apiTarget,
        changeOrigin: true,
        rewrite: (path) =>
          /^\/api\/(models|canvases|tasks|workbench|projects|drama|admin\/projects\/summary)(\/|\?|$)/.test(path)
            ? path
            : path.replace(/^\/api/, ''),
      },
    },
  },
})
