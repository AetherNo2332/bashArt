import { fileURLToPath, URL } from 'node:url'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

/**
 * 资源模型（对应 docs/gen2 §4）：
 * - 唯一稳定 index.html，hash 产物长缓存；
 * - 不设递归合并 vendor group，避免 L2/L3 资源被拖进入口图；
 * - 当前路由 chunk 由 app/router 懒加载，入口只含壳与 i18n 门。
 */
export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  build: {
    target: 'es2022',
    sourcemap: false,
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
  },
})