// G25 负例：hooks 层直连 services（适配器只落 app/ 与 services/api 线合同）。
import { http } from '@/services/api/http'

export const caller = http
