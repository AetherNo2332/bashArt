package taskstore

import (
	taskapp "yingce/backend/internal/task/application"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"
)

// ShortplayCreationTx returns the exact transaction repository as the
// shortplay creation port. It accepts only the task store's own transaction
// wrapper and never substitutes the root handle.
func ShortplayCreationTx(port taskapp.StoreTxPort) (shortplayadapter.CreationTxPort, bool) {
	repo, ok := RepoFromTxPort(port)
	if !ok {
		return nil, false
	}
	return repo, true
}
