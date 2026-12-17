export type { AsyncKvPort, LocalKvPort } from './ports'
export { createFakeKvStore } from './fake-storage'
export type { FakeKvStore } from './fake-storage'

// 浏览器适配器（createBrowserLocalKvPort / createBrowserAsyncKvPort）只允许
// app 装配层深路径 import，不在本门面导出。
