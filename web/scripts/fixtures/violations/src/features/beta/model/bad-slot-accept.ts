// 故意违规夹具：手写槽位接受关系表（第二份清单）+ 按节点类型字面量分派。
// 期望：declaration-mirror 报出两条。
export const acceptKinds = ['media.image', 'text']

export const isVideoNode = (node: { type: string }): boolean => node.type === 'video'