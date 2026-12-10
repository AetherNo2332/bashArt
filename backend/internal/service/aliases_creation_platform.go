package service

import (
	cpapp "yingce/backend/internal/creationplatform/application"
)

// 创作平台合同由 internal/creationplatform 定义；这里只为 handler 再导出错误映射。
var CreationPlatformError = cpapp.PlatformError
