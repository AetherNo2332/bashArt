package bootstrap

import (
	porterror "yingce/backend/internal/agent/porterror"
)

// Preserve the original public text and expose both classifications to Is/As.
type step17PortError = porterror.Error

func step17Classify(kind, cause error) error { return porterror.Classify(kind, cause) }
