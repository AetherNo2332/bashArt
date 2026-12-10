package handler

import "yingce/backend/cmd/server/bootstrap"

// These assignments keep existing service-backed fixtures honest without
// widening the production handler contracts to the concrete service.
var (
	_ TaskMediaPort          = (*bootstrap.Host)(nil)
	_ CustomRelayMessagePort = (*bootstrap.Host)(nil)
)
