// G21 负例：端口文件引入别域类型（端口只收本域自有类型）。
import type { OtherDto } from '@/features/alpha/model/types'

export interface BetaPorts {
  inspect(item: OtherDto): void
}
