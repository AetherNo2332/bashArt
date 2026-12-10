package application

func mediaStageLabel(stage string) string {
	switch stage {
	case "download":
		return "下载结果失败"
	case "upload":
		return "上传 OSS 失败"
	case "local_save":
		return "保存本地文件失败"
	case "register":
		return "登记作品失败"
	case "local_fallback":
		return "本地兜底保存失败"
	case "offload":
		return "同步对象存储失败"
	default:
		return "记录恢复信息失败"
	}
}
