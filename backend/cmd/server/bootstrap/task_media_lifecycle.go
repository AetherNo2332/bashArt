package bootstrap

import (
	"yingce/backend/internal/taskadapters/media"
)

// mediaLifecycle resolves the one task application runtime lazily. It is an
// alias so generation composition keeps constructing the adapter with the
// original field name while the implementation lives in the task adapter.
type mediaLifecycle = media.Lifecycle
