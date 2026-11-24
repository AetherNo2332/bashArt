package app

// 本地磁盘准入：给 PostgreSQL/WAL、日志与恢复检查点留出余量。
//
// 这是**准入判断**而不是预留：并发 IO 仍可能在这之后把磁盘写满，所以真正的写入路径
// 依然要检查每一步 write/sync 的错误并保持可恢复。它的作用是把「磁盘快满了还继续收活」
// 变成明确的 503，而不是让用户提交后才在写入阶段失败。

// storageDiskReserveBytes 是必须留出的余量（1 GiB）。
const storageDiskReserveBytes int64 = 1 << 30

// validateLocalDiskCapacity 判断当前磁盘能否容纳 incoming 字节。
//
// 拒绝的四种情况：磁盘信息不可用、目录不可写、incoming 为负、剩余空间不足以
// 「容纳本次写入 + 保留余量」。返回 503，提示里说明已有作品不会重新生成。
func validateLocalDiskCapacity(disk SystemPerformanceDisk, incoming int64) error {
	if !disk.Available || !disk.Writable || incoming < 0 {
		return NewAppError(503, "服务器存储空间不足或暂不可写，请稍后重试；已有作品不会重新生成")
	}
	if disk.FreeBytes < uint64(storageDiskReserveBytes) {
		return NewAppError(503, "服务器存储空间不足或暂不可写，请稍后重试；已有作品不会重新生成")
	}
	if uint64(incoming) > disk.FreeBytes-uint64(storageDiskReserveBytes) {
		return NewAppError(503, "服务器存储空间不足或暂不可写，请稍后重试；已有作品不会重新生成")
	}
	return nil
}

// requireLocalDiskCapacity 采集指定路径所在磁盘的可用空间后再判断。
func requireLocalDiskCapacity(path string, incoming int64) error {
	return validateLocalDiskCapacity(collectSystemDisk(path), incoming)
}
