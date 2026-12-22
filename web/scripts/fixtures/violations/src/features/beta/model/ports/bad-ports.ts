// G21 负例：子目录形态（一轴一文件）的端口文件引入别域类型（端口只收本域自有类型）。
// 端口声明挪进 model/ports/ 子目录后，G21 仍须生效——否则「拆进子目录」就成了免检通道。
import type { OtherDto } from '@/features/alpha/model/types'

export interface BetaCatalogPorts {
  inspect(item: OtherDto): void
}
