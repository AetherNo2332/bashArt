// G51 negative: second origin runtime / VITE_API_ORIGIN breaks the single /api chain.
export const originBaseUrl = import.meta.env.VITE_API_ORIGIN ?? ''
export const originRuntime = { baseUrl: originBaseUrl }
