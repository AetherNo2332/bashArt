/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_API_BASE?: string
  readonly VITE_CANVAS_BACKEND?: 'fake' | 'http'
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}